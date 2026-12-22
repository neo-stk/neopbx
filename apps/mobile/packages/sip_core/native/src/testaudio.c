/*
 * Test audio drivers, see testaudio.h.
 *
 * Sources:
 *   "sctest,<hz>"  a sine of that frequency at about -12 dBFS (0: silence)
 *   "sctest,mix:<hz>:<noise dBFS>:<player>:<delay ms>:<echo dB>"
 *                  the sine, white noise at that level (0: none) and what
 *                  the player named <player> played <delay> ms ago at
 *                  <echo dB>: a microphone that hears its own speaker
 *   any other      the sine set by testaudio_set_tone()
 *
 * Players ("sctest,<name>") pull what the call plays and cut it into 20 ms
 * blocks; for each block they keep the level and the share of the block's
 * energy at each of the phone farm's eight table tones. "hears" reports
 * the last 200 ms of every open player; a block of nothing but zeros is a
 * gap, not a sound (summarise). "stalls" counts how often a test device's
 * thread came back more than STALL_MS late: the machine stood still, and the
 * audio of that time was not there when it was due.
 */
#include <math.h>
#include <stdlib.h>
#include <stdio.h>
#include <string.h>
#ifdef __APPLE__
#include <pthread/qos.h>
#endif
#include <re.h>
#include <re_atomic.h>
#include <rem.h>
#include <baresip.h>
#ifdef _WIN32
#include <windows.h>
#include <timeapi.h>
#endif
#include "testaudio.h"

#define PI 3.14159265358979323846
#define NTONES 8
#define NBLOCKS 10              /* 200 ms */
#define AMPLITUDE (0.25 * 32767.0)

static const int tones[NTONES] = {1550, 1700, 1900, 2000, 2200, 2500, 2700,
				  2800};

static RE_ATOMIC int tone_hz;
static RE_ATOMIC unsigned stalls;
static struct ausrc *src;
static struct auplay *play;
static mtx_t probes_lock;
static struct list probes;
static unsigned next_id;

#define STALL_MS 100
#define RING_SAMPLES (48000 * 2)

/* What a player played lately, for the sources that echo it. */
struct ring {
	char dev[32];
	uint32_t srate;
	uint64_t total;
	int16_t v[RING_SAMPLES];
};

static struct ring *rings[8];

struct ausrc_st {
	struct ausrc_prm prm;
	int hz;                 /* the device's own tone, 0: the global one */
	bool mix;
	double noise;           /* RMS of the noise, 0: none */
	char echo_dev[32];
	uint32_t delay_ms;
	double echo_gain;
	uint64_t echo_read;     /* the player's sample the echo takes next */
	bool echo_started;
	uint32_t rand;
	size_t sampc;
	RE_ATOMIC bool run;
	thrd_t thread;
	ausrc_read_h *rh;
	void *arg;
	double phase;
};

struct block {
	uint64_t at;            /* ms */
	double dbfs;
	double frac[NTONES];
	bool gap;               /* nothing but zeros: the player had no audio */
};

/* What a player heard in the last 200 ms (testaudio_hears_json). */
struct heard {
	size_t n, gaps;
	uint64_t newest;
	double maxdb, mindb;
	double minf[NTONES], maxf[NTONES];
};

static void summarise(const struct block *blocks, size_t nblocks, uint64_t now, struct heard *h);

struct auplay_st {
	struct le le;
	struct auplay_prm prm;
	size_t sampc;
	RE_ATOMIC bool run;
	thrd_t thread;
	auplay_write_h *wh;
	void *arg;
	unsigned id;
	char *dev;
	/* the block being filled */
	int16_t *buf;
	size_t bufn;
	size_t blockn;
	/* the newest blocks, a ring */
	struct block blocks[NBLOCKS];
	size_t nblocks;
	size_t head;
};


void testaudio_set_tone(int hz)
{
	re_atomic_rlx_set(&tone_hz, hz);
}


static void src_destructor(void *arg)
{
	struct ausrc_st *st = arg;

	if (re_atomic_rlx(&st->run)) {
		re_atomic_rlx_set(&st->run, false);
		thrd_join(st->thread, NULL);
	}
}


static struct ring *ring_find(const char *dev, bool make)
{
	size_t i;

	for (i = 0; i < RE_ARRAY_SIZE(rings); i++) {
		if (rings[i] && 0 == str_cmp(rings[i]->dev, dev))
			return rings[i];
	}
	if (!make)
		return NULL;
	for (i = 0; i < RE_ARRAY_SIZE(rings); i++) {
		if (!rings[i]) {
			rings[i] = mem_zalloc(sizeof(struct ring), NULL);
			if (rings[i])
				str_ncpy(rings[i]->dev, dev,
					 sizeof(rings[i]->dev));
			return rings[i];
		}
	}
	return NULL;
}


