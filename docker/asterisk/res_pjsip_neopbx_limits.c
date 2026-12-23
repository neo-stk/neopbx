/*
 * NeoPBX: a limit of SIP requests before anything is looked up.
 *
 * Copyright (C) 2026, the NeoPBX contributors
 *
 * This program is free software, distributed under the terms of
 * the GNU General Public License Version 2. See the LICENSE file
 * at the top of the Asterisk source tree.
 */

/*! \file
 *
 * \brief Counts SIP requests per address and per phone, right after the address list
 * (res_pjsip_acl) and before Asterisk looks up an endpoint or asks for a password, and
 * leaves out what is over the limits in neopbx_limits.conf. docs/security.md in NeoPBX's
 * repository has the rules.
 *
 * What always passes, in this order: an address of [exempt] (the lines' providers),
 * a call to an emergency number of [emergency], and a request inside a call
 * that is there. A phone that registered has an allowance of its own, by its address, port
 * and user, so nobody else at its address can use it up.
 *
 * At an address where a user registered within the last day, a part of the address's limit is
 * set aside for registrations of the users that did, so phones that start again get back while
 * the rest of the limit is used up. Both parts together are the address's limit, never more.
 */

/*** MODULEINFO
	<depend>pjproject</depend>
	<depend>res_pjsip</depend>
	<support_level>extended</support_level>
 ***/

#include "asterisk.h"

#include <arpa/inet.h>
#include <pthread.h>
#include <time.h>

#include <pjsip.h>
#include <pjsip_ua.h>

#include "asterisk/channel.h"
#include "asterisk/config.h"
#include "asterisk/lock.h"
#include "asterisk/manager.h"
#include "asterisk/module.h"
#include "asterisk/options.h"
#include "asterisk/res_pjsip.h"
#include "asterisk/utils.h"
#include "asterisk/vector.h"

#define CONFIG_FILE "neopbx_limits.conf"
/*! \brief An allowance holds this many seconds of its rate, so a phone that starts has room */
#define BURST_SECONDS 10
/*! \brief How often what was limited is reported, and old sources are forgotten */
#define SWEEP_SECONDS 5
/*! \brief How long a registration makes a phone known */
#define KNOWN_MS (2 * 3600 * 1000LL)
/*! \brief How long a registration makes a user known at its address, whatever port it comes from */
#define USER_KNOWN_MS (24 * 3600 * 1000LL)
/*! \brief The part of an address's limit set aside for registrations of its known users: a fifth */
#define ASIDE_PART 5
/*! \brief What one known user may take of it a second, so one broken phone leaves it to the others */
#define USER_ASIDE_RATE 1
/*! \brief A source limited again within this time is not logged again */
#define TOLD_MS (600 * 1000LL)
#define MAX_SOURCES 65536
#define HASH_SIZE 8192
/*! \brief The most sources one sweep reports */
#define MAX_REPORTS 50
/*! \brief The most answers a source gets between two sweeps; the rest is dropped */
#define MAX_ANSWERS 50
#define RETRY_AFTER 5
#define USER_SIZE 48

enum source_kind {
	/*! Everyone at an address, an IPv6 address as its /64 */
	SOURCE_ADDRESS = 1,
	/*! One user at an address that has not registered */
	SOURCE_PHONE,
	/*! One user at an address and port that registered */
	SOURCE_KNOWN,
	/*! One user that registered from an address, for registering there again */
	SOURCE_USER,
	/*! What is set aside at an address for its SOURCE_USERs */
	SOURCE_ASIDE,
};

/*! \brief What a source is found by; compared as bytes, so it is cleared before use */
struct source_key {
	/*! An IPv4 address as ::ffff:a.b.c.d */
	unsigned char addr[16];
	char user[USER_SIZE];
	unsigned short port;
	unsigned short kind;
};

struct source {
	struct source_key key;
	struct source *next;
	double left;
	/*! When left was worked out */
	int64_t at;
	/*! Until when a SOURCE_KNOWN, SOURCE_USER or SOURCE_ASIDE holds */
	int64_t until;
	/*! When the log last named it */
	int64_t told;
	/*! Requests left out since the last report */
	unsigned int dropped;
};

struct network {
	unsigned char addr[16];
	int bits;
};

AST_VECTOR(networks, struct network);

