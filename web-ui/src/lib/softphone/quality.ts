/**
 * Call quality from RTCPeerConnection.getStats(). Each reading becomes a
 * Sample; two samples give the numbers of the time between them (loss,
 * bitrate and concealment of that stretch, not of the whole call), and a
 * score on the MOS scale from a simple E-model (ITU-T G.107):
 *
 *   one-way delay  d  = rtt / 2 + 2 × jitter + 10 ms    (jitter buffer, codec)
 *   delay cost     Id = d / 40              when d < 160 ms
 *                     = (d − 120) / 10      from 160 ms on
 *   loss cost      Ie = 2.5 × loss in %     (loss: packets lost or audio concealed, the larger)
 *   R   = 93.2 − Id − Ie, held between 0 and 100
 *   MOS = 1 + 0.035 R + 0.000007 R (R − 60) (100 − R)
 *
 * MOS 4.0 and above is good, from 3.6 fair, below that poor. The main
 * reason of a fair or poor score is the largest of the three costs: the
 * loss, the part of Id the round trip makes, or the part jitter makes. A
 * stretch without a single audio packet is poor with the reason no_audio.
 * docs/call-quality.md explains the choice.
 *
 * QualityTracker keeps the samples of one call and makes the summary the
 * device sends when the call ends.
 */

import type { Quality, QualityLevel, QualityReason, QualitySummary } from './types.ts';

type Stat = Record<string, unknown> & { type: string; id: string };

/** What one getStats() reading says about the audio we receive. */
export interface Sample {
	/** When it was read, ms. */
	at: number;
	packets_received: number | null;
	packets_lost: number | null;
	bytes_received: number | null;
	concealed_samples: number | null;
	total_samples_received: number | null;
	/** Seconds, as the browser gives them. */
	jitter: number | null;
	rtt: number | null;
	codec: string | null;
	/** The selected candidate pair runs through a TURN relay. */
	relayed: boolean;
}

const num = (v: unknown): number | null => (typeof v === 'number' && Number.isFinite(v) ? v : null);

/**
 * The reports of a getStats() answer. A browser's RTCStatsReport is a
 * maplike, not a Map: iterating it gives [id, report] pairs, so read its
 * values(); an array of reports (tests) has values() too.
 */
export function statsList(report: Iterable<Stat> | Map<string, Stat> | RTCStatsReport): Stat[] {
	const r = report as { values?: () => Iterable<Stat> };
	return typeof r.values === 'function' ? [...r.values()] : [...(report as Iterable<Stat>)];
}

function list(report: Iterable<Stat> | Map<string, Stat>): Stat[] {
	return statsList(report);
}

/** The selected candidate pair of a report. */
function selectedPair(stats: Stat[], byId: Map<string, Stat>): Stat | undefined {
	const transport = stats.find(
		(s) => s.type === 'transport' && typeof s.selectedCandidatePairId === 'string'
	);
	if (transport) {
		const pair = byId.get(String(transport.selectedCandidatePairId));
		if (pair) return pair;
	}
	return (
		stats.find((s) => s.type === 'candidate-pair' && s.nominated === true && s.state === 'succeeded') ??
		stats.find((s) => s.type === 'candidate-pair' && s.selected === true)
	);
}

/** Reads one report. Values the browser does not give stay null. */
export function sampleOf(report: Iterable<Stat> | Map<string, Stat>, at: number): Sample {
	const stats = list(report);
	const byId = new Map(stats.map((s) => [s.id, s]));
	const inbound = stats.find((s) => s.type === 'inbound-rtp' && (s.kind ?? s.mediaType) === 'audio');
	const pair = selectedPair(stats, byId);
	let rtt = num(pair?.currentRoundTripTime);
	if (rtt === null) {
		const remote = stats.find((s) => s.type === 'remote-inbound-rtp' && (s.kind ?? s.mediaType) === 'audio');
		rtt = num(remote?.roundTripTime);
	}
	const codec = inbound?.codecId ? byId.get(String(inbound.codecId)) : undefined;
	const mime = typeof codec?.mimeType === 'string' ? codec.mimeType : null;
	const local = pair?.localCandidateId ? byId.get(String(pair.localCandidateId)) : undefined;
	const remote = pair?.remoteCandidateId ? byId.get(String(pair.remoteCandidateId)) : undefined;
	return {
		at,
		packets_received: num(inbound?.packetsReceived),
		packets_lost: num(inbound?.packetsLost),
		bytes_received: num(inbound?.bytesReceived),
		concealed_samples: num(inbound?.concealedSamples),
		total_samples_received: num(inbound?.totalSamplesReceived),
		jitter: num(inbound?.jitter),
		rtt,
		codec: mime ? (mime.split('/')[1] ?? mime).toLowerCase() : null,
		relayed: local?.candidateType === 'relay' || remote?.candidateType === 'relay'
	};
}

