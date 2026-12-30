/**
 * The own camera in a meeting while the blur is on (livekit.ts): LiveKit gets
 * nothing but what the blur gives, however the blur or the camera ends.
 */
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { liveKitRoom } from '../../../src/lib/meetings/livekit.ts';
import { DEFAULT_MEDIA, readMedia, writeMedia } from '../../../src/lib/meetings/media.ts';
import type { BlurProblem } from '../../../src/lib/meetings/blur.ts';
import type { BlurState } from '../../../src/lib/meetings/room.ts';

const { rooms, FakeRoom, cams, blurCamera } = vi.hoisted(() => {
	interface Pub {
		source: string;
		isMuted: boolean;
		track?: object | undefined;
	}
	const rooms: FakeRoom[] = [];
	class FakeRoom {
		heard = new Map<string, ((...args: unknown[]) => void)[]>();
		remoteParticipants = new Map();
		/** What was sent, in order */
		sent: unknown[] = [];
		raw = 0;
		pubs: Pub[] = [];
		localParticipant = {
			identity: 'me',
			name: 'me',
			attributes: {},
			createTracks: async () => [],
			getTrackPublication: (source: string) => this.pubs.find((p) => p.source === source),
			setCameraEnabled: async (on: boolean) => {
				if (on) this.raw++;
				const pub = this.pubs.find((p) => p.source === 'camera');
				if (pub) pub.isMuted = !on;
				else if (on) this.pubs.push({ source: 'camera', isMuted: false, track: { raw: true } });
			},
			publishTrack: async (track: object, o: { source: string }) => {
				this.sent.push(track);
				this.pubs.push({ source: o.source, isMuted: false, track });
			},
			unpublishTrack: async (track: object) => {
				this.pubs = this.pubs.filter((p) => p.track !== track);
			}
		};
		constructor() {
			rooms.push(this);
		}
		on(event: string, fn: (...args: unknown[]) => void) {
			this.heard.set(event, [...(this.heard.get(event) ?? []), fn]);
		}
		emit(event: string, ...args: unknown[]) {
			this.heard.get(event)?.forEach((fn) => fn(...args));
		}
		async disconnect() {}
	}
	/** The cameras handed to the blur, each answered by the test */
	const cams: {
		ended: (why: string) => void;
		signal: AbortSignal;
		ready: () => { track: { readyState: string }; stop: () => void };
		fails: (err: unknown) => void;
	}[] = [];
	const blurCamera = (_cam: unknown, _rate: number, ended: (why: string) => void, signal: AbortSignal) =>
		new Promise((resolve, reject) => {
			signal.addEventListener('abort', () => reject(new Error('aborted')));
			cams.push({
				ended,
				signal,
				fails: reject,
				ready: () => {
					const track = { readyState: 'live' };
					const got = { track, stop: vi.fn(() => (track.readyState = 'ended')) };
					resolve(got);
					return got;
				}
			});
		});
	return { rooms, FakeRoom, cams, blurCamera };
});
vi.mock('livekit-client', async (original) => ({ ...(await original<object>()), Room: FakeRoom }));
vi.mock('../../../src/lib/meetings/blur.ts', async (original) => ({
	...(await original<object>()),
	blurCamera
}));

const settle = () => new Promise((done) => setTimeout(done, 0));

beforeEach(() => {
	cams.length = 0;
	rooms.length = 0;
	localStorage.clear();
	writeMedia({ ...DEFAULT_MEDIA, blur: true });
	vi.stubGlobal('navigator', {
		userAgent: 'test',
		mediaDevices: { getUserMedia: async () => ({ getVideoTracks: () => [{ kind: 'video' }] }) }
	});
});
afterEach(() => vi.unstubAllGlobals());

async function meeting() {
	const port = await liveKitRoom();
	const states: BlurState[] = [];
	port.onBlur((s) => states.push(s));
	return { port, room: rooms[0]!, states, on: () => port.peers()[0]!.cameraOn };
}
async function withBlur() {
	const m = await meeting();
	const turnedOn = m.port.setSource('camera', true);
	await settle();
	const cam = cams[0]!.ready();
	await turnedOn;
	return { ...m, cam };
}
const problem = async (why: BlurProblem) =>
	new (await import('../../../src/lib/meetings/blur.ts')).BlurError(why);

test('the camera is sent once it is blurred, and never as it is', async () => {
	const { port, room, states, on } = await meeting();
	const turnedOn = port.setSource('camera', true);
	await settle();
	expect([states, on(), room.sent, room.raw]).toEqual([['starting'], false, [], 0]);
	const cam = cams[0]!.ready();
	await turnedOn;
	expect([states.at(-1), on(), room.sent, room.raw]).toEqual([null, true, [cam.track], 0]);
	await port.setSource('camera', false);
	expect(cam.stop).toHaveBeenCalled();
	expect([on(), room.raw]).toEqual([false, 0]);
});

