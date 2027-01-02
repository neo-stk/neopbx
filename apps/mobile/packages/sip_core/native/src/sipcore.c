/*
 * sipcore: the engine thread, the calls into it and the event queue. See
 * include/sipcore.h for the interface.
 *
 * Every public function packs its arguments, hands them to the engine
 * thread through an mqueue and waits until they ran there, so baresip and
 * libre are only ever touched from the thread that runs re_main.
 */
#include <stdio.h>
#include <string.h>
#include <stdlib.h>
#ifdef __APPLE__
#include <TargetConditionals.h>
#endif
#include <re.h>
#include <baresip.h>
#include "sipcore.h"
#include "testaudio.h"
#include "speexaec.h"
#include "trust.h"
/* From the Dart SDK (third_party/dart, BSD-3-Clause): the layout of the
 * table NativeApi.initializeApiDLData points to. Only Dart_PostInteger is
 * looked up, into a static pointer, so nothing of Dart's is exported. */
#include "dart_version.h"
#include "internal/dart_api_dl_impl.h"

#define SIPCORE_VERSION "0.2.0"
#define QUEUE_MAX 1024

enum { MQ_JOB = 1, MQ_STOP = 2 };

struct account_ref {
	struct le le;
	char *id;
	struct ua *ua;
	char *server;  /* the host of a TLS or WSS account's first hop */
};

struct blf {
	struct le le;
	struct sipsub *sub;
	char *account;
	char *target;
};

struct dtmf_job {
	struct le le;
	struct tmr tmr;
	char *call;
	char *keys;
	size_t pos;
	bool down;
};

/* A hold or resume asked for while the call's last offer still waits for
 * its answer: baresip would change only the local state then, and the
 * far side would never hear of it. It goes out once the answer is in. */
struct pending_hold {
	struct le le;
	struct tmr tmr;
	char call[SIPCORE_HANDLE];
	bool hold;
};

struct job {
	int (*fn)(void *arg);
	void *arg;
	int ret;
	bool started;
	bool done;
	bool abandoned;
	mtx_t lock;
	cnd_t cond;
};

static struct {
	thrd_t thread;
	mtx_t lock;
	cnd_t cond;
	bool ready;
	bool running;
	int err;
	char *config;
	struct mqueue *mq;
	struct list accounts;
	struct list blfs;
	struct list dtmfs;
	struct list holds;
} g;

/* The event queue, a ring. */
static struct {
	mtx_t lock;
	cnd_t cond;
	bool init;
	sipcore_event *v;
	unsigned head, n;
	unsigned dropped;
	sipcore_notify_cb notify;
	int64_t port;           /* a Dart isolate's native port, or 0 */
} q;

/* Dart_PostInteger: posting to a port whose isolate has ended returns
 * false and does nothing, so the engine outlives the isolate that started
 * it. */
static bool (*post_integer)(int64_t port, int64_t message);

static char version[96];


/* baresip's log goes to standard error. */
static void log_handler(uint32_t level, const char *msg)
{
	(void)level;
	(void)re_fprintf(stderr, "%s", msg);
}

static struct log logh = {LE_INIT, log_handler};


static void push(const sipcore_event *e)
{
	sipcore_notify_cb notify;
	int64_t port;
	int32_t pending;

	mtx_lock(&q.lock);
	if (q.n == QUEUE_MAX) {
		q.dropped++;
		mtx_unlock(&q.lock);
		return;
	}
	if (q.dropped && q.n < QUEUE_MAX - 1) {
		sipcore_event *o = &q.v[(q.head + q.n) % QUEUE_MAX];
		memset(o, 0, sizeof(*o));
		o->type = SIPCORE_EVENT_OVERFLOW;
		o->value = (int32_t)q.dropped;
		q.dropped = 0;
		q.n++;
	}
	q.v[(q.head + q.n) % QUEUE_MAX] = *e;
	q.n++;
	pending = (int32_t)q.n;
	notify = q.notify;
	port = q.port;
	cnd_broadcast(&q.cond);
	mtx_unlock(&q.lock);
	if (notify)
		notify(pending);
	if (port && post_integer)
		(void)post_integer(port, pending);
}


static struct account_ref *account_by_id(const char *id)
{
	struct le *le;

	for (le = g.accounts.head; le; le = le->next) {
		struct account_ref *a = le->data;
		if (0 == str_cmp(a->id, id))
			return a;
	}
	return NULL;
}


static const char *account_id(const struct ua *ua)
{
	struct le *le;

	for (le = g.accounts.head; le; le = le->next) {
		struct account_ref *a = le->data;
		if (a->ua == ua)
			return a->id;
	}
	return "";
}


/* The host the account's (or, without an outbound proxy, the call's)
 * certificate is for. */
static const char *server_of(const struct ua *ua, const struct call *call)
{
	static char host[256];
	const struct account *acc = ua ? ua_account(ua) : NULL;
	struct sip_addr addr;
	struct pl pl;
	struct le *le;

	if (call && call_peeruri(call) && !account_outbound(acc, 0)) {
		pl_set_str(&pl, call_peeruri(call));
		if (sip_addr_decode(&addr, &pl) ||
		    pl_strcpy(&addr.uri.host, host, sizeof(host)))
			return NULL;
		return host;
	}
	for (le = g.accounts.head; le; le = le->next) {
		struct account_ref *a = le->data;
		if (a->ua == ua)
			return a->server;
	}
	return NULL;
}


/* "<account id>:<SIP Call-ID>": both ends of a call the engine makes to
 * itself share the Call-ID. */
static void handle(char *buf, size_t sz, const struct call *call)
{
	re_snprintf(buf, sz, "%s:%s", account_id(call_get_ua(call)),
		    call_id(call));
}


static struct call *find_call(const char *h)
{
	const char *colon = h ? strchr(h, ':') : NULL;
	struct account_ref *a;
	char id[64];
	struct le *le;

	if (!colon || (size_t)(colon - h) >= sizeof(id))
		return NULL;
	memcpy(id, h, (size_t)(colon - h));
	id[colon - h] = '\0';
	a = account_by_id(id);
	if (!a)
		return NULL;
	for (le = list_head(ua_calls(a->ua)); le; le = le->next) {
		if (0 == str_cmp(call_id(le->data), colon + 1))
			return le->data;
	}
	return NULL;
}


static void event_for_call(sipcore_event *e, int type, struct call *call)
{
	memset(e, 0, sizeof(*e));
	e->type = type;
	if (!call)
		return;
	str_ncpy(e->account, account_id(call_get_ua(call)),
		 sizeof(e->account));
	handle(e->call, sizeof(e->call), call);
	str_ncpy(e->peer_uri, call_peeruri(call), sizeof(e->peer_uri));
	str_ncpy(e->peer_name, call_peername(call), sizeof(e->peer_name));
	e->direction = call_is_outgoing(call) ? 2 : 1;
	e->status = call_scode(call);
}