/** What one getStats() reading says about the selected transport path (STUN consent and RTP/RTCP bytes). */
export interface TransportSample {
	/** Selected candidate pair id, null when ICE has not chosen a pair. */
	pair_id: string | null;
	/** STUN binding/consent responses received on the selected candidate pair. */
	responses_received: number | null;
	/** Total bytes received on the selected pair (RTP and RTCP together; falls back to transport bytesReceived). */
	bytes_received: number | null;
}

/** Reads the selected candidate pair's liveness counters from a report. */
export function transportOf(report: Iterable<Stat> | Map<string, Stat>): TransportSample {
	const stats = list(report);
	const byId = new Map(stats.map((s) => [s.id, s]));
	const transport = stats.find((s) => s.type === 'transport');
	const pair = selectedPair(stats, byId);
	return {
		pair_id: pair ? String(pair.id) : null,
		responses_received: num(pair?.responsesReceived),
		bytes_received: pair ? (num(pair.bytesReceived) ?? num(transport?.bytesReceived)) : null
	};
}

const round1 = (v: number) => Math.round(v * 10) / 10;
const round2 = (v: number) => Math.round(v * 100) / 100;

/** The numbers a score is made of. */
export interface ScoreInput {
	rtt_ms: number | null;
	jitter_ms: number | null;
	/** Lost or concealed audio, percent. */
	loss_percent: number | null;
}

/** A score with its level and main reason. */
export interface Score {
	r: number;
	mos: number;
	level: QualityLevel;
	reason: QualityReason | null;
}

/** The MOS from the R factor (G.107 annex B). */
export function mosOf(r: number): number {
	if (r <= 0) return 1;
	if (r >= 100) return 4.5;
	return 1 + 0.035 * r + 0.000007 * r * (r - 60) * (100 - r);
}

/** Where good ends and fair and poor begin, on the MOS scale. */
export const GOOD_FROM = 4.0;
export const FAIR_FROM = 3.6;

export function levelOf(mos: number): QualityLevel {
	if (mos >= GOOD_FROM) return 'good';
	if (mos >= FAIR_FROM) return 'fair';
	return 'poor';
}

/** The simple E-model of the file comment. Unknown numbers count as 0. */
export function scoreOf(input: ScoreInput): Score {
	const oneWay = (input.rtt_ms ?? 0) / 2;
	const jitter = input.jitter_ms ?? 0;
	const loss = Math.max(0, input.loss_percent ?? 0);
	const d = oneWay + 2 * jitter + 10;
	const id = d < 160 ? d / 40 : (d - 120) / 10;
	const ie = 2.5 * loss;
	const r = Math.min(100, Math.max(0, 93.2 - id - ie));
	const mos = round2(mosOf(r));
	const level = levelOf(mos);
	let reason: QualityReason | null = null;
	if (level !== 'good') {
		// Id split by what makes up d: the round trip (with the fixed 10 ms)
		// and the jitter buffer.
		const delayCost = (id * (oneWay + 10)) / d;
		const jitterCost = (id * 2 * jitter) / d;
		const top = Math.max(ie, delayCost, jitterCost);
		reason = top === ie ? 'packet_loss' : top === jitterCost ? 'jitter' : 'latency';
	}
	return { r: round1(r), mos, level, reason };
}

/** The quality of the stretch between two samples. */
export function qualityBetween(prev: Sample, cur: Sample): Quality {
	const dt = (cur.at - prev.at) / 1000;
	const delta = (a: number | null, b: number | null) =>
		a !== null && b !== null ? Math.max(0, b - a) : null;
	const received = delta(prev.packets_received, cur.packets_received);
	const lost = delta(prev.packets_lost, cur.packets_lost);
	const bytes = delta(prev.bytes_received, cur.bytes_received);
	const concealed = delta(prev.concealed_samples, cur.concealed_samples);
	const total = delta(prev.total_samples_received, cur.total_samples_received);
	let lossPercent: number | null = null;
	if (received !== null && lost !== null && received + lost > 0)
		lossPercent = round1((lost / (received + lost)) * 100);
	let concealedPercent: number | null = null;
	if (concealed !== null && total !== null && total > 0)
		concealedPercent = round1(Math.min(100, (concealed / total) * 100));
	const rtt = cur.rtt === null ? null : Math.round(cur.rtt * 1000);
	const jitter = cur.jitter === null ? null : Math.round(cur.jitter * 1000);
	const bitrate = bytes !== null && dt > 0 ? round1((bytes * 8) / dt / 1000) : null;
	const base = {
		rtt_ms: rtt,
		jitter_ms: jitter,
		packets_lost_percent: lossPercent,
		concealed_percent: concealedPercent,
		bitrate_kbps: bitrate,
		codec: cur.codec,
		relayed: cur.relayed
	};
	if (received === 0) return { ...base, mos: 1, level: 'poor', reason: 'no_audio' };
	const loss = Math.max(lossPercent ?? 0, concealedPercent ?? 0);
	const s = scoreOf({
		rtt_ms: rtt,
		jitter_ms: jitter,
		loss_percent: lossPercent === null && concealedPercent === null ? null : loss
	});
	return { ...base, mos: s.mos, level: s.level, reason: s.reason };
}

