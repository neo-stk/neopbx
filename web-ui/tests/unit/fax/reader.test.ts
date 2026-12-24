/**
 * The reader asks only for pages that are there: of a fax coming in the
 * ones that arrived whole, never the one on its way, and all of them once
 * its document is written. While a fax goes out its strip says which pages
 * are over and which one goes.
 */
import { render } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import type { Fax } from '../../../src/lib/api/fax.ts';
import FaxReader from '../../../src/lib/fax/FaxReader.svelte';
import { FaxStore } from '../../../src/lib/fax/store.svelte.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';

type Strings = Parameters<typeof setStrings>[2];

const fetched: string[] = [];

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
	fetched.length = 0;
	// jsdom has no layout: every element is in view and keeps its size
	Object.defineProperty(HTMLElement.prototype, 'clientWidth', { configurable: true, get: () => 600 });
	vi.stubGlobal(
		'ResizeObserver',
		class {
			observe() {}
			unobserve() {}
			disconnect() {}
		}
	);
	vi.stubGlobal(
		'IntersectionObserver',
		class {
			constructor(private readonly cb: (e: { isIntersecting: boolean; target: Element }[]) => void) {}
			observe(target: Element) {
				this.cb([{ isIntersecting: true, target }]);
			}
			unobserve() {}
			disconnect() {}
		}
	);
	vi.stubGlobal(
		'fetch',
		vi.fn(async (url: string) => {
			fetched.push(String(url));
			return new Response(new Blob(['x'], { type: 'image/png' }));
		})
	);
});

afterEach(() => {
	vi.unstubAllGlobals();
	delete (HTMLElement.prototype as { clientWidth?: number }).clientWidth;
});

function fax(over: Partial<Fax>): Fax {
	return {
		id: '16',
		box_id: '1',
		box_name: 'Office fax',
		department_id: '1',
		direction: 'in',
		status: 'receiving',
		remote_number: '+493023125991',
		remote_name: '',
		remote_station_id: '',
		subject: '',
		pages: 2,
		rate_bps: 14400,
		ecm: true,
		t38: true,
		error: '',
		detail: '',
		call_id: '',
		file_bytes: 0,
		has_document: false,
		cover: false,
		attempts: 0,
		max_attempts: 1,
		next_attempt_at: null,
		sent_by: null,
		read_at: null,
		created_at: '2026-12-12T10:00:00.000Z',
		started_at: null,
		finished_at: null,
		...over
	};
}

const store = new FaxStore({ mine: true });
const asked = (page: number) => fetched.some((u) => u.includes(`/api/faxes/16/pages/${page}?`));

test('asks for the pages of a fax coming in that arrived, and for all once it is there', async () => {
	const running = { stage: 'receiving' as const, page_estimate_ms: 40_000 };
	const none = render(FaxReader, {
		fax: fax({ ...running, pages: 0, pages_done: 0, page: 1 }),
		store,
		side: true
	});
	await new Promise((r) => setTimeout(r, 50));
	expect(fetched.filter((u) => u.includes('/pages/'))).toEqual([]);
	none.unmount();

	const coming = render(FaxReader, {
		fax: fax({ ...running, pages: 2, pages_done: 2, page: 3 }),
		store,
		side: true
	});
	await vi.waitFor(() => expect(asked(1) && asked(2)).toBe(true));
	// The third is on its way: its paper stands in the strip, nobody asks for it
	expect(coming.container.querySelector('.strip .coming .n')?.textContent).toBe('3');
	expect(coming.container.querySelectorAll('.strip button')).toHaveLength(2);
	expect(asked(3)).toBe(false);
	coming.unmount();

	const there = render(FaxReader, {
		fax: fax({ status: 'received', stage: 'done', pages: 3, pages_done: 3, has_document: true }),
		store,
		side: true
	});
	await vi.waitFor(() => expect(asked(3)).toBe(true));
	expect(there.container.querySelector('.coming')).toBeNull();
});

test('says which pages of a fax going out are over, and moves with the one going', () => {
	const out = fax({
		direction: 'out',
		status: 'sending',
		stage: 'sending',
		pages: 4,
		pages_done: 2,
		page: 3,
		page_elapsed_ms: 10_000,
		page_estimate_ms: 40_000,
		has_document: true
	});
	const { container } = render(FaxReader, { fax: out, store, side: true });
	const pages = [...container.querySelectorAll('.strip button')];
	expect(pages.map((p) => p.getAttribute('aria-label'))).toEqual([
		'Page 1, Done',
		'Page 2, Done',
		'Page 3',
		'Page 4'
	]);
	const bars = pages.map((p) => p.querySelector<HTMLElement>('.np-fax-meter > span')?.style.inlineSize ?? '');
	expect(bars.map((b) => Math.round(parseFloat(b)) || 0)).toEqual([0, 0, 25, 0]);
});
