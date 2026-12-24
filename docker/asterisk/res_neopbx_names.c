/*
 * NeoPBX: the lines' host names, from the server instead of from DNS.
 *
 * Copyright (C) 2026, the NeoPBX contributors
 *
 * This program is free software, distributed under the terms of
 * the GNU General Public License Version 2. See the LICENSE file
 * at the top of the Asterisk source tree.
 */

/*! \file
 *
 * \brief A DNS resolver for Asterisk's own lookups (dns_core), before the system's. It
 * answers for the host names in neopbx_names.conf with the records in that file and asks
 * nobody: the server looked them up and checked them. Every other name goes to the
 * system's name server, as without this module. docs/asterisk-config.md in NeoPBX's
 * repository has the rules.
 *
 * SIP requests to a line keep the provider's name in the Request-URI and for the
 * certificate check, since only where the name leads comes from here. All the servers of
 * a name are in the file, in the order of its SRV records, so Asterisk goes on to the
 * next one as with DNS. A record type that is not in the file, such as NAPTR, has the
 * answer that there is none.
 *
 * An SRV record in the file names an address, not another host, and an address asked for
 * as a name is its own answer: no second name is looked up on the way.
 *
 * A name that leaves the file keeps its last records for an hour: a line that was taken
 * away still signs off at its provider.
 *
 * The file is read when the module loads and at its reload, as a whole or not at all: a
 * file that is gone, broken or not complete changes nothing. A name without a record in
 * a complete file has the answer that there is none, at once.
 *
 * The names nobody has in the file are asked for with ast_search_dns_ex on a thread of
 * their own, one after the other, which is what Asterisk's own resolver does. A resolver
 * cannot hand a query on to another one: which one a query has is fixed when it is made.
 */

/*** MODULEINFO
	<support_level>extended</support_level>
 ***/

#include "asterisk.h"

#include <arpa/inet.h>
#include <arpa/nameser.h>
#include <netdb.h>
#include <resolv.h>
#include <time.h>
#include <unistd.h>

#include "asterisk/astobj2.h"
#include "asterisk/config.h"
#include "asterisk/dns.h"
#include "asterisk/dns_core.h"
#include "asterisk/dns_resolver.h"
#include "asterisk/module.h"
#include "asterisk/strings.h"
#include "asterisk/taskprocessor.h"
#include "asterisk/utils.h"
#include "asterisk/vector.h"

#define CONFIG_FILE "neopbx_names.conf"
/*! \brief How long a name that left the file keeps its last records */
#define KEPT_SECONDS 3600
/*! \brief The time to live in an answer; Asterisk asks again for every request */
#define ANSWER_TTL 60
#define NAME_SIZE 254
/*! \brief A name with the longest prefix of a service, "_sips._tcp." */
#define SERVICE_SIZE (NAME_SIZE + 11)
/*! \brief The most entries of the file */
#define MAX_ENTRIES 20000
/*! \brief The most lookups that wait for the system's name server; more fail at once */
#define MAX_WAITING 400
/*! \brief Priority, weight, port and an address as a name */
#define SRV_SIZE (6 + INET6_ADDRSTRLEN + 2)

struct record {
	int type;
	int size;
	unsigned char data[SRV_SIZE];
};

/*! \brief A name, or a name with the prefix of a service, and its records */
struct name {
	AST_VECTOR(, struct record) records;
	/*! \brief When the name is forgotten; 0 while it is in the file */
	time_t until;
	char name[0];
};

/*! \brief The names in use, replaced as a whole by a reload */
static AO2_GLOBAL_OBJ_STATIC(names);

/*! \brief Answers from the file wait for no name server */
static struct ast_taskprocessor *names_tp;
static struct ast_taskprocessor *system_tp;

AO2_STRING_FIELD_CASE_HASH_FN(name, name)
AO2_STRING_FIELD_CASE_CMP_FN(name, name)

static void name_destroy(void *obj)
{
	struct name *name = obj;

	AST_VECTOR_FREE(&name->records);
}

/*! \brief The entry of a name in a table, made when it is not there */
static struct name *name_get(struct ao2_container *table, const char *key)
{
	struct name *name = ao2_find(table, key, OBJ_SEARCH_KEY);

	if (name) {
		return name;
	}
	name = ao2_alloc_options(sizeof(*name) + strlen(key) + 1, name_destroy, AO2_ALLOC_OPT_LOCK_NOLOCK);
	if (!name) {
		return NULL;
	}
	strcpy(name->name, key); /* SAFE */
	if (AST_VECTOR_INIT(&name->records, 2) || !ao2_link(table, name)) {
		ao2_ref(name, -1);
		return NULL;
	}
	return name;
}

