/*
 * The engine's self-test: two accounts of one engine call each other over
 * the loopback, each playing its own tone into the call and measuring what
 * it hears, the way the phone farm does. It needs no server and no network
 * besides 127.0.0.1, so it runs wherever the engine is built: on the
 * desktops, in the Android emulator (adb shell) and in the iOS simulator
 * (simctl spawn). The calls against servers are in
 * neopbx-server/calls/sipcore.
 *
 *   sipcore-cli --selftest <udp|tcp|tls> <PCMU|PCMA|G722|opus> [srtp]
 *       a call with audio both ways, the codec and SRTP, hold and resume,
 *       RFC 4733 keys, hang up
 *   sipcore-cli --selftest trust <tls|wss> <pem file>
 *       a call over TLS, or an account that registers over a secure
 *       WebSocket (wssserver.c), without a CA file: ok only when the
 *       system trusts the file's authority and the certificate is valid
 *       for 127.0.0.1 today, else "refused:" and why (test/trust-ca.sh
 *       makes the files)
 *   sipcore-cli --selftest aec [codec]
 *       a's microphone hears a's speaker 60 ms later, 6 dB down: b hears
 *       its own tone back until echo cancellation is on; then c's
 *       microphone hears noise, which d hears until noise suppression is
 *       on
 *   sipcore-cli --devices
 *       the audio drivers and devices of this system
 *
 * Exit status 0 when every step passed.
 */
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>
#include "sipcore.h"
#include "wssserver.h"

#ifdef _WIN32
#include <windows.h>
#include <process.h>
static void pause_ms(int ms) { Sleep(ms); }
static int pid(void) { return _getpid(); }
#else
#include <pthread.h>
#include <unistd.h>
static void pause_ms(int ms) { usleep((useconds_t)ms * 1000); }
static int pid(void) { return (int)getpid(); }
#endif

/* No variant takes more than a minute; one that hangs (a deadlock in the
 * engine) fails after LIMIT_S instead of keeping its runner or container
 * busy. SIPCORE_SELFTEST_LIMIT overrides it, in seconds. */
#define LIMIT_S 180

static int limit_s;

static void time_is_up(void)
{
	printf("selftest: FAIL time limit: not done within %d s\n", limit_s);
	fflush(stdout);
	_Exit(3);
}

#ifdef _WIN32
static DWORD WINAPI watchdog(LPVOID arg)
{
	(void)arg;
	Sleep((DWORD)limit_s * 1000);
	time_is_up();
	return 0;
}

static void start_watchdog(void)
{
	HANDLE h = CreateThread(NULL, 0, watchdog, NULL, 0, NULL);

	if (h)
		CloseHandle(h);
}
#else
static void *watchdog(void *arg)
{
	(void)arg;
	sleep((unsigned)limit_s);
	time_is_up();
	return NULL;
}

static void start_watchdog(void)
{
	pthread_t t;

	if (!pthread_create(&t, NULL, watchdog, NULL))
		pthread_detach(t);
}
#endif

#define TONE_A 1700
#define TONE_B 1900
#define WAIT_MS 10000
#define HISTORY 4096

static sipcore_event *seen;
static int nseen;
static int verbose;

static int failed(const char *step, const char *detail)
{
	printf("selftest: FAIL %s%s%s\n", step, detail ? ": " : "",
	       detail ? detail : "");
	return 1;
}

/* Takes every queued event into the history. */
static void drain(void)
{
	sipcore_event e;

	while (sipcore_next_event(&e)) {
		if (verbose)
			printf("event %d %s %s status=%d value=%d %.120s\n",
			       e.type, e.account, e.call, e.status, e.value,
			       e.text);
		if (nseen < HISTORY)
			seen[nseen++] = e;
	}
}

/* The first event from index from on of that type (0: any) for that account
 * (NULL: any) whose text contains text (NULL: any); its index or -1. */
static int await(int from, int type, const char *account, const char *text)
{
	int waited = 0;

	for (;;) {
		int i;
		drain();
		for (i = from; i < nseen; i++) {
			const sipcore_event *e = &seen[i];
			if ((!type || e->type == type) &&
			    (!account || !strcmp(e->account, account)) &&
			    (!text || strstr(e->text, text)))
				return i;
		}
		from = nseen;
		if (waited >= WAIT_MS)
			return -1;
		pause_ms(10);
		waited += 10;
	}
}

static int mark(void)
{
	drain();
	return nseen;
}

