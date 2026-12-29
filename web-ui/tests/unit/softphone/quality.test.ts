// @vitest-environment node
import { describe, expect, test } from 'vitest';
import {
	QualityTracker,
	levelOf,
	mosOf,
	qualityBetween,
	sampleOf,
	scoreOf,
	transportOf,
	type Sample
} from '#lib/softphone/quality.ts';

/**
 * The score's formula with fixed inputs (docs/call-quality.md), the
 * readings of a report, the stretch between two readings and the summary
 * of a call.
 */

function sample(at: number, over: Partial<Sample> = {}): Sample {
	return {
		at,
		packets_received: 0,
		packets_lost: 0,
		bytes_received: 0,
		concealed_samples: 0,
		total_samples_received: 0,
		jitter: 0.005,
		rtt: 0.04,
		codec: 'opus',
		relayed: false,
		...over
	};
}

/** A reading two seconds after `prev` with these packets: 50 a second at 20 ms. */
function next(prev: Sample, received: number, lost = 0, over: Partial<Sample> = {}): Sample {
	return sample(prev.at + 2000, {
		packets_received: (prev.packets_received ?? 0) + received,
		packets_lost: (prev.packets_lost ?? 0) + lost,
		bytes_received: (prev.bytes_received ?? 0) + received * 80,
		total_samples_received: (prev.total_samples_received ?? 0) + (received + lost) * 960,
		concealed_samples: (prev.concealed_samples ?? 0) + lost * 960,
		...over
	});
}

describe('the score', () => {
	test.each([
		// rtt, jitter, loss -> R, MOS
		[0, 0, 0, 93, 4.4],
		[40, 5, 0, 92.2, 4.39],
		[40, 5, 5, 79.7, 4.01],
		[40, 5, 10, 67.2, 3.46],
		[300, 5, 0, 88.2, 4.29],
		[600, 5, 0, 73.2, 3.74],
		[40, 100, 0, 82.2, 4.1],
		[40, 5, 40, 0, 1]
	])('rtt %i ms, jitter %i ms, loss %i %% give R %f and MOS %f', (rtt, jitter, loss, r, mos) => {
		const s = scoreOf({ rtt_ms: rtt, jitter_ms: jitter, loss_percent: loss });
		expect(s.r).toBeCloseTo(r, 1);
		expect(s.mos).toBeCloseTo(mos, 2);
	});

	test('MOS runs from 1 to 4.5 over R', () => {
		expect(mosOf(-5)).toBe(1);
		expect(mosOf(0)).toBe(1);
		expect(mosOf(100)).toBe(4.5);
		expect(mosOf(120)).toBe(4.5);
		expect(mosOf(50)).toBeCloseTo(2.58, 2);
	});

	test.each([
		[4.4, 'good'],
		[4.0, 'good'],
		[3.99, 'fair'],
		[3.6, 'fair'],
		[3.59, 'poor'],
		[1, 'poor']
	] as const)('MOS %f is %s', (mos, level) => expect(levelOf(mos)).toBe(level));

	test.each([
		[{ rtt_ms: 40, jitter_ms: 5, loss_percent: 12 }, 'poor', 'packet_loss'],
		[{ rtt_ms: 600, jitter_ms: 5, loss_percent: 0 }, 'fair', 'latency'],
		[{ rtt_ms: 20, jitter_ms: 200, loss_percent: 0 }, 'poor', 'jitter'],
		[{ rtt_ms: 40, jitter_ms: 5, loss_percent: 1 }, 'good', null]
	] as const)('%o is %s because of %s', (input, level, reason) => {
		const s = scoreOf(input);
		expect(s.level).toBe(level);
		expect(s.reason).toBe(reason);
	});

	test('unknown numbers count as nothing', () => {
		expect(scoreOf({ rtt_ms: null, jitter_ms: null, loss_percent: null })).toMatchObject({
			level: 'good',
			reason: null
		});
	});
});

