/*
 * sipcore-cli: the engine without a screen, for tests and for trying an
 * account by hand. Commands come on standard input, one per line; every
 * event and every command's result goes to standard output as one line of
 * JSON. "quit" or the end of input stops it.
 *
 *   sipcore-cli [--ca <pem file>] [--listen <addr:port>] [--loopback]
 *               [--system-audio]
 *   sipcore-cli --selftest <udp|tcp|tls> <codec> [srtp]      (selftest.c)
 *   sipcore-cli --selftest aec                               (selftest.c)
 *   sipcore-cli --devices                                    (selftest.c)
 *
 * Without --system-audio, calls use the test audio driver (tone source,
 * measuring player).
 *
 * Commands (a call is its handle from the events):
 *   account <id> aor=<sip:user@host> [password=] [auth_user=] [name=]
 *           [transport=udp|tcp|tls|ws|wss] [outbound=<uri>]
 *           [media=plain|sdes-optional|sdes|dtls] [nat=none|stun|turn|ice]
 *           [stun=<uri>] [codecs=opus,G722,PCMU,PCMA] [register=<seconds>]
 *           [mwi=1] [keepalive=1] [source=<driver,device>]
 *           [player=<driver,device>]
 *   remove <id>                 register <id> on|off
 *   dial <id> <uri>             answer <call>
 *   hangup <call> [status]      hold <call> | resume <call>
 *   mute <call> on|off          dtmf <call> <keys>
 *   transfer <call> <uri>       attended <call> <consult call>
 *   conference on|off           calls
 *   blf <id> <uri>              unblf <id> <uri>
 *   devices in|out              select in|out|ring <driver> [device]
 *   processing <aec 0|1> <ns 0|1>
 *   tone <hz>                   hears
 *   selfsigned                  trace on|off            ping
 */
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include "sipcore.h"

int selftest(int argc, char *argv[]);
int list_devices(void);

static const char *type_name(int t)
{
	switch (t) {
	case SIPCORE_EVENT_REGISTERING: return "registering";
	case SIPCORE_EVENT_REGISTERED: return "registered";
	case SIPCORE_EVENT_REGISTER_FAILED: return "register_failed";
	case SIPCORE_EVENT_UNREGISTERED: return "unregistered";
	case SIPCORE_EVENT_CALL_INCOMING: return "call_incoming";
	case SIPCORE_EVENT_CALL_OUTGOING: return "call_outgoing";
	case SIPCORE_EVENT_CALL_RINGING: return "call_ringing";
	case SIPCORE_EVENT_CALL_EARLY_MEDIA: return "call_early_media";
	case SIPCORE_EVENT_CALL_ANSWERED: return "call_answered";
	case SIPCORE_EVENT_CALL_ESTABLISHED: return "call_established";
	case SIPCORE_EVENT_CALL_CLOSED: return "call_closed";
	case SIPCORE_EVENT_CALL_HELD_REMOTE: return "call_held_remote";
	case SIPCORE_EVENT_CALL_RESUMED_REMOTE: return "call_resumed_remote";
	case SIPCORE_EVENT_CALL_DTMF: return "call_dtmf";
	case SIPCORE_EVENT_CALL_SECURE: return "call_secure";
	case SIPCORE_EVENT_CALL_TRANSFERRING: return "call_transferring";
	case SIPCORE_EVENT_CALL_TRANSFER_FAILED: return "call_transfer_failed";
	case SIPCORE_EVENT_CALL_MEDIA_UPDATED: return "call_media_updated";
	case SIPCORE_EVENT_DTMF_SENT: return "dtmf_sent";
	case SIPCORE_EVENT_MESSAGE_WAITING: return "message_waiting";
	case SIPCORE_EVENT_DIALOG: return "dialog";
	case SIPCORE_EVENT_SUBSCRIPTION_ENDED: return "subscription_ended";
	case SIPCORE_EVENT_AUDIO_ERROR: return "audio_error";
	case SIPCORE_EVENT_OVERFLOW: return "overflow";
	default: return "unknown";
	}
}