static int name_add(struct ao2_container *table, const char *key, const struct record *record)
{
	struct name *name = name_get(table, key);
	int res;

	if (!name) {
		return -1;
	}
	res = record ? AST_VECTOR_APPEND(&name->records, *record) : 0;
	ao2_ref(name, -1);
	return res;
}

/*! \brief The record of an address, -1 when the text is none */
static int address_record(const char *text, struct record *record)
{
	if (inet_pton(AF_INET, text, record->data) == 1) {
		record->type = T_A;
		record->size = sizeof(struct in_addr);
		return 0;
	}
	if (inet_pton(AF_INET6, text, record->data) == 1) {
		record->type = T_AAAA;
		record->size = sizeof(struct in6_addr);
		return 0;
	}
	return -1;
}

/*! \brief "name = <name>" */
static int read_name(struct ao2_container *table, const char *value)
{
	char key[NAME_SIZE], rest;

	return sscanf(value, "%253s %c", key, &rest) != 1 ? -1 : name_add(table, key, NULL);
}

/*! \brief "address = <name> <address>" */
static int read_address(struct ao2_container *table, const char *value)
{
	char key[NAME_SIZE], text[INET6_ADDRSTRLEN], rest;
	struct record record;

	if (sscanf(value, "%253s %45s %c", key, text, &rest) != 2 || address_record(text, &record)) {
		return -1;
	}
	return name_add(table, key, &record);
}

/*! \brief "srv = <service>.<name> <priority> <weight> <port> <address>" */
static int read_srv(struct ao2_container *table, const char *value)
{
	char key[SERVICE_SIZE], text[INET6_ADDRSTRLEN], rest;
	unsigned short priority, weight, port;
	struct record record, address;
	unsigned char *at = record.data;
	const char *label;
	size_t len;

	if (sscanf(value, "%264s %5hu %5hu %5hu %45s %c", key, &priority, &weight, &port, text, &rest) != 5
		|| address_record(text, &address)) {
		return -1;
	}
	NS_PUT16(priority, at);
	NS_PUT16(weight, at);
	NS_PUT16(port, at);
	for (label = text; ; label += len + 1) {
		len = strcspn(label, ".");
		*at++ = len;
		memcpy(at, label, len);
		at += len;
		if (!label[len]) {
			break;
		}
	}
	*at++ = 0;
	record.type = T_SRV;
	record.size = at - record.data;
	return name_add(table, key, &record);
}

/*! \brief The host name in a question: without the prefix of a service */
static const char *host_of(const char *question)
{
	static const char *services[] = { "_sip._udp.", "_sip._tcp.", "_sips._tcp." };
	size_t i;

	for (i = 0; i < ARRAY_LEN(services); i++) {
		if (!strncasecmp(question, services[i], strlen(services[i]))) {
			return question + strlen(services[i]);
		}
	}
	return question;
}

/*! \brief Whether the file has a name; one that is only kept does not count */
static int in_file(struct ao2_container *table, const char *key)
{
	struct name *name = ao2_find(table, key, OBJ_SEARCH_KEY);
	int res = name && !name->until;

	ao2_cleanup(name);
	return res;
}

/*!
 * \brief The names of the last table that are not in the new one stay for a while
 *
 * Only whole names: when the file has the host, it also says which services the host has,
 * and one it no longer lists is gone at once.
 */
static int keep_names(struct ao2_container *table, struct ao2_container *last)
{
	struct ao2_iterator it = ao2_iterator_init(last, 0);
	time_t now = time(NULL);
	struct name *old;
	int res = 0;

	for (; !res && (old = ao2_iterator_next(&it)); ao2_ref(old, -1)) {
		struct name *kept;
		size_t i;

		if (in_file(table, old->name) || in_file(table, host_of(old->name))
			|| (old->until && old->until <= now)) {
			continue;
		}
		if (!(kept = name_get(table, old->name))) {
			res = -1;
			continue;
		}
		kept->until = old->until ? old->until : now + KEPT_SECONDS;
		for (i = 0; !res && i < AST_VECTOR_SIZE(&old->records); i++) {
			res = AST_VECTOR_APPEND(&kept->records, AST_VECTOR_GET(&old->records, i));
		}
		ao2_ref(kept, -1);
	}
	ao2_iterator_destroy(&it);
	return res;
}