static struct pending_hold *pending_find(const char *h)
{
	struct le *le;

	for (le = g.holds.head; le; le = le->next) {
		struct pending_hold *p = le->data;
		if (0 == str_cmp(p->call, h))
			return p;
	}
	return NULL;
}


static void pending_destructor(void *arg)
{
	struct pending_hold *p = arg;

	tmr_cancel(&p->tmr);
	list_unlink(&p->le);
}


static void pending_retry(void *arg);


/* Sends the hold or resume that waited, once the call takes offers; until
 * then it looks again every 100 ms. */
static void pending_apply(struct call *call, bool closed)
{
	char h[SIPCORE_HANDLE];
	struct pending_hold *p;

	handle(h, sizeof(h), call);
	p = pending_find(h);
	if (!p)
		return;
	if (!closed && !call_refresh_allowed(call)) {
		tmr_start(&p->tmr, 100, pending_retry, p);
		return;
	}
	if (!closed)
		(void)call_hold(call, p->hold);
	mem_deref(p);
}


static void pending_retry(void *arg)
{
	struct pending_hold *p = arg;
	struct call *call = find_call(p->call);

	if (!call) {
		mem_deref(p);
		return;
	}
	pending_apply(call, false);
}


/* "Voice-Message: 2/1 (0/0)" in a message-summary body. */
static void parse_mwi(sipcore_event *e, const char *body)
{
	struct pl n, o;

	if (0 == re_regex(body, str_len(body),
			  "Voice-Message:[ \t]*[0-9]+/[0-9]+", NULL, &n, &o)) {
		e->value = (int32_t)pl_u32(&n);
		e->value2 = (int32_t)pl_u32(&o);
	}
}


static void bevent_handler(enum bevent_ev ev, struct bevent *event, void *arg)
{
	struct ua *ua = bevent_get_ua(event);
	struct call *call = bevent_get_call(event);
	const char *text = bevent_get_text(event);
	sipcore_event e;
	int type = 0;
	(void)arg;

	switch (ev) {
	case BEVENT_SIPSESS_CONN: {
		/* A new INVITE: the account it is for takes it, and it rings
		 * (CALL_INCOMING follows). A second one is call waiting. */
		const struct sip_msg *msg = bevent_get_msg(event);
		struct ua *mua = uag_find_msg(msg);
		if (!mua || ua_accept(mua, msg)) {
			(void)sip_treply(NULL, uag_sip(), msg, 480,
					 "Temporarily Unavailable");
		}
		bevent_stop(event);
		return;
	}
	case BEVENT_CALL_TRANSFER: {
		/* The far side transfers this call (REFER): call the target
		 * and report the result to the transferrer. */
		struct call *call2 = NULL;
		struct pl target;
		int err;
		pl_set_str(&target, text);
		err = ua_call_alloc(&call2, call_get_ua(call), VIDMODE_OFF,
				    NULL, call, call_localuri(call), true);
		if (!err)
			err = call_connect(call2, &target);
		if (err)
			(void)call_notify_sipfrag(call, 500, "Call Error");
		type = SIPCORE_EVENT_CALL_TRANSFERRING;
		break;
	}
	case BEVENT_REGISTERING:   type = SIPCORE_EVENT_REGISTERING; break;
	case BEVENT_REGISTER_OK:   type = SIPCORE_EVENT_REGISTERED; break;
	case BEVENT_REGISTER_FAIL: type = SIPCORE_EVENT_REGISTER_FAILED; break;
	case BEVENT_UNREGISTERING: type = SIPCORE_EVENT_UNREGISTERED; break;
	case BEVENT_CALL_INCOMING: type = SIPCORE_EVENT_CALL_INCOMING; break;
	case BEVENT_CALL_OUTGOING: type = SIPCORE_EVENT_CALL_OUTGOING; break;
	case BEVENT_CALL_RINGING:  type = SIPCORE_EVENT_CALL_RINGING; break;
	case BEVENT_CALL_PROGRESS: type = SIPCORE_EVENT_CALL_EARLY_MEDIA; break;
	case BEVENT_CALL_ANSWERED: type = SIPCORE_EVENT_CALL_ANSWERED; break;
	case BEVENT_CALL_ESTABLISHED:
		type = SIPCORE_EVENT_CALL_ESTABLISHED;
		break;
	case BEVENT_CALL_CLOSED:   type = SIPCORE_EVENT_CALL_CLOSED; break;
	case BEVENT_CALL_HOLD:     type = SIPCORE_EVENT_CALL_HELD_REMOTE; break;
	case BEVENT_CALL_RESUME:
		type = SIPCORE_EVENT_CALL_RESUMED_REMOTE;
		break;
	case BEVENT_CALL_DTMF_START: type = SIPCORE_EVENT_CALL_DTMF; break;
	case BEVENT_CALL_MENC:     type = SIPCORE_EVENT_CALL_SECURE; break;
	case BEVENT_CALL_TRANSFER_FAILED:
		type = SIPCORE_EVENT_CALL_TRANSFER_FAILED;
		break;
	case BEVENT_CALL_REMOTE_SDP:
		type = SIPCORE_EVENT_CALL_MEDIA_UPDATED;
		break;
	case BEVENT_MWI_NOTIFY:    type = SIPCORE_EVENT_MESSAGE_WAITING; break;
	case BEVENT_AUDIO_ERROR:   type = SIPCORE_EVENT_AUDIO_ERROR; break;
	default:
		return;
	}

	if (call && (type == SIPCORE_EVENT_CALL_MEDIA_UPDATED ||
		     type == SIPCORE_EVENT_CALL_ESTABLISHED ||
		     type == SIPCORE_EVENT_CALL_CLOSED))
		pending_apply(call, type == SIPCORE_EVENT_CALL_CLOSED);

	/* A new try: what an earlier one was refused for is over. */
	if (type == SIPCORE_EVENT_REGISTERING)
		trust_forget(server_of(ua, NULL));
	else if (type == SIPCORE_EVENT_CALL_OUTGOING)
		trust_forget(server_of(ua, call));

	event_for_call(&e, type, call);
	if (!call && ua)
		str_ncpy(e.account, account_id(ua), sizeof(e.account));
	str_ncpy(e.text, text ? text : "", sizeof(e.text));
	switch (type) {
	case SIPCORE_EVENT_REGISTERED:
		e.status = 200;
		break;
	case SIPCORE_EVENT_REGISTER_FAILED:
		/* "401 Unauthorized" or an error text */
		e.status = atoi(e.text);
		if (!e.status)
			e.value = trust_problem(server_of(ua, NULL));
		break;
	case SIPCORE_EVENT_CALL_CLOSED:
		if (!e.status)
			e.value = trust_problem(server_of(ua, call));
		break;
	case SIPCORE_EVENT_CALL_DTMF:
		e.value = text ? (unsigned char)text[0] : 0;
		break;
	case SIPCORE_EVENT_MESSAGE_WAITING:
		parse_mwi(&e, e.text);
		break;
	default:
		break;
	}
	push(&e);
}