/* A number after "key": in the object at obj. */
static double jnum(const char *obj, const char *key)
{
	char pat[64];
	const char *p;

	snprintf(pat, sizeof(pat), "\"%s\":", key);
	p = strstr(obj, pat);
	return p ? atof(p + strlen(pat)) : -1;
}

/* The player of device dev in a hears report, and its section. */
static const char *player(const char *report, const char *dev)
{
	char pat[64];

	snprintf(pat, sizeof(pat), "\"device\":\"%s\"", dev);
	return strstr(report, pat);
}

/* Whether dev hears only hz: at least 80 % of every block of the last
 * 200 ms that carries sound at hz, no other table tone above 5 %. */
static int hears_only(const char *report, const char *dev, int hz)
{
	static const int tones[] = {1550, 1700, 1900, 2000, 2200, 2500, 2700,
				    2800};
	const char *obj = player(report, dev), *tsec, *msec;
	char key[16];
	size_t i;

	if (!obj || jnum(obj, "blocks") < 8 || jnum(obj, "age_ms") > 100)
		return 0;
	tsec = strstr(obj, "\"tones\":{");
	msec = strstr(obj, "\"max\":{");
	if (!tsec || !msec)
		return 0;
	snprintf(key, sizeof(key), "%d", hz);
	if (jnum(tsec, key) < 0.8)
		return 0;
	for (i = 0; i < sizeof(tones) / sizeof(tones[0]); i++) {
		if (tones[i] == hz)
			continue;
		snprintf(key, sizeof(key), "%d", tones[i]);
		if (jnum(msec, key) > 0.05)
			return 0;
	}
	return 1;
}

static int both_hear(char *report, size_t sz)
{
	int i;

	for (i = 0; i < WAIT_MS / 100; i++) {
		if (sipcore_test_hears(report, sz))
			return -1;
		if (hears_only(report, "a", TONE_B) &&
		    hears_only(report, "b", TONE_A))
			return 0;
		pause_ms(100);
	}
	return -1;
}

/* The loudest block of dev in the last 200 ms, in dBFS. */
static double level(const char *dev)
{
	static char report[16384];
	const char *obj;

	if (sipcore_test_hears(report, sizeof(report)))
		return 0;
	obj = player(report, dev);
	if (!obj || jnum(obj, "blocks") < 8)
		return 0;
	return jnum(obj, "max_dbfs");
}

/* The level of dev, the median of 9 readings over 1.8 seconds. */
static double steady_level(const char *dev)
{
	double v[9], t;
	int i, j;

	for (i = 0; i < 9; i++) {
		v[i] = level(dev);
		pause_ms(200);
	}
	for (i = 0; i < 9; i++)
		for (j = i + 1; j < 9; j++)
			if (v[j] < v[i]) {
				t = v[i];
				v[i] = v[j];
				v[j] = t;
			}
	return v[4];
}

/* How often the test's audio threads stood still for more than 100 ms. */
static int stalls(void)
{
	static char report[16384];

	if (sipcore_test_hears(report, sizeof(report)))
		return 0;
	return (int)jnum(report, "stalls");
}

static int start(int *port)
{
	sipcore_config cfg;
	char listen[64];
	int err, tries;

	srand((unsigned)time(NULL) ^ (unsigned)pid());
	/* A port (or the one above it, for TLS) another program holds:
	 * another pair. */
	for (tries = 0; tries < 8; tries++) {
		*port = 20000 + rand() % 20000;
		snprintf(listen, sizeof(listen), "127.0.0.1:%d", *port);
		memset(&cfg, 0, sizeof(cfg));
		cfg.listen = listen;
		cfg.loopback = 1;
		err = sipcore_start(&cfg);
		if (!err)
			break;
	}
	if (err)
		return err;
	seen = calloc(HISTORY, sizeof(*seen));
	return seen ? 0 : 12;
}

static int add(const char *id, int32_t transport, const char *codec,
	       int srtp, const char *source)
{
	char player[32];
	sipcore_account a;
	char aor[64];

	snprintf(aor, sizeof(aor), "sip:%s@127.0.0.1", id);
	snprintf(player, sizeof(player), "sctest,%s", id);
	memset(&a, 0, sizeof(a));
	a.aor = aor;
	a.transport = transport;
	a.codecs = codec;
	a.media_encryption = srtp ? SIPCORE_MEDIA_SDES : SIPCORE_MEDIA_PLAIN;
	a.audio_source = source;
	a.audio_player = player;
	return sipcore_account_add(id, &a);
}

