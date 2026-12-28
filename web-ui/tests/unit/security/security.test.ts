// @vitest-environment node
/**
 * The Security page without DOM: its tabs and addresses, the end of a new
 * entry, the check of what is typed, and the conversions between the
 * server's seconds and the page's minutes. The fixtures were recorded from
 * a seeded server and are read through the console's schemas.
 */
import * as v from 'valibot';
import { describe, expect, test } from 'vitest';
import {
	CallLimitsAnswer,
	PasswordPolicy,
	SecurityEntryPage,
	SecurityEventPage,
	SecurityFeedPage,
	SecuritySettings,
	SecurityStatus
} from '../../../src/lib/api/security.ts';
import {
	EVENT_KEY,
	SOURCE_KEY,
	automatic,
	entryStatus,
	eventTone,
	expiresAt,
	hasOwnLimits,
	looksLikeAddress,
	parseSecurityTab,
	requestLimitLow,
	securityHref,
	toCallLimits,
	toDepartmentLimits,
	toDepartmentValues,
	toLimitValues,
	toProtectionChange,
	toProtectionValues,
	sipBlockKey
} from '../../../src/lib/security/security.ts';
import addresses from '../../fixtures/security/addresses.json';
import callLimits from '../../fixtures/security/call-limits.json';
import events from '../../fixtures/security/events.json';
import feeds from '../../fixtures/security/feeds.json';
import policy from '../../fixtures/security/password-policy.json';
import settings from '../../fixtures/security/settings.json';
import status from '../../fixtures/security/status.json';

describe('the recorded answers', () => {
	test('read through the console schemas', () => {
		expect(() => v.parse(SecurityStatus, status.data)).not.toThrow();
		expect(v.parse(SecurityEntryPage, addresses.data).items.length).toBeGreaterThan(3);
		expect(() => v.parse(SecuritySettings, settings.data)).not.toThrow();
		expect(v.parse(SecurityEventPage, events.data).items[0]!.kind).toBe('blocked');
		expect(v.parse(SecurityFeedPage, feeds.data).items[0]!.enabled).toBe(false);
		expect(() => v.parse(PasswordPolicy, policy.data)).not.toThrow();
		expect(v.parse(CallLimitsAnswer, callLimits.data).departments.length).toBe(4);
	});
});

describe('the tabs', () => {
	test('read ?tab=, and a setting in the address picks its tab', () => {
		expect(parseSecurityTab(null)).toBe('addresses');
		expect(parseSecurityTab('Feeds')).toBe('feeds');
		expect(parseSecurityTab('nonsense')).toBe('addresses');
		expect(parseSecurityTab(null, '#sip-block')).toBe('protection');
		expect(parseSecurityTab(null, '#min-length')).toBe('passwords');
		expect(parseSecurityTab(null, '#allowed-countries')).toBe('limits');
		expect(parseSecurityTab('events', '#min-length')).toBe('events');
	});

	test('have addresses without a tab for the first', () => {
		expect(securityHref('addresses')).toBe('/admin/settings/security/protection');
		expect(securityHref('limits')).toBe('/admin/settings/security/protection?tab=limits');
	});
});

describe('entries and events', () => {
	test('say what an entry does with the tone that fits', () => {
		expect(entryStatus({ action: 'block' })).toEqual({ tone: 'danger', key: 'security.status_blocked' });
		expect(entryStatus({ action: 'allow' })).toEqual({ tone: 'good', key: 'security.status_allowed' });
	});

	test('know which sources are the automatic protection', () => {
		expect(automatic('sip_password')).toBe(true);
		expect(automatic('web_sign_in')).toBe(true);
		expect(automatic('manual')).toBe(false);
		expect(automatic('local')).toBe(false);
		for (const e of v.parse(SecurityEntryPage, addresses.data).items)
			expect(SOURCE_KEY[e.source]).toBeTruthy();
	});

	test('give every event kind a word and a tone', () => {
		for (const e of v.parse(SecurityEventPage, events.data).items) {
			expect(EVENT_KEY[e.kind]).toMatch(/^security\.kind\./);
		}
		expect(eventTone('blocked')).toBe('danger');
		expect(eventTone('spared')).toBe('warning');
		expect(eventTone('expired')).toBe('neutral');
	});
});

describe('a new entry', () => {
	const now = Date.UTC(2026, 11, 5, 10, 0, 0);

	test('ends never, or after the chosen time in UTC with milliseconds', () => {
		expect(expiresAt('never', now)).toBeNull();
		expect(expiresAt('hour', now)).toBe('2026-12-05T11:00:00.000Z');
		expect(expiresAt('day', now)).toBe('2026-12-06T10:00:00.000Z');
		expect(expiresAt('week', now)).toBe('2026-12-12T10:00:00.000Z');
		expect(expiresAt('month', now)).toBe('2027-01-04T10:00:00.000Z');
	});

	test('takes addresses, networks and ranges and refuses names', () => {
		for (const ok of ['203.0.113.7', ' 203.0.113.0/24 ', '2001:db8::/48', '203.0.113.10-203.0.113.20', '::1'])
			expect(looksLikeAddress(ok), ok).toBe(true);
		for (const bad of ['', 'pbx.example.com', '203.0.113.7/', 'a-b-c', '203.0.113.0/24/8'])
			expect(looksLikeAddress(bad), bad).toBe(false);
	});
});