/* Running a function on the engine thread and waiting for it, at most
 * RUN_TIMEOUT_MS: a stuck engine thread gives the caller ETIMEDOUT, not a
 * hang. Once the function has started it reads the caller's arguments,
 * so the caller waits for it to finish whatever the time. The job is
 * shared (refcounted) so a late run can still finish. */
#define RUN_TIMEOUT_MS 15000

static void job_destructor(void *arg)
{
	struct job *j = arg;

	cnd_destroy(&j->cond);
	mtx_destroy(&j->lock);
}


static int run(int (*fn)(void *), void *arg)
{
	uint64_t until;
	struct job *j;
	int err;

	if (!g.running)
		return ENODEV;
	if (thrd_equal(thrd_current(), g.thread))
		return fn(arg);
	j = mem_zalloc(sizeof(*j), job_destructor);
	if (!j)
		return ENOMEM;
	j->fn = fn;
	j->arg = arg;
	mtx_init(&j->lock, mtx_plain);
	cnd_init(&j->cond);
	/* one reference for the engine thread, one for this caller */
	err = mqueue_push(g.mq, MQ_JOB, mem_ref(j));
	if (err) {
		mem_deref(j);
		mem_deref(j);
		return err;
	}
	until = tmr_jiffies() + RUN_TIMEOUT_MS;
	mtx_lock(&j->lock);
	while (!j->done && (j->started || tmr_jiffies() < until)) {
		mtx_unlock(&j->lock);
		sys_usleep(200);
		mtx_lock(&j->lock);
	}
	if (j->done)
		err = j->ret;
	else {
		/* The engine must not touch the caller's arguments later. */
		j->abandoned = true;
		err = ETIMEDOUT;
	}
	mtx_unlock(&j->lock);
	mem_deref(j);
	return err;
}


static void mq_handler(int id, void *data, void *arg)
{
	(void)arg;

	if (id == MQ_JOB) {
		struct job *j = data;
		bool skip;
		mtx_lock(&j->lock);
		skip = j->abandoned;
		j->started = !skip;
		mtx_unlock(&j->lock);
		if (!skip)
			j->ret = j->fn(j->arg);
		mtx_lock(&j->lock);
		j->done = true;
		mtx_unlock(&j->lock);
		mem_deref(j);
	}
	else if (id == MQ_STOP) {
		struct le *le;
		/* The engine's own references go first: ua_stop_all waits
		 * while anyone else holds a user agent. Then it unregisters
		 * every account and the exit handler ends the loop. */
		for (le = g.accounts.head; le; le = le->next) {
			struct account_ref *ref = le->data;
			ref->ua = mem_deref(ref->ua);
		}
		ua_stop_all(false);
	}
}


/* Accounts */

struct account_args {
	const char *id;
	const sipcore_account *a;
	int32_t on;
};


static const char *transport_name(int32_t t)
{
	switch (t) {
	case SIPCORE_TCP: return "tcp";
	case SIPCORE_TLS: return "tls";
	case SIPCORE_WS:  return "ws";
	case SIPCORE_WSS: return "wss";
	default:          return "udp";
	}
}


/* "opus,G722,PCMU" in the names baresip's codecs register under. */
static int codec_list(struct mbuf *mb, const char *codecs)
{
	struct pl rest, name;
	int err = 0;
	bool first = true;

	pl_set_str(&rest, codecs);
	while (!err && 0 == re_regex(rest.p, rest.l, "[^,]+", &name)) {
		const char *full = NULL;
		if (0 == pl_strcasecmp(&name, "opus"))
			full = "opus/48000/2";
		else if (0 == pl_strcasecmp(&name, "G722"))
			full = "G722/16000/1";
		if (full)
			err = mbuf_printf(mb, "%s%s", first ? "" : ",", full);
		else
			err = mbuf_printf(mb, "%s%r", first ? "" : ",", &name);
		first = false;
		rest.l -= (size_t)(name.p + name.l - rest.p);
		rest.p = name.p + name.l;
		if (rest.l && rest.p[0] == ',') {
			rest.p++;
			rest.l--;
		}
	}
	return err;
}


/* The host whose certificate the account's connection must show: the
 * outbound proxy's, else its address'. Nothing without TLS. */
static int first_hop(char **hostp, const sipcore_account *a)
{
	bool proxy = a->outbound && *a->outbound;
	struct pl pl, transport = PL_INIT;
	struct sip_addr addr;
	bool secure = a->transport == SIPCORE_TLS ||
		a->transport == SIPCORE_WSS;

	pl_set_str(&pl, proxy ? a->outbound : a->aor);
	if (sip_addr_decode(&addr, &pl))
		return 0;
	if (proxy) {
		if (msg_param_decode(&addr.uri.params, "transport",
				     &transport))
			(void)msg_param_decode(&addr.params, "transport",
					       &transport);
		secure = 0 == pl_strcasecmp(&transport, "tls") ||
			0 == pl_strcasecmp(&transport, "wss") ||
			0 == pl_strcasecmp(&addr.uri.scheme, "sips");
	}
	if (!secure)
		return 0;
	return pl_strdup(hostp, &addr.uri.host);
}


static void account_free(struct account_ref *ref, bool destroy);