/* Adds what the echo player played delay_ms ago (the first channel). The
 * reading point advances with the source's own time, so the echo's delay
 * stays the same however the player's writes bunch up, as in a room. */
static void add_echo(struct ausrc_st *st, int16_t *sampv, size_t frames)
{
	struct ring *r;
	size_t i;

	mtx_lock(&probes_lock);
	r = ring_find(st->echo_dev, false);
	if (r && r->srate == st->prm.srate) {
		uint64_t delay = (uint64_t)st->prm.srate * st->delay_ms / 1000;
		if (!st->echo_started) {
			if (r->total < delay)
				goto out;
			st->echo_read = r->total - delay;
			st->echo_started = true;
		}
		for (i = 0; i < frames; i++) {
			uint64_t at = st->echo_read + i;
			double v;
			if (at >= r->total || at + RING_SAMPLES <= r->total)
				continue;
			v = sampv[i * st->prm.ch] + st->echo_gain *
				r->v[at % RING_SAMPLES];
			if (v > 32767)
				v = 32767;
			if (v < -32768)
				v = -32768;
			sampv[i * st->prm.ch] = (int16_t)v;
		}
		st->echo_read += frames;
	}
 out:
	mtx_unlock(&probes_lock);
}


/* The test audio's threads keep their 20 ms by sleeping: ask for a short
 * timer (Windows otherwise sleeps a whole 15.6 ms tick, so frames come in
 * bursts) and for the scheduler's attention (macOS otherwise delays them by
 * timer coalescing). A device's own audio thread runs in real time. */
static void audio_thread_begin(void)
{
#ifdef __APPLE__
	(void)pthread_set_qos_class_self_np(QOS_CLASS_USER_INTERACTIVE, 0);
#elif defined(_WIN32)
	(void)timeBeginPeriod(1);
	(void)SetThreadPriority(GetCurrentThread(), THREAD_PRIORITY_HIGHEST);
#endif
}


/* Counts a stall when the frame due at ts comes too late. After one the
 * thread catches up frame by frame, which is the same stall still. */
static void note_stall(uint64_t ts, bool *late)
{
	uint64_t now = tmr_jiffies();
	bool stalled = now > ts + STALL_MS;

	if (stalled && !*late)
		re_atomic_rlx_add(&stalls, 1);
	*late = stalled;
}


static void audio_thread_end(void)
{
#ifdef _WIN32
	(void)timeEndPeriod(1);
#endif
}


static int src_thread(void *arg)
{
	struct ausrc_st *st = arg;
	uint64_t ts = tmr_jiffies();
	bool late = false;
	int16_t *sampv;

	sampv = mem_zalloc(st->sampc * sizeof(int16_t), NULL);
	if (!sampv)
		return ENOMEM;
	audio_thread_begin();
	while (re_atomic_rlx(&st->run)) {
		struct auframe af;
		int hz = st->hz ? st->hz : re_atomic_rlx(&tone_hz);
		size_t frames = st->sampc / st->prm.ch;
		size_t i, c;

		if (ts > tmr_jiffies()) {
			sys_msleep(2);
			continue;
		}
		note_stall(ts, &late);
		for (i = 0; i < frames; i++) {
			double v = 0;
			if (hz > 0) {
				v = AMPLITUDE * sin(st->phase);
				st->phase += 2 * PI * hz / st->prm.srate;
				if (st->phase > 2 * PI)
					st->phase -= 2 * PI;
			}
			if (st->noise > 0) {
				/* uniform white noise of that RMS */
				st->rand = st->rand * 1103515245u + 12345u;
				v += st->noise * 1.7320508 *
					((double)(st->rand >> 8) / 8388608.0 -
					 1.0);
			}
			sampv[i * st->prm.ch] = (int16_t)v;
		}
		if (st->mix && st->echo_dev[0])
			add_echo(st, sampv, frames);
		for (i = 0; i < frames; i++) {
			for (c = 1; c < st->prm.ch; c++)
				sampv[i * st->prm.ch + c] =
					sampv[i * st->prm.ch];
		}
		auframe_init(&af, AUFMT_S16LE, sampv, st->sampc,
			     st->prm.srate, st->prm.ch);
		af.timestamp = ts * 1000;
		st->rh(&af, st->arg);
		ts += st->prm.ptime;
	}
	audio_thread_end();
	mem_deref(sampv);
	return 0;
}