/* s as a JSON string, into out. */
static void jesc(char *out, size_t sz, const char *s)
{
	size_t n = 0;

	for (; *s && n + 7 < sz; s++) {
		unsigned char c = (unsigned char)*s;
		if (c == '"' || c == '\\') {
			out[n++] = '\\';
			out[n++] = (char)c;
		}
		else if (c == '\n') {
			out[n++] = '\\';
			out[n++] = 'n';
		}
		else if (c == '\r') {
			out[n++] = '\\';
			out[n++] = 'r';
		}
		else if (c < 0x20) {
			n += (size_t)snprintf(out + n, sz - n, "\\u%04x", c);
		}
		else
			out[n++] = (char)c;
	}
	out[n] = '\0';
}

static void print_event(const sipcore_event *e)
{
	static char text[9000], peer[600], name[300], line[12000];
	static char account[2 * sizeof(e->account)], call[2 * sizeof(e->call)];

	jesc(text, sizeof(text), e->text);
	jesc(peer, sizeof(peer), e->peer_uri);
	jesc(name, sizeof(name), e->peer_name);
	jesc(account, sizeof(account), e->account);
	jesc(call, sizeof(call), e->call);
	snprintf(line, sizeof(line),
		 "{\"type\":\"%s\",\"account\":\"%s\",\"call\":\"%s\","
		 "\"status\":%d,\"direction\":%d,\"value\":%d,\"value2\":%d,"
		 "\"peer\":\"%s\",\"peer_name\":\"%s\",\"text\":\"%s\"}\n",
		 type_name(e->type), account, call, e->status,
		 e->direction, e->value, e->value2, peer, name, text);
	fputs(line, stdout);
	fflush(stdout);
}

/* Runs on the engine thread: the queue may be read from here. */
static void on_notify(int32_t pending)
{
	sipcore_event e;
	(void)pending;

	while (sipcore_next_event(&e))
		print_event(&e);
}

static void result(const char *cmd, int err, const char *extra)
{
	char line[2048];

	if (err)
		snprintf(line, sizeof(line),
			 "{\"type\":\"error\",\"command\":\"%s\",\"error\":%d}\n",
			 cmd, err);
	else
		snprintf(line, sizeof(line),
			 "{\"type\":\"ok\",\"command\":\"%s\"%s%s}\n", cmd,
			 extra ? "," : "", extra ? extra : "");
	fputs(line, stdout);
	fflush(stdout);
}

static int32_t enum_of(const char *v, const char *const *names, int n)
{
	int i;

	for (i = 0; i < n; i++) {
		if (0 == strcmp(v, names[i]))
			return i;
	}
	return 0;
}

static int cmd_account(char *id, char *rest)
{
	static const char *const transports[] = {"udp", "tcp", "tls", "ws",
						  "wss"};
	static const char *const medias[] = {"plain", "sdes-optional", "sdes",
					      "dtls"};
	static const char *const nats[] = {"none", "stun", "turn", "ice"};
	sipcore_account a;
	char *tok;

	memset(&a, 0, sizeof(a));
	for (tok = strtok(rest, " "); tok; tok = strtok(NULL, " ")) {
		char *v = strchr(tok, '=');
		if (!v)
			continue;
		*v++ = '\0';
		if (!strcmp(tok, "aor")) a.aor = v;
		else if (!strcmp(tok, "password")) a.password = v;
		else if (!strcmp(tok, "auth_user")) a.auth_user = v;
		else if (!strcmp(tok, "name")) a.display_name = v;
		else if (!strcmp(tok, "transport"))
			a.transport = enum_of(v, transports, 5);
		else if (!strcmp(tok, "outbound")) a.outbound = v;
		else if (!strcmp(tok, "media"))
			a.media_encryption = enum_of(v, medias, 4);
		else if (!strcmp(tok, "nat")) a.media_nat = enum_of(v, nats, 4);
		else if (!strcmp(tok, "stun")) a.stun_server = v;
		else if (!strcmp(tok, "codecs")) a.codecs = v;
		else if (!strcmp(tok, "register"))
			a.register_seconds = atoi(v);
		else if (!strcmp(tok, "mwi")) a.message_waiting = atoi(v);
		else if (!strcmp(tok, "keepalive")) a.keepalive = atoi(v);
		else if (!strcmp(tok, "source")) a.audio_source = v;
		else if (!strcmp(tok, "player")) a.audio_player = v;
	}
	return sipcore_account_add(id, &a);
}

static int on(const char *v)
{
	return v && (!strcmp(v, "on") || !strcmp(v, "1"));
}

/* The next word of *p, cut off with a zero; NULL at the end. */
static char *next_word(char **p)
{
	char *w;

	while (**p == ' ' || **p == '\t')
		(*p)++;
	if (!**p)
		return NULL;
	w = *p;
	while (**p && **p != ' ' && **p != '\t')
		(*p)++;
	if (**p)
		*(*p)++ = '\0';
	return w;
}

