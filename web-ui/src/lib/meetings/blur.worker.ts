/**
 * Blurs what is behind the person in the camera's picture, away from the
 * page's own thread (blur.ts). The page hands in a picture when asked for one
 * and gets it back blurred. MediaPipe finds the person on the processor.
 *
 * The server sends this file with a policy of its own (console/webui,
 * BlurWorkerPolicy): WebAssembly may run here and nowhere else, and it
 * reaches no other server.
 */

import { ImageSegmenter } from '@mediapipe/tasks-vision';
import loader from '@mediapipe/tasks-vision/wasm/vision_wasm_module_internal.js?url';
import wasm from '@mediapipe/tasks-vision/wasm/vision_wasm_module_internal.wasm?url';
import model from './selfie_segmenter.tflite?url';
import { Pace, type FromBlur, type ToBlur } from './blurpace.ts';

const scope = self as unknown as {
	postMessage(m: FromBlur, transfer?: Transferable[]): void;
	onmessage: ((e: MessageEvent<ToBlur>) => void) | null;
};

/** The model looks at a square of this size */
const LOOK = 256;
/** The background goes through a picture this wide: nothing on a wall or a screen stays readable */
const COARSE = 48;
/** How much of the last look counts, so the edge does not flicker */
const KEEP = 0.35;

/** Good scaling costs three times as much at the camera's size and shows only in the small ones */
function canvas(width: number, height: number, quality: ImageSmoothingQuality = 'high') {
	const c = new OffscreenCanvas(width, height);
	const ctx = c.getContext('2d');
	if (!ctx) throw new Error('no canvas');
	ctx.imageSmoothingQuality = quality;
	return { c, ctx };
}

const look = canvas(LOOK, LOOK);
const person = canvas(LOOK, LOOK);
const edge = new ImageData(LOOK, LOOK);
const seen = new Float32Array(LOOK * LOOK);
let first = true;
/** Of the camera's size: a device that is slow sends half of it before it gives up */
let share = 1;

/** Between "surely background" and "surely the person" the two mix */
function alpha(confidence: number): number {
	const x = Math.min(1, Math.max(0, (confidence - 0.3) / 0.4));
	return x * x * (3 - 2 * x) * 255;
}

let out: ReturnType<typeof canvas> | null = null;
let steps: ReturnType<typeof canvas>[] = [];

function sizes(width: number, height: number) {
	if (out?.c.width === width && out.c.height === height) return out;
	out = canvas(width, height, 'low');
	steps = [COARSE * 4, COARSE * 2, COARSE].map((w) =>
		canvas(w, Math.max(1, Math.round((w * height) / width)))
	);
	first = true;
	return out;
}

function blurred(segmenter: ImageSegmenter, picture: ImageBitmap, at: number): ImageBitmap {
	const width = Math.round(picture.width * share);
	const height = Math.round(picture.height * share);
	const { c, ctx } = sizes(width, height);
	look.ctx.drawImage(picture, 0, 0, LOOK, LOOK);
	const result = segmenter.segmentForVideo(look.c, at);
	const mask = result.confidenceMasks?.[0]?.getAsFloat32Array();
	if (mask?.length !== seen.length) throw new Error('no mask');
	const keep = first ? 0 : KEEP;
	first = false;
	for (let i = 0; i < seen.length; i++) {
		const now = (seen[i] ?? 0) * keep + (mask[i] ?? 0) * (1 - keep);
		seen[i] = now;
		edge.data[i * 4 + 3] = alpha(now);
	}
	result.close();
	person.ctx.putImageData(edge, 0, 0);

	// The person alone, then what is behind it, made small and large again
	ctx.globalCompositeOperation = 'copy';
	ctx.drawImage(person.c, 0, 0, width, height);
	ctx.globalCompositeOperation = 'source-in';
	ctx.drawImage(picture, 0, 0, width, height);
	const [large, middle, small] = steps;
	if (!large || !middle || !small) throw new Error('no canvas');
	large.ctx.drawImage(picture, 0, 0, large.c.width, large.c.height);
	middle.ctx.drawImage(large.c, 0, 0, middle.c.width, middle.c.height);
	small.ctx.drawImage(middle.c, 0, 0, small.c.width, small.c.height);
	middle.ctx.drawImage(small.c, 0, 0, middle.c.width, middle.c.height);
	large.ctx.drawImage(middle.c, 0, 0, large.c.width, large.c.height);
	ctx.globalCompositeOperation = 'destination-over';
	ctx.drawImage(large.c, 0, 0, width, height);
	return c.transferToImageBitmap();
}

let segmenter: ImageSegmenter | null = null;
let pace = new Pace();
/** Counts the cameras: what still comes from the one before is dropped */
let turn = 0;
let every = 0;
let last = 0;

async function load(): Promise<ImageSegmenter> {
	segmenter ??= await ImageSegmenter.createFromOptions(
		{ wasmLoaderPath: loader, wasmBinaryPath: wasm },
		{
			baseOptions: { modelAssetPath: model, delegate: 'CPU' },
			runningMode: 'VIDEO',
			outputCategoryMask: false,
			outputConfidenceMasks: true
		}
	);
	return segmenter;
}

/** Asks for the next picture. Timers of a worker run on in a hidden tab, those of a page do not. */
function next(after: number) {
	const mine = turn;
	setTimeout(() => {
		if (mine === turn) scope.postMessage({ kind: 'next', turn });
	}, after);
}

function failed(err: unknown) {
	scope.postMessage({ kind: 'failed', turn, why: err instanceof Error ? err.message : String(err) });
}

scope.onmessage = (e) => {
	const m = e.data;
	if (m.kind === 'start') {
		turn = m.turn;
		every = 1000 / m.rate;
		pace = new Pace();
		first = true;
		share = 1;
		const mine = turn;
		load().then(
			() => {
				if (mine === turn) next(0);
			},
			(err: unknown) => {
				if (mine === turn) failed(err);
			}
		);
		return;
	}
	if (m.kind === 'stop') {
		if (m.turn === turn) turn = 0;
		return;
	}
	if (m.turn !== turn || !segmenter) {
		m.picture?.close();
		return;
	}
	// The camera has none yet
	if (!m.picture) return next(50);
	const began = performance.now();
	// The library takes no time twice
	last = Math.max(last + 1, Math.round(began));
	try {
		const picture = blurred(segmenter, m.picture, last);
		m.picture.close();
		scope.postMessage({ kind: 'picture', turn, picture }, [picture]);
	} catch (err) {
		failed(err);
		return;
	}
	const took = performance.now() - began;
	if (pace.slow(began, took)) {
		if (share < 1) return scope.postMessage({ kind: 'slow', turn });
		share = 0.5;
		pace = new Pace();
	}
	next(Math.max(0, every - took));
};