describe('a report', () => {
	test('reads the audio we receive, the selected pair and the codec', () => {
		const s = sampleOf(
			new Map([
				[
					'in',
					{
						id: 'in',
						type: 'inbound-rtp',
						kind: 'audio',
						jitter: 0.0125,
						packetsLost: 3,
						packetsReceived: 297,
						bytesReceived: 24000,
						concealedSamples: 960,
						totalSamplesReceived: 288000,
						codecId: 'c1'
					}
				],
				['c1', { id: 'c1', type: 'codec', mimeType: 'audio/PCMU' }],
				['t', { id: 't', type: 'transport', selectedCandidatePairId: 'p2' }],
				[
					'p1',
					{ id: 'p1', type: 'candidate-pair', nominated: true, state: 'succeeded', currentRoundTripTime: 0.3 }
				],
				[
					'p2',
					{
						id: 'p2',
						type: 'candidate-pair',
						state: 'succeeded',
						currentRoundTripTime: 0.0504,
						localCandidateId: 'l',
						remoteCandidateId: 'r'
					}
				],
				['l', { id: 'l', type: 'local-candidate', candidateType: 'relay' }],
				['r', { id: 'r', type: 'remote-candidate', candidateType: 'host' }]
			]),
			7
		);
		expect(s).toEqual({
			at: 7,
			packets_received: 297,
			packets_lost: 3,
			bytes_received: 24000,
			concealed_samples: 960,
			total_samples_received: 288000,
			jitter: 0.0125,
			rtt: 0.0504,
			codec: 'pcmu',
			relayed: true
		});
	});

	test("reads a browser's RTCStatsReport, a maplike whose iterator gives [id, report] pairs", () => {
		const m = new Map([['in', { id: 'in', type: 'inbound-rtp', kind: 'audio', packetsReceived: 10 }]]);
		const maplike = { values: () => m.values(), [Symbol.iterator]: () => m.entries() };
		expect(sampleOf(maplike as never, 0).packets_received).toBe(10);
	});

	test('falls back to the remote report for the round trip and leaves the unknown null', () => {
		const s = sampleOf(
			[
				{ id: 'r', type: 'remote-inbound-rtp', kind: 'audio', roundTripTime: 0.03 },
				{ id: 'v', type: 'inbound-rtp', kind: 'video', jitter: 1 }
			],
			0
		);
		expect(s).toMatchObject({ rtt: 0.03, jitter: null, packets_received: null, codec: null, relayed: false });
	});
});

describe('a stretch between two readings', () => {
	test('counts loss, bitrate and concealment of the stretch only', () => {
		const a = sample(0, { packets_received: 1000, packets_lost: 500, bytes_received: 80000 });
		const q = qualityBetween(a, next(a, 95, 5));
		expect(q).toMatchObject({
			rtt_ms: 40,
			jitter_ms: 5,
			packets_lost_percent: 5,
			concealed_percent: 5,
			bitrate_kbps: 30.4,
			codec: 'opus',
			mos: 4.01,
			level: 'good'
		});
	});

	test('concealment counts as loss when it is larger', () => {
		const a = sample(0);
		const b = next(a, 100, 0, { concealed_samples: 30 * 960, total_samples_received: 100 * 960 });
		expect(qualityBetween(a, b)).toMatchObject({
			packets_lost_percent: 0,
			concealed_percent: 30,
			level: 'poor',
			reason: 'packet_loss'
		});
	});

	test('a stretch without a packet is poor for no audio', () => {
		const a = sample(0, { packets_received: 500 });
		expect(qualityBetween(a, sample(2000, { packets_received: 500 }))).toMatchObject({
			mos: 1,
			level: 'poor',
			reason: 'no_audio'
		});
	});
});

