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
 * The section [blocked] names networks whose requests are refused here as res_pjsip_acl would,
 * except for calls to emergency numbers (on_blocked). What follows is for all other addresses.
 *
 * What always passes, in this order: an address of [exempt] (the lines' providers),
 * a call to an emergency number of [emergency], and a request inside a call
 * that is there. Each call has an allowance for those, whoever sends them (over_call). A phone
 * that registered has an allowance of its own, by its address, port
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
#include <ctype.h>
#include <errno.h>
#include <limits.h>
#include <pthread.h>
#include <sys/stat.h>
#include <time.h>

#include <pjsip.h>
#include <pjsip_ua.h>

#include "asterisk/channel.h"
#include "asterisk/config.h"
#include "asterisk/lock.h"
#include "asterisk/manager.h"
#include "asterisk/module.h"
#include "asterisk/options.h"
#include "asterisk/paths.h"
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
/*! \brief Requests a second for calls to emergency numbers from a blocked address, and from one user
 * there. A call takes two */
#define BLOCKED_ADDRESS_RATE 20
#define BLOCKED_PHONE_RATE 1
/*! \brief After this many wrong passwords in them a phone's calls from there are left out, until
 * BLOCKED_WRONG_MS after the last. It is what source_get() gives a new source at a rate of 1 */
#define BLOCKED_WRONG BURST_SECONDS
#define BLOCKED_WRONG_MS (600 * 1000LL)
/*! \brief What may be sent inside one call a second, and at once. A phone sends one REFER for a
 * transfer. INVITE and UPDATE are hold, resume, a change of the media and session timers, one
 * after the other, and Asterisk makes many events of each. The rest is INFO above all, a key press
 * or the wish for a new picture: a number that a phone dials so, key by key, has room many times */
#define CALL_REFER_RATE 2
#define CALL_REFER_ROOM 10
#define CALL_MEDIA_RATE 5
#define CALL_MEDIA_ROOM 30
#define CALL_REST_RATE 20
#define CALL_REST_ROOM 150
/*! \brief What calls to emergency numbers have beside that, all of them together: more than any
 * phone sends */
#define CALL_EMERGENCY_RATE 100
#define CALL_EMERGENCY_ROOM 300
/*! \brief How many codes before an emergency number from there are read */
#define BLOCKED_CODES 3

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
	/*! Everyone at a blocked address, for calls to emergency numbers */
	SOURCE_BLOCKED_ADDRESS,
	/*! One user there */
	SOURCE_BLOCKED_PHONE,
	/*! The wrong passwords for one phone there */
	SOURCE_BLOCKED_WRONG,
	/*! One call, by the tag Asterisk gave it: its REFERs, its INVITEs and UPDATEs, and the rest */
	SOURCE_CALL_REFER,
	SOURCE_CALL_MEDIA,
	SOURCE_CALL_REST,
	/*! All calls to emergency numbers together, for what is over the allowance of one of them */
	SOURCE_CALL_EMERGENCY,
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
	/*! Who sent what was left out inside a call, for the log */
	struct source_key sender;
};

struct network {
	unsigned char addr[16];
	int bits;
};

AST_VECTOR(networks, struct network);

struct range {
	unsigned char first[16];
	unsigned char last[16];
};

/*! \brief Networks as ranges, sorted and without overlaps: the list may hold many thousand and is
 * searched for every request */
AST_VECTOR(ranges, struct range);

/*! \brief The section [blocked]. The first list of networks is for IPv6, the second for IPv4 */
struct blocked {
	struct ranges networks[2];
	/*! What is not blocked, also inside a blocked network */
	struct ranges except[2];
	/*! Every way to dial an emergency number, whole and sorted; an X stands for any digit */
	struct ast_vector_string numbers;
	/*! What may stand before one, up to BLOCKED_CODES times: the codes that hide the caller */
	struct ast_vector_string codes;
};