static int src_alloc(struct ausrc_st **stp, const struct ausrc *as,
		     struct ausrc_prm *prm, const char *device,
		     ausrc_read_h *rh, ausrc_error_h *errh, void *arg)
{
	struct ausrc_st *st;
	(void)as;
	(void)errh;

	if (!stp || !prm || !rh)
		return EINVAL;
	if (prm->fmt != AUFMT_S16LE)
		return ENOTSUP;
	st = mem_zalloc(sizeof(*st), src_destructor);
	if (!st)
		return ENOMEM;
	st->prm = *prm;
	st->rh = rh;
	st->arg = arg;
	if (device && 0 == strncmp(device, "mix:", 4)) {
		/* mix:<hz>:<noise dBFS>:<player>:<delay ms>:<echo dB> */
		char spec[96], *part, *rest;
		int k = 0;
		st->mix = true;
		str_ncpy(spec, device + 4, sizeof(spec));
		rest = spec;
		while ((part = rest) != NULL) {
			char *colon = strchr(part, ':');
			rest = colon ? colon + 1 : NULL;
			if (colon)
				*colon = '\0';
			switch (k++) {
			case 0: st->hz = atoi(part); break;
			case 1: if (atof(part) < 0)
					st->noise = 32768.0 *
						pow(10, atof(part) / 20);
				break;
			case 2: str_ncpy(st->echo_dev, part,
					 sizeof(st->echo_dev));
				break;
			case 3: st->delay_ms = (uint32_t)atoi(part); break;
			case 4: st->echo_gain = pow(10, atof(part) / 20); break;
			default: break;
			}
		}
		st->rand = 12345;
	}
	else
		st->hz = device ? atoi(device) : 0;
	st->sampc = prm->srate * prm->ch * prm->ptime / 1000;
	re_atomic_rlx_set(&st->run, true);
	if (thrd_create(&st->thread, src_thread, st) != thrd_success) {
		re_atomic_rlx_set(&st->run, false);
		mem_deref(st);
		return EAGAIN;
	}
	*stp = st;
	return 0;
}


/* The share of a block's energy at hz: 1 for a pure tone at hz. */
static double goertzel_share(const int16_t *x, size_t n, uint32_t srate,
			     int hz, double energy)
{
	double w = 2 * PI * hz / srate;
	double coeff = 2 * cos(w);
	double s0, s1 = 0, s2 = 0, power;
	size_t i;

	if (energy <= 0)
		return 0;
	for (i = 0; i < n; i++) {
		s0 = x[i] + coeff * s1 - s2;
		s2 = s1;
		s1 = s0;
	}
	power = s1 * s1 + s2 * s2 - coeff * s1 * s2;
	return 2 * power / ((double)n * energy);
}


static void analyse_block(struct auplay_st *st)
{
	struct block b;
	double energy = 0, rms;
	size_t i;

	for (i = 0; i < st->blockn; i++)
		energy += (double)st->buf[i] * st->buf[i];
	rms = sqrt(energy / st->blockn);
	b.at = tmr_jiffies();
	b.dbfs = rms > 0 ? 20 * log10(rms / 32768.0) : -120;
	b.gap = energy == 0;
	for (i = 0; i < NTONES; i++)
		b.frac[i] = goertzel_share(st->buf, st->blockn, st->prm.srate,
					   tones[i], energy);
	mtx_lock(&probes_lock);
	st->blocks[st->head] = b;
	st->head = (st->head + 1) % NBLOCKS;
	if (st->nblocks < NBLOCKS)
		st->nblocks++;
	mtx_unlock(&probes_lock);
}


static void play_destructor(void *arg)
{
	struct auplay_st *st = arg;

	if (re_atomic_rlx(&st->run)) {
		re_atomic_rlx_set(&st->run, false);
		thrd_join(st->thread, NULL);
	}
	mtx_lock(&probes_lock);
	list_unlink(&st->le);
	mtx_unlock(&probes_lock);
	mem_deref(st->buf);
	mem_deref(st->dev);
}


