/*
 * Audio filter "speexaec": echo cancellation and noise suppression with
 * speexdsp (BSD-3-Clause).
 *
 * The receive side writes every decoded frame into a ring of the far end's
 * audio, counted in samples; the send side reads the reference for each
 * microphone frame from that ring 40 ms behind the newest sample,
 * cancels the echo (speex_echo_cancellation) and runs the preprocessor,
 * which removes the residual echo and, when noise suppression is on, the
 * noise. Counting samples instead of frames keeps the alignment when the
 * two sides run in bursts or stall, as on a busy machine; when they drift
 * more than half the ring apart, the reading point is set anew. One state
 * per call, shared by both sides.
 * The echo tail is 200 ms. A stereo pipeline (Opus) is processed on its
 * first channel, and the result goes to both; other formats pass through.
 *
 * Both are on by default and switched for every call at once
 * (speexaec_set). The phones' drivers (aaudio, audiounit) use the system's
 * voice processing instead, so the filter leaves their calls alone.
 */
#include <stdlib.h>
#include <string.h>
#include <re.h>
#include <re_atomic.h>
#include <rem.h>
#include <baresip.h>
#include <speex/speex_echo.h>
#include <speex/speex_preprocess.h>
#include "speexaec.h"

#define TAIL_MS 200

static RE_ATOMIC bool aec_on = true;
static RE_ATOMIC bool ns_on = true;

#define REF_RING_MS 1000
#define REF_LAG_FRAMES 2

struct shared {
	mtx_t lock;
	uint8_t ch;
	int16_t *ref;           /* the far end's audio, a ring */
	size_t ref_size;
	uint64_t ref_written;   /* samples written so far */
	uint64_t ref_read;      /* the next sample the microphone takes */
	bool ref_synced;
	unsigned starved;       /* frames that lacked reference, for debug */
	uint64_t debug_at;
	SpeexEchoState *echo;
	SpeexPreprocessState *pre;
	uint32_t srate;
	size_t frame;           /* samples in 20 ms */
	bool system_aec;        /* the driver does it */
	bool denoise;           /* the preprocessor's settings now */
	bool residual;
};

struct enc {
	struct aufilt_enc_st af;
	struct shared *s;       /* NULL: a format it passes through */
	int16_t *in;
	int16_t *out;
	int16_t *farend;
};

struct dec {
	struct aufilt_dec_st af;
	struct shared *s;
};


void speexaec_set(bool echo_cancel, bool noise_suppress)
{
	re_atomic_rlx_set(&aec_on, echo_cancel);
	re_atomic_rlx_set(&ns_on, noise_suppress);
}


static void shared_destructor(void *arg)
{
	struct shared *s = arg;

	mem_deref(s->ref);
	if (s->pre)
		speex_preprocess_state_destroy(s->pre);
	if (s->echo)
		speex_echo_state_destroy(s->echo);
	mtx_destroy(&s->lock);
}


/* The drivers whose systems cancel echo themselves. */
static bool driver_has_aec(const char *mod)
{
	return 0 == str_cmp(mod, "aaudio") || 0 == str_cmp(mod, "opensles") ||
		0 == str_cmp(mod, "audiounit");
}


static int shared_get(struct shared **sp, void **ctx,
		      const struct aufilt_prm *prm)
{
	struct shared *s;
	int rate;

	if (prm->fmt != AUFMT_S16LE || prm->ch < 1 || prm->ch > 2)
		return ENOTSUP;
	if (*ctx) {
		s = *ctx;
		if (s->srate != prm->srate || s->ch != prm->ch)
			return ENOTSUP;
		*sp = mem_ref(s);
		return 0;
	}
	s = mem_zalloc(sizeof(*s), shared_destructor);
	if (!s)
		return ENOMEM;
	mtx_init(&s->lock, mtx_plain);
	s->srate = prm->srate;
	s->ch = prm->ch;
	s->frame = prm->srate / 50;
	s->ref_size = prm->srate * REF_RING_MS / 1000;
	s->ref = mem_zalloc(s->ref_size * sizeof(int16_t), NULL);
	if (!s->ref) {
		mem_deref(s);
		return ENOMEM;
	}
	s->system_aec = driver_has_aec(conf_config()->audio.src_mod);
	s->echo = speex_echo_state_init((int)s->frame,
					(int)(prm->srate * TAIL_MS / 1000));
	s->pre = speex_preprocess_state_init((int)s->frame, (int)prm->srate);
	if (!s->echo || !s->pre) {
		mem_deref(s);
		return ENOMEM;
	}
	rate = (int)prm->srate;
	speex_echo_ctl(s->echo, SPEEX_ECHO_SET_SAMPLING_RATE, &rate);
	/* speexdsp starts with denoising on and no echo state. */
	s->denoise = true;
	*ctx = s;
	*sp = s;
	return 0;
}


