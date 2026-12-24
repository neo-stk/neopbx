// @vitest-environment node
import { describe, expect, it } from 'vitest';
import { LIMITS, MAX_LIMIT, limitOf } from '#lib/settings/tabs/call-flow-limits.ts';

describe('call flow limits', () => {
	it('takes whole numbers from 1 to the largest the server takes', () => {
		expect(limitOf('1')).toBe(1);
		expect(limitOf(' 20 ')).toBe(20);
		expect(limitOf(String(MAX_LIMIT))).toBe(MAX_LIMIT);
	});

	it('refuses what the server would refuse', () => {
		for (const bad of ['', '0', '-1', '1.5', '2e3', 'ten', String(MAX_LIMIT + 1)])
			expect(limitOf(bad)).toBeNull();
	});

	it('lists the five limits once each, with a default in range', () => {
		expect(LIMITS.map((l) => l.key).sort()).toEqual([
			'mails_per_flow_hour',
			'mails_per_recipient_day',
			'posts_per_flow_hour',
			'sms_per_flow_hour',
			'sms_per_recipient_day'
		]);
		for (const l of LIMITS) expect(limitOf(String(l.default))).toBe(l.default);
	});
});