static int play_thread(void *arg)
{
	struct auplay_st *st = arg;
	uint64_t ts = tmr_jiffies();
	bool late = false;
	int16_t *sampv;

	sampv = mem_zalloc(st->sampc * sizeof(int16_t), NULL);
	if (!sampv)
		return ENOMEM;
	audio_thread_begin();
	while (re_atomic_rlx(&st->run)) {
		struct auframe af;
		size_t frames = st->sampc / st->prm.ch;
		size_t i;

		if (ts > tmr_jiffies()) {
			sys_msleep(2);
			continue;
		}
		note_stall(ts, &late);
		auframe_init(&af, AUFMT_S16LE, sampv, st->sampc,
			     st->prm.srate, st->prm.ch);
		af.timestamp = ts * 1000;
		st->wh(&af, st->arg);
		/* What it played, for a source that echoes it. */
		mtx_lock(&probes_lock);
		{
			struct ring *r = ring_find(st->dev, true);
			if (r) {
				if (r->srate != st->prm.srate) {
					r->srate = st->prm.srate;
					r->total = 0;
				}
				for (i = 0; i < frames; i++)
					r->v[(r->total++) % RING_SAMPLES] =
						sampv[i * st->prm.ch];
			}
		}
		mtx_unlock(&probes_lock);
		/* The first channel, in 20 ms blocks. */
		for (i = 0; i < frames; i++) {
			st->buf[st->bufn++] = sampv[i * st->prm.ch];
			if (st->bufn == st->blockn) {
				analyse_block(st);
				st->bufn = 0;
			}
		}
		ts += st->prm.ptime;
	}
	audio_thread_end();
	mem_deref(sampv);
	return 0;
}


static int play_alloc(struct auplay_st **stp, const struct auplay *ap,
		      struct auplay_prm *prm, const char *device,
		      auplay_write_h *wh, void *arg)
{
	struct auplay_st *st;
	(void)ap;

	if (!stp || !prm || !wh)
		return EINVAL;
	if (prm->fmt != AUFMT_S16LE)
		return ENOTSUP;
	st = mem_zalloc(sizeof(*st), play_destructor);
	if (!st)
		return ENOMEM;
	st->prm = *prm;
	st->wh = wh;
	st->arg = arg;
	st->sampc = prm->srate * prm->ch * prm->ptime / 1000;
	st->blockn = prm->srate / 50;
	st->buf = mem_zalloc(st->blockn * sizeof(int16_t), NULL);
	if (!st->buf || str_dup(&st->dev, device ? device : "")) {
		mem_deref(st);
		return ENOMEM;
	}
	mtx_lock(&probes_lock);
	st->id = ++next_id;
	list_append(&probes, &st->le, st);
	mtx_unlock(&probes_lock);
	re_atomic_rlx_set(&st->run, true);
	if (thrd_create(&st->thread, play_thread, st) != thrd_success) {
		re_atomic_rlx_set(&st->run, false);
		mem_deref(st);
		return EAGAIN;
	}
	*stp = st;
	return 0;
}


/* What blocks of the last 200 ms say: their number and gaps, the newest,
 * the loudest and quietest, and each tone's smallest and largest share.
 * A gap is a block of nothing but zeros: the player had no audio for those
 * 20 ms, as when a busy runner stalls a thread (macOS runners stall them
 * for up to 300 ms). A gap holds no other sound, so the smallest shares
 * leave it out (#1791); when fewer than half the blocks carry sound, they
 * are all 0, and the player counts as hearing nothing. */
static void summarise(const struct block *blocks, size_t nblocks, uint64_t now, struct heard *h)
{
	size_t i, k;

	memset(h, 0, sizeof(*h));
	h->maxdb = -200;
	h->mindb = 200;
	for (k = 0; k < NTONES; k++)
		h->minf[k] = 1e9;
	for (i = 0; i < nblocks; i++) {
		const struct block *b = &blocks[i];
		if (now - b->at > 200)
			continue;
		h->n++;
		if (b->at > h->newest)
			h->newest = b->at;
		if (b->dbfs > h->maxdb)
			h->maxdb = b->dbfs;
		if (b->dbfs < h->mindb)
			h->mindb = b->dbfs;
		if (b->gap) {
			h->gaps++;
			continue;
		}
		for (k = 0; k < NTONES; k++) {
			if (b->frac[k] < h->minf[k])
				h->minf[k] = b->frac[k];
			if (b->frac[k] > h->maxf[k])
				h->maxf[k] = b->frac[k];
		}
	}
	if (h->n == 0 || (h->n - h->gaps) * 2 < h->n) {
		for (k = 0; k < NTONES; k++)
			h->minf[k] = 0;
	}
}


/* {"type":"hears","stalls":0,"players":[{"id":1,"blocks":10,"gaps":0,"age_ms":12,
 *  "max_dbfs":-12.1,"min_dbfs":-12.3,"tones":{"1550":0.99,...}}]}
 * "tones" holds each tone's smallest share over the blocks that carry
 * sound, "max" its largest; "gaps" counts the blocks without audio (see
 * summarise). Only blocks of the last 200 ms count. */