struct settings {
	/*! Requests a second; 0 is no limit */
	int address_rate;
	int phone_rate;
	struct networks exempt;
	/*! Addresses many phones share: the server itself, where web phones and site gateways come
	 * from, and allowed addresses. Only the limit per phone counts there */
	struct networks shared;
	struct ast_vector_string emergency;
};

/*! \brief Guards settings and sources */
AST_MUTEX_DEFINE_STATIC(limits_lock);
static struct settings *settings;
static struct source *sources[HASH_SIZE];
static int source_count;
static uint32_t hash_seed;

static pthread_t sweep_thread = AST_PTHREADT_NULL;
static ast_cond_t sweep_cond;
static int stopping;

static int64_t now_ms(void)
{
	struct timespec ts;

	clock_gettime(CLOCK_MONOTONIC, &ts);
	return ts.tv_sec * 1000LL + ts.tv_nsec / 1000000;
}

static void settings_free(struct settings *s)
{
	if (!s) {
		return;
	}
	AST_VECTOR_FREE(&s->exempt);
	AST_VECTOR_FREE(&s->shared);
	AST_VECTOR_CALLBACK_VOID(&s->emergency, ast_free);
	AST_VECTOR_FREE(&s->emergency);
	ast_free(s);
}

/*! \brief Reads "192.0.2.0/24" or "2001:db8::/32" */
static int network_parse(const char *text, struct network *net)
{
	char buf[INET6_ADDRSTRLEN + 5];
	char *slash;
	int bits = -1;

	memset(net, 0, sizeof(*net));
	ast_copy_string(buf, text, sizeof(buf));
	if ((slash = strchr(buf, '/'))) {
		*slash++ = '\0';
		if (sscanf(slash, "%30d", &bits) != 1 || bits < 0) {
			return -1;
		}
	}
	if (inet_pton(AF_INET, buf, net->addr + 12) == 1) {
		net->addr[10] = net->addr[11] = 0xff;
		net->bits = 96 + (bits < 0 ? 32 : bits);
	} else if (inet_pton(AF_INET6, buf, net->addr) == 1) {
		net->bits = bits < 0 ? 128 : bits;
	} else {
		return -1;
	}
	return net->bits > 128 ? -1 : 0;
}

static int network_holds(const struct network *net, const unsigned char *addr)
{
	int bytes = net->bits / 8;
	int rest = net->bits % 8;

	if (memcmp(net->addr, addr, bytes)) {
		return 0;
	}
	return !rest || !((net->addr[bytes] ^ addr[bytes]) & (0xff << (8 - rest)));
}

static int networks_hold(const struct networks *nets, const unsigned char *addr)
{
	int i;

	for (i = 0; i < AST_VECTOR_SIZE(nets); i++) {
		if (network_holds(AST_VECTOR_GET_ADDR(nets, i), addr)) {
			return 1;
		}
	}
	return 0;
}

static struct settings *settings_read(struct ast_config *cfg)
{
	struct settings *s = ast_calloc(1, sizeof(*s));
	struct ast_variable *v;
	struct network net;
	const char *list[] = { "exempt", "shared" };
	int i;

	if (!s) {
		return NULL;
	}
	for (v = ast_variable_browse(cfg, "general"); v; v = v->next) {
		int *rate = !strcasecmp(v->name, "address_per_second") ? &s->address_rate
			: !strcasecmp(v->name, "phone_per_second") ? &s->phone_rate : NULL;

		if (!rate || sscanf(v->value, "%30d", rate) != 1 || *rate < 0) {
			ast_log(LOG_WARNING, "%s: cannot read %s at line %d\n", CONFIG_FILE, v->name, v->lineno);
			if (rate) {
				*rate = 0;
			}
		}
	}
	for (i = 0; i < ARRAY_LEN(list); i++) {
		for (v = ast_variable_browse(cfg, list[i]); v; v = v->next) {
			if (network_parse(v->value, &net)) {
				ast_log(LOG_WARNING, "%s: cannot read the network at line %d\n", CONFIG_FILE, v->lineno);
			} else if (AST_VECTOR_APPEND(i ? &s->shared : &s->exempt, net)) {
				goto fail;
			}
		}
	}
	for (v = ast_variable_browse(cfg, "emergency"); v; v = v->next) {
		char *number = ast_strdup(v->value);

		if (!number || AST_VECTOR_APPEND(&s->emergency, number)) {
			ast_free(number);
			goto fail;
		}
	}
	return s;

fail:
	settings_free(s);
	return NULL;
}