/* from calls to, to answers; fcall and tcall get the handles. */
static int connect2(int port, const char *transport, const char *from,
		    const char *to, char *fcall, char *tcall)
{
	char uri[128];
	int m = mark(), i;

	snprintf(uri, sizeof(uri), "sip:%s@127.0.0.1:%d;transport=%s", to,
		 !strcmp(transport, "tls") ? port + 1 : port, transport);
	if (sipcore_call_dial(from, uri, fcall, SIPCORE_HANDLE))
		return failed("dial", uri);
	i = await(m, SIPCORE_EVENT_CALL_INCOMING, to, NULL);
	if (i < 0)
		return failed("incoming call", NULL);
	strcpy(tcall, seen[i].call);
	if (sipcore_call_answer(tcall))
		return failed("answer", NULL);
	if (await(m, SIPCORE_EVENT_CALL_ESTABLISHED, from, NULL) < 0 ||
	    await(m, SIPCORE_EVENT_CALL_ESTABLISHED, to, NULL) < 0)
		return failed("established", NULL);
	return 0;
}

static int connect_ab(int port, const char *transport, char *acall,
		      char *bcall)
{
	return connect2(port, transport, "a", "b", acall, bcall);
}

static int call_test(const char *transport, const char *codec, int srtp)
{
	static char report[16384];
	char acall[SIPCORE_HANDLE], bcall[SIPCORE_HANDLE], src[32];
	sipcore_call_info info;
	int32_t tp = !strcmp(transport, "tls") ? SIPCORE_TLS :
		!strcmp(transport, "tcp") ? SIPCORE_TCP : SIPCORE_UDP;
	int port, m, i;

	if (start(&port))
		return failed("start", NULL);
	printf("selftest: %s, %s over %s%s, port %d\n", sipcore_version(),
	       codec, transport, srtp ? " with SRTP" : "", port);
	if (sipcore_test_selfsigned())
		return failed("certificate", NULL);
	/* Steady test tones are not speech: the noise suppressor would
	 * learn them as noise. */
	sipcore_audio_processing(0, 0);
	snprintf(src, sizeof(src), "sctest,%d", TONE_A);
	if (add("a", tp, codec, srtp, src))
		return failed("account", "a");
	snprintf(src, sizeof(src), "sctest,%d", TONE_B);
	if (add("b", tp, codec, srtp, src))
		return failed("account", "b");
	if (connect_ab(port, transport, acall, bcall))
		return 1;
	printf("selftest: call established\n");

	if (both_hear(report, sizeof(report)))
		return failed("audio both ways", report);
	printf("selftest: audio both ways\n");

	if (sipcore_call_info_get(acall, &info))
		return failed("call info", NULL);
	if (strcmp(info.codec, codec))
		return failed("codec", info.codec);
	if (srtp && !info.secure)
		return failed("srtp", NULL);
	printf("selftest: %s %d Hz%s\n", info.codec, info.srate,
	       info.secure ? ", SRTP" : "");

	/* Hold and take back at once, within one round trip: b sees both,
	 * the resume waiting for the hold's answer. */
	m = mark();
	if (sipcore_call_hold(acall, 1) || sipcore_call_hold(acall, 0))
		return failed("hold and resume", NULL);
	if (await(m, SIPCORE_EVENT_CALL_HELD_REMOTE, "b", NULL) < 0)
		return failed("held", NULL);
	if (await(m, SIPCORE_EVENT_CALL_RESUMED_REMOTE, "b", NULL) < 0)
		return failed("resumed", NULL);
	if (sipcore_call_info_get(acall, &info) || info.on_hold)
		return failed("resumed", "a still holds");
	if (both_hear(report, sizeof(report)))
		return failed("audio after hold", report);
	printf("selftest: hold and resume\n");

	/* Keys from a reach b one by one (RFC 4733), also those pressed while
	 * others are still being sent. */
	m = mark();
	if (sipcore_call_dtmf(acall, "15") || sipcore_call_dtmf(acall, "9#"))
		return failed("dtmf", NULL);
	{
		static const char keys[] = "159#";
		int from = m;
		for (i = 0; keys[i]; i++) {
			int at;
			for (;;) {
				at = await(from, SIPCORE_EVENT_CALL_DTMF, "b",
					   NULL);
				if (at < 0 || seen[at].value == keys[i])
					break;
				from = at + 1;
			}
			if (at < 0) {
				char k[2] = {keys[i], 0};
				return failed("dtmf", k);
			}
			from = at + 1;
		}
	}
	printf("selftest: dtmf 159#\n");

	m = mark();
	if (sipcore_call_hangup(acall, 0))
		return failed("hangup", NULL);
	if (await(m, SIPCORE_EVENT_CALL_CLOSED, "b", NULL) < 0)
		return failed("closed", NULL);
	sipcore_stop();
	printf("selftest: ok\n");
	return 0;
}

