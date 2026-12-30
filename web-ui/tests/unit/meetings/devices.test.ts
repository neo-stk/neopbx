/**
 * The camera and the microphone of a meeting: what the browser opens after
 * the person changed their mind or left closes at once, before joining
 * (PreJoin.svelte), in the room (livekit.ts, on the real library) and in the
 * web caller's microphone test (LevelMeter.svelte).
 */
import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import type { Public } from '../../../src/lib/api/meetings.ts';
import LevelMeter from '../../../src/lib/caller/LevelMeter.svelte';
import PreJoin from '../../../src/lib/meetings/PreJoin.svelte';
import { MeetingChoice } from '../../../src/lib/meetings/audio.svelte.ts';
import { liveKitRoom } from '../../../src/lib/meetings/livekit.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';

const info = {
	title: 'Stand-up',
	kind: 'instant',
	organiser: 'Anna Berger',
	role: 'participant',
	viewer_name: 'Kai'
} as Public;

type Track = { kind: string; stop: ReturnType<typeof vi.fn> };

/** The browser's questions for a device, in order, each answered by the test */
let asked: { wants: MediaStreamConstraints; allow: () => Track[] }[];

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Parameters<typeof setStrings>[2]);
	asked = [];
	vi.stubGlobal('MediaStream', vi.fn());
	vi.stubGlobal('MediaStreamTrack', vi.fn());
	vi.stubGlobal('navigator', {
		userAgent: 'test',
		mediaDevices: {
			getUserMedia: (wants: MediaStreamConstraints) =>
				new Promise((done) =>
					asked.push({
						wants,
						allow: () => {
							const tracks = (['audio', 'video'] as const)
								.filter((k) => wants[k])
								.map((kind) => ({
									kind,
									stop: vi.fn(),
									addEventListener: () => undefined,
									removeEventListener: () => undefined,
									getSettings: () => ({}),
									getConstraints: () => ({})
								}));
							const of = (kind: string) => tracks.filter((x) => x.kind === kind);
							done({
								getTracks: () => tracks,
								// The level meter is not what this looks at
								getAudioTracks: () => (wants.video ? [] : of('audio')),
								getVideoTracks: () => of('video')
							});
							return tracks;
						}
					})
				),
			enumerateDevices: async () => [],
			addEventListener: () => undefined,
			removeEventListener: () => undefined
		}
	});
});
afterEach(() => {
	cleanup();
	vi.unstubAllGlobals();
});

const settle = () => new Promise((done) => setTimeout(done, 0));
const stopped = (tracks: Track[]) => tracks.map((x) => x.stop.mock.calls.length > 0);

test('a preview asked for before the camera was switched off closes when it comes', async () => {
	render(PreJoin, { choice: new MeetingChoice(), info, busy: false, error: null, onjoin: vi.fn() });
	await fireEvent.click(screen.getByRole('checkbox', { name: en.meet.join_with_mic }));
	await fireEvent.click(screen.getByRole('checkbox', { name: en.meet.join_with_camera }));
	const late = asked[0]!.allow();
	await settle();
	expect(late.map((x) => x.kind)).toEqual(['audio', 'video']);
	expect(stopped(late)).toEqual([true, true]);
});

test('a preview that comes after Join or after leaving the page closes', async () => {
	const onjoin = vi.fn();
	const joined = render(PreJoin, { choice: new MeetingChoice(), info, busy: false, error: null, onjoin });
	await fireEvent.click(screen.getByRole('button', { name: new RegExp(en.meet.join) }));
	expect(onjoin).toHaveBeenCalledOnce();
	const afterJoin = asked[0]!.allow();
	await settle();
	expect(stopped(afterJoin)).toEqual([true, true]);
	joined.unmount();

	const gone = render(PreJoin, { choice: new MeetingChoice(), info, busy: false, error: null, onjoin });
	gone.unmount();
	const afterLeave = asked[1]!.allow();
	await settle();
	expect(stopped(afterLeave)).toEqual([true, true]);
});

test('a microphone the browser opens after the room was left closes', async () => {
	const room = await liveKitRoom();
	const on = room.setSource('camera', true).catch(() => 'refused');
	await vi.waitFor(() => expect(asked).toHaveLength(1));
	await room.disconnect();
	const late = asked[0]!.allow();
	await vi.waitFor(() => expect(stopped(late)).toEqual([true]));
	expect(await on).toBe('refused');
});

test('the microphone test asks once and closes a microphone that comes after it was left', async () => {
	const { unmount } = render(LevelMeter, { deviceId: '' });
	const button = screen.getByRole('button', { name: en.webcaller.settings.test_mic });
	await fireEvent.click(button);
	await fireEvent.click(button);
	expect(asked).toHaveLength(1);
	unmount();
	const late = asked[0]!.allow();
	await settle();
	expect(stopped(late)).toEqual([true]);
});