static void run_line(char *line)
{
	static char after1[8192];
	char *p = line, *cmd, *a1, *a2, *after2;
	char extra[1024];
	int err = 0;
	size_t n = strlen(line);

	while (n && (line[n - 1] == '\n' || line[n - 1] == '\r'))
		line[--n] = '\0';
	cmd = next_word(&p);
	if (!cmd || cmd[0] == '#')
		return;
	a1 = next_word(&p);
	/* the rest after the first argument, as it was */
	snprintf(after1, sizeof(after1), "%s", p);
	a2 = next_word(&p);
	while (*p == ' ')
		p++;
	after2 = *p ? p : NULL;
	extra[0] = '\0';

	if (!strcmp(cmd, "ping")) {
		result(cmd, 0, "\"pong\":true");
		return;
	}
	if (!strcmp(cmd, "account")) {
		/* everything after the id is key=value pairs */
		err = a1 ? cmd_account(a1, after1) : 22;
		snprintf(extra, sizeof(extra), "\"account\":\"%s\"",
			 a1 ? a1 : "");
	}
	else if (!strcmp(cmd, "remove"))
		err = sipcore_account_remove(a1);
	else if (!strcmp(cmd, "register"))
		err = sipcore_account_register(a1, on(a2));
	else if (!strcmp(cmd, "dial")) {
		char call[SIPCORE_HANDLE] = "", handle[2 * SIPCORE_HANDLE];
		err = sipcore_call_dial(a1, a2, call, sizeof(call));
		jesc(handle, sizeof(handle), call);
		snprintf(extra, sizeof(extra), "\"call\":\"%s\"", handle);
	}
	else if (!strcmp(cmd, "answer"))
		err = sipcore_call_answer(a1);
	else if (!strcmp(cmd, "hangup"))
		err = sipcore_call_hangup(a1, a2 ? atoi(a2) : 0);
	else if (!strcmp(cmd, "hold") || !strcmp(cmd, "resume"))
		err = sipcore_call_hold(a1, !strcmp(cmd, "hold"));
	else if (!strcmp(cmd, "mute"))
		err = sipcore_call_mute(a1, on(a2));
	else if (!strcmp(cmd, "dtmf"))
		err = sipcore_call_dtmf(a1, a2);
	else if (!strcmp(cmd, "transfer"))
		err = sipcore_call_transfer(a1, a2);
	else if (!strcmp(cmd, "attended"))
		err = sipcore_call_attended(a1, a2);
	else if (!strcmp(cmd, "conference"))
		err = sipcore_conference(on(a1));
	else if (!strcmp(cmd, "blf"))
		err = sipcore_subscribe_dialog(a1, a2);
	else if (!strcmp(cmd, "unblf"))
		err = sipcore_unsubscribe_dialog(a1, a2);
	else if (!strcmp(cmd, "calls")) {
		sipcore_call_info info[16];
		static char list[16 * 700];
		int i, k = sipcore_calls(info, 16);
		size_t m = 0;
		if (k < 0) {
			err = -k;
		}
		else {
			m += (size_t)snprintf(list + m, sizeof(list) - m,
					      "{\"type\":\"calls\",\"calls\":[");
			for (i = 0; i < k && i < 16; i++) {
				const sipcore_call_info *c = &info[i];
				char handle[2 * SIPCORE_HANDLE];
				jesc(handle, sizeof(handle), c->call);
				m += (size_t)snprintf(list + m,
					sizeof(list) - m,
					"%s{\"call\":\"%s\",\"account\":\"%s\","
					"\"state\":%d,\"direction\":%d,"
					"\"onhold\":%s,\"muted\":%s,"
					"\"secure\":%s,\"codec\":\"%s\","
					"\"srate\":%d}", i ? "," : "",
					handle, c->account, c->state,
					c->direction,
					c->on_hold ? "true" : "false",
					c->muted ? "true" : "false",
					c->secure ? "true" : "false",
					c->codec, c->srate);
			}
			snprintf(list + m, sizeof(list) - m, "]}\n");
			fputs(list, stdout);
			fflush(stdout);
			return;
		}
	}
	else if (!strcmp(cmd, "devices")) {
		sipcore_audio_device d[64];
		static char list[64 * 600];
		int i, k = sipcore_audio_devices(
			a1 && !strcmp(a1, "out") ? SIPCORE_AUDIO_OUTPUT :
			SIPCORE_AUDIO_INPUT, d, 64);
		size_t m = 0;
		char nm[400];
		m += (size_t)snprintf(list, sizeof(list),
				      "{\"type\":\"devices\",\"devices\":[");
		for (i = 0; i < k && i < 64; i++) {
			jesc(nm, sizeof(nm), d[i].name);
			m += (size_t)snprintf(list + m, sizeof(list) - m,
				"%s{\"driver\":\"%s\",\"name\":\"%s\","
				"\"default\":%s}", i ? "," : "", d[i].driver,
				nm, d[i].is_default ? "true" : "false");
		}
		snprintf(list + m, sizeof(list) - m, "]}\n");
		fputs(list, stdout);
		fflush(stdout);
		return;
	}
	else if (!strcmp(cmd, "select")) {
		char *dev = after2;
		int32_t role = a1 && !strcmp(a1, "out") ? SIPCORE_AUDIO_OUTPUT :
			a1 && !strcmp(a1, "ring") ? SIPCORE_AUDIO_RINGER :
			SIPCORE_AUDIO_INPUT;
		err = sipcore_audio_select(role, a2, dev);
	}
	else if (!strcmp(cmd, "processing"))
		err = sipcore_audio_processing(a1 ? atoi(a1) : 0,
					       a2 ? atoi(a2) : 0);
	else if (!strcmp(cmd, "tone")) {
		err = sipcore_test_tone(a1 ? atoi(a1) : 0);
		snprintf(extra, sizeof(extra), "\"hz\":%d", a1 ? atoi(a1) : 0);
	}
	else if (!strcmp(cmd, "hears")) {
		static char json[16384];
		err = sipcore_test_hears(json, sizeof(json));
		if (!err) {
			fputs(json, stdout);
			fputc('\n', stdout);
			fflush(stdout);
			return;
		}
	}
	else if (!strcmp(cmd, "selfsigned"))
		err = sipcore_test_selfsigned();
	else if (!strcmp(cmd, "trace"))
		err = sipcore_test_trace(on(a1));
	else
		err = 95; /* not supported */
	result(cmd, err, extra[0] ? extra : NULL);
}

