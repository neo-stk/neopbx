/**
 * What the page does around the blur worker: which pictures leave it, and
 * that the camera goes off whichever way the blur ends. The browser's parts
 * are stand-ins; e2e/meetings/room.spec.ts runs the real ones.
 */
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { BlurError, blurCamera, type BlurProblem } from '../../../src/lib/meetings/blur.ts';
import type { FromBlur, ToBlur } from '../../../src/lib/meetings/blurpace.ts';

class FakeWorker {
	static all: FakeWorker[] = [];
	onmessage: ((e: { data: FromBlur }) => void) | null = null;
	onerror: (() => void) | null = null;
	said: ToBlur[] = [];
	terminate = vi.fn();
	constructor() {
		FakeWorker.all.push(this);
	}
	postMessage(m: ToBlur) {
		this.said.push(m);
	}
	get turn() {
		return this.said.findLast((m) => m.kind === 'start')!.turn;
	}
	says(m: Record<string, unknown>) {
		this.onmessage?.({ data: { turn: this.turn, ...m } as FromBlur });
	}
}

class FakeTrack extends EventTarget {
	readyState = 'live';
	stop() {
		this.readyState = 'ended';
	}
	unplug() {
		this.stop();
		this.dispatchEvent(new Event('ended'));
	}
}

let captured: FakeTrack[];
let drawn: unknown[];
const picture = () => ({ width: 1280, height: 720, close: vi.fn() });
const camera = () => new FakeTrack() as FakeTrack & MediaStreamTrack;

beforeEach(() => {
	vi.useFakeTimers();
	captured = [];
	drawn = [];
	FakeWorker.all = [];
	vi.stubGlobal('Worker', FakeWorker);
	vi.stubGlobal('OffscreenCanvas', vi.fn());
	vi.stubGlobal('MediaStream', vi.fn());
	vi.stubGlobal('createImageBitmap', async () => picture());
	const proto = HTMLCanvasElement.prototype as unknown as Record<string, unknown>;
	proto.captureStream = () => {
		const track = new FakeTrack();
		captured.push(track);
		return { getVideoTracks: () => [track] };
	};
	vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue({
		drawImage: (p: unknown) => drawn.push(p)
	} as never);
	vi.spyOn(HTMLMediaElement.prototype, 'play').mockResolvedValue(undefined);
});
afterEach(() => {
	// The worker kept for the next meeting goes with its timer
	vi.runAllTimers();
	vi.useRealTimers();
	delete (HTMLCanvasElement.prototype as unknown as Record<string, unknown>).captureStream;
	vi.unstubAllGlobals();
});

function begin(cam = camera(), signal?: AbortSignal) {
	const ended: BlurProblem[] = [];
	const result = blurCamera(cam, 30, (why) => ended.push(why), signal);
	let failed: unknown = null;
	result.catch((err: unknown) => (failed = err));
	return { cam, ended, result, worker: FakeWorker.all.at(-1)!, why: () => (failed as BlurError | null)?.why };
}
const settle = () => vi.advanceTimersByTimeAsync(0);

test('there is no track before the first blurred picture, and it shows only those', async () => {
	const { cam, result, worker } = begin();
	worker.says({ kind: 'next' });
	await settle();
	expect(captured).toHaveLength(0);
	const first = picture();
	worker.says({ kind: 'picture', picture: first });
	const got = await result;
	expect(got.track).toBe(captured[0]);
	expect(drawn).toEqual([first]);
	got.stop();
	expect([cam.readyState, captured[0]!.readyState]).toEqual(['ended', 'ended']);
	// One still on its way is dropped
	worker.says({ kind: 'picture', picture: picture() });
	expect(drawn).toHaveLength(1);
});

test('a blur that cannot start gives no track and turns the camera off', async () => {
	const broken = begin();
	broken.worker.says({ kind: 'failed', why: 'no WebGL' });
	await settle();
	expect([broken.why(), broken.cam.readyState]).toEqual(['failed', 'ended']);
	expect(broken.worker.terminate).toHaveBeenCalled();

	const silent = begin();
	await vi.advanceTimersByTimeAsync(60_000);
	expect([silent.why(), silent.cam.readyState]).toEqual(['failed', 'ended']);

	vi.stubGlobal('OffscreenCanvas', undefined);
	const old = begin();
	await settle();
	expect([old.why(), old.cam.readyState]).toEqual(['failed', 'ended']);
	expect(captured).toHaveLength(0);
});

test('a blur that ends later turns the camera off and says why', async () => {
	for (const [how, why] of [
		[(b: ReturnType<typeof begin>) => b.worker.says({ kind: 'slow' }), 'slow'],
		[(b: ReturnType<typeof begin>) => b.worker.says({ kind: 'failed', why: 'x' }), 'failed'],
		[(b: ReturnType<typeof begin>) => b.worker.onerror?.(), 'failed'],
		[(b: ReturnType<typeof begin>) => b.cam.unplug(), 'camera']
	] as const) {
		const b = begin();
		b.worker.says({ kind: 'picture', picture: picture() });
		await b.result;
		how(b);
		expect(b.ended).toEqual([why]);
		expect([b.cam.readyState, captured.at(-1)!.readyState]).toEqual(['ended', 'ended']);
	}
});

test('whoever changes their mind meanwhile gets no track, and the camera goes off', async () => {
	const abort = new AbortController();
	const b = begin(camera(), abort.signal);
	abort.abort();
	await settle();
	expect([b.why(), b.cam.readyState]).toEqual(['camera', 'ended']);
	b.worker.says({ kind: 'picture', picture: picture() });
	expect(captured).toHaveLength(0);
	const late = begin(camera(), abort.signal);
	await settle();
	expect(late.cam.readyState).toBe('ended');
});

test('the meeting takes the worker of its preview, and one nobody needs goes', async () => {
	const first = begin();
	first.worker.says({ kind: 'picture', picture: picture() });
	(await first.result).stop();
	const second = begin();
	expect(FakeWorker.all).toHaveLength(1);
	// What it still says about the first camera is not the second one's
	const late = picture();
	second.worker.says({ kind: 'picture', turn: second.worker.turn - 1, picture: late });
	expect([captured.length, late.close.mock.calls.length]).toEqual([1, 1]);
	second.worker.says({ kind: 'picture', picture: picture() });
	(await second.result).stop();
	await vi.advanceTimersByTimeAsync(31_000);
	expect(second.worker.terminate).toHaveBeenCalled();
});
