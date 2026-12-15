/*
 * Tests of our changes to baresip (native/patches), against baresip and
 * libre directly. Each test fails without its patch.
 *
 *   sipcore-patches-test mwi
 *
 * mwi-subscribe-once: an account that registered before the mwi module's
 * timer ran gets one subscription. Before the patch the timer walked the
 * list it appended to and never returned (a watchdog ends the test).
 */
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>
#include <re.h>
#include <baresip.h>
#include "../src/testaudio.h"

static int subscribes;

static void log_handler(uint32_t level, const char *msg)
{
	(void)level;
	if (strstr(msg, "mwi: subscribing"))
		subscribes++;
}

static struct log logh = {LE_INIT, log_handler};

static int watchdog(void *arg)
{
	const char *name = arg;

	sys_msleep(10000);
	printf("patches: FAIL %s: the engine did not come back within 10 s\n",
	       name);
	fflush(stdout);
	exit(1);
	return 0;
}

static void stop(void *arg)
{
	(void)arg;
	re_cancel();
}

static int setup(const char *extra)
{
	char cfg[1024];
	int err;

	snprintf(cfg, sizeof(cfg),
		 "sip_listen 127.0.0.1:%d\n"
		 "sip_transports udp\n"
		 "audio_player sctest,probe\n"
		 "audio_source sctest,1700\n"
		 "audio_alert sctest,probe\n"
		 "module g711.so\n%s", 20000 + rand() % 20000, extra);
	err = libre_init();
	if (!err)
		err = conf_configure_buf((const uint8_t *)cfg, strlen(cfg));
	if (!err)
		err = baresip_init(conf_config());
	if (!err)
		err = testaudio_register();
	if (!err) {
		struct sa sa;
		sa_set_str(&sa, "127.0.0.1", 0);
		net_add_address(baresip_network(), &sa);
		err = ua_init("patches test", true, true, false);
	}
	if (!err)
		err = conf_modules();
	return err;
}

static int mwi_subscribe_once(void)
{
	struct ua *ua = NULL;
	struct tmr t;
	thrd_t wd;

	log_register_handler(&logh);
	if (setup("module mwi.so\n"))
		return printf("patches: FAIL mwi: setup\n"), 1;
	/* An account with the message lamp that registered before the
	 * module's timer ran: REGISTER_OK subscribes it once. */
	if (ua_alloc(&ua, "<sip:lamp@127.0.0.1:9>;regint=0;mwi=yes"))
		return printf("patches: FAIL mwi: account\n"), 1;
	bevent_ua_emit(BEVENT_REGISTER_OK, ua, "200 OK");
	thrd_create(&wd, watchdog, "mwi-subscribe-once");
	tmr_init(&t);
	tmr_start(&t, 300, stop, NULL);
	re_main(NULL);
	tmr_cancel(&t);
	if (subscribes != 1) {
		printf("patches: FAIL mwi-subscribe-once: %d subscriptions, "
		       "want 1\n", subscribes);
		return 1;
	}
	printf("patches: ok mwi-subscribe-once\n");
	return 0;
}

int main(int argc, char *argv[])
{
	srand((unsigned)time(NULL));
	/* Each test needs a fresh process: libre and baresip keep state. */
	if (argc > 1 && !strcmp(argv[1], "mwi"))
		return mwi_subscribe_once();
	if (argc > 1 && !strcmp(argv[1], "hears")) {
		if (testaudio_test_summary())
			return 1;
		printf("patches: ok hears-gaps\n");
		return 0;
	}
	printf("usage: sipcore-patches-test mwi|hears\n");
	return 2;
}
