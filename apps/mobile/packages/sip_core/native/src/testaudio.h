/*
 * Test audio for sipcore: a source that plays a sine tone and a player that
 * measures what arrives, the way the phone farm does (Goertzel over 20 ms
 * blocks). The apps use the system's audio drivers instead; the tests and
 * the spike select these with "sctest".
 */
#ifndef SIPCORE_TESTAUDIO_H
#define SIPCORE_TESTAUDIO_H

struct re_printf;

int  testaudio_register(void);
void testaudio_unregister(void);
void testaudio_set_tone(int hz);
int  testaudio_hears_json(struct re_printf *pf, void *arg);
#ifdef TESTAUDIO_TESTS
int  testaudio_test_summary(void);
#endif

#endif