/* b plays TONE_B over noise; a is silent but its microphone hears its
 * speaker 60 ms later at -6 dB. Then c's microphone hears only noise at
 * -40 dBFS. */
static int aec_test(const char *codec)
{
	char acall[SIPCORE_HANDLE], bcall[SIPCORE_HANDLE], src[32];
	double echo_off, echo_on = 0, noise_off, noise_on;
	int port, m, i, windows, stalled, now;

	if (start(&port))
		return failed("start", NULL);
	printf("selftest: %s, echo cancellation and noise suppression, %s, "
	       "port %d\n", sipcore_version(), codec, port);
	sipcore_audio_processing(0, 0);
	if (add("a", SIPCORE_UDP, codec, 0, "sctest,mix:0:0:a:60:-6"))
		return failed("account", "a");
	/* b's tone with noise under it: broadband, as speech is, which an
	 * adaptive echo canceller needs to learn the path. */
	snprintf(src, sizeof(src), "sctest,mix:%d:-30", TONE_B);
	if (add("b", SIPCORE_UDP, codec, 0, src))
		return failed("account", "b");
	if (connect_ab(port, "udp", acall, bcall))
		return 1;

	/* Off: b hears itself back from a. */
	pause_ms(1500);
	echo_off = steady_level("b");
	printf("selftest: b hears its echo at %.1f dBFS without echo "
	       "cancellation\n", echo_off);
	if (echo_off < -30)
		return failed("echo path", "b does not hear its echo");

	/* On: the canceller learns the path and takes the echo out, at 48
	 * kHz within some seconds; the check waits up to 12 for it. When the
	 * machine stands still, the echo has a hole in it and the canceller
	 * learns the path again, so the 12 seconds start again too (#1450),
	 * for a minute at most. */
	sipcore_audio_processing(1, 0);
	stalled = stalls();
	for (i = 0, windows = 0; i < 6 && windows < 30; i++, windows++) {
		echo_on = steady_level("b");
		if (echo_on <= echo_off - 20)
			break;
		now = stalls();
		if (now != stalled)
			i = -1;
		stalled = now;
	}
	printf("selftest: b hears its echo at %.1f dBFS with echo "
	       "cancellation (%d stalls of the machine)\n", echo_on, stalls());
	if (echo_on > echo_off - 20)
		return failed("echo cancellation",
			      "the echo is not 20 dB quieter");
	m = mark();
	sipcore_call_hangup(acall, 0);
	await(m, SIPCORE_EVENT_CALL_CLOSED, "b", NULL);

	/* Noise: c's microphone hears only noise at -40 dBFS; d listens. */
	sipcore_audio_processing(0, 0);
	if (add("c", SIPCORE_UDP, codec, 0, "sctest,mix:0:-40") ||
	    add("d", SIPCORE_UDP, codec, 0, "sctest,0"))
		return failed("account", NULL);
	if (connect2(port, "udp", "c", "d", acall, bcall))
		return 1;
	pause_ms(1500);
	noise_off = steady_level("d");
	sipcore_audio_processing(0, 1);
	pause_ms(3000);
	noise_on = steady_level("d");
	printf("selftest: d hears c's noise at %.1f dBFS, %.1f dBFS with "
	       "noise suppression\n", noise_off, noise_on);
	if (noise_off < -50)
		return failed("noise path", "d does not hear the noise");
	if (noise_on > noise_off - 10)
		return failed("noise suppression",
			      "the noise is not 10 dB quieter");
	sipcore_call_hangup(acall, 0);
	sipcore_stop();
	printf("selftest: ok\n");
	return 0;
}

/* Says why the certificate was refused, for native/trusttest.sh. */
static int refused(int i)
{
	static const char *const why[] = {"no certificate problem", "name",
		"expired", "authority", "other"};
	int32_t v = i < 0 ? 0 : seen[i].value;

	if (i < 0) {
		printf("selftest: nothing heard in %d s, neither connected "
		       "nor refused\n", WAIT_MS / 1000);
		return 1;
	}
	printf("selftest: refused: %s\n",
	       v >= 0 && v < (int32_t)(sizeof(why) / sizeof(why[0])) ?
	       why[v] : "unknown");
	return 1;
}