static void enc_destructor(void *arg)
{
	struct enc *st = arg;

	list_unlink(&st->af.le);
	mem_deref(st->in);
	mem_deref(st->out);
	mem_deref(st->farend);
	mem_deref(st->s);
}


static void dec_destructor(void *arg)
{
	struct dec *st = arg;

	list_unlink(&st->af.le);
	mem_deref(st->s);
}


static int encode_update(struct aufilt_enc_st **stp, void **ctx,
			 const struct aufilt *af, struct aufilt_prm *prm,
			 const struct audio *au)
{
	struct enc *st;
	int err;
	(void)af;
	(void)au;

	if (!stp || !ctx || !prm)
		return EINVAL;
	if (*stp)
		return 0;
	st = mem_zalloc(sizeof(*st), enc_destructor);
	if (!st)
		return ENOMEM;
	err = shared_get(&st->s, ctx, prm);
	if (err == ENOTSUP) {
		/* passes the audio through unchanged */
		*stp = (struct aufilt_enc_st *)st;
		return 0;
	}
	if (!err) {
		st->in = mem_alloc(st->s->frame * sizeof(int16_t), NULL);
		st->out = mem_alloc(st->s->frame * sizeof(int16_t), NULL);
		st->farend = mem_alloc(st->s->frame * sizeof(int16_t), NULL);
		if (!st->in || !st->out || !st->farend)
			err = ENOMEM;
	}
	if (err) {
		mem_deref(st);
		return err;
	}
	*stp = (struct aufilt_enc_st *)st;
	return 0;
}


static int decode_update(struct aufilt_dec_st **stp, void **ctx,
			 const struct aufilt *af, struct aufilt_prm *prm,
			 const struct audio *au)
{
	struct dec *st;
	int err;
	(void)af;
	(void)au;

	if (!stp || !ctx || !prm)
		return EINVAL;
	if (*stp)
		return 0;
	st = mem_zalloc(sizeof(*st), dec_destructor);
	if (!st)
		return ENOMEM;
	err = shared_get(&st->s, ctx, prm);
	if (err == ENOTSUP) {
		*stp = (struct aufilt_dec_st *)st;
		return 0;
	}
	if (err) {
		mem_deref(st);
		return err;
	}
	*stp = (struct aufilt_dec_st *)st;
	return 0;
}


/* The reference for the next microphone frame, REF_LAG_FRAMES behind the
 * newest far end sample; silence for what the ring does not hold yet.
 * SIPCORE_AEC_DEBUG set prints the alignment every second. */
