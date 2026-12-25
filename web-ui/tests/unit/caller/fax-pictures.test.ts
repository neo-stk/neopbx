// @vitest-environment node
/**
 * The page pictures of the open fax: the server sends them with no-store,
 * so the reader holds each one in memory while the fax is open, asks for
 * a width the server draws, fetches nothing twice, and lets go of the
 * pictures when another fax opens or the tab closes.
 */
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import { faxPictures, stepFor } from '../../../src/lib/fax/pictures.svelte.ts';

let fetched: string[];
let revoked: string[];
let made = 0;

beforeEach(() => {
	fetched = [];
	revoked = [];
	made = 0;
	vi.stubGlobal(
		'fetch',
		vi.fn(async (url: string) => {
			fetched.push(url);
			return { ok: true, blob: async () => 'png' } as unknown as Response;
		})
	);
	URL.createObjectURL = () => `blob:${++made}`;
	URL.revokeObjectURL = (u: string) => void revoked.push(u);
	faxPictures.forget();
	revoked = [];
});

afterEach(() => vi.unstubAllGlobals());

describe('the pictures of the open fax', () => {
	test('a width is asked at the next width the server draws', () => {
		expect(stepFor(88)).toBe(160);
		expect(stepFor(320)).toBe(320);
		expect(stepFor(700)).toBe(1200);
		expect(stepFor(4000)).toBe(1728);
	});

	test('each page is fetched once, also when asked again or twice at once', async () => {
		await Promise.all([faxPictures.load('7', 1, 600), faxPictures.load('7', 1, 640)]);
		await faxPictures.load('7', 1, 500);
		expect(fetched).toHaveLength(1);
		expect(fetched[0]).toContain('/7/');
		expect(faxPictures.url('7', 1, 640)).toBe('blob:1');
		await faxPictures.load('7', 2, 640);
		expect(fetched).toHaveLength(2);
	});

	test('another fax lets go of the pictures of the one before', async () => {
		await faxPictures.load('7', 1, 640);
		await faxPictures.load('8', 1, 640);
		expect(revoked).toEqual(['blob:1']);
		expect(faxPictures.url('7', 1, 640)).toBeUndefined();
		expect(faxPictures.url('8', 1, 640)).toBe('blob:2');
	});

	test('forgetting while the fax stays open keeps its pictures; closing lets go of all', async () => {
		await faxPictures.load('7', 1, 640);
		faxPictures.forget('7');
		expect(faxPictures.url('7', 1, 640)).toBe('blob:1');
		faxPictures.forget();
		expect(revoked).toEqual(['blob:1']);
		expect(faxPictures.url('7', 1, 640)).toBeUndefined();
	});

	test('a picture that arrives after its fax closed is not kept', async () => {
		const going = faxPictures.load('7', 1, 640);
		faxPictures.forget();
		await going;
		expect(faxPictures.url('7', 1, 640)).toBeUndefined();
	});

	test('a fetch on its way stops when its fax goes', async () => {
		let signal: AbortSignal | undefined;
		vi.stubGlobal(
			'fetch',
			vi.fn((_url: string, init?: RequestInit) => {
				signal = init?.signal ?? undefined;
				return new Promise(() => undefined);
			})
		);
		void faxPictures.load('7', 1, 640);
		expect(signal?.aborted).toBe(false);
		faxPictures.forget();
		expect(signal?.aborted).toBe(true);
	});
});