describe('the summary of a call', () => {
	test('averages the stretches, finds the worst ten seconds and the share of each level', () => {
		const t = new QualityTracker();
		let s = sample(0);
		t.add(s);
		// 20 seconds good, 10 seconds with 20 % loss, 10 seconds good
		for (let i = 0; i < 10; i++) t.add((s = next(s, 100)));
		for (let i = 0; i < 5; i++) t.add((s = next(s, 80, 20)));
		for (let i = 0; i < 5; i++) t.add((s = next(s, 100)));
		t.recoveries = 1;
		const sum = t.summary(40_000)!;
		expect(sum).toMatchObject({
			duration_ms: 40_000,
			samples: 20,
			codec: 'opus',
			level: 'fair',
			reason: 'packet_loss',
			levels_percent: { good: 75, fair: 0, poor: 25 },
			recoveries: 1,
			relayed: false
		});
		expect(sum.average.packets_lost_percent).toBe(5);
		expect(sum.worst).toMatchObject({
			offset_ms: 20_000,
			duration_ms: 10_000,
			reason: 'packet_loss',
			packets_lost_percent: 20
		});
		expect(sum.worst.mos).toBeCloseTo(2.17, 2);
		expect(sum.mos).toBeCloseTo(3.84, 1);
	});

	test('a call with a stretch through the relay says so; one without a stretch has no summary', () => {
		const t = new QualityTracker();
		expect(t.summary(1000)).toBeNull();
		const a = sample(0);
		t.add(a);
		expect(t.summary(1000)).toBeNull();
		t.add(next(a, 100, 0, { relayed: true }));
		expect(t.summary(2000)).toMatchObject({ relayed: true, level: 'good', reason: null, samples: 1 });
	});

	test('the worst stretch has its own time and length, also after a long hold', () => {
		const t = new QualityTracker();
		let s = sample(0);
		t.add(s);
		for (let i = 0; i < 10; i++) t.add((s = next(s, 100)));
		t.restart(null);
		t.add((s = sample(s.at + 600_000, { packets_received: s.packets_received })));
		for (let i = 0; i < 5; i++) t.add((s = next(s, 80, 20)));
		for (let i = 0; i < 5; i++) t.add((s = next(s, 100)));
		expect(t.summary(640_000)!.worst).toMatchObject({ offset_ms: 620_000, duration_ms: 10_000 });
	});

	test('a gap after hold is not measured as silence', () => {
		const t = new QualityTracker();
		let s = sample(0);
		t.add(s);
		t.add((s = next(s, 100)));
		t.restart(null);
		// On hold nothing arrived; after the resume the next reading is a new base
		s = sample(s.at + 20_000, { packets_received: s.packets_received });
		expect(t.add(s)).toBeNull();
		t.add(next(s, 100));
		expect(t.summary(30_000)).toMatchObject({ samples: 2, levels_percent: { good: 100, fair: 0, poor: 0 } });
	});
});

describe('transportOf', () => {
	test('reads STUN responses and bytes received of the selected candidate pair', () => {
		const report = [
			{ id: 't1', type: 'transport', selectedCandidatePairId: 'p2', bytesReceived: 900 },
			{ id: 'p1', type: 'candidate-pair', state: 'failed', responsesReceived: 1, bytesReceived: 0 },
			{ id: 'p2', type: 'candidate-pair', state: 'succeeded', responsesReceived: 4, bytesReceived: 820 }
		];
		expect(transportOf(report)).toEqual({
			pair_id: 'p2',
			responses_received: 4,
			bytes_received: 820
		});
	});

	test('falls back to transport bytesReceived when the pair omits it, and returns nulls without a pair', () => {
		expect(
			transportOf([
				{ id: 't1', type: 'transport', selectedCandidatePairId: 'p1', bytesReceived: 320 },
				{ id: 'p1', type: 'candidate-pair', state: 'succeeded', responsesReceived: 2 }
			])
		).toEqual({
			pair_id: 'p1',
			responses_received: 2,
			bytes_received: 320
		});
		expect(transportOf([{ id: 't1', type: 'transport', bytesReceived: 100 }])).toEqual({
			pair_id: null,
			responses_received: null,
			bytes_received: null
		});
	});
});
