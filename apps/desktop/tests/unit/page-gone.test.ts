import { beforeEach, describe, expect, it, vi } from 'vitest';
import { AGAIN_AFTER_MS, PageGone } from '../../src/page-gone.ts';

describe('a page whose process ended by itself', () => {
	const forget = vi.fn();
	const load = vi.fn();
	let unwanted: boolean;
	let now: number;
	let page: PageGone;

	beforeEach(() => {
		forget.mockClear();
		load.mockClear();
		unwanted = false;
		now = 0;
		page = new PageGone({ forget, load, unwanted: () => unwanted, now: () => now });
	});

	it('loses its last report and is loaded again, once a minute at most', () => {
		page.gone();
		expect([forget.mock.calls.length, load.mock.calls.length]).toEqual([1, 1]);
		now = AGAIN_AFTER_MS - 1;
		page.gone();
		expect([forget.mock.calls.length, load.mock.calls.length]).toEqual([2, 1]);
		now = AGAIN_AFTER_MS;
		page.gone();
		expect(load).toHaveBeenCalledTimes(2);
	});

	it('only loses its report while the app quits or shows its unreachable page', () => {
		unwanted = true;
		page.gone();
		expect(forget).toHaveBeenCalledOnce();
		expect(load).not.toHaveBeenCalled();
	});
});