/*! \brief Reads the settings; without the file nothing is limited */
static int settings_load(int reload)
{
	struct ast_flags flags = { reload ? CONFIG_FLAG_FILEUNCHANGED : 0 };
	struct ast_config *cfg = ast_config_load(CONFIG_FILE, flags);
	struct settings *s;
	struct settings *old;

	if (cfg == CONFIG_STATUS_FILEUNCHANGED) {
		return 0;
	}
	if (cfg == CONFIG_STATUS_FILEINVALID) {
		ast_log(LOG_ERROR, "%s does not read; the limits stay as they were\n", CONFIG_FILE);
		return -1;
	}
	if (cfg == CONFIG_STATUS_FILEMISSING) {
		s = ast_calloc(1, sizeof(*s));
	} else {
		s = settings_read(cfg);
		ast_config_destroy(cfg);
	}
	if (!s) {
		return -1;
	}
	ast_mutex_lock(&limits_lock);
	old = settings;
	settings = s;
	ast_mutex_unlock(&limits_lock);
	settings_free(old);
	return 0;
}

static int address_of(const pj_sockaddr *sa, unsigned char *addr, unsigned short *port)
{
	memset(addr, 0, 16);
	if (sa->addr.sa_family == pj_AF_INET()) {
		addr[10] = addr[11] = 0xff;
		memcpy(addr + 12, &sa->ipv4.sin_addr, 4);
	} else if (sa->addr.sa_family == pj_AF_INET6()) {
		memcpy(addr, &sa->ipv6.sin6_addr, 16);
	} else {
		return -1;
	}
	*port = pj_sockaddr_get_port(sa);
	return 0;
}

static int is_ipv4(const unsigned char *addr)
{
	static const unsigned char mapped[12] = { 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0xff, 0xff };

	return !memcmp(addr, mapped, sizeof(mapped));
}

static void address_text(const struct source_key *key, char *buf, size_t size)
{
	if (is_ipv4(key->addr)) {
		inet_ntop(AF_INET, key->addr + 12, buf, size);
	} else {
		inet_ntop(AF_INET6, key->addr, buf, size);
	}
}

static void key_fill(struct source_key *key, enum source_kind kind, const unsigned char *addr,
	unsigned short port, const pj_str_t *user)
{
	memset(key, 0, sizeof(*key));
	key->kind = kind;
	/* A host has a whole /64 of IPv6 */
	memcpy(key->addr, addr, kind == SOURCE_KNOWN || is_ipv4(addr) ? 16 : 8);
	if (kind == SOURCE_KNOWN) {
		key->port = port;
	}
	if (kind != SOURCE_ADDRESS && kind != SOURCE_ASIDE && user && user->slen > 0) {
		memcpy(key->user, user->ptr, MIN((size_t) user->slen, sizeof(key->user) - 1));
	}
}

static unsigned int key_hash(const struct source_key *key)
{
	const unsigned char *p = (const unsigned char *) key;
	uint32_t h = 2166136261U ^ hash_seed;
	size_t i;

	for (i = 0; i < sizeof(*key); i++) {
		h = (h ^ p[i]) * 16777619U;
	}
	return h % HASH_SIZE;
}

/*! \brief Finds a source, with rate also makes it, full; limits_lock is held */
static struct source *source_get(const struct source_key *key, int rate, int64_t now)
{
	unsigned int slot = key_hash(key);
	struct source *src;

	for (src = sources[slot]; src; src = src->next) {
		if (!memcmp(&src->key, key, sizeof(*key))) {
			return src;
		}
	}
	/* With no room the request passes: an address nobody counts is better
	 * than a phone nobody serves */
	if (!rate || source_count >= MAX_SOURCES || !(src = ast_calloc(1, sizeof(*src)))) {
		return NULL;
	}
	src->key = *key;
	src->left = rate * BURST_SECONDS;
	src->at = now;
	src->next = sources[slot];
	sources[slot] = src;
	source_count++;
	return src;
}

/*! \brief Whether the source may send one more; limits_lock is held */
static int source_has(struct source *src, int rate, int64_t now)
{
	src->left = MIN(src->left + (now - src->at) * rate / 1000.0, (double) rate * BURST_SECONDS);
	src->at = now;
	return src->left >= 1;
}

