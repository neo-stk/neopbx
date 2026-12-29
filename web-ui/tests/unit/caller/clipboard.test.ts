// @vitest-environment node
/**
 * Smart paste on the dial pad (lib/caller/clipboard.ts): a number on the
 * clipboard is offered only when the page may read it without asking; a
 * click on Paste reads it and keeps only the number.
 */
import { afterEach, describe, expect, test, vi } from 'vitest';
import {
	canPaste,
	forgetHandled,
	markHandled,
	offeredNumber,
	readNumber,
	setSmartPaste,
	type ClipboardHost
} from '../../../src/lib/caller/clipboard.ts';

afterEach(() => {
	setSmartPaste(true);
	forgetHandled();
});

function host(text: string, state: string | 'throws'): ClipboardHost & { reads: () => number } {
	const readText = vi.fn(async () => text);
	return {
		clipboard: { readText },
		permissions: {
			query: async () => {
				if (state === 'throws') throw new TypeError('clipboard-read is not a permission here');
				return { state };
			}
		},
		reads: () => readText.mock.calls.length
	};
}

describe('smart paste', () => {
	test('a number on the clipboard is offered, written as one number', async () => {
		expect(await offeredNumber(host('+49 (0)30 231 25-000', 'granted'))).toBe('+493023125000');
		expect(await offeredNumber(host('tel:030-23125-417', 'granted'))).toBe('03023125417');
	});

	test('nothing is offered, and nothing read, while the browser would have to ask', async () => {
		for (const state of ['prompt', 'denied', 'throws']) {
			const h = host('030 23125 417', state);
			expect(await offeredNumber(h)).toBe('');
			expect(h.reads()).toBe(0);
		}
	});

	test('text that is no number is not offered', async () => {
		expect(await offeredNumber(host('Meeting at 3 with Lea', 'granted'))).toBe('');
		// A date or a single digit is written like a number, but is none to call
		for (const text of ['09.12.2026', '2026-12-09', '12/9/26', '1', '42'])
			expect(await offeredNumber(host(text, 'granted'))).toBe('');
		// The phone app's rules (#973): an extension or a sign-in code is not offered by itself
		for (const text of ['201', '482913']) expect(await offeredNumber(host(text, 'granted'))).toBe('');
	});

	test('Paste reads the clipboard on a click and keeps only the number', async () => {
		expect(await readNumber(host(' +49 30 23125 000 ', 'prompt'))).toBe('+493023125000');
		expect(await readNumber(host('no number here', 'prompt'))).toBeNull();
		expect(await canPaste({})).toBe(false);
		// Forbidden, or looked at already and no number there: Paste could do nothing
		expect(await canPaste(host('+49 30 23125 000', 'denied'))).toBe(false);
		expect(await canPaste(host('no number here', 'granted'))).toBe(false);
		expect(await canPaste(host('no number here', 'prompt'))).toBe(true);
		expect(await readNumber({})).toBeNull();
	});

	test('Smart paste off in Settings offers nothing and reads nothing (#973)', async () => {
		setSmartPaste(false);
		const h = host('030 23125 417', 'granted');
		expect(await offeredNumber(h)).toBe('');
		expect(h.reads()).toBe(0);
		setSmartPaste(true);
		expect(await offeredNumber(h)).toBe('03023125417');
	});

	test('a number called, pasted or typed over is not offered again (#973)', async () => {
		const h = host('030 23125 417', 'granted');
		expect(await offeredNumber(h)).toBe('03023125417');
		markHandled('03023125417');
		expect(await offeredNumber(h)).toBe('');
		// Another number on the clipboard is offered
		expect(await offeredNumber(host('030 23125 418', 'granted'))).toBe('03023125418');
	});
});