int main(int argc, char *argv[])
{
	static char line[8192];
	sipcore_config cfg;
	int system_audio = 0;
	int i, err;

	if (argc > 1 && 0 == strcmp(argv[1], "--selftest"))
		return selftest(argc - 2, argv + 2);
	if (argc > 1 && 0 == strcmp(argv[1], "--devices"))
		return list_devices();
	memset(&cfg, 0, sizeof(cfg));
	for (i = 1; i < argc; i++) {
		if (!strcmp(argv[i], "--ca") && i + 1 < argc)
			cfg.ca_file = argv[++i];
		else if (!strcmp(argv[i], "--listen") && i + 1 < argc)
			cfg.listen = argv[++i];
		else if (!strcmp(argv[i], "--loopback"))
			cfg.loopback = 1;
		else if (!strcmp(argv[i], "--system-audio"))
			system_audio = 1;
		else {
			fprintf(stderr, "sipcore-cli: unknown option %s\n",
				argv[i]);
			return 2;
		}
	}
	err = sipcore_start(&cfg);
	if (err) {
		fprintf(stderr, "sipcore-cli: start failed: %d\n", err);
		return 1;
	}
	if (!system_audio) {
		/* Test tones are not speech: no echo cancellation or noise
		 * suppression on them. */
		sipcore_audio_processing(0, 0);
		sipcore_audio_select(SIPCORE_AUDIO_INPUT, "sctest", "tone");
		sipcore_audio_select(SIPCORE_AUDIO_OUTPUT, "sctest", "probe");
		sipcore_audio_select(SIPCORE_AUDIO_RINGER, "sctest", "probe");
	}
	printf("{\"type\":\"started\",\"version\":\"%s\"}\n", sipcore_version());
	fflush(stdout);
	sipcore_set_notify(on_notify);
	while (fgets(line, sizeof(line), stdin)) {
		if (0 == strncmp(line, "quit", 4))
			break;
		run_line(line);
	}
	sipcore_stop();
	sipcore_set_notify(NULL);
	on_notify(0);
	printf("{\"type\":\"stopped\"}\n");
	return 0;
}