static int do_account_add(void *arg)
{
	struct account_args *x = arg;
	const sipcore_account *a = x->a;
	struct account_ref *ref = NULL;
	struct ua *ua = NULL;
	struct account *acc;
	struct mbuf *mb;
	char *line = NULL;
	int err;

	if (!x->id || !*x->id || strchr(x->id, ':') ||
	    strlen(x->id) >= 64 || !a || !a->aor)
		return EINVAL;
	if (account_by_id(x->id))
		return EALREADY;

	/* The address and what is safe in parameters; the password, the
	 * name and the proxy are set below, so any character works. */
	mb = mbuf_alloc(256);
	if (!mb)
		return ENOMEM;
	err  = mbuf_printf(mb, "<%s;transport=%s>;regint=%d;mwi=%s",
			   a->aor, transport_name(a->transport),
			   a->register_seconds,
			   a->message_waiting ? "yes" : "no");
	if (a->codecs && *a->codecs) {
		err |= mbuf_printf(mb, ";audio_codecs=");
		err |= codec_list(mb, a->codecs);
	}
	if (a->audio_source && *a->audio_source)
		err |= mbuf_printf(mb, ";audio_source=%s", a->audio_source);
	if (a->audio_player && *a->audio_player)
		err |= mbuf_printf(mb, ";audio_player=%s", a->audio_player);
	if (a->keepalive)
		err |= mbuf_printf(mb, ";sipnat=outbound");
	if (err)
		goto out;
	mb->pos = 0;
	err = mbuf_strdup(mb, &line, mb->end);
	if (err)
		goto out;
	err = ua_alloc(&ua, line);
	if (err)
		goto out;
	acc = ua_account(ua);
	if (a->display_name && *a->display_name)
		err |= account_set_display_name(acc, a->display_name);
	if (a->auth_user && *a->auth_user)
		err |= account_set_auth_user(acc, a->auth_user);
	if (a->password)
		err |= account_set_auth_pass(acc, a->password);
	if (a->outbound && *a->outbound)
		err |= account_set_outbound(acc, a->outbound, 0);
	switch (a->media_encryption) {
	case SIPCORE_MEDIA_SDES_OPTIONAL:
		err |= account_set_mediaenc(acc, "srtp");
		break;
	case SIPCORE_MEDIA_SDES:
		err |= account_set_mediaenc(acc, "srtp-mand");
		break;
	case SIPCORE_MEDIA_DTLS:
		err |= account_set_mediaenc(acc, "dtls_srtp");
		break;
	default:
		break;
	}
	switch (a->media_nat) {
	case SIPCORE_NAT_STUN:
		err |= account_set_medianat(acc, "stun");
		break;
	case SIPCORE_NAT_TURN:
		err |= account_set_medianat(acc, "turn");
		break;
	case SIPCORE_NAT_ICE:
		err |= account_set_medianat(acc, "ice");
		break;
	default:
		break;
	}
	if (a->stun_server && *a->stun_server)
		err |= account_set_stun_uri(acc, a->stun_server);
	if (a->stun_user && *a->stun_user)
		err |= account_set_stun_user(acc, a->stun_user);
	if (a->stun_password && *a->stun_password)
		err |= account_set_stun_pass(acc, a->stun_password);
	if (err)
		goto out;
	err = ua_update_account(ua);
	if (err)
		goto out;

	ref = mem_zalloc(sizeof(*ref), NULL);
	if (!ref || str_dup(&ref->id, x->id)) {
		err = ENOMEM;
		goto out;
	}
	/* baresip's list owns the user agent; the engine keeps a reference
	 * of its own until the account is removed. */
	ref->ua = mem_ref(ua);
	err = first_hop(&ref->server, a);
	if (err)
		goto out;
	list_append(&g.accounts, &ref->le, ref);
	ua = NULL;
	if (a->register_seconds > 0)
		err = ua_register(ref->ua);
	if (err) {
		/* An account that was refused is not there: it can be added
		 * again, corrected. */
		account_free(ref, true);
		ref = NULL;
	}
 out:
	/* Not in the list yet: ref->ua and ua are still both held. */
	if (ref && ua) {
		mem_deref(ref->ua);
		mem_deref(ref->server);
		mem_deref(ref->id);
		mem_deref(ref);
	}
	if (ua)
		(void)ua_destroy(ua);
	mem_deref(line);
	mem_deref(mb);
	return err;
}


/* destroy: unregister and take the user agent out of baresip's list; at
 * shutdown ua_stop_all has done that already. */
static void account_free(struct account_ref *ref, bool destroy)
{
	struct le *le = g.blfs.head;

	while (le) {
		struct blf *b = le->data;
		le = le->next;
		if (0 == str_cmp(b->account, ref->id))
			mem_deref(b);
	}
	list_unlink(&ref->le);
	if (destroy)
		(void)ua_destroy(ref->ua);
	mem_deref(ref->ua);
	mem_deref(ref->server);
	mem_deref(ref->id);
	mem_deref(ref);
}


static int do_account_remove(void *arg)
{
	struct account_args *x = arg;
	struct account_ref *ref = account_by_id(x->id);

	if (!ref)
		return ENOENT;
	account_free(ref, true);
	return 0;
}


static int do_account_register(void *arg)
{
	struct account_args *x = arg;
	struct account_ref *ref = account_by_id(x->id);

	if (!ref)
		return ENOENT;
	if (x->on)
		return ua_register(ref->ua);
	ua_unregister(ref->ua);
	return 0;
}


int sipcore_account_add(const char *id, const sipcore_account *a)
{
	struct account_args x = {id, a, 0};
	return run(do_account_add, &x);
}


int sipcore_account_remove(const char *id)
{
	struct account_args x = {id, NULL, 0};
	return run(do_account_remove, &x);
}


int sipcore_account_register(const char *id, int32_t on)
{
	struct account_args x = {id, NULL, on};
	return run(do_account_register, &x);
}


/* Calls */

struct call_args {
	const char *call;
	const char *other;
	const char *uri;
	int32_t value;
	char *out;
	size_t out_size;
	sipcore_call_info *info;
	int32_t max;
};


static int do_dial(void *arg)
{
	struct call_args *x = arg;
	struct account_ref *a = account_by_id(x->call);
	struct call *call = NULL;
	int err;

	if (!a)
		return ENOENT;
	if (!x->uri || !*x->uri)
		return EINVAL;
	err = ua_connect(a->ua, &call, NULL, x->uri, VIDMODE_OFF);
	if (!err && x->out && x->out_size)
		handle(x->out, x->out_size, call);
	return err;
}


static int do_answer(void *arg)
{
	struct call_args *x = arg;
	struct call *call = find_call(x->call);

	if (!call)
		return ENOENT;
	return ua_answer(call_get_ua(call), call, VIDMODE_OFF);
}


static int do_hangup(void *arg)
{
	struct call_args *x = arg;
	struct call *call = find_call(x->call);

	if (!call)
		return ENOENT;
	ua_hangup(call_get_ua(call), call, (uint16_t)x->value,
		  x->value == 486 ? "Busy Here" :
		  x->value == 603 ? "Decline" : NULL);
	return 0;
}


static int do_hold(void *arg)
{
	struct call_args *x = arg;
	struct call *call = find_call(x->call);
	struct pending_hold *p;

	if (!call)
		return ENOENT;
	p = pending_find(x->call);
	if (!p && call_refresh_allowed(call))
		return call_hold(call, x->value != 0);
	if (!p) {
		p = mem_zalloc(sizeof(*p), pending_destructor);
		if (!p)
			return ENOMEM;
		str_ncpy(p->call, x->call, sizeof(p->call));
		list_append(&g.holds, &p->le, p);
		tmr_start(&p->tmr, 100, pending_retry, p);
	}
	/* The newest wish wins. */
	p->hold = x->value != 0;
	return 0;
}


static int do_mute(void *arg)
{
	struct call_args *x = arg;
	struct call *call = find_call(x->call);

	if (!call || !call_audio(call))
		return ENOENT;
	audio_mute(call_audio(call), x->value != 0);
	return 0;
}


static void dtmf_destructor(void *arg)
{
	struct dtmf_job *j = arg;

	tmr_cancel(&j->tmr);
	list_unlink(&j->le);
	mem_deref(j->call);
	mem_deref(j->keys);
}