/*! \brief The rate set aside at an address for its known users, 0 where nobody registered; limits_lock is held */
static int aside_rate(const struct source *aside, int address_rate, int64_t now)
{
	return aside && aside->until > now ? address_rate / ASIDE_PART : 0;
}

/*!
 * \brief Remembers that a user registered from an address; limits_lock is held
 *
 * What is set aside comes out of what the address has left at that moment, so a registration
 * gives nobody more than the address's limit.
 */
static void user_remember(const unsigned char *addr, const pj_str_t *user, int address_rate, int64_t now)
{
	struct source_key key;
	struct source *everyone;
	struct source *aside;
	struct source *src;
	int part = address_rate / ASIDE_PART;

	key_fill(&key, SOURCE_USER, addr, 0, user);
	/* These stay for a day: they must not take the room of what is counted now */
	if (!part || !(src = source_get(&key, source_count < MAX_SOURCES / 2 ? USER_ASIDE_RATE : 0, now))) {
		return;
	}
	src->until = now + USER_KNOWN_MS;

	key_fill(&key, SOURCE_ASIDE, addr, 0, NULL);
	if (!(aside = source_get(&key, part, now))) {
		return;
	}
	if (aside->until <= now) {
		aside->left = part * BURST_SECONDS;
		aside->at = now;
		key_fill(&key, SOURCE_ADDRESS, addr, 0, NULL);
		if ((everyone = source_get(&key, 0, now))) {
			source_has(everyone, address_rate, now);
			aside->left = everyone->left / ASIDE_PART;
			everyone->left -= aside->left;
		}
	}
	aside->until = now + USER_KNOWN_MS;
}

/*! \brief The user or number of a URI */
static int uri_user(pjsip_uri *uri, pj_str_t *user)
{
	if (!uri) {
		return 0;
	}
	uri = pjsip_uri_get_uri(uri);
	if (PJSIP_URI_SCHEME_IS_SIP(uri) || PJSIP_URI_SCHEME_IS_SIPS(uri)) {
		*user = ((pjsip_sip_uri *) uri)->user;
	} else if (PJSIP_URI_SCHEME_IS_TEL(uri)) {
		*user = ((pjsip_tel_uri *) uri)->number;
	} else {
		return 0;
	}
	return user->slen > 0;
}

static int ends_emergency(const struct settings *s, const char *digits, int len)
{
	int i;

	for (i = 0; i < AST_VECTOR_SIZE(&s->emergency); i++) {
		const char *number = AST_VECTOR_GET(&s->emergency, i);
		int n = strlen(number);

		if (n && n <= len && !memcmp(digits + len - n, number, n)) {
			return 1;
		}
	}
	return 0;
}

/*!
 * \brief Whether a URI dials an emergency number; limits_lock is held
 *
 * It takes more than the server would: whatever stands before the number (an outside line,
 * a code that hides the caller) or between its digits, and whatever follows after a
 * character that is no digit. So no way of writing one is limited by mistake.
 */
static int is_emergency(const struct settings *s, pjsip_uri *uri)
{
	char digits[64];
	pj_str_t user;
	int len = 0;
	int i;

	if (!uri_user(uri, &user)) {
		return 0;
	}
	/* Asterisk dials no more of it than this, and whoever sends a longer one must not keep
	 * the lock */
	user.slen = MIN(user.slen, AST_MAX_EXTENSION - 1);
	for (i = 0; i < user.slen; i++) {
		char c = user.ptr[i];

		if (c >= '0' && c <= '9') {
			if (len == sizeof(digits)) {
				memmove(digits, digits + 1, --len);
			}
			digits[len++] = c;
		} else if (len && ends_emergency(s, digits, len)) {
			return 1;
		}
	}
	return ends_emergency(s, digits, len);
}

/*! \brief Whether the request can belong to a call, as against a registration or a subscription */
static int is_call_method(const pjsip_method *method)
{
	static const pj_str_t names[] = {
		{ "PRACK", 5 }, { "UPDATE", 6 }, { "INFO", 4 }, { "REFER", 5 },
	};
	int i;

	switch (method->id) {
	case PJSIP_INVITE_METHOD:
	case PJSIP_ACK_METHOD:
	case PJSIP_BYE_METHOD:
	case PJSIP_CANCEL_METHOD:
		return 1;
	case PJSIP_OTHER_METHOD:
		for (i = 0; i < ARRAY_LEN(names); i++) {
			if (!pj_strcmp(&method->name, &names[i])) {
				return 1;
			}
		}
		/* fall through */
	default:
		return 0;
	}
}

