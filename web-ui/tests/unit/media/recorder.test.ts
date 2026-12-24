// @vitest-environment node
/** The WAV file a browser recording leaves as (the server reads WAV and MP3) */
import { describe, expect, test } from 'vitest';
import { encodeWAV } from '../../../src/lib/media/recorder.ts';

describe('encodeWAV', () => {
	test('writes 16-bit mono PCM, with samples beyond the range held at its ends', async () => {
		const view = new DataView(
			await encodeWAV(new Float32Array([0, 1, -1, 2, -2, 0.5]), 16_000).arrayBuffer()
		);
		const text = (at: number, n: number) =>
			String.fromCharCode(...Array.from({ length: n }, (_, i) => view.getUint8(at + i)));
		expect([text(0, 4), text(8, 8), text(36, 4)]).toEqual(['RIFF', 'WAVEfmt ', 'data']);
		expect(view.getUint32(4, true)).toBe(view.byteLength - 8);
		expect([view.getUint16(20, true), view.getUint16(22, true), view.getUint16(34, true)]).toEqual([
			1, 1, 16
		]);
		expect(view.getUint32(24, true)).toBe(16_000);
		expect(view.getUint32(40, true)).toBe(12);
		expect(Array.from({ length: 6 }, (_, i) => view.getInt16(44 + i * 2, true))).toEqual([
			0, 32767, -32768, 32767, -32768, 16384
		]);
	});
});
