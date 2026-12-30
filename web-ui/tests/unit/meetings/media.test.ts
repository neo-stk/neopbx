import { beforeEach, describe, expect, test } from 'vitest';
import { constraints, DEFAULT_MEDIA, readMedia, writeMedia } from '../../../src/lib/meetings/media.ts';
import { figures, rate, reading, type Counters } from '../../../src/lib/meetings/stats.ts';

describe('the audio and video settings', () => {
	beforeEach(() => localStorage.clear());

	test('come back as they were kept, without what no longer fits', () => {
		writeMedia({ ...DEFAULT_MEDIA, quality: 'full_hd', noiseSuppression: false, mic: 'usb' });
		expect(readMedia()).toEqual({
			...DEFAULT_MEDIA,
			quality: 'full_hd',
			noiseSuppression: false,
			mic: 'usb'
		});
		localStorage.setItem(
			'neopbx_meeting_media',
			JSON.stringify({ quality: '8k', mic: 5, autoGainControl: 'no' })
		);
		expect(readMedia()).toEqual(DEFAULT_MEDIA);
	});

	test('ask for a kept device without insisting on it, and for nothing that is off', () => {
		const c = constraints(
			{ ...DEFAULT_MEDIA, quality: 'save', camera: 'gone', echoCancellation: false },
			false,
			true
		);
		expect(c.audio).toBe(false);
		expect(c.video).toMatchObject({ deviceId: { ideal: 'gone' }, height: { ideal: 360 } });
	});
});

const counters = (over: Partial<Counters> = {}): Counters => ({
	at: 0,
	bytes: 0,
	packets: 0,
	lost: 0,
	jitter: null,
	roundTrip: null,
	width: null,
	height: null,
	fps: null,
	...over
});
const report = (rows: Record<string, unknown>[]) =>
	new Map(rows.map((r) => [r['id'], r])) as unknown as RTCStatsReport;

describe('the figures of a connection', () => {
	test('take what the other end says of what was sent, and the largest of the sizes that go', () => {
		const got = reading([
			report([
				{
					id: 'a',
					type: 'outbound-rtp',
					kind: 'video',
					timestamp: 5,
					bytesSent: 100,
					packetsSent: 10,
					frameWidth: 320,
					frameHeight: 180
				},
				{
					id: 'b',
					type: 'outbound-rtp',
					kind: 'video',
					timestamp: 5,
					bytesSent: 900,
					packetsSent: 30,
					frameWidth: 1280,
					frameHeight: 720,
					framesPerSecond: 30
				},
				{
					id: 'c',
					type: 'outbound-rtp',
					kind: 'video',
					timestamp: 5,
					bytesSent: 0,
					packetsSent: 0,
					frameWidth: 1920,
					frameHeight: 1080,
					active: false
				},
				{
					id: 'r',
					type: 'remote-inbound-rtp',
					kind: 'video',
					timestamp: 5,
					localId: 'b',
					packetsLost: 4,
					jitter: 0.02,
					roundTripTime: 0.08
				}
			])
		]).sent_video;
		expect(got).toMatchObject({
			bytes: 1000,
			packets: 40,
			lost: 4,
			width: 1280,
			height: 720,
			fps: 30,
			roundTrip: 0.08
		});
	});

	test('count between two readings, and from nought after a track was replaced', () => {
		const was = counters({ at: 1000, bytes: 1000, packets: 100, lost: 50 });
		const f = figures(was, counters({ at: 3000, bytes: 251000, packets: 290, lost: 60, jitter: 0.005 }));
		expect(f?.rate).toBe(1_000_000);
		expect(f?.loss).toBeCloseTo(0.05);
		expect(f?.jitter).toBe(5);
		expect(figures(was, counters({ at: 3000, bytes: 10, packets: 3 }))?.loss).toBe(0);
		expect(figures(was, { ...was, at: 3000 })).toBeNull();
	});

	test('are rated by the worst of them', () => {
		const f = (loss: number, roundTrip = 40, jitter = 5) => ({
			rate: 1,
			loss,
			roundTrip,
			jitter,
			picture: null
		});
		expect(rate([f(0.01), null])).toBe('good');
		expect(rate([f(0), f(0.03)])).toBe('fair');
		expect(rate([f(0, 350)])).toBe('fair');
		expect(rate([f(0), f(0.1)])).toBe('poor');
		expect(rate([f(0, 40, 60)])).toBe('fair');
		expect(rate([{ ...f(0, 40, 60), picture: { width: 1280, height: 720, fps: 30 } }])).toBe('good');
	});
});