describe('the automatic blocks', () => {
	test('show minutes and send seconds for what changed only', () => {
		const values = toProtectionValues(v.parse(SecuritySettings, settings.data));
		expect(values.sip_window_minutes).toBe(10);
		expect(values.sip_block_minutes).toBe(1440);
		const change = toProtectionChange(
			{ ...values, sip_block_minutes: 30, web_failures: 7, notify_to: [' it@fernhill.example ', ''] },
			['sip_block_minutes', 'web_failures', 'notify_to']
		);
		expect(change).toEqual({ sip_block_seconds: 1800, web_failures: 7, notify_to: ['it@fernhill.example'] });
	});

	test('send the limits of SIP requests as they are', () => {
		expect(
			toProtectionChange({ ...toProtectionValues(null), sip_phone_requests_per_second: 0 }, [
				'sip_phone_requests_per_second',
				'sip_address_requests_per_second'
			])
		).toEqual({ sip_phone_requests_per_second: 0, sip_address_requests_per_second: 100 });
	});

	test('take no limit of SIP requests between off and what an office needs', () => {
		const low = (n: number) => [
			requestLimitLow('sip_phone_requests_per_second', n),
			requestLimitLow('sip_address_requests_per_second', n)
		];
		expect([0, 1, 9, 10, 19, 20].map(low)).toEqual([
			[false, false],
			[true, true],
			[true, true],
			[false, true],
			[false, true],
			[false, false]
		]);
	});

	test('send a number below 0 as it is, for the server to refuse', () => {
		expect(
			toProtectionChange({ ...toProtectionValues(null), sip_password_failures: -3 }, [
				'sip_password_failures'
			])
		).toEqual({
			sip_password_failures: -3
		});
	});
});

describe('the call limits', () => {
	const answer = v.parse(CallLimitsAnswer, callLimits.data);

	test('show the longest call in minutes and send the whole limits back', () => {
		const values = toLimitValues(answer.server);
		expect(values.max_call_minutes).toBe(180);
		expect(toCallLimits({ ...values, allowed_countries: ['43', '31'], max_call_minutes: 90 })).toEqual({
			...answer.server,
			allowed_countries: ['31', '43'],
			max_call_seconds: 5400
		});
	});

	test('only a typed 0 becomes 0, which is no limit', () => {
		const values = toLimitValues(answer.server);
		expect(toCallLimits({ ...values, max_outbound_calls: -2, daily_mobile_minutes: 0.3 })).toMatchObject({
			max_outbound_calls: -2,
			daily_mobile_minutes: 1
		});
		const own = toDepartmentValues(answer.departments[0]!.own);
		expect(toDepartmentLimits({ ...own, max_call_minutes: -1, daily_mobile_minutes: 0 })).toMatchObject({
			max_call_seconds: -60,
			daily_mobile_minutes: 0
		});
	});

	test("keep a department's values apart from the server's", () => {
		const sales = answer.departments.find((d) => d.department_name === 'Sales')!;
		const others = answer.departments.filter((d) => d.department_name !== 'Sales');
		expect(hasOwnLimits(sales.own)).toBe(true);
		for (const d of others) expect(hasOwnLimits(d.own)).toBe(false);
		const values = toDepartmentValues(sales.own);
		expect(values.max_outbound_calls).toBe(2);
		expect(values.allowed_countries).toBeNull();
		expect(toDepartmentLimits({ ...values, max_call_minutes: 15 })).toEqual({
			allowed_countries: null,
			max_outbound_calls: 2,
			max_call_seconds: 900,
			max_internal_call_seconds: null,
			daily_national_minutes: null,
			daily_mobile_minutes: 60,
			daily_international_minutes: null
		});
		expect(sales.effective.max_outbound_calls).toBe(2);
	});
});

test('the security page says whether the firewall drops blocked SIP addresses or Asterisk rejects them, and why', () => {
	expect(sipBlockKey({ mode: 'firewall', reason: '' })).toBe('security.sip_block_firewall');
	expect(sipBlockKey({ mode: 'module', reason: '' })).toBe('security.sip_block_module');
	expect(sipBlockKey({ mode: 'acl', reason: 'no_permission' })).toBe('security.sip_block_acl_no_permission');
	expect(sipBlockKey({ mode: 'acl', reason: 'no_helper' })).toBe('security.sip_block_acl_no_helper');
	expect(sipBlockKey({ mode: 'acl', reason: 'helper_gone' })).toBe('security.sip_block_acl_helper_gone');
	expect(sipBlockKey({ mode: 'acl', reason: 'no_nft' })).toBe('security.sip_block_acl_no_nft');
	expect(sipBlockKey({ mode: 'acl', reason: 'failed' })).toBe('security.sip_block_acl_failed');
	expect(sipBlockKey({ mode: 'acl', reason: 'off' })).toBe('security.sip_block_acl_off');
});