test('a blur that does not start leaves the camera off and says so', async () => {
	const { port, room, states, on } = await meeting();
	const turnedOn = port.setSource('camera', true);
	await settle();
	cams[0]!.fails(await problem('failed'));
	await turnedOn;
	expect([states.at(-1), on(), room.sent, room.raw]).toEqual(['failed', false, [], 0]);
});

test('a device that gets too slow turns camera and blur off until the person turns the camera on', async () => {
	const { port, room, states, on } = await withBlur();
	cams[0]!.ended('slow');
	await settle();
	expect([states.at(-1), on(), room.raw]).toEqual(['slow', false, 0]);
	// What they chose stays for another day
	expect(readMedia().blur).toBe(false);
	expect(JSON.parse(localStorage.getItem('neopbx_meeting_media')!)).toMatchObject({ blur: true });
	await port.setSource('camera', true);
	expect([states.at(-1), on(), room.raw]).toEqual([null, true, 1]);
	// Another setting does not lose it either, and choosing it again tries again
	writeMedia({ ...readMedia(), quality: 'save' });
	expect(JSON.parse(localStorage.getItem('neopbx_meeting_media')!)).toMatchObject({
		blur: true,
		quality: 'save'
	});
	writeMedia({ ...readMedia(), blur: true });
	expect(readMedia().blur).toBe(true);
});

test('turning the blur on takes away a camera that is sent as it is, at once', async () => {
	writeMedia(DEFAULT_MEDIA);
	const { port, room, on } = await meeting();
	await port.setSource('camera', true);
	expect([on(), room.raw]).toEqual([true, 1]);
	const changed = port.setMedia({ ...DEFAULT_MEDIA, blur: true });
	await settle();
	expect([on(), room.pubs]).toEqual([false, []]);
	const cam = cams[0]!.ready();
	await changed;
	expect([on(), room.sent, room.raw]).toEqual([true, [cam.track], 1]);
});

test('a camera that was switched off is not sent again as the blur goes on', async () => {
	writeMedia(DEFAULT_MEDIA);
	const { port, room, on } = await meeting();
	await port.setSource('camera', true);
	await port.setSource('camera', false);
	await port.setMedia({ ...DEFAULT_MEDIA, blur: true });
	expect([on(), cams.length]).toEqual([false, 0]);
	const turnedOn = port.setSource('camera', true);
	await settle();
	const cam = cams[0]!.ready();
	await turnedOn;
	expect([on(), room.raw]).toEqual([true, 1]);
	expect(room.pubs.map((p) => p.track)).toEqual([cam.track]);
});

test('switched off, left or changed while it starts, the blur gives nothing', async () => {
	for (const end of ['off', 'leave', 'plain'] as const) {
		cams.length = rooms.length = 0;
		const { port, room } = await meeting();
		const turnedOn = port.setSource('camera', true);
		await settle();
		if (end === 'off') await port.setSource('camera', false);
		if (end === 'leave') await port.disconnect();
		if (end === 'plain') await port.setMedia(DEFAULT_MEDIA);
		await turnedOn;
		expect(cams[0]!.signal.aborted).toBe(true);
		expect(room.sent).toEqual([]);
		// Without the blur the camera goes on as it is: that was the choice
		expect(room.raw).toBe(end === 'plain' ? 1 : 0);
	}
});

test('muted by the organiser, taken away or left, a blurred camera goes off with its light', async () => {
	for (const end of ['trackMuted', 'localTrackUnpublished', 'disconnected', 'leave']) {
		cams.length = rooms.length = 0;
		const { port, room, cam, on } = await withBlur();
		const pub = room.pubs[0]!;
		if (end === 'trackMuted') pub.isMuted = true;
		if (end === 'localTrackUnpublished') cam.track.readyState = 'ended';
		if (end === 'leave') await port.disconnect();
		else room.emit(end, pub, room.localParticipant);
		await settle();
		expect(cam.stop).toHaveBeenCalled();
		if (end === 'trackMuted' || end === 'localTrackUnpublished') expect(on()).toBe(false);
	}
	// LiveKit publishes what it has anew after a lost connection: that camera stays
	cams.length = rooms.length = 0;
	const { room, cam } = await withBlur();
	room.emit('localTrackUnpublished', room.pubs[0], room.localParticipant);
	await settle();
	expect(cam.stop).not.toHaveBeenCalled();
});
