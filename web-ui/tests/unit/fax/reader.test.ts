/**
 * The reader asks for a fax's page pictures only once its document is
 * there: a fax coming in counts pages before the server wrote it, and a
 * picture asked then is refused with 404.
 */
import { render } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import type { Fax } from '../../../src/lib/api/fax.ts';
import FaxReader from '../../../src/lib/fax/FaxReader.svelte';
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

test('asks for no page of a fax still coming in, and for its pages once it is there', async () => {
	const coming = render(FaxReader, { fax: fax({}), side: true });
	await new Promise((r) => setTimeout(r, 50));
	expect(fetched.filter((u) => u.includes('/pages/'))).toEqual([]);
	coming.unmount();

	render(FaxReader, { fax: fax({ status: 'received', has_document: true }), side: true });
	await vi.waitFor(() => expect(fetched.some((u) => u.includes('/api/faxes/16/pages/1'))).toBe(true));
});
