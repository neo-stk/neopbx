/** The page before joining while the blur is on: its preview and its connection test get the blurred camera only. */
import { cleanup, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import type { Public } from '../../../src/lib/api/meetings.ts';
import PreJoin from '../../../src/lib/meetings/PreJoin.svelte';
import { BlurError, type BlurProblem, type BlurredCamera } from '../../../src/lib/meetings/blur.ts';
import { DEFAULT_MEDIA, writeMedia } from '../../../src/lib/meetings/media.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';

const cam = vi.hoisted(() => ({
	ready: null as ((c: unknown) => void) | null,
	fails: null as ((err: unknown) => void) | null,
	ended: null as ((why: string) => void) | null
}));
vi.mock('../../../src/lib/meetings/blur.ts', async (original) => ({
	...(await original<object>()),
	blurCamera: (_c: unknown, _r: number, ended: (why: string) => void) =>
		new Promise((resolve, reject) => Object.assign(cam, { ready: resolve, fails: reject, ended }))
}));

const info = { title: 'Stand-up', kind: 'instant', organiser: 'Anna', role: 'participant' } as Public;
const raw = { kind: 'video', stop: vi.fn() };

class FakeStream {
	tracks: unknown[];
	constructor(tracks: unknown[] = []) {
		this.tracks = tracks;
	}
	getTracks = () => this.tracks;
	getAudioTracks = () => [];
	getVideoTracks = () => this.tracks;
}

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Parameters<typeof setStrings>[2]);
	localStorage.clear();
	writeMedia({ ...DEFAULT_MEDIA, blur: true });
	vi.stubGlobal('MediaStream', FakeStream);
	vi.stubGlobal('navigator', {
		userAgent: 'test',
		mediaDevices: { getUserMedia: async () => new FakeStream([raw]) }
	});
});
afterEach(() => {
	cleanup();
	vi.unstubAllGlobals();
});

async function preview() {
	cam.ready = null;
	const { container } = render(PreJoin, { link: 'l1', info, busy: false, error: null, onjoin: vi.fn() });
	await waitFor(() => expect(cam.ready).not.toBeNull());
	const video = () => container.querySelector('video');
	return { video, testing: () => screen.getByRole('button', { name: en.meet.test }) };
}

test('nothing is shown or tested until the camera is blurred, then the blurred one', async () => {
	const { video, testing } = await preview();
	expect(await screen.findByText(en.meet.blur_starting)).toBeVisible();
	expect(video()).toBeNull();
	expect(testing()).toBeDisabled();
	const track = { kind: 'video', stop: vi.fn() };
	cam.ready!({ track, stop: vi.fn() } as unknown as BlurredCamera);
	await waitFor(() => expect(video()).not.toBeNull());
	await waitFor(() => expect((video()!.srcObject as unknown as FakeStream).tracks).toEqual([track]));
	expect(testing()).toBeEnabled();
});

test('a blur that fails shows no camera and says why', async () => {
	const { video, testing } = await preview();
	cam.fails!(new BlurError('failed'));
	expect(await screen.findByText(en.meet.blur_failed)).toBeVisible();
	expect(video()).toBeNull();
	expect(testing()).toBeDisabled();
});

test('a device that is too slow joins without the camera unless the person wants it', async () => {
	const { video } = await preview();
	cam.ready!({ track: { kind: 'video', stop: vi.fn() }, stop: vi.fn() });
	await waitFor(() => expect(video()).not.toBeNull());
	cam.ended!('slow' satisfies BlurProblem);
	expect(await screen.findByText(en.meet.blur_slow)).toBeVisible();
	expect(video()).toBeNull();
	expect(screen.getByRole('checkbox', { name: en.meet.join_with_camera })).not.toBeChecked();
});