/* The keys pressed first of those the call still has to send. */
static struct dtmf_job *dtmf_first(const char *call)
{
	struct le *le;

	for (le = g.dtmfs.head; le; le = le->next) {
		struct dtmf_job *j = le->data;
		if (0 == str_cmp(j->call, call))
			return j;
	}
	return NULL;
}


static void dtmf_step(void *arg);


/* j is done; the keys pressed meanwhile follow after the pause. */
static void dtmf_done(struct dtmf_job *j)
{
	struct dtmf_job *next;

	list_unlink(&j->le);
	next = dtmf_first(j->call);
	if (next)
		tmr_start(&next->tmr, 60, dtmf_step, next);
	mem_deref(j);
}


/* Each key is held for 100 ms, then 60 ms of pause, as a desk phone does. */
static void dtmf_step(void *arg)
{
	struct dtmf_job *j = arg;
	struct call *call = find_call(j->call);

	if (!call) {
		dtmf_done(j);
		return;
	}
	if (j->down) {
		(void)call_send_digit(call, KEYCODE_REL);
		j->down = false;
		j->pos++;
		if (!j->keys[j->pos]) {
			sipcore_event e;
			event_for_call(&e, SIPCORE_EVENT_DTMF_SENT, call);
			str_ncpy(e.text, j->keys, sizeof(e.text));
			push(&e);
			dtmf_done(j);
			return;
		}
		tmr_start(&j->tmr, 60, dtmf_step, j);
		return;
	}
	(void)call_send_digit(call, j->keys[j->pos]);
	j->down = true;
	tmr_start(&j->tmr, 100, dtmf_step, j);
}


static int do_dtmf(void *arg)
{
	struct call_args *x = arg;
	struct dtmf_job *j;

	if (!find_call(x->call))
		return ENOENT;
	if (!x->uri || !*x->uri || strspn(x->uri, "0123456789*#ABCD") !=
	    strlen(x->uri))
		return EINVAL;
	j = mem_zalloc(sizeof(*j), dtmf_destructor);
	if (!j || str_dup(&j->call, x->call) || str_dup(&j->keys, x->uri)) {
		mem_deref(j);
		return ENOMEM;
	}
	/* One key at a time: these wait for those still being sent. */
	if (!dtmf_first(x->call))
		tmr_start(&j->tmr, 0, dtmf_step, j);
	list_append(&g.dtmfs, &j->le, j);
	return 0;
}


static int do_transfer(void *arg)
{
	struct call_args *x = arg;
	struct call *call = find_call(x->call);

	if (!call)
		return ENOENT;
	return call_transfer(call, x->uri);
}


static int do_attended(void *arg)
{
	struct call_args *x = arg;
	struct call *call = find_call(x->call);
	struct call *consult = find_call(x->other);

	if (!call || !consult)
		return ENOENT;
	return call_replace_transfer(call, consult);
}


/* Every call is taken off hold and the mixminus filter sends each far
 * side the local audio mixed with the others'. */
static int do_conference(void *arg)
{
	struct call_args *x = arg;
	struct le *le, *cle;

	for (le = list_head(uag_list()); le; le = le->next) {
		for (cle = list_head(ua_calls(le->data)); cle;
		     cle = cle->next) {
			struct call *c = cle->data;
			if (x->value && call_is_onhold(c))
				(void)call_hold(c, false);
			if (call_audio(c))
				audio_set_conference(call_audio(c),
						     x->value != 0);
		}
	}
	return 0;
}


static void call_info(sipcore_call_info *o, struct call *c)
{
	struct audio *au = call_audio(c);
	const struct aucodec *ac = au ? audio_codec(au, true) : NULL;

	memset(o, 0, sizeof(*o));
	handle(o->call, sizeof(o->call), c);
	str_ncpy(o->account, account_id(call_get_ua(c)), sizeof(o->account));
	str_ncpy(o->peer_uri, call_peeruri(c), sizeof(o->peer_uri));
	str_ncpy(o->peer_name, call_peername(c), sizeof(o->peer_name));
	str_ncpy(o->codec, ac ? ac->name : "", sizeof(o->codec));
	switch (call_state(c)) {
	case CALL_STATE_INCOMING:   o->state = SIPCORE_CALL_INCOMING; break;
	case CALL_STATE_OUTGOING:   o->state = SIPCORE_CALL_OUTGOING; break;
	case CALL_STATE_RINGING:    o->state = SIPCORE_CALL_RINGING; break;
	case CALL_STATE_EARLY:      o->state = SIPCORE_CALL_EARLY; break;
	case CALL_STATE_ESTABLISHED:
		o->state = SIPCORE_CALL_ESTABLISHED;
		break;
	default:                    o->state = SIPCORE_CALL_TERMINATED; break;
	}
	o->direction = call_is_outgoing(c) ? 2 : 1;
	o->on_hold = call_is_onhold(c);
	o->muted = au && audio_ismuted(au);
	o->secure = au && stream_is_secure(audio_strm(au));
	o->srate = ac ? (int32_t)ac->srate : 0;
	o->duration_s = (int32_t)call_duration(c);
}


static int do_call_info(void *arg)
{
	struct call_args *x = arg;
	struct call *call = find_call(x->call);

	if (!call)
		return ENOENT;
	call_info(x->info, call);
	return 0;
}


static int do_calls(void *arg)
{
	struct call_args *x = arg;
	struct le *le, *cle;
	int n = 0;

	for (le = g.accounts.head; le; le = le->next) {
		struct account_ref *a = le->data;
		for (cle = list_head(ua_calls(a->ua)); cle; cle = cle->next) {
			if (x->info && n < x->max)
				call_info(&x->info[n], cle->data);
			n++;
		}
	}
	x->value = n;
	return 0;
}


int sipcore_call_dial(const char *account, const char *uri, char *call,
		      size_t call_size)
{
	struct call_args x = {account, NULL, uri, 0, call, call_size, NULL, 0};
	return run(do_dial, &x);
}


#define CALL_FN(name, fn, uri_, val_) \
	int name { struct call_args x = {call, NULL, uri_, val_, NULL, 0, \
					 NULL, 0}; return run(fn, &x); }

CALL_FN(sipcore_call_answer(const char *call), do_answer, NULL, 0)
CALL_FN(sipcore_call_hangup(const char *call, int32_t status), do_hangup,
	NULL, status)
CALL_FN(sipcore_call_hold(const char *call, int32_t hold), do_hold, NULL,
	hold)
CALL_FN(sipcore_call_mute(const char *call, int32_t mute), do_mute, NULL,
	mute)
CALL_FN(sipcore_call_dtmf(const char *call, const char *keys), do_dtmf, keys,
	0)
CALL_FN(sipcore_call_transfer(const char *call, const char *uri),
	do_transfer, uri, 0)