static int names_load(int reload)
{
	/* Read each time: a file that could not be used must fail the next reload too */
	struct ast_flags flags = { 0 };
	struct ast_config *cfg = ast_config_load(CONFIG_FILE, flags);
	struct ao2_container *table, *last;
	struct ast_variable *var;
	int res = 0, entries = 0, complete = 0;

	if (cfg == CONFIG_STATUS_FILEMISSING && !reload) {
		/* A server from before this module: every name is the system's */
		return 0;
	}
	if (!cfg || cfg == CONFIG_STATUS_FILEMISSING || cfg == CONFIG_STATUS_FILEINVALID) {
		ast_log(LOG_ERROR, "%s cannot be read, the lines' names stay as they were\n", CONFIG_FILE);
		return -1;
	}
	table = ao2_container_alloc_hash(AO2_ALLOC_OPT_LOCK_NOLOCK, 0, 61, name_hash_fn, NULL, name_cmp_fn);
	if (!table) {
		ast_config_destroy(cfg);
		return -1;
	}
	for (var = ast_variable_browse(cfg, "names"); var && !res; var = var->next) {
		if (complete || ++entries > MAX_ENTRIES) {
			res = -1;
		} else if (!strcasecmp(var->name, "name")) {
			res = read_name(table, var->value);
		} else if (!strcasecmp(var->name, "address")) {
			res = read_address(table, var->value);
		} else if (!strcasecmp(var->name, "srv")) {
			res = read_srv(table, var->value);
		} else if (!strcasecmp(var->name, "source")) {
			/* The server's own: where the name's calls come from (identify) */
			continue;
		} else {
			/* The server's last line, so half a file is seen */
			complete = !strcasecmp(var->name, "complete");
			res = complete ? 0 : -1;
		}
		if (res) {
			ast_log(LOG_ERROR, "%s line %d cannot be used, the lines' names stay as they were\n",
				CONFIG_FILE, var->lineno);
		}
	}
	if (!res && !complete) {
		ast_log(LOG_ERROR, "%s is not complete, the lines' names stay as they were\n", CONFIG_FILE);
		res = -1;
	}
	ast_config_destroy(cfg);
	last = ao2_global_obj_ref(names);
	if (!res && last) {
		res = keep_names(table, last);
	}
	ao2_cleanup(last);
	if (!res) {
		ao2_global_obj_replace_unref(names, table);
	}
	ao2_ref(table, -1);
	return res ? -1 : 0;
}

/*! \brief A question as the file has it, without the dot of a full name at the end */
static void plain(const char *question, char *key, size_t size)
{
	size_t len;

	ast_copy_string(key, question, size);
	len = strlen(key);
	if (len > 1 && key[len - 1] == '.') {
		key[len - 1] = '\0';
	}
}

static struct name *name_find(struct ao2_container *table, const char *key)
{
	struct name *name = ao2_find(table, key, OBJ_SEARCH_KEY);

	if (name && name->until && name->until <= time(NULL)) {
		ao2_ref(name, -1);
		return NULL;
	}
	return name;
}

/*!
 * \brief End a query, once, and give back the reference names_resolve took
 *
 * Every query that names_resolve takes ends here, and always with a result: those who ask
 * read it. One that has none by now, since the queue was full or memory ran out, has the
 * answer of a name server that failed, which says nothing about the name.
 */
static int end_query(struct ast_dns_query *query)
{
	while (!ast_dns_query_get_result(query)
		&& ast_dns_resolver_set_result(query, 0, 0, ns_r_servfail, ast_dns_query_get_name(query), "", 0)) {
		/* Not even that much memory now */
		usleep(100000);
	}
	ast_dns_resolver_completed(query);
	ao2_ref(query, -1);
	return 0;
}

/*!
 * \brief Give a query its answer: the records of its type, or none
 *
 * Without memory for all of them the name server failed (end_query).
 */
static void answer(struct ast_dns_query *query, const struct record *records, size_t count)
{
	const char *question = ast_dns_query_get_name(query);
	int type = ast_dns_query_get_rr_type(query);
	/* Several addresses take turns as the first, as name servers do. Asterisk puts SRV
	 * records in their order itself. */
	size_t first = type != T_SRV && count > 1 ? ast_random() % count : 0;
	unsigned char *all;
	size_t i, size = 0;

	/* Asterisk reads an SRV record's name out of the whole answer */
	all = ast_malloc(count * SRV_SIZE + 1);
	if (!all) {
		return;
	}
	for (i = 0; i < count; i++) {
		if (records[i].type == type) {
			memcpy(all + size, records[i].data, records[i].size);
			size += records[i].size;
		}
	}
	if (!ast_dns_resolver_set_result(query, 0, 0, ns_r_noerror, question, (const char *) all, size)) {
		for (i = 0; i < count; i++) {
			const struct record *record = &records[(first + i) % count];

			if (record->type == type && ast_dns_resolver_add_record(query, type, C_IN, ANSWER_TTL,
				(const char *) record->data, record->size)) {
				ast_dns_resolver_set_result(query, 0, 0, ns_r_servfail, question, "", 0);
				break;
			}
		}
	}
	ast_free(all);
}

