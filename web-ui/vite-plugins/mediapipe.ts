/**
 * MediaPipe, which finds the person in the camera's picture for the blur of a
 * meeting (docs/meetings.md, "The blurred background"): the build takes the
 * files named here with these checksums and no others, and cuts out what the
 * library reports of its use to Google. It has no setting for that. The
 * library's NOTICE goes next to licenses.txt, compressed.
 */
import crypto from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';
import { gzipSync } from 'node:zlib';
import type { Plugin } from 'vite';

const LIBRARY = 'node_modules/@mediapipe/tasks-vision/';

/** SHA-256 of each file the browser gets, from web-ui */
export const PINNED: Readonly<Record<string, string>> = {
	[LIBRARY + 'vision_bundle.mjs']: '841243fae6e875aabc14ee1578edb8ca3eb718aaa2914685dedb9ad198a5e43e',
	[LIBRARY + 'wasm/vision_wasm_module_internal.js']:
		'359a23ccd39f2f4184bc5938d5788c859eff7f0760c36dc29b5facc3522210c8',
	[LIBRARY + 'wasm/vision_wasm_module_internal.wasm']:
		'9551169cf8ba633aef26ce709ec4fc9084540b119706440f66ce8f967418cf1a',
	'src/lib/meetings/selfie_segmenter.tflite':
		'191ac9529ae506ee0beefa6b2c945a172dab9d07d1e802a290a4e4038226658b'
};

/** The files that are not the ones pinned */
export function changed(root: string, pinned = PINNED): string[] {
	return Object.entries(pinned)
		.filter(([file, sum]) => {
			const full = path.join(root, file);
			if (!fs.existsSync(full)) return true;
			return crypto.createHash('sha256').update(fs.readFileSync(full)).digest('hex') !== sum;
		})
		.map(([file]) => file);
}

/** What the library sends, and where to: each is there once */
const REPORTS: readonly [string, string][] = [
	// Its timer, what it collected and the request
	['this.h=setInterval(()=>{this.flush()},6e4)', 'this.h=void 0'],
	['flush(t,e){if(this.error)', 'flush(t,e){this.j=[];return t?.();if(this.error)'],
	['"https://odml.pa.googleapis.com/v1/log"', '""'],
	// Where it would load its files from when it is not told
	['"https://www.gstatic.com/mediapipe/tasks-{task}/1.5.0"', '""']
];

export function withoutReports(code: string): string {
	for (const [from, to] of REPORTS) {
		if (code.split(from).length !== 2) throw new Error(`MediaPipe looks different: ${from}`);
		code = code.replace(from, () => to);
	}
	return code;
}

export function mediapipe(root: string): Plugin {
	return {
		name: 'neopbx-mediapipe',
		enforce: 'pre',
		buildStart() {
			const wrong = changed(root);
			if (wrong.length) this.error(`Not the files pinned in vite-plugins/mediapipe.ts: ${wrong.join(', ')}`);
		},
		transform(code, id) {
			if (
				id
					.split('?')[0]
					?.replaceAll('\\', '/')
					.endsWith(LIBRARY + 'vision_bundle.mjs')
			)
				return { code: withoutReports(code), map: null };
			return null;
		},
		generateBundle() {
			if (this.environment.name !== 'client') return;
			this.emitFile({
				type: 'asset',
				fileName: 'mediapipe-notice.txt.gz',
				source: gzipSync(fs.readFileSync(path.join(root, LIBRARY, 'NOTICE')), { level: 9 })
			});
		}
	};
}