int sipcore_call_attended(const char *call, const char *consult)
{
	struct call_args x = {call, consult, NULL, 0, NULL, 0, NULL, 0};
	return run(do_attended, &x);
}


int sipcore_conference(int32_t on)
{
	struct call_args x = {NULL, NULL, NULL, on, NULL, 0, NULL, 0};
	return run(do_conference, &x);
}


int sipcore_call_info_get(const char *call, sipcore_call_info *out)
{
	struct call_args x = {call, NULL, NULL, 0, NULL, 0, out, 1};
	if (!out)
		return EINVAL;
	return run(do_call_info, &x);
}


int sipcore_calls(sipcore_call_info *out, int32_t max)
{
	struct call_args x = {NULL, NULL, NULL, 0, NULL, 0, out, max};
	int err = run(do_calls, &x);
	return err ? -err : x.value;
}


/* Busy lamps */

static void blf_destructor(void *arg)
{
	struct blf *b = arg;

	list_unlink(&b->le);
	mem_deref(b->sub);
	mem_deref(b->account);
	mem_deref(b->target);
}


static int blf_auth(char **username, char **password, const char *realm,
		    void *arg)
{
	return account_auth(arg, username, password, realm);
}


static void blf_notify(struct sip *sip, const struct sip_msg *msg, void *arg)
{
	struct blf *b = arg;
	sipcore_event e;

	(void)sip_treply(NULL, sip, msg, 200, "OK");
	memset(&e, 0, sizeof(e));
	e.type = SIPCORE_EVENT_DIALOG;
	str_ncpy(e.account, b->account, sizeof(e.account));
	str_ncpy(e.peer_uri, b->target, sizeof(e.peer_uri));
	if (mbuf_get_left(msg->mb))
		(void)re_snprintf(e.text, sizeof(e.text), "%b",
				  mbuf_buf(msg->mb), mbuf_get_left(msg->mb));
	push(&e);
}


static void blf_close(int err, const struct sip_msg *msg,
		      const struct sipevent_substate *substate, void *arg)
{
	struct blf *b = arg;
	sipcore_event e;
	(void)substate;

	memset(&e, 0, sizeof(e));
	e.type = SIPCORE_EVENT_SUBSCRIPTION_ENDED;
	e.status = msg ? msg->scode : 0;
	e.value = err;
	str_ncpy(e.account, b->account, sizeof(e.account));
	str_ncpy(e.peer_uri, b->target, sizeof(e.peer_uri));
	push(&e);
	mem_deref(b);
}


static int do_subscribe(void *arg)
{
	struct call_args *x = arg;
	struct account_ref *a = account_by_id(x->call);
	const char *routev[1];
	struct account *acc;
	struct blf *b;
	int err;

	if (!a)
		return ENOENT;
	if (!x->uri || !*x->uri)
		return EINVAL;
	acc = ua_account(a->ua);
	b = mem_zalloc(sizeof(*b), blf_destructor);
	if (!b)
		return ENOMEM;
	err  = str_dup(&b->account, a->id);
	err |= str_dup(&b->target, x->uri);
	if (err)
		goto out;
	routev[0] = ua_outbound(a->ua);
	err = sipevent_subscribe(&b->sub, uag_sipevent_sock(), x->uri, NULL,
				 account_aor(acc), "dialog", NULL, 600,
				 ua_cuser(a->ua), routev, routev[0] ? 1 : 0,
				 blf_auth, acc, true, NULL, blf_notify,
				 blf_close, b,
				 "Accept: application/dialog-info+xml\r\n");
	if (err)
		goto out;
	list_append(&g.blfs, &b->le, b);
	return 0;
 out:
	mem_deref(b);
	return err;
}


static int do_unsubscribe(void *arg)
{
	struct call_args *x = arg;
	struct le *le;

	for (le = g.blfs.head; le; le = le->next) {
		struct blf *b = le->data;
		if (0 == str_cmp(b->account, x->call) &&
		    0 == str_cmp(b->target, x->uri)) {
			mem_deref(b);
			return 0;
		}
	}
	return ENOENT;
}


int sipcore_subscribe_dialog(const char *account, const char *uri)
{
	struct call_args x = {account, NULL, uri, 0, NULL, 0, NULL, 0};
	return run(do_subscribe, &x);
}


int sipcore_unsubscribe_dialog(const char *account, const char *uri)
{
	struct call_args x = {account, NULL, uri, 0, NULL, 0, NULL, 0};
	return run(do_unsubscribe, &x);
}


/* Audio */

struct audio_args {
	int32_t role;
	const char *driver;
	const char *device;
	sipcore_audio_device *out;
	int32_t max;
	int32_t n;
	int32_t a, b;
};


static void add_device(struct audio_args *x, const char *driver,
		       const char *name, bool is_default)
{
	if (x->out && x->n < x->max) {
		sipcore_audio_device *d = &x->out[x->n];
		memset(d, 0, sizeof(*d));
		str_ncpy(d->driver, driver, sizeof(d->driver));
		str_ncpy(d->name, name, sizeof(d->name));
		d->is_default = is_default;
	}
	x->n++;
}


static int do_devices(void *arg)
{
	struct audio_args *x = arg;
	struct list *l = x->role == SIPCORE_AUDIO_INPUT ? baresip_ausrcl() :
		baresip_auplayl();
	struct le *le;

	for (le = list_head(l); le; le = le->next) {
		/* struct ausrc and struct auplay start alike: le, name,
		 * dev_list. */
		const char *driver;
		struct list *devs;
		struct le *dle;
		if (x->role == SIPCORE_AUDIO_INPUT) {
			struct ausrc *s = le->data;
			driver = s->name;
			devs = &s->dev_list;
		}
		else {
			struct auplay *p = le->data;
			driver = p->name;
			devs = &p->dev_list;
		}
		if (0 == str_cmp(driver, "sctest"))
			continue;
		if (!list_head(devs)) {
			add_device(x, driver, "default", true);
			continue;
		}
		for (dle = list_head(devs); dle; dle = dle->next) {
			struct mediadev *d = dle->data;
			add_device(x, driver, d->name,
				   x->role == SIPCORE_AUDIO_INPUT ?
				   d->src.is_default : d->play.is_default);
		}
	}
	return 0;
}