/* Without a CA file, against the certificate and key of pem_file for
 * 127.0.0.1: a call over TLS, or an account that registers over a secure
 * WebSocket. Both work only when the system's store trusts the authority
 * that issued it. */
static int trust_test(const char *transport, const char *pem_file)
{
	char acall[SIPCORE_HANDLE], uri[128];
	int port, m, i;

	if (start(&port))
		return failed("start", NULL);
	printf("selftest: %s, the system's certificate authorities over %s, "
	       "port %d\n", sipcore_version(), transport, port);
	sipcore_audio_processing(0, 0);
	m = mark();
	if (!strcmp(transport, "wss")) {
		sipcore_account a;

		/* The engine has port and the one above it. */
		if (wssserver_start(port + 2, pem_file))
			return failed("server", pem_file);
		memset(&a, 0, sizeof(a));
		snprintf(uri, sizeof(uri), "sip:a@127.0.0.1:%d", port + 2);
		a.aor = uri;
		a.transport = SIPCORE_WSS;
		a.register_seconds = 60;
		if (sipcore_account_add("a", &a))
			return failed("account", NULL);
		for (i = m; i >= 0;) {
			i = await(i, 0, "a", NULL);
			if (i < 0 || seen[i].type ==
			    SIPCORE_EVENT_REGISTER_FAILED)
				return refused(i);
			if (seen[i++].type == SIPCORE_EVENT_REGISTERED)
				break;
		}
		printf("selftest: registered over a secure WebSocket\n");
	}
	else {
		if (sipcore_test_certificate(pem_file))
			return failed("certificate", pem_file);
		if (add("a", SIPCORE_TLS, "PCMU", 0, "sctest,1700") ||
		    add("b", SIPCORE_TLS, "PCMU", 0, "sctest,1900"))
			return failed("account", NULL);
		snprintf(uri, sizeof(uri),
			 "sip:b@127.0.0.1:%d;transport=tls", port + 1);
		if (sipcore_call_dial("a", uri, acall, sizeof(acall)))
			return failed("dial", uri);
		for (i = m; i >= 0;) {
			i = await(i, 0, NULL, NULL);
			if (i < 0 || seen[i].type == SIPCORE_EVENT_CALL_CLOSED)
				return refused(i);
			if (seen[i++].type == SIPCORE_EVENT_CALL_INCOMING)
				break;
		}
		printf("selftest: call over TLS with the certificate checked\n");
		sipcore_call_hangup(acall, 0);
	}
	sipcore_stop();
	printf("selftest: ok\n");
	return 0;
}

int selftest(int argc, char *argv[])
{
	const char *limit = getenv("SIPCORE_SELFTEST_LIMIT");

	verbose = getenv("SIPCORE_VERBOSE") != NULL;
	limit_s = limit ? atoi(limit) : LIMIT_S;
	if (limit_s <= 0)
		limit_s = LIMIT_S;
	start_watchdog();
	if (argc >= 3 && !strcmp(argv[0], "trust"))
		return trust_test(argv[1], argv[2]);
	if (argc >= 1 && !strcmp(argv[0], "aec"))
		return aec_test(argc > 1 ? argv[1] : "PCMU");
	if (argc < 2)
		return failed("arguments", "<udp|tcp|tls> <codec> [srtp] | aec [codec] | trust <tls|wss> <pem>");
	return call_test(argv[0], argv[1], argc > 2 && !strcmp(argv[2], "srtp"));
}

int list_devices(void)
{
	sipcore_audio_device d[64];
	sipcore_config cfg;
	int role, i, n;

	memset(&cfg, 0, sizeof(cfg));
	if (sipcore_start(&cfg))
		return failed("start", NULL);
	printf("%s\n", sipcore_version());
	for (role = SIPCORE_AUDIO_INPUT; role <= SIPCORE_AUDIO_OUTPUT; role++) {
		n = sipcore_audio_devices(role, d, 64);
		printf("%s: %d\n", role == SIPCORE_AUDIO_INPUT ? "inputs" :
		       "outputs", n);
		for (i = 0; i < n && i < 64; i++)
			printf("  %s, %s%s\n", d[i].driver, d[i].name,
			       d[i].is_default ? " (default)" : "");
	}
	sipcore_stop();
	return 0;
}
