// @vitest-environment node
/**
 * Fax calls in the console's call views (src/lib/fax/calls.ts): the word,
 * the box and direction, how far the fax got, and that a fax call keeps
 * only End.
 */
import { describe, expect, test } from 'vitest';
import type { CallFax } from '../../../src/lib/api/calls.ts';
import {
	faxCallAllows,
	faxCallBox,
	faxCallLine,
	faxCallProgress,
	isFaxCall
} from '../../../src/lib/fax/calls.ts';

const T = (key: string, vars?: Record<string, string>) =>
	vars
		? `${key}(${Object.entries(vars)
				.map(([k, v]) => `${k}=${v}`)
				.join(',')})`
		: key;

function fax(over: Partial<CallFax> = {}): CallFax {
	return {
		box_id: '3',
		direction: 'out',
		stage: 'connected',
		page: 0,
		pages_done: 0,
		page_count: 7,
		rate_bps: 14400,
		t38: true,
		page_elapsed_ms: 0,
		page_estimate_ms: 0,
		left_ms: 0,
		...over
	};
}

describe('fax calls', () => {
	test('a call is a fax call by its kind', () => {
		expect(isFaxCall({ kind: 'fax' })).toBe(true);
		expect(isFaxCall({ kind: 'voice' })).toBe(false);
		expect(isFaxCall({})).toBe(false);
	});

	test('names the box and the direction, or the direction alone', () => {
		expect(faxCallBox('in', 'Office fax', T)).toBe('fax.call_into(box=Office fax)');
		expect(faxCallBox('inbound', 'Office fax', T)).toBe('fax.call_into(box=Office fax)');
		expect(faxCallBox('out', 'Invoices', T)).toBe('fax.call_from(box=Invoices)');
		expect(faxCallBox('in', '', T)).toBe('fax.call_in');
		expect(faxCallBox('outbound', '', T)).toBe('fax.call_out');
	});

	test('says how far a running fax got', () => {
		expect(faxCallProgress(fax({ stage: 'dialling' }), T)).toBe('fax.stage.dialling');
		expect(faxCallProgress(fax(), T)).toBe('fax.stage.connected');
		expect(faxCallProgress(fax({ page: 3 }), T)).toBe('fax.progress.page_of(page=3,pages=7)');
		// A received fax does not know its page count
		expect(faxCallProgress(fax({ direction: 'in', page: 2, page_count: 0 }), T)).toBe(
			'fax.progress.page(page=2)'
		);
		expect(faxCallProgress(fax({ stage: 'ended', page: 7 }), T)).toBe('');
		expect(faxCallProgress(null, T)).toBe('');
	});

	test('the live board line joins the box and the progress', () => {
		expect(faxCallLine(fax({ page: 2 }), 'Office fax', T)).toBe(
			'fax.call_from(box=Office fax), fax.progress.page_of(page=2,pages=7)'
		);
		expect(faxCallLine(null, '', T)).toBe('fax.call_fax');
	});

	test('a fax call keeps only End', () => {
		for (const a of ['transfer', 'park', 'listen', 'pickup', 'hold', 'record'] as const) {
			expect(faxCallAllows({ kind: 'fax' }, a)).toBe(false);
			expect(faxCallAllows({ kind: 'voice' }, a)).toBe(true);
		}
		expect(faxCallAllows({ kind: 'fax' }, 'end')).toBe(true);
	});
});