static void take_reference(struct shared *s, int16_t *farend)
{
	uint64_t lag = (uint64_t)s->frame * REF_LAG_FRAMES;
	bool short_frame = false;
	size_t k;

	/* Set the reading point anew when it has none yet or the two sides
	 * drifted half the ring apart. When the far end stalls, the reading
	 * goes on in time and takes silence for what has not come yet, so a
	 * burst afterwards does not move the alignment. Until the lag is
	 * there, the reference is silence. */
	if (!s->ref_synced ||
	    s->ref_written > s->ref_read + s->ref_size / 2 ||
	    s->ref_read > s->ref_written + s->ref_size / 2) {
		if (s->ref_written < lag) {
			memset(farend, 0, s->frame * sizeof(int16_t));
			s->ref_synced = false;
			return;
		}
		s->ref_read = s->ref_written - lag;
		s->ref_synced = true;
	}
	for (k = 0; k < s->frame; k++) {
		uint64_t i = s->ref_read + k;
		bool have = i < s->ref_written && i + s->ref_size > s->ref_written;
		farend[k] = have ? s->ref[i % s->ref_size] : 0;
		if (!have)
			short_frame = true;
	}
	s->ref_read += s->frame;
	if (short_frame)
		s->starved++;
	if (getenv("SIPCORE_AEC_DEBUG") && tmr_jiffies() >= s->debug_at) {
		s->debug_at = tmr_jiffies() + 1000;
		re_fprintf(stderr, "speexaec: %u Hz, reference %lld samples "
			   "ahead, %u frames lacked it\n", s->srate,
			   (long long)(s->ref_written - s->ref_read),
			   s->starved);
	}
}


static int encode(struct aufilt_enc_st *aest, struct auframe *af)
{
	struct enc *st = (struct enc *)aest;
	struct shared *s = st->s;
	int16_t *sampv = af->sampv;
	size_t i, k, block;
	bool aec, ns;

	if (!s || !af->sampv || af->fmt != AUFMT_S16LE)
		return 0;
	block = s->frame * s->ch;
	if (af->sampc % block)
		return 0;
	aec = re_atomic_rlx(&aec_on) && !s->system_aec;
	ns = re_atomic_rlx(&ns_on) && !s->system_aec;
	if (!aec && !ns)
		return 0;
	mtx_lock(&s->lock);
	if (s->denoise != ns) {
		int on = ns;
		speex_preprocess_ctl(s->pre, SPEEX_PREPROCESS_SET_DENOISE, &on);
		s->denoise = ns;
	}
	if (s->residual != aec) {
		/* The preprocessor takes out the echo the canceller left. */
		speex_preprocess_ctl(s->pre, SPEEX_PREPROCESS_SET_ECHO_STATE,
				     aec ? s->echo : NULL);
		s->residual = aec;
	}
	for (i = 0; i < af->sampc; i += block) {
		int16_t *frame = &sampv[i];
		for (k = 0; k < s->frame; k++)
			st->in[k] = frame[k * s->ch];
		if (aec) {
			take_reference(s, st->farend);
			speex_echo_cancellation(s->echo, st->in, st->farend,
						st->out);
		}
		else
			memcpy(st->out, st->in, s->frame * sizeof(int16_t));
		speex_preprocess_run(s->pre, st->out);
		for (k = 0; k < s->frame; k++) {
			frame[k * s->ch] = st->out[k];
			if (s->ch == 2)
				frame[k * 2 + 1] = st->out[k];
		}
	}
	mtx_unlock(&s->lock);
	return 0;
}


static int decode(struct aufilt_dec_st *adst, struct auframe *af)
{
	struct dec *st = (struct dec *)adst;
	struct shared *s = st->s;
	const int16_t *sampv = af->sampv;
	size_t i, k, block;

	if (!s || !af->sampv || af->fmt != AUFMT_S16LE)
		return 0;
	block = s->frame * s->ch;
	if (af->sampc % block)
		return 0;
	if (!re_atomic_rlx(&aec_on) || s->system_aec)
		return 0;
	mtx_lock(&s->lock);
	for (i = 0; i < af->sampc; i += block) {
		for (k = 0; k < s->frame; k++)
			s->ref[(s->ref_written + k) % s->ref_size] =
				sampv[i + k * s->ch];
		s->ref_written += s->frame;
	}
	mtx_unlock(&s->lock);
	return 0;
}


static struct aufilt filt = {
	.name = "speexaec",
	.enabled = true,
	.encupdh = encode_update,
	.ench = encode,
	.decupdh = decode_update,
	.dech = decode,
};


int speexaec_register(void)
{
	aufilt_register(baresip_aufiltl(), &filt);
	return 0;
}


void speexaec_unregister(void)
{
	aufilt_unregister(&filt);
}
