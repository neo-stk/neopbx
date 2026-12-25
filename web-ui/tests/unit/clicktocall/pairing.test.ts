// @vitest-environment node
import { describe, expect, it } from 'vitest';
import type { Token } from '#lib/api/tokens.ts';
import { browserName, isWholeCode, pairedBrowsers, typedCode } from '#lib/clicktocall/pairing.ts';

const token = (over: Partial<Token>): Token => ({
	id: 'abc',
	name: 'Click to call: Firefox (Linux)',
	user_id: '6',
	username: 'e2e_user',
	full: false,
	permissions: [],
	read_only: false,
	purpose: 'click_to_call',
	created_at: '2026-12-01T09:00:00.000Z',
	expires_at: '2027-12-01T09:00:00.000Z',
	last_used_at: null,
	last_used_ip: '',
	revoked_at: null,
	...over
});

describe('the code people type', () => {
	it('becomes capitals with a dash after the fourth letter', () => {
		expect(typedCode('wdjb')).toBe('WDJB');
		expect(typedCode('wdjbm')).toBe('WDJB-M');
		expect(typedCode('wdjb mjht')).toBe('WDJB-MJHT');
		expect(typedCode('WDJB-MJHT-XX')).toBe('WDJB-MJHT');
	});

	it('drops what is not in the code alphabet', () => {
		expect(typedCode('a1e-WDJB')).toBe('WDJB');
	});

	it('is whole with eight letters only', () => {
		expect(isWholeCode('WDJB-MJHT')).toBe(true);
		expect(isWholeCode('WDJB-MJH')).toBe(false);
		expect(isWholeCode('WDJBMJHT')).toBe(false);
	});
});

describe('paired browsers', () => {
	it('are the working tokens made for click to call', () => {
		const now = Date.parse('2026-12-06T09:00:00.000Z');
		const list = [
			token({ id: 'a' }),
			token({ id: 'b', purpose: '', name: 'Script' }),
			token({ id: 'c', revoked_at: '2026-12-02T09:00:00.000Z' }),
			token({ id: 'd', expires_at: '2026-12-05T09:00:00.000Z' })
		];
		expect(pairedBrowsers(list, now).map((t) => t.id)).toEqual(['a']);
	});

	it('are named by the browser', () => {
		expect(browserName(token({}))).toBe('Firefox (Linux)');
		expect(browserName(token({ name: 'Edge' }))).toBe('Edge');
	});
});