/*! \brief Whether the request belongs to a call or a call's start that is there */
static int in_call(pjsip_rx_data *rdata)
{
	pjsip_method *method = &rdata->msg_info.msg->line.req.method;
	pj_str_t key;

	if (rdata->msg_info.to->tag.slen && pjsip_ua_find_dialog(&rdata->msg_info.cid->id,
			&rdata->msg_info.to->tag, &rdata->msg_info.from->tag, PJ_FALSE)) {
		return 1;
	}
	/* The INVITE sent again, and its CANCEL and ACK */
	if (method->id != PJSIP_INVITE_METHOD && method->id != PJSIP_CANCEL_METHOD && method->id != PJSIP_ACK_METHOD) {
		return 0;
	}
	if (pjsip_tsx_create_key(rdata->tp_info.pool, &key, PJSIP_ROLE_UAS, pjsip_get_invite_method(), rdata) != PJ_SUCCESS) {
		return 0;
	}
	return pjsip_tsx_layer_find_tsx(&key, PJ_FALSE) != NULL;
}

/*! \brief Answers over TCP, TLS and WebSocket, where a phone does not send again by itself */
static void answer_busy(pjsip_rx_data *rdata)
{
	pjsip_hdr hdrs;
	pjsip_retry_after_hdr *retry;

	pj_list_init(&hdrs);
	retry = pjsip_retry_after_hdr_create(rdata->tp_info.pool, RETRY_AFTER);
	if (retry) {
		pj_list_push_back(&hdrs, (pjsip_hdr *) retry);
	}
	pjsip_endpt_respond_stateless(ast_sip_get_pjsip_endpoint(), rdata, PJSIP_SC_SERVICE_UNAVAILABLE, NULL, &hdrs, NULL);
}

static pj_bool_t limits_on_rx_request(pjsip_rx_data *rdata)
{
	const pjsip_method *method = &rdata->msg_info.msg->line.req.method;
	int call_method = is_call_method(method);
	int64_t now = now_ms();
	struct source_key key;
	struct source *over = NULL;
	struct source *everyone = NULL;
	struct source *known = NULL;
	struct source *phone;
	unsigned char addr[16];
	unsigned short port;
	pj_str_t user = { NULL, 0 };
	int answer = 0;

	/* Until Asterisk has started it answers nobody, and the phones that try meanwhile must
	 * not find their allowance used up */
	if (!ast_fully_booted || !rdata->msg_info.from || !rdata->msg_info.to || !rdata->msg_info.cid
		|| address_of(&rdata->pkt_info.src_addr, addr, &port)) {
		return PJ_FALSE;
	}
	uri_user(rdata->msg_info.from->uri, &user);

	ast_mutex_lock(&limits_lock);
	if (!settings || (!settings->address_rate && !settings->phone_rate)
		|| networks_hold(&settings->exempt, addr)
		|| (call_method && is_emergency(settings, rdata->msg_info.msg->line.req.uri))) {
		ast_mutex_unlock(&limits_lock);
		return PJ_FALSE;
	}

	key_fill(&key, SOURCE_KNOWN, addr, port, &user);
	phone = source_get(&key, 0, now);
	if (phone && phone->until > now) {
		if (settings->phone_rate) {
			if (source_has(phone, settings->phone_rate, now)) {
				phone->left--;
			} else {
				over = phone;
			}
		}
	} else {
		if (settings->address_rate && !networks_hold(&settings->shared, addr)) {
			struct source *aside;
			int part;
			int rate;

			key_fill(&key, SOURCE_ASIDE, addr, 0, NULL);
			aside = source_get(&key, 0, now);
			part = aside_rate(aside, settings->address_rate, now);
			rate = settings->address_rate - part;
			key_fill(&key, SOURCE_ADDRESS, addr, 0, NULL);
			everyone = source_get(&key, rate, now);
			if (everyone && !source_has(everyone, rate, now)) {
				over = everyone;
				/* What is set aside is for registering again and for nothing else */
				if (part && method->id == PJSIP_REGISTER_METHOD) {
					key_fill(&key, SOURCE_USER, addr, 0, &user);
					known = source_get(&key, 0, now);
					if (known && known->until > now && source_has(known, USER_ASIDE_RATE, now)
						&& source_has(aside, part, now)) {
						over = NULL;
						everyone = aside;
					} else {
						known = NULL;
					}
				}
			}
		}
		if (!over && settings->phone_rate) {
			/* What one phone sends too much does not count for the others at
			 * its address */
			key_fill(&key, SOURCE_PHONE, addr, 0, &user);
			phone = source_get(&key, settings->phone_rate, now);
			if (phone && !source_has(phone, settings->phone_rate, now)) {
				over = phone;
			} else if (phone) {
				phone->left--;
			}
		}
		if (!over && everyone) {
			everyone->left--;
		}
		if (!over && known) {
			known->left--;
		}
	}
	if (!over) {
		ast_mutex_unlock(&limits_lock);
		return PJ_FALSE;
	}
	key = over->key;
	ast_mutex_unlock(&limits_lock);

	if (call_method && in_call(rdata)) {
		return PJ_FALSE;
	}

	ast_mutex_lock(&limits_lock);
	/* The sweep may have forgotten it meanwhile */
	if ((over = source_get(&key, 0, now))) {
		answer = over->dropped++ < MAX_ANSWERS;
	}
	ast_mutex_unlock(&limits_lock);

	/* Over UDP there is no answer: a phone sends again after half a second, then after one
	 * and so on, and gets through once there is room. A 503 would make it give up, and would
	 * go to whoever the sender claims to be. */
	if (answer && method->id != PJSIP_ACK_METHOD
		&& PJSIP_TRANSPORT_IS_RELIABLE(rdata->tp_info.transport)) {
		answer_busy(rdata);
	}
	return PJ_TRUE;
}