int testaudio_hears_json(struct re_printf *pf, void *arg)
{
	uint64_t now = tmr_jiffies();
	struct le *le;
	int err = 0;
	bool first = true;
	/* A variable of its own: re_hprintf checks each argument's size, and
	 * an atomic read is wider than its type on Windows. */
	unsigned nstalls = re_atomic_rlx(&stalls);
	(void)arg;

	err |= re_hprintf(pf, "{\"type\":\"hears\",\"stalls\":%u,"
			  "\"players\":[", nstalls);
	mtx_lock(&probes_lock);
	for (le = probes.head; le; le = le->next) {
		struct auplay_st *st = le->data;
		struct heard h;
		size_t k;

		summarise(st->blocks, st->nblocks, now, &h);
		err |= re_hprintf(pf, "%s{\"id\":%u,\"device\":\"%s\","
				  "\"blocks\":%zu,\"gaps\":%zu,"
				  "\"age_ms\":%llu,\"max_dbfs\":%.1f,"
				  "\"min_dbfs\":%.1f,\"tones\":{",
				  first ? "" : ",", st->id, st->dev, h.n, h.gaps,
				  h.n ? (unsigned long long)(now - h.newest) : 0ULL,
				  h.n ? h.maxdb : -120.0, h.n ? h.mindb : -120.0);
		for (k = 0; k < NTONES; k++)
			err |= re_hprintf(pf, "%s\"%d\":%.3f", k ? "," : "",
					  tones[k], h.n ? h.minf[k] : 0.0);
		err |= re_hprintf(pf, "},\"max\":{");
		for (k = 0; k < NTONES; k++)
			err |= re_hprintf(pf, "%s\"%d\":%.3f", k ? "," : "",
					  tones[k], h.maxf[k]);
		err |= re_hprintf(pf, "}}");
		first = false;
	}
	mtx_unlock(&probes_lock);
	err |= re_hprintf(pf, "]}");
	return err;
}


#ifdef TESTAUDIO_TESTS
/* The summary of a hears report, with blocks made up here: 0 when it says
 * what it should, else 1 and why on stderr (sipcore-patches-test hears). */
int testaudio_test_summary(void)
{
	struct block bl[NBLOCKS];
	struct heard h;
	size_t i;
	int k1700 = 1;

	memset(bl, 0, sizeof(bl));
	/* Ten blocks of 1700 Hz, one of them a gap, as on a stalled runner */
	for (i = 0; i < NBLOCKS; i++) {
		bl[i].at = 1000 + 20 * i;
		bl[i].dbfs = -15;
		bl[i].frac[k1700] = 0.999;
	}
	bl[4].gap = true;
	bl[4].dbfs = -120;
	bl[4].frac[k1700] = 0;
	summarise(bl, NBLOCKS, 1200, &h);
	if (h.n != 10 || h.gaps != 1 || h.minf[k1700] < 0.99 || h.maxf[k1700] < 0.99 || h.mindb > -119) {
		fprintf(stderr, "one gap: n %zu gaps %zu share %.3f..%.3f min %.1f dBFS\n",
			h.n, h.gaps, h.minf[k1700], h.maxf[k1700], h.mindb);
		return 1;
	}
	/* A block of another sound still counts */
	bl[4].gap = false;
	bl[4].dbfs = -15;
	summarise(bl, NBLOCKS, 1200, &h);
	if (h.minf[k1700] != 0) {
		fprintf(stderr, "a block without the tone: share %.3f\n", h.minf[k1700]);
		return 1;
	}
	/* Mostly gaps: nothing heard */
	for (i = 0; i < 6; i++) {
		bl[i].gap = true;
		bl[i].dbfs = -120;
		bl[i].frac[k1700] = 0;
	}
	for (i = 6; i < NBLOCKS; i++)
		bl[i].frac[k1700] = 0.999;
	summarise(bl, NBLOCKS, 1200, &h);
	if (h.gaps != 6 || h.minf[k1700] != 0) {
		fprintf(stderr, "six gaps: gaps %zu share %.3f\n", h.gaps, h.minf[k1700]);
		return 1;
	}
	return 0;
}
#endif


int testaudio_register(void)
{
	int err;

	mtx_init(&probes_lock, mtx_plain);
	list_init(&probes);
	err  = ausrc_register(&src, baresip_ausrcl(), "sctest", src_alloc);
	err |= auplay_register(&play, baresip_auplayl(), "sctest", play_alloc);
	return err;
}


void testaudio_unregister(void)
{
	size_t i;

	src = mem_deref(src);
	play = mem_deref(play);
	for (i = 0; i < RE_ARRAY_SIZE(rings); i++)
		rings[i] = mem_deref(rings[i]);
	mtx_destroy(&probes_lock);
}