static int do_select(void *arg)
{
	struct audio_args *x = arg;
	struct config_audio *cfg = &conf_config()->audio;
	struct le *le, *cle;

	if (!x->driver || !*x->driver)
		return EINVAL;
	switch (x->role) {
	case SIPCORE_AUDIO_INPUT:
		if (!ausrc_find(baresip_ausrcl(), x->driver))
			return ENOENT;
		str_ncpy(cfg->src_mod, x->driver, sizeof(cfg->src_mod));
		str_ncpy(cfg->src_dev, x->device ? x->device : "",
			 sizeof(cfg->src_dev));
		break;
	case SIPCORE_AUDIO_OUTPUT:
		if (!auplay_find(baresip_auplayl(), x->driver))
			return ENOENT;
		str_ncpy(cfg->play_mod, x->driver, sizeof(cfg->play_mod));
		str_ncpy(cfg->play_dev, x->device ? x->device : "",
			 sizeof(cfg->play_dev));
		break;
	case SIPCORE_AUDIO_RINGER:
		if (!auplay_find(baresip_auplayl(), x->driver))
			return ENOENT;
		str_ncpy(cfg->alert_mod, x->driver, sizeof(cfg->alert_mod));
		str_ncpy(cfg->alert_dev, x->device ? x->device : "",
			 sizeof(cfg->alert_dev));
		return 0;
	default:
		return EINVAL;
	}
	/* The calls running now switch too. */
	for (le = list_head(uag_list()); le; le = le->next) {
		for (cle = list_head(ua_calls(le->data)); cle;
		     cle = cle->next) {
			struct audio *au = call_audio(cle->data);
			if (!au)
				continue;
			if (x->role == SIPCORE_AUDIO_INPUT)
				(void)audio_set_source(au, cfg->src_mod,
						       cfg->src_dev);
			else
				(void)audio_set_player(au, cfg->play_mod,
						       cfg->play_dev);
		}
	}
	return 0;
}


int sipcore_audio_devices(int32_t role, sipcore_audio_device *out,
			  int32_t max)
{
	struct audio_args x = {role, NULL, NULL, out, max, 0, 0, 0};
	int err = run(do_devices, &x);
	return err ? -err : x.n;
}


int sipcore_audio_select(int32_t role, const char *driver,
			 const char *device)
{
	struct audio_args x = {role, driver, device, NULL, 0, 0, 0, 0};
	return run(do_select, &x);
}


int sipcore_audio_processing(int32_t echo_cancel, int32_t noise_suppress)
{
	speexaec_set(echo_cancel != 0, noise_suppress != 0);
	return 0;
}


/* Tests */

int sipcore_test_tone(int32_t hz)
{
	testaudio_set_tone(hz);
	return 0;
}


struct text_args {
	char *out;
	size_t size;
	int32_t on;
};


static int do_hears(void *arg)
{
	struct text_args *x = arg;
	return re_snprintf(x->out, x->size, "%H", testaudio_hears_json,
			   NULL) < 0 ? ENOMEM : 0;
}


static int do_selfsigned(void *arg)
{
	(void)arg;
	return trust_test_selfsigned(uag_tls());
}


static void trace_packet(bool outgoing, enum sip_transp transport,
			 const struct sa *source, const struct sa *destination,
			 const uint8_t *packet, size_t length, void *arg)
{
	(void)arg;
	(void)re_fprintf(stderr, "%H %s %s %J -> %J\n%b\n", fmt_timestamp,
			 NULL, outgoing ? "sent" : "received",
			 sip_transp_name(transport), source, destination,
			 packet, length);
}


static int do_trace(void *arg)
{
	struct text_args *x = arg;
	sip_set_trace_handler(uag_sip(), x->on ? trace_packet : NULL);
	return 0;
}


int sipcore_test_hears(char *json, size_t size)
{
	struct text_args x = {json, size, 0};
	if (!json || !size)
		return EINVAL;
	return run(do_hears, &x);
}


int sipcore_test_selfsigned(void)
{
	return run(do_selfsigned, NULL);
}


static int do_certificate(void *arg)
{
	const char *file = arg;
	struct mbuf *mb = mbuf_alloc(8192);
	char buf[4096];
	size_t n;
	FILE *f;
	int err = 0;

	if (!mb)
		return ENOMEM;
	f = fopen(file, "rb");
	if (!f) {
		mem_deref(mb);
		return ENOENT;
	}
	while (!err && (n = fread(buf, 1, sizeof(buf), f)) > 0)
		err = mbuf_write_mem(mb, (uint8_t *)buf, n);
	fclose(f);
	if (!err)
		err = tls_set_certificate(uag_tls(), (char *)mb->buf, mb->end);
	mem_deref(mb);
	return err;
}


int sipcore_test_certificate(const char *pem_file)
{
	if (!pem_file || !*pem_file)
		return EINVAL;
	return run(do_certificate, (void *)pem_file);
}


static int do_stall(void *arg)
{
	sys_msleep(*(int32_t *)arg);
	return 0;
}


int sipcore_test_stall(int32_t ms)
{
	if (ms < 0 || ms > 10000)
		return EINVAL;
	return run(do_stall, &ms);
}


int sipcore_test_trace(int32_t on)
{
	struct text_args x = {NULL, 0, on};
	return run(do_trace, &x);
}


/* The engine thread */

static void exit_handler(void *arg)
{
	(void)arg;
	re_cancel();
}


static void ready(int err)
{
	mtx_lock(&g.lock);
	g.err = err;
	g.ready = true;
	cnd_signal(&g.cond);
	mtx_unlock(&g.lock);
}


/* The system's audio driver of each platform, and the codecs, media
 * encryption, NAT traversal and filters. Modules a build lacks fail to
 * load and are skipped. */
static const char modules[] =
#if defined(__ANDROID__)
	"module aaudio.so\n"
#elif defined(__APPLE__)
#if TARGET_OS_IPHONE
	"module audiounit.so\n"
#else
	"module coreaudio.so\n"
#endif
#elif defined(_WIN32)
	"module wasapi.so\n"
#else
	"module pulse.so\n"
	"module alsa.so\n"
#endif
	"module g711.so\n"
	"module libg722.so\n"
	"module opus.so\n"
	"module srtp.so\n"
	"module dtls_srtp.so\n"
	"module stun.so\n"
	"module turn.so\n"
	"module ice.so\n"
	"module mwi.so\n"
	"module mixminus.so\n";


static int make_config(const sipcore_config *c, char **out)
{
	struct mbuf *mb = mbuf_alloc(1024);
	int err;

	if (!mb)
		return ENOMEM;
	err  = mbuf_printf(mb, "sip_transports udp,tcp,tls,ws,wss\n");
	/* First, so no later line of the app's can say otherwise. */
	err |= mbuf_printf(mb, "sip_verify_server yes\n");
	if (c && c->ca_file && *c->ca_file)
		err |= mbuf_printf(mb, "sip_cafile %s\n", c->ca_file);
	if (c && c->listen && *c->listen)
		err |= mbuf_printf(mb, "sip_listen %s\n", c->listen);
	if (c && c->loopback)
		err |= mbuf_printf(mb, "sipcore_loopback yes\n");
	err |= mbuf_printf(mb, "audio_txmode thread\n%s", modules);
	if (c && c->extra && *c->extra)
		err |= mbuf_printf(mb, "%s\n", c->extra);
	if (!err) {
		mb->pos = 0;
		err = mbuf_strdup(mb, out, mb->end);
	}
	mem_deref(mb);
	return err;
}