struct settings {
	/*! Requests a second; 0 is no limit */
	int address_rate;
	int phone_rate;
	struct networks exempt;
	/*! Addresses many phones share: the server itself, where web phones and site gateways come
	 * from, and allowed addresses. Only the limit per phone counts there */
	struct networks shared;
	struct ast_vector_string emergency;
	struct blocked blocked;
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
	int i;

	if (!s) {
		return;
	}
	for (i = 0; i < 2; i++) {
		AST_VECTOR_FREE(&s->blocked.networks[i]);
		AST_VECTOR_FREE(&s->blocked.except[i]);
	}
	AST_VECTOR_CALLBACK_VOID(&s->blocked.numbers, ast_free);
	AST_VECTOR_FREE(&s->blocked.numbers);
	AST_VECTOR_CALLBACK_VOID(&s->blocked.codes, ast_free);
	AST_VECTOR_FREE(&s->blocked.codes);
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

static int is_ipv4(const unsigned char *addr)
{
	static const unsigned char mapped[12] = { 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0xff, 0xff };

	return !memcmp(addr, mapped, sizeof(mapped));
}

static int ranges_add(struct ranges *lists, const struct network *net)
{
	struct range r;
	int i;

	for (i = 0; i < 16; i++) {
		int bits = MAX(0, MIN(8, net->bits - 8 * i));
		unsigned char mask = 0xff << (8 - bits);

		r.first[i] = net->addr[i] & mask;
		r.last[i] = r.first[i] | (unsigned char) ~mask;
	}
	return AST_VECTOR_APPEND(&lists[net->bits >= 96 && is_ipv4(net->addr)], r);
}

static int range_compare(const void *a, const void *b)
{
	return memcmp(((const struct range *) a)->first, ((const struct range *) b)->first, 16);
}

/*! \brief Sorts the ranges and joins those that overlap */
static void ranges_sort(struct ranges *list)
{
	int count = AST_VECTOR_SIZE(list);
	int last = 0;
	int i;

	if (count < 2) {
		return;
	}
	AST_VECTOR_SORT(list, range_compare);
	for (i = 1; i < count; i++) {
		struct range *before = AST_VECTOR_GET_ADDR(list, last);
		struct range *r = AST_VECTOR_GET_ADDR(list, i);

		if (memcmp(r->first, before->last, 16) > 0) {
			*AST_VECTOR_GET_ADDR(list, ++last) = *r;
		} else if (memcmp(r->last, before->last, 16) > 0) {
			memcpy(before->last, r->last, 16);
		}
	}
	list->current = last + 1;
}

static int ranges_hold(const struct ranges *lists, const unsigned char *addr)
{
	const struct ranges *list = &lists[is_ipv4(addr)];
	int low = 0;
	int high = AST_VECTOR_SIZE(list);

	/* The first range that starts after the address; the one before it may hold it */
	while (low < high) {
		int middle = low + (high - low) / 2;

		if (memcmp(AST_VECTOR_GET_ADDR(list, middle)->first, addr, 16) > 0) {
			high = middle;
		} else {
			low = middle + 1;
		}
	}
	return low > 0 && memcmp(AST_VECTOR_GET_ADDR(list, low - 1)->last, addr, 16) >= 0;
}

static int string_compare(const void *a, const void *b)
{
	return strcmp(*(char *const *) a, *(char *const *) b);
}

/*! \brief Reads the section [blocked]; a line that does not read is left out */
static int blocked_read(struct ast_config *cfg, struct blocked *b)
{
	struct ast_variable *v;
	int i;

	for (v = ast_variable_browse(cfg, "blocked"); v; v = v->next) {
		struct ranges *lists = !strcasecmp(v->name, "network") ? b->networks
			: !strcasecmp(v->name, "except") ? b->except : NULL;
		struct ast_vector_string *strings = !strcasecmp(v->name, "number") ? &b->numbers
			: !strcasecmp(v->name, "code") ? &b->codes : NULL;
		struct network net;

		if ((!lists && !strings) || (lists && network_parse(v->value, &net)) || (strings && ast_strlen_zero(v->value))) {
			ast_log(LOG_WARNING, "%s: cannot read %s at line %d\n", CONFIG_FILE, v->name, v->lineno);
		} else if (lists) {
			if (ranges_add(lists, &net)) {
				return -1;
			}
		} else {
			char *text = ast_strdup(v->value);

			if (!text || AST_VECTOR_APPEND(strings, text)) {
				ast_free(text);
				return -1;
			}
		}
	}
	for (i = 0; i < 2; i++) {
		ranges_sort(&b->networks[i]);
		ranges_sort(&b->except[i]);
	}
	if (AST_VECTOR_SIZE(&b->numbers)) {
		AST_VECTOR_SORT(&b->numbers, string_compare);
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
	if (blocked_read(cfg, &s->blocked)) {
		goto fail;
	}
	return s;

fail:
	settings_free(s);
	return NULL;
}

/*!
 * \brief Whether the file is there, when Asterisk says it is missing
 *
 * It says so too of one that it cannot open, for want of a file descriptor for
 * example. Only a file that is known not to be there counts as missing.
 */
static int file_is_there(void)
{
	char path[PATH_MAX];
	struct stat st;

	snprintf(path, sizeof(path), "%s/%s", ast_config_AST_CONFIG_DIR, CONFIG_FILE);
	return !stat(path, &st) || errno != ENOENT;
}

/*! \brief Reads the settings; without the file nothing is limited */
static int settings_load(int reload)
{
	/* The file was not opened the last time, and Asterisk takes it for one it knows */
	static int unread;
	struct ast_flags flags = { reload && !unread ? CONFIG_FLAG_FILEUNCHANGED : 0 };
	struct ast_config *cfg = ast_config_load(CONFIG_FILE, flags);
	struct settings *s;
	struct settings *old;

	if (cfg == CONFIG_STATUS_FILEUNCHANGED) {
		return 0;
	}
	unread = cfg == CONFIG_STATUS_FILEMISSING && file_is_there();
	if (unread) {
		ast_log(LOG_ERROR, "%s is there but cannot be opened; the limits stay as they were\n", CONFIG_FILE);
		return -1;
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

/*! \brief Finds a source, with rate also makes it, full, while there are fewer than most; limits_lock is held */
static struct source *source_find(const struct source_key *key, int rate, int64_t now, int most)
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
	if (!rate || source_count >= most || !(src = ast_calloc(1, sizeof(*src)))) {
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

static struct source *source_get(const struct source_key *key, int rate, int64_t now)
{
	return source_find(key, rate, now, MAX_SOURCES);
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

/*! \brief The bytes at p that only separate digits, as numbering.EmergencyKey of the server has them */
static int separator(const char *p, int left)
{
	static const char *const wide[] = {
		"\u00ad", "\u2010", "\u2011", "\u2012", "\u2013", "\u2014", "\u2015", "\u2212",
		"\u2002", "\u2003", "\u2004", "\u2005", "\u2006", "\u2007", "\u2008", "\u2009", "\u200a",
		"\u202f", "\u205f", "\u3000",
	};
	int i;

	for (i = 0; (*p & 0x80) && i < ARRAY_LEN(wide); i++) {
		int n = strlen(wide[i]);

		if (n <= left && !memcmp(p, wide[i], n)) {
			return n;
		}
	}
	/* The last two are a no-break space */
	return *p && strchr(" \t\n\v\f\r-./()\xc2\xa0", *p) ? 1 : 0;
}

/*!
 * \brief Reads the number of a dialled string as the server does (numbering.EmergencyKey)
 *
 * It ends at a pause, tones or parameters, separators and a # sent as the send key are left out.
 * \return its length, 0 with any other character in it
 */
static int dialled_number(const pj_str_t *user, char *number)
{
	/* Asterisk dials no more of it than this */
	int size = MIN(user->slen, AST_MAX_EXTENSION - 1);
	int len = 0;
	int end;
	int i = 0;

	while (i < size) {
		const char *p = user->ptr + i;
		int skip = separator(p, size - i);

		if (skip) {
			i += skip;
		} else if (*p && strchr("0123456789*#+", *p)) {
			number[len++] = *p;
			i++;
		} else if ((*p && strchr(";,:xXpPwW", *p)) || (size - i >= 3 && !strncasecmp(p, "ext", 3))) {
			break;
		} else {
			return 0;
		}
	}
	for (end = len; end > 0 && number[end - 1] == '#'; end--) {
	}
	return end > 0 && isdigit((unsigned char) number[end - 1]) ? end : len;
}

/*! \brief The first of the sorted forms from low to high that has c or more at a place, where all
 * are the same before it */
static int forms_from(const struct ast_vector_string *forms, int at, int c, int low, int high)
{
	while (low < high) {
		int middle = low + (high - low) / 2;

		if ((unsigned char) AST_VECTOR_GET(forms, middle)[at] < c) {
			low = middle + 1;
		} else {
			high = middle;
		}
	}
	return low;
}

/*!
 * \brief Whether a number is one of the sorted forms from low to high, which begin like it up to a
 * place
 *
 * Each character narrows them down with a binary search, so that thousands take little longer than
 * a few.
 */
static int is_form(const struct ast_vector_string *forms, const char *number, int len, int at, int low, int high)
{
	for (; at < len && low < high; at++) {
		int c = (unsigned char) number[at];

		if (isdigit(c)) {
			int any = forms_from(forms, at, 'X', low, high);

			if (is_form(forms, number, len, at + 1, any, forms_from(forms, at, 'X' + 1, any, high))) {
				return 1;
			}
		}
		low = forms_from(forms, at, c, low, high);
		high = forms_from(forms, at, c + 1, low, high);
	}
	/* The one that ends here comes before the longer ones */
	return low < high && !AST_VECTOR_GET(forms, low)[len];
}

/*! \brief Whether a number is an emergency number after so many codes at most */
static int is_blocked_number(const struct blocked *b, const char *number, int len, int codes)
{
	int i;

	if (is_form(&b->numbers, number, len, 0, 0, AST_VECTOR_SIZE(&b->numbers))) {
		return 1;
	}
	for (i = 0; codes > 0 && i < AST_VECTOR_SIZE(&b->codes); i++) {
		const char *code = AST_VECTOR_GET(&b->codes, i);
		int n = strlen(code);

		if (n < len && !memcmp(number, code, n) && is_blocked_number(b, number + n, len - n, codes - 1)) {
			return 1;
		}
	}
	return 0;
}

/*!
 * \brief Whether a URI dials an emergency number and nothing else; limits_lock is held
 *
 * As against is_emergency() the whole number has to be one of [blocked], after any codes.
 */
static int is_only_emergency(const struct blocked *b, pjsip_uri *uri)
{
	char number[AST_MAX_EXTENSION];
	pj_str_t user;
	int len;

	if (!uri_user(uri, &user)) {
		return 0;
	}
	len = dialled_number(&user, number);
	return len && is_blocked_number(b, number, len, BLOCKED_CODES);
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
	static const pj_str_t no_tag = { "", 0 };
	pjsip_method *method = &rdata->msg_info.msg->line.req.method;
	pj_str_t *to = &rdata->msg_info.to->tag;
	pj_str_t key;

	/* A phone that was called may send something before Asterisk has read its answer, which
	 * brings the phone's tag: its call has none until then */
	if (to->slen && (pjsip_ua_find_dialog(&rdata->msg_info.cid->id, to, &rdata->msg_info.from->tag, PJ_FALSE)
		|| pjsip_ua_find_dialog(&rdata->msg_info.cid->id, to, &no_tag, PJ_FALSE))) {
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

/*! \brief Takes one from an allowance of a call, or of the emergency calls; limits_lock is held */
static struct source *call_take(const struct source_key *key, int rate, int room, int64_t now, int *is_over)
{
	/* There are never more of these than calls, so they have room beside the addresses */
	struct source *src = source_find(key, rate, now, 2 * MAX_SOURCES);

	*is_over = 0;
	if (src) {
		src->left = MIN(src->left + (now - src->at) * rate / 1000.0, (double) room);
		src->at = now;
		if (src->left >= 1) {
			src->left--;
		} else {
			*is_over = 1;
		}
	}
	return src;
}

/*!
 * \brief Whether a request inside a call is over what that call may have; key is the limit then
 *
 * Asterisk makes an event of each, so each call has a limit. This holds for lines too, and never
 * for an address, where many calls may come from. What ends, sets up or confirms a call never
 * counts: BYE, CANCEL, ACK and PRACK. Nor does a text (MESSAGE): res_pjsip_messaging has a limit
 * for those, and answers what is over it.
 */
static int over_call(pjsip_rx_data *rdata, const unsigned char *addr, unsigned short port, const pj_str_t *user,
	int64_t now, struct source_key *key)
{
	const pjsip_method *method = &rdata->msg_info.msg->line.req.method;
	enum source_kind kind;
	int rate;
	int room;
	struct source *src;
	int is_over;
	int i;

	if (method->id == PJSIP_ACK_METHOD || method->id == PJSIP_BYE_METHOD || method->id == PJSIP_CANCEL_METHOD
		|| !pj_strcmp2(&method->name, "PRACK") || !pj_strcmp2(&method->name, "MESSAGE")) {
		return 0;
	} else if (method->id == PJSIP_INVITE_METHOD || !pj_strcmp2(&method->name, "UPDATE")) {
		kind = SOURCE_CALL_MEDIA;
		rate = CALL_MEDIA_RATE;
		room = CALL_MEDIA_ROOM;
	} else if (!pj_strcmp2(&method->name, "REFER")) {
		kind = SOURCE_CALL_REFER;
		rate = CALL_REFER_RATE;
		room = CALL_REFER_ROOM;
	} else {
		/* Whatever its name */
		kind = SOURCE_CALL_REST;
		rate = CALL_REST_RATE;
		room = CALL_REST_ROOM;
	}
	/* Only a call that is there has an allowance */
	if (!rdata->msg_info.to->tag.slen || !in_call(rdata)) {
		return 0;
	}
	memset(key, 0, sizeof(*key));
	key->kind = kind;
	/* PJSIP finds the call whatever the case of its tag */
	for (i = 0; i < MIN(rdata->msg_info.to->tag.slen, (pj_ssize_t) sizeof(key->user) - 1); i++) {
		key->user[i] = pj_tolower(rdata->msg_info.to->tag.ptr[i]);
	}

	ast_mutex_lock(&limits_lock);
	src = call_take(key, rate, room, now, &is_over);
	if (is_over && kind != SOURCE_CALL_REFER && settings && is_emergency(settings, rdata->msg_info.to->uri)) {
		struct source_key all;

		/* There is one for the whole server */
		memset(&all, 0, sizeof(all));
		all.kind = SOURCE_CALL_EMERGENCY;
		call_take(&all, CALL_EMERGENCY_RATE, CALL_EMERGENCY_ROOM, now, &is_over);
	}
	if (is_over) {
		key_fill(&src->sender, SOURCE_KNOWN, addr, port, user);
	}
	ast_mutex_unlock(&limits_lock);
	return is_over;
}

/*!
 * \brief Whether a request names a call that is not there
 *
 * Those get 481. Asterisk and this module look at the Call-ID too. What PJSIP takes or ignores
 * without a call is left to it, and so is a request that is sent again because its answer was lost.
 */
static int names_no_call(pjsip_rx_data *rdata)
{
	pjsip_method *method = &rdata->msg_info.msg->line.req.method;
	pj_str_t key;

	if (!rdata->msg_info.to->tag.slen || method->id == PJSIP_ACK_METHOD || method->id == PJSIP_CANCEL_METHOD
		|| method->id == PJSIP_REGISTER_METHOD || !pj_strcmp2(&method->name, "NOTIFY") || in_call(rdata)) {
		return 0;
	}
	return pjsip_tsx_create_key(rdata->tp_info.pool, &key, PJSIP_ROLE_UAS, method, rdata) != PJ_SUCCESS
		|| !pjsip_tsx_layer_find_tsx(&key, PJ_FALSE);
}

/*! \brief Lets a request within the limits go on to Asterisk, or answers one that names no call */
static pj_bool_t let_in(pjsip_rx_data *rdata)
{
	if (!names_no_call(rdata)) {
		return PJ_FALSE;
	}
	pjsip_endpt_respond_stateless(ast_sip_get_pjsip_endpoint(), rdata, PJSIP_SC_CALL_TSX_DOES_NOT_EXIST, NULL, NULL, NULL);
	return PJ_TRUE;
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

/*! \brief Leaves out a request of a source that is over its limit */
static void leave_out(pjsip_rx_data *rdata, const struct source_key *key, int64_t now)
{
	struct source *over;
	int answer = 0;

	ast_mutex_lock(&limits_lock);
	/* The sweep may have forgotten it meanwhile */
	if ((over = source_get(key, 0, now))) {
		answer = over->dropped++ < MAX_ANSWERS;
	}
	ast_mutex_unlock(&limits_lock);

	/* Over UDP there is no answer: a phone sends again after half a second, then after one
	 * and so on, and gets through once there is room. A 503 would make it give up, and would
	 * go to whoever the sender claims to be. */
	if (answer && rdata->msg_info.msg->line.req.method.id != PJSIP_ACK_METHOD
		&& PJSIP_TRANSPORT_IS_RELIABLE(rdata->tp_info.transport)) {
		answer_busy(rdata);
	}
}

/*! \brief Refuses a request as res_pjsip_acl does */
static void refuse_blocked(pjsip_rx_data *rdata)
{
	char address[PJ_INET6_ADDRSTRLEN + 10];

	/* The address list's own line, so neopbx-asterisk-log counts it with the others */
	ast_log(__LOG_WARNING, "res_pjsip_acl.c", 158, "apply_acl", "Incoming SIP message from %s did not pass ACL test\n",
		pj_sockaddr_print(&rdata->pkt_info.src_addr, address, sizeof(address), 3));
	if (rdata->msg_info.msg->line.req.method.id != PJSIP_ACK_METHOD) {
		pjsip_endpt_respond_stateless(ast_sip_get_pjsip_endpoint(), rdata, PJSIP_SC_FORBIDDEN, NULL, NULL, NULL);
	}
}

/*! \brief Whether the password in a request is wrong. Asterisk checks it again after this module,
 * and answers and reports it as from any address */
static int password_wrong(pjsip_rx_data *rdata, struct ast_sip_endpoint *endpoint)
{
	pjsip_tx_data *tdata;
	int wrong;

	if (pjsip_endpt_create_response(ast_sip_get_pjsip_endpoint(), rdata, PJSIP_SC_UNAUTHORIZED, NULL, &tdata) != PJ_SUCCESS) {
		return 1;
	}
	wrong = ast_sip_check_authentication(endpoint, rdata, tdata) == AST_SIP_AUTHENTICATION_FAILED;
	pjsip_tx_data_dec_ref(tdata);
	return wrong;
}

/*! \brief Whether a request came over TCP or TLS, where nobody else can send as this address */
static int is_stream(pjsip_rx_data *rdata)
{
	return PJSIP_TRANSPORT_IS_RELIABLE(rdata->tp_info.transport) ? 1 : 0;
}

/*!
 * \brief Whether a call to an emergency number from a blocked address is over what is allowed there
 *
 * What comes over TCP and TLS counts apart from what comes over UDP, where the sender may be
 * forged, and there each connection of a user has its own part.
 */
static int over_blocked(pjsip_rx_data *rdata, const unsigned char *addr, const pj_str_t *user, int64_t now, struct source_key *over)
{
	int stream = is_stream(rdata);
	struct source_key key;
	struct source *everyone;
	struct source *phone = NULL;
	int is_over;

	key_fill(over, SOURCE_BLOCKED_ADDRESS, addr, 0, NULL);
	over->port = stream;
	key_fill(&key, SOURCE_BLOCKED_PHONE, addr, 0, user);
	key.port = stream ? pj_sockaddr_get_port(&rdata->pkt_info.src_addr) : 0;
	ast_mutex_lock(&limits_lock);
	everyone = source_get(over, BLOCKED_ADDRESS_RATE, now);
	is_over = everyone && !source_has(everyone, BLOCKED_ADDRESS_RATE, now);
	/* Names take room only within the limit of their address */
	if (!is_over && (phone = source_get(&key, BLOCKED_PHONE_RATE, now)) && !source_has(phone, BLOCKED_PHONE_RATE, now)) {
		*over = key;
		is_over = 1;
	}
	if (!is_over && everyone) {
		everyone->left--;
	}
	if (!is_over && phone) {
		phone->left--;
	}
	ast_mutex_unlock(&limits_lock);
	return is_over;
}

/*!
 * \brief Whether a phone had too many wrong passwords in such calls, this one not counted
 *
 * They count against the phone they are for, so whoever tries them for one takes nothing from the
 * others at the address. A name that is no phone counts like one, so nobody learns which are.
 */
static int over_wrong(pjsip_rx_data *rdata, struct ast_sip_endpoint *endpoint, const unsigned char *addr, const pj_str_t *user,
	int64_t now, struct source_key *over)
{
	pj_str_t name = *user;
	struct source *tries;
	int is_over;

	if (endpoint) {
		pj_cstr(&name, ast_sorcery_object_get_id(endpoint));
	}
	key_fill(over, SOURCE_BLOCKED_WRONG, addr, 0, &name);
	over->port = is_stream(rdata);
	ast_mutex_lock(&limits_lock);
	/* These stay for a while: made-up names must not take the room of what counts now. Without
	 * room to count there is no try for a phone, not even with the right password: the answer
	 * would tell it from a wrong one */
	if ((tries = source_get(over, endpoint || source_count < MAX_SOURCES / 4 ? 1 : 0, now))) {
		is_over = tries->until > now && tries->left < 1;
		tries->at = now;
	} else {
		is_over = endpoint != NULL;
	}
	ast_mutex_unlock(&limits_lock);
	return is_over;
}

static void count_wrong(const struct source_key *key, int64_t now)
{
	struct source *tries;

	ast_mutex_lock(&limits_lock);
	if ((tries = source_get(key, 0, now))) {
		if (tries->until <= now) {
			tries->left = BLOCKED_WRONG;
		}
		tries->left--;
		tries->until = now + BLOCKED_WRONG_MS;
	}
	ast_mutex_unlock(&limits_lock);
}

enum blocked_verdict {
	BLOCKED_PASS,
	BLOCKED_LEAVE_OUT,
	BLOCKED_REFUSE,
};

/*! \brief What becomes of a call to an emergency number from a blocked address; over is the limit it
 * is left out for */
static enum blocked_verdict emergency_from_blocked(pjsip_rx_data *rdata, const unsigned char *addr, pj_str_t user, int64_t now,
	struct source_key *over)
{
	RAII_VAR(struct ast_sip_endpoint *, endpoint, NULL, ao2_cleanup);
	RAII_VAR(struct ast_sip_endpoint *, asked, NULL, ao2_cleanup);
	const char *options = user.slen > 0 ? memchr(user.ptr, ';', user.slen) : NULL;

	/* Asterisk looks the name up without its options: with others it is the same phone */
	if (options) {
		user.slen = options - user.ptr;
	}
	if (over_blocked(rdata, addr, &user, now, over)) {
		return BLOCKED_LEAVE_OUT;
	}
	/* The one Asterisk will ask for the password: its artificial endpoint for a name it doesn't
	 * know. A line found by its address is asked for none, and no call from here goes without */
	endpoint = ast_sip_identify_endpoint(rdata);
	asked = endpoint ? ao2_bump(endpoint) : ast_sip_get_artificial_endpoint();
	if (!ast_sip_requires_authentication(asked, rdata)) {
		return BLOCKED_REFUSE;
	}
	if (pjsip_msg_find_hdr(rdata->msg_info.msg, PJSIP_H_AUTHORIZATION, NULL)) {
		if (over_wrong(rdata, endpoint, addr, &user, now, over)) {
			return BLOCKED_LEAVE_OUT;
		}
		if (password_wrong(rdata, asked)) {
			count_wrong(over, now);
		}
	}
	return BLOCKED_PASS;
}

/*!
 * \brief A request from a blocked address
 *
 * It is refused, but for a call to an emergency number, which goes on to the check of its
 * password like any other, and for what belongs to a call that is there. REFER and Replaces are
 * refused there too: they lead to other calls.
 */
static pj_bool_t on_blocked(pjsip_rx_data *rdata, const unsigned char *addr, const pj_str_t *user, int emergency,
	int64_t now)
{
	static const pj_str_t replaces = { "Replaces", 8 };
	const pjsip_method *method = &rdata->msg_info.msg->line.req.method;
	struct source_key over;

	if (!is_call_method(method) || !pj_strcmp2(&method->name, "REFER")
		|| pjsip_msg_find_hdr_by_name(rdata->msg_info.msg, &replaces, NULL)) {
		refuse_blocked(rdata);
		return PJ_TRUE;
	}
	if (in_call(rdata)) {
		return PJ_FALSE;
	}
	switch (emergency ? emergency_from_blocked(rdata, addr, *user, now, &over) : BLOCKED_REFUSE) {
	case BLOCKED_PASS:
		return PJ_FALSE;
	case BLOCKED_LEAVE_OUT:
		leave_out(rdata, &over, now);
		return PJ_TRUE;
	case BLOCKED_REFUSE:
		break;
	}
	refuse_blocked(rdata);
	return PJ_TRUE;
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

	/* Until Asterisk has started it answers nobody, and the phones that try meanwhile must
	 * not find their allowance used up */
	if (!ast_fully_booted || !rdata->msg_info.from || !rdata->msg_info.to || !rdata->msg_info.cid
		|| address_of(&rdata->pkt_info.src_addr, addr, &port)) {
		return PJ_FALSE;
	}
	uri_user(rdata->msg_info.from->uri, &user);

	if (over_call(rdata, addr, port, &user, now, &key)) {
		leave_out(rdata, &key, now);
		return PJ_TRUE;
	}

	ast_mutex_lock(&limits_lock);
	if (settings && ranges_hold(settings->blocked.networks, addr) && !ranges_hold(settings->blocked.except, addr)) {
		int emergency = method->id == PJSIP_INVITE_METHOD && !rdata->msg_info.to->tag.slen
			&& is_only_emergency(&settings->blocked, rdata->msg_info.msg->line.req.uri);

		ast_mutex_unlock(&limits_lock);
		return on_blocked(rdata, addr, &user, emergency, now);
	}
	if (!settings || (!settings->address_rate && !settings->phone_rate)
		|| networks_hold(&settings->exempt, addr)
		|| (call_method && !rdata->msg_info.to->tag.slen && is_emergency(settings, rdata->msg_info.msg->line.req.uri))) {
		ast_mutex_unlock(&limits_lock);
		return let_in(rdata);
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
		return let_in(rdata);
	}
	key = over->key;
	ast_mutex_unlock(&limits_lock);

	if (call_method && in_call(rdata)) {
		return PJ_FALSE;
	}
	leave_out(rdata, &key, now);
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
	int in_call;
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
				reports[count].in_call = src->key.kind >= SOURCE_CALL_REFER;
				reports[count].key = reports[count].in_call ? src->sender : src->key;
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
				ast_log(LOG_WARNING, "More SIP requests %sthan allowed from %s%s%s; the rest is left out\n",
					reports[i].in_call ? "inside a call " : "", address, *user ? ", user " : "", user);
			}
			if (reports[i].in_call) {
				/* Its call goes on: nobody to block */
				continue;
			}
			manager_event(EVENT_FLAG_SECURITY, "NeoPBXRequestLimit",
				"Address: %s\r\n"
				"Limit: %s\r\n"
				"User: %s\r\n"
				"Registered: %s\r\n"
				"Dropped: %u\r\n",
				address, key->kind == SOURCE_ADDRESS || key->kind == SOURCE_BLOCKED_ADDRESS ? "address" : "phone", user,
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