/** How long the worst stretch of a summary is. */
export const WORST_MS = 10_000;

interface Entry {
	/** The reading before: a stretch's quality belongs to the time from there to `at` */
	from: number;
	at: number;
	q: Quality;
}

const mean = (xs: (number | null)[]): number | null => {
	const v = xs.filter((x): x is number => x !== null);
	return v.length ? v.reduce((a, b) => a + b, 0) / v.length : null;
};

/** The most frequent reason of the entries that were not good. */
function mainReason(entries: Entry[]): QualityReason | null {
	const counts = new Map<QualityReason, number>();
	for (const e of entries) if (e.q.reason) counts.set(e.q.reason, (counts.get(e.q.reason) ?? 0) + 1);
	let best: QualityReason | null = null;
	let n = 0;
	for (const [reason, c] of counts) {
		if (c > n) {
			best = reason;
			n = c;
		}
	}
	return best;
}

/**
 * The samples of one call. add() takes a reading and answers the quality
 * since the one before (null for the first); summary() sums the call up.
 */
export class QualityTracker {
	private prev: Sample | null = null;
	private entries: Entry[] = [];
	private startedAt: number | null = null;
	private relayed = false;
	/** How often the call's media or signalling had to recover. */
	recoveries = 0;

	add(sample: Sample): Quality | null {
		this.startedAt ??= sample.at;
		const prev = this.prev;
		this.prev = sample;
		if (sample.relayed) this.relayed = true;
		if (!prev) return null;
		const q = qualityBetween(prev, sample);
		this.entries.push({ from: prev.at, at: sample.at, q });
		return q;
	}

	/** Starts the next stretch from this reading, without a quality for the gap (after hold or recovery). */
	restart(sample: Sample | null): void {
		this.prev = sample;
	}

	get samples(): number {
		return this.entries.length;
	}

	/** The summary of the call; null without a single stretch. */
	summary(durationMs: number): QualitySummary | null {
		const all = this.entries;
		if (!all.length) return null;
		const pick = (f: (q: Quality) => number | null) => all.map((e) => f(e.q));
		const avgMos = mean(pick((q) => q.mos)) ?? 1;
		const r1 = (v: number | null) => (v === null ? null : round1(v));
		// The worst stretch: the run of samples within WORST_MS with the lowest mean MOS.
		let worstFrom = 0;
		let worstTo = all.length;
		let worstMos = Infinity;
		const at = all.map((e) => e.at);
		for (let i = 0; i < all.length; i++) {
			let j = i;
			while (j + 1 < all.length && (at[j + 1] ?? Infinity) - (at[i] ?? 0) < WORST_MS) j++;
			const m = mean(all.slice(i, j + 1).map((e) => e.q.mos)) ?? 1;
			if (m < worstMos) {
				worstMos = m;
				worstFrom = i;
				worstTo = j + 1;
			}
			if (j === all.length - 1) break;
		}
		const worst = all.slice(worstFrom, worstTo);
		const share = (level: QualityLevel) =>
			round1((all.filter((e) => e.q.level === level).length / all.length) * 100);
		const codecs = all.map((e) => e.q.codec).filter((c): c is string => !!c);
		const level = levelOf(avgMos);
		const worstStart = worst[0]?.from ?? 0;
		const worstEnd = worst.at(-1)?.at ?? worstStart;
		return {
			duration_ms: Math.max(0, Math.round(durationMs)),
			samples: all.length,
			codec: codecs[codecs.length - 1] ?? null,
			mos: round2(avgMos),
			level,
			reason: level === 'good' ? null : mainReason(all),
			average: {
				packets_lost_percent: r1(mean(pick((q) => q.packets_lost_percent))),
				jitter_ms: r1(mean(pick((q) => q.jitter_ms))),
				rtt_ms: r1(mean(pick((q) => q.rtt_ms))),
				bitrate_kbps: r1(mean(pick((q) => q.bitrate_kbps))),
				concealed_percent: r1(mean(pick((q) => q.concealed_percent)))
			},
			worst: {
				offset_ms: Math.max(0, Math.round(worstStart - (this.startedAt ?? worstStart))),
				duration_ms: Math.round(worstEnd - worstStart),
				mos: round2(worstMos),
				reason: mainReason(worst),
				packets_lost_percent: r1(mean(worst.map((e) => e.q.packets_lost_percent))),
				jitter_ms: r1(mean(worst.map((e) => e.q.jitter_ms))),
				rtt_ms: r1(mean(worst.map((e) => e.q.rtt_ms)))
			},
			levels_percent: { good: share('good'), fair: share('fair'), poor: share('poor') },
			recoveries: this.recoveries,
			relayed: this.relayed
		};
	}
}