static int engine_thread(void *arg)
{
	const sipcore_config *c = arg;
	char *cfg = NULL;
	int err;

	err = libre_init();
	if (err)
		goto out0;
	log_enable_stdout(false);
	log_enable_timestamps(true);
	log_register_handler(&logh);
	err = make_config(c, &cfg);
	if (err)
		goto out1;
	err = conf_configure_buf((const uint8_t *)cfg, strlen(cfg));
	if (err)
		goto out1;
	err = re_thread_async_init(4);
	if (err)
		goto out1;
	err = baresip_init(conf_config());
	if (err)
		goto out2;
	err  = testaudio_register();
	err |= speexaec_register();
	if (err)
		goto out3;
	/* SIP on 127.0.0.1, which baresip leaves out otherwise: the
	 * self-test calls itself there. */
	{
		bool loop = false;
		struct sa sa;
		(void)conf_get_bool(conf_cur(), "sipcore_loopback", &loop);
		if (loop && 0 == sa_set_str(&sa, "127.0.0.1", 0))
			(void)net_add_address(baresip_network(), &sa);
	}
	err = ua_init(c && c->user_agent && *c->user_agent ? c->user_agent :
		      "NeoPBX", true, true, true);
	if (err)
		goto out3;
	/* Without a CA file of the app's, the system's authorities. SIP over
	 * TLS and secure WebSockets have a TLS context each. */
	{
		struct tls *contexts[] = {uag_tls(), uag_wss_tls()};
		bool own = c && c->ca_file && *c->ca_file;
		size_t i;

		for (i = 0; i < RE_ARRAY_SIZE(contexts); i++) {
			int terr = trust_setup(contexts[i], own);
			if (terr)
				warning("sipcore: no certificate authorities "
					"of the system (%m)\n", terr);
		}
	}
	uag_set_exit_handler(exit_handler, NULL);
	err = bevent_register(bevent_handler, NULL);
	if (err)
		goto out4;
	/* A module this build lacks is skipped (conf_modules logs it). */
	(void)conf_modules();
	err = mqueue_alloc(&g.mq, mq_handler, NULL);
	if (err)
		goto out5;
	mem_deref(cfg);
	cfg = NULL;

	ready(0);
	(void)re_main(NULL);

	list_flush(&g.dtmfs);
	list_flush(&g.blfs);
	list_flush(&g.holds);
	g.mq = mem_deref(g.mq);
 out5:
	bevent_unregister(bevent_handler);
 out4:
	ua_stop_all(true);
	while (g.accounts.head)
		account_free(g.accounts.head->data, false);
	ua_close();
	module_app_unload();
 out3:
	speexaec_unregister();
	testaudio_unregister();
	conf_close();
	baresip_close();
	mod_close();
 out2:
	re_thread_async_close();
 out1:
	mem_deref(cfg);
	log_unregister_handler(&logh);
	libre_close();
 out0:
	if (err)
		ready(err);
	return err;
}


static int queue_init(void)
{
	if (q.init)
		return 0;
	q.v = calloc(QUEUE_MAX, sizeof(*q.v));
	if (!q.v)
		return ENOMEM;
	mtx_init(&q.lock, mtx_plain);
	cnd_init(&q.cond);
	q.init = true;
	return 0;
}


int sipcore_start(const sipcore_config *config)
{
	int err;

	if (g.running)
		return EALREADY;
	memset(&g, 0, sizeof(g));
	if (queue_init())
		return ENOMEM;
	mtx_init(&g.lock, mtx_plain);
	cnd_init(&g.cond);
	/* config is read on the engine thread before ready(): the caller's
	 * strings live until this function returns. */
	if (thrd_create(&g.thread, engine_thread, (void *)config) !=
	    thrd_success)
		return EAGAIN;
	mtx_lock(&g.lock);
	while (!g.ready)
		cnd_wait(&g.cond, &g.lock);
	err = g.err;
	mtx_unlock(&g.lock);
	if (err) {
		thrd_join(g.thread, NULL);
		return err;
	}
	g.running = true;
	return 0;
}


void sipcore_stop(void)
{
	if (!g.running)
		return;
	(void)mqueue_push(g.mq, MQ_STOP, NULL);
	thrd_join(g.thread, NULL);
	g.running = false;
}


void sipcore_set_notify(sipcore_notify_cb cb)
{
	int32_t pending;

	if (queue_init())
		return;
	mtx_lock(&q.lock);
	q.notify = cb;
	pending = (int32_t)q.n;
	mtx_unlock(&q.lock);
	if (cb && pending)
		cb(pending);
}


int sipcore_dart_init(void *api_dl_data)
{
	const DartApi *api = api_dl_data;
	const DartApiEntry *e;

	if (!api)
		return EINVAL;
	if (api->major != DART_API_DL_MAJOR_VERSION)
		return ENOTSUP;
	for (e = api->functions; e && e->name; e++) {
		if (!strcmp(e->name, "Dart_PostInteger")) {
			post_integer = (bool (*)(int64_t, int64_t))e->function;
			return 0;
		}
	}
	return ENOTSUP;
}


void sipcore_set_notify_port(int64_t port)
{
	int32_t pending;

	if (queue_init())
		return;
	mtx_lock(&q.lock);
	q.port = port;
	pending = (int32_t)q.n;
	mtx_unlock(&q.lock);
	if (port && pending && post_integer)
		(void)post_integer(port, pending);
}


int sipcore_running(void)
{
	return g.running ? 1 : 0;
}


static int pop(sipcore_event *out)
{
	if (!q.n)
		return 0;
	*out = q.v[q.head];
	q.head = (q.head + 1) % QUEUE_MAX;
	q.n--;
	return 1;
}


int sipcore_next_event(sipcore_event *out)
{
	int n;

	if (!q.init || !out)
		return 0;
	mtx_lock(&q.lock);
	n = pop(out);
	mtx_unlock(&q.lock);
	return n;
}


int sipcore_wait_event(sipcore_event *out, int32_t timeout_ms)
{
	uint64_t until = tmr_jiffies() + (uint64_t)timeout_ms;
	int n = 0;

	if (!q.init || !out)
		return 0;
	mtx_lock(&q.lock);
	while (!(n = pop(out)) && tmr_jiffies() < until) {
		/* A short sleep instead of a timed wait: timespec_get is not
		 * on every system the engine runs on (Android before 29). */
		mtx_unlock(&q.lock);
		sys_msleep(5);
		mtx_lock(&q.lock);
	}
	mtx_unlock(&q.lock);
	return n;
}


const char *sipcore_version(void)
{
	if (!version[0])
		re_snprintf(version, sizeof(version),
			    "sipcore " SIPCORE_VERSION " baresip %s libre %s",
			    baresip_version(), sys_libre_version_get());
	return version;
}