/*! \brief Remembers a phone Asterisk registered, which takes its password */
static pj_status_t limits_on_tx_response(pjsip_tx_data *tdata)
{
	pjsip_cseq_hdr *cseq = pjsip_msg_find_hdr(tdata->msg, PJSIP_H_CSEQ, NULL);
	pjsip_from_hdr *from;
	struct source_key key;
	struct source *src;
	unsigned char addr[16];
	unsigned short port;
	pj_str_t user;
	int64_t now;

	if (tdata->msg->line.status.code != 200 || !cseq || cseq->method.id != PJSIP_REGISTER_METHOD) {
		return PJ_SUCCESS;
	}
	from = pjsip_msg_find_hdr(tdata->msg, PJSIP_H_FROM, NULL);
	if (!from || !uri_user(from->uri, &user) || address_of(&tdata->tp_info.dst_addr, addr, &port)) {
		return PJ_SUCCESS;
	}
	now = now_ms();
	key_fill(&key, SOURCE_KNOWN, addr, port, &user);
	ast_mutex_lock(&limits_lock);
	if (settings && settings->phone_rate + settings->address_rate > 0
		&& (src = source_get(&key, MAX(settings->phone_rate, 1), now))) {
		src->until = now + KNOWN_MS;
	}
	if (settings && !networks_hold(&settings->shared, addr)) {
		user_remember(addr, &user, settings->address_rate, now);
	}
	ast_mutex_unlock(&limits_lock);
	return PJ_SUCCESS;
}

static pjsip_module limits_module = {
	.name = { "NeoPBX Limits", 13 },
	/* After the address list (res_pjsip_acl, 1), before everything else */
	.priority = 2,
	.on_rx_request = limits_on_rx_request,
	.on_tx_response = limits_on_tx_response,
};

struct report {
	struct source_key key;
	unsigned int dropped;
	int log;
};

/*! \brief Forgets sources that are full again, and takes what was left out into reports; limits_lock is held */
static int sweep(struct report *reports, int64_t now)
{
	/* The next sweep goes on where the reports were full, so everybody has a turn */
	static int first;
	int start = first;
	int count = 0;
	int i;

	for (i = 0; i < HASH_SIZE; i++) {
		int slot = (start + i) % HASH_SIZE;
		struct source **at = &sources[slot];
		struct source *src;

		while ((src = *at)) {
			if (src->dropped && count < MAX_REPORTS) {
				reports[count].key = src->key;
				reports[count].dropped = src->dropped;
				reports[count++].log = !src->told || now - src->told > TOLD_MS;
				src->told = now;
				src->dropped = 0;
				first = slot + 1;
			} else if (now - src->at > (BURST_SECONDS + SWEEP_SECONDS) * 1000 && src->until <= now
				&& (!src->told || now - src->told > TOLD_MS)) {
				*at = src->next;
				ast_free(src);
				source_count--;
				continue;
			}
			at = &src->next;
		}
	}
	return count;
}