/*! \brief Answer a query from the file */
static int names_task(void *data)
{
	struct ast_dns_query *query = data;
	char key[NI_MAXHOST];
	struct record address;

	plain(ast_dns_query_get_name(query), key, sizeof(key));
	if (!address_record(key, &address)) {
		answer(query, &address, 1);
	} else {
		struct ao2_container *table = ao2_global_obj_ref(names);
		struct name *name = table ? name_find(table, key) : NULL;

		if (name) {
			answer(query, name->records.elems, AST_VECTOR_SIZE(&name->records));
			ao2_ref(name, -1);
		} else {
			answer(query, NULL, 0);
		}
		ao2_cleanup(table);
	}
	return end_query(query);
}

static int system_response(void *context, unsigned char *response, int len, int rcode)
{
	struct ast_dns_query *query = context;

	if (ast_dns_query_get_result(query)) {
		return 0;
	}
	return ast_dns_resolver_set_result(query, 0, 0, rcode, ast_dns_query_get_name(query),
		(const char *) response, len);
}

static int system_record(void *context, unsigned char *record, int len, int ttl)
{
	struct ast_dns_query *query = context;

	return ast_dns_resolver_add_record(query, ast_dns_query_get_rr_type(query),
		ast_dns_query_get_rr_class(query), ttl, (const char *) record, len);
}

/*! \brief Ask the system's name server, as Asterisk's own resolver does */
static int system_task(void *data)
{
	struct ast_dns_query *query = data;

	ast_search_dns_ex(query, ast_dns_query_get_name(query), ast_dns_query_get_rr_class(query),
		ast_dns_query_get_rr_type(query), system_response, system_record);
	return end_query(query);
}

/*! \brief Whether the file answers for a question */
static int is_held(const char *question)
{
	struct ao2_container *table;
	char key[NI_MAXHOST];
	struct record address;
	struct name *name;
	int held;

	plain(question, key, sizeof(key));
	if (!address_record(key, &address)) {
		return 1;
	}
	if (!(table = ao2_global_obj_ref(names))) {
		return 0;
	}
	name = name_find(table, host_of(key));
	held = name != NULL;
	ao2_cleanup(name);
	ao2_ref(table, -1);
	return held;
}

/*! \brief A query too many: its answer is that the name server failed */
static int refused_task(void *data)
{
	return end_query(data);
}

/*!
 * \brief Runs on the thread that asks, so it only puts the query in a queue
 *
 * A query that is in no queue is not completed here: the one who asked is told with -1.
 */
static int names_resolve(struct ast_dns_query *query)
{
	struct ast_taskprocessor *tp = names_tp;
	int (*task)(void *) = names_task;

	if (!is_held(ast_dns_query_get_name(query))) {
		if (ast_taskprocessor_size(system_tp) < MAX_WAITING) {
			tp = system_tp;
			task = system_task;
		} else {
			task = refused_task;
		}
	}
	ao2_ref(query, +1);
	if (ast_taskprocessor_push(tp, task, query)) {
		ao2_ref(query, -1);
		return -1;
	}
	return 0;
}

/*! \brief A lookup cannot be taken back, as with Asterisk's own resolver: it ends by itself */
static int names_cancel(struct ast_dns_query *query)
{
	return -1;
}

static struct ast_dns_resolver names_resolver = {
	.name = "neopbx",
	.priority = 0,
	.resolve = names_resolve,
	.cancel = names_cancel,
};

static int unload_module(void)
{
	ast_dns_resolver_unregister(&names_resolver);
	names_tp = ast_taskprocessor_unreference(names_tp);
	system_tp = ast_taskprocessor_unreference(system_tp);
	ao2_global_obj_release(names);
	return 0;
}

static int load_module(void)
{
	names_tp = ast_taskprocessor_get("neopbx/names", TPS_REF_DEFAULT);
	system_tp = ast_taskprocessor_get("neopbx/names-system", TPS_REF_DEFAULT);
	/* Without a file that can be used, every name is the system's until the next reload */
	names_load(0);
	if (!names_tp || !system_tp || ast_dns_resolver_register(&names_resolver)) {
		unload_module();
		return AST_MODULE_LOAD_DECLINE;
	}
	/* A lookup under way holds the resolver, so the module stays until Asterisk stops */
	ast_module_shutdown_ref(ast_module_info->self);
	return AST_MODULE_LOAD_SUCCESS;
}

static int reload_module(void)
{
	return names_load(1) ? AST_MODULE_LOAD_DECLINE : AST_MODULE_LOAD_SUCCESS;
}

/* Before res_pjsip, which looks up the lines' names as soon as it runs */
AST_MODULE_INFO(ASTERISK_GPL_KEY, AST_MODFLAG_LOAD_ORDER, "NeoPBX names of the lines",
	.support_level = AST_MODULE_SUPPORT_EXTENDED,
	.load = load_module,
	.unload = unload_module,
	.reload = reload_module,
	.load_pri = AST_MODPRI_CHANNEL_DEPEND - 6,
);
