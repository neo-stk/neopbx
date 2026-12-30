/**
 * The blurred background of a camera (docs/meetings.md, "The blurred
 * background"): takes the camera's own track and gives one that carries only
 * blurred pictures. The camera's own picture leaves this module nowhere:
 * there is no track before the first blurred picture is there, and none after
 * the blur failed.
 */

import type { FromBlur, ToBlur } from './blurpace.ts';

/** camera: it went, as when it is unplugged */
export type BlurProblem = 'failed' | 'slow' | 'camera';

export class BlurError extends Error {
	readonly why: BlurProblem;
	constructor(why: BlurProblem) {
		super(`the background is not blurred: ${why}`);
		this.why = why;
	}
}

export interface BlurredCamera {
	track: MediaStreamTrack;
	/** Turns the camera off as well */
	stop(): void;
}

/** The first time the browser loads 4 MB for it */
const START_MS = 45_000;
/** A meeting that begins right after its preview needs no second start */
const IDLE_MS = 30_000;

/** Whether this browser has what the blur needs */
export function canBlur(): boolean {
	return (
		typeof Worker !== 'undefined' &&
		typeof OffscreenCanvas !== 'undefined' &&
		typeof WebAssembly !== 'undefined' &&
		typeof HTMLCanvasElement !== 'undefined' &&
		'captureStream' in HTMLCanvasElement.prototype
	);
}

let idle: { worker: Worker; timer: ReturnType<typeof setTimeout> } | null = null;
let turns = 0;

function takeWorker(): Worker {
	if (idle) {
		clearTimeout(idle.timer);
		const { worker } = idle;
		idle = null;
		return worker;
	}
	return new Worker(new URL('./blur.worker.ts', import.meta.url), { type: 'module', name: 'blur' });
}

function giveBack(worker: Worker) {
	worker.onmessage = worker.onerror = null;
	if (idle) return worker.terminate();
	idle = {
		worker,
		timer: setTimeout(() => {
			worker.terminate();
			idle = null;
		}, IDLE_MS)
	};
}

/**
 * Blurs the pictures of `camera`, which it owns from now on, at `rate` a
 * second. Rejects with a BlurError, and calls `ended` when the blur ends
 * later; the camera is off then. An aborted `signal` turns it off as well.
 */
export function blurCamera(
	camera: MediaStreamTrack,
	rate: number,
	ended: (why: BlurProblem) => void,
	signal?: AbortSignal
): Promise<BlurredCamera> {
	return new Promise((resolve, reject) => {
		const turn = ++turns;
		let worker: Worker | null = null;
		let track: MediaStreamTrack | null = null;
		let over = false;
		const video = document.createElement('video');
		video.muted = true;
		video.playsInline = true;
		const canvas = document.createElement('canvas');
		const ctx = canvas.getContext('2d', { alpha: false });
		const say = (m: ToBlur, transfer: Transferable[] = []) => worker?.postMessage(m, transfer);

		function stop(broken = false) {
			if (over) return;
			over = true;
			clearTimeout(timer);
			camera.removeEventListener('ended', gone);
			signal?.removeEventListener('abort', gone);
			camera.stop();
			track?.stop();
			video.srcObject = null;
			say({ kind: 'stop', turn });
			if (worker) {
				if (broken) worker.terminate();
				else giveBack(worker);
			}
			worker = null;
		}
		function end(why: BlurProblem) {
			if (over) return;
			stop(why === 'failed');
			if (track) ended(why);
			else reject(new BlurError(why));
		}
		const gone = () => end('camera');
		const timer = setTimeout(() => end('failed'), START_MS);

		async function hand() {
			let picture: ImageBitmap | null = null;
			try {
				if (video.readyState >= HTMLMediaElement.HAVE_CURRENT_DATA) picture = await createImageBitmap(video);
			} catch {
				// Between two sizes of the camera there is none
			}
			if (over) picture?.close();
			else say({ kind: 'picture', turn, picture }, picture ? [picture] : []);
		}

		function show(picture: ImageBitmap) {
			if (canvas.width !== picture.width || canvas.height !== picture.height) {
				canvas.width = picture.width;
				canvas.height = picture.height;
			}
			ctx?.drawImage(picture, 0, 0);
			picture.close();
			if (track) return;
			clearTimeout(timer);
			track = canvas.captureStream(rate).getVideoTracks()[0] ?? null;
			if (!track) return end('failed');
			resolve({ track, stop: () => stop() });
		}

		camera.addEventListener('ended', gone);
		signal?.addEventListener('abort', gone);
		if (signal?.aborted) return gone();
		if (!ctx || !canBlur() || camera.readyState === 'ended')
			return end(camera.readyState === 'ended' ? 'camera' : 'failed');
		try {
			worker = takeWorker();
		} catch {
			return end('failed');
		}
		worker.onerror = () => end('failed');
		worker.onmessage = (e: MessageEvent<FromBlur>) => {
			const m = e.data;
			if (over || m.turn !== turn) {
				if (m.kind === 'picture') m.picture.close();
				return;
			}
			if (m.kind === 'next') void hand();
			else if (m.kind === 'picture') show(m.picture);
			else end(m.kind);
		};
		video.srcObject = new MediaStream([camera]);
		void video.play().catch(() => undefined);
		say({ kind: 'start', turn, rate });
	});
}