static void *sweep_run(void *data)
{
	struct report *reports = data;

	ast_mutex_lock(&limits_lock);
	while (!stopping) {
		struct timespec until = ast_tsnow();
		int count;
		int i;

		until.tv_sec += SWEEP_SECONDS;
		ast_cond_timedwait(&sweep_cond, &limits_lock, &until);
		if (stopping) {
			break;
		}
		count = sweep(reports, now_ms());
		ast_mutex_unlock(&limits_lock);
		for (i = 0; i < count; i++) {
			const struct source_key *key = &reports[i].key;
			char address[INET6_ADDRSTRLEN];
			char user[USER_SIZE];
			char *c;

			address_text(key, address, sizeof(address));
			ast_copy_string(user, key->user, sizeof(user));
			/* What a sender calls itself ends no line and opens no header */
			for (c = user; *c; c++) {
				if (!strchr("ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789._+-", *c)) {
					*c = '?';
				}
			}
			if (reports[i].log) {
				ast_log(LOG_WARNING, "More SIP requests than allowed from %s%s%s; the rest is left out\n",
					address, *user ? ", user " : "", user);
			}
			manager_event(EVENT_FLAG_SECURITY, "NeoPBXRequestLimit",
				"Address: %s\r\n"
				"Limit: %s\r\n"
				"User: %s\r\n"
				"Registered: %s\r\n"
				"Dropped: %u\r\n",
				address, key->kind == SOURCE_ADDRESS ? "address" : "phone", user,
				key->kind == SOURCE_KNOWN ? "yes" : "no", reports[i].dropped);
		}
		ast_mutex_lock(&limits_lock);
	}
	ast_mutex_unlock(&limits_lock);
	ast_free(reports);
	return NULL;
}

static void clear_all(void)
{
	int i;

	for (i = 0; i < HASH_SIZE; i++) {
		struct source *src;

		while ((src = sources[i])) {
			sources[i] = src->next;
			ast_free(src);
		}
	}
	source_count = 0;
	settings_free(settings);
	settings = NULL;
}

static int unload_module(void)
{
	ast_sip_unregister_service(&limits_module);
	ast_mutex_lock(&limits_lock);
	stopping = 1;
	ast_cond_signal(&sweep_cond);
	ast_mutex_unlock(&limits_lock);
	pthread_join(sweep_thread, NULL);
	sweep_thread = AST_PTHREADT_NULL;
	ast_cond_destroy(&sweep_cond);
	clear_all();
	return 0;
}

static int load_module(void)
{
	struct report *reports;

	hash_seed = ast_random();
	if (settings_load(0) || !(reports = ast_calloc(MAX_REPORTS, sizeof(*reports)))) {
		clear_all();
		return AST_MODULE_LOAD_DECLINE;
	}
	stopping = 0;
	ast_cond_init(&sweep_cond, NULL);
	if (ast_pthread_create_background(&sweep_thread, NULL, sweep_run, reports)) {
		ast_cond_destroy(&sweep_cond);
		ast_free(reports);
		clear_all();
		return AST_MODULE_LOAD_DECLINE;
	}
	if (ast_sip_register_service(&limits_module)) {
		unload_module();
		return AST_MODULE_LOAD_DECLINE;
	}
	return AST_MODULE_LOAD_SUCCESS;
}

static int reload_module(void)
{
	return settings_load(1) ? AST_MODULE_LOAD_DECLINE : AST_MODULE_LOAD_SUCCESS;
}

AST_MODULE_INFO(ASTERISK_GPL_KEY, AST_MODFLAG_LOAD_ORDER, "NeoPBX SIP request limits",
	.support_level = AST_MODULE_SUPPORT_EXTENDED,
	.load = load_module,
	.unload = unload_module,
	.reload = reload_module,
	.load_pri = AST_MODPRI_APP_DEPEND,
	.requires = "res_pjsip",
);
