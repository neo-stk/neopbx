// @vitest-environment node
import * as v from 'valibot';
import { describe, expect, test } from 'vitest';
import { AccountSettings } from '../../../src/lib/api/accountSettings.ts';
import { toSettings, toValues } from '../../../src/lib/settings/tabs/signin.ts';
import { TABS, parseTab, placeHref, tabDescKey, tabSearch } from '../../../src/lib/settings/tabs.ts';
import fixture from '../../fixtures/accounts/account-settings.json';

const saved = v.parse(AccountSettings, fixture.data);

describe('Settings › Sign-in values', () => {
	test('the server keeps seconds, the page shows minutes, hours and days', () => {
		expect(toValues(saved)).toEqual({
			idle_minutes: 30,
			max_age_hours: 12,
			remember_days: 30,
			sessions_per_account: 10,
			login_max_failures: 10,
			lockout_minutes: 15,
			address_max_failures: 30,
			require_second_factor: false,
			passkey_sign_in: true,
			pictures_from_sign_in: true,
			console_allow_from: []
		});
	});

	test('the pictures switch goes back only when it changed', () => {
		const values = { ...toValues(saved), pictures_from_sign_in: false };
		expect(toSettings(values, ['pictures_from_sign_in'])).toEqual({ pictures_from_sign_in: false });
		expect(toSettings(values, ['passkey_sign_in'])).not.toHaveProperty('pictures_from_sign_in');
	});

	test('the passkey sign-in goes back only when it changed', () => {
		const values = { ...toValues(saved), passkey_sign_in: false };
		expect(toSettings(values, ['passkey_sign_in'])).toEqual({ passkey_sign_in: false });
		expect(toSettings(values, ['idle_minutes'])).not.toHaveProperty('passkey_sign_in');
	});

	test('only the changed fields go back, in seconds', () => {
		const values = { ...toValues(saved), idle_minutes: 45, lockout_minutes: 5, remember_days: 7 };
		expect(toSettings(values, ['idle_minutes', 'lockout_minutes'])).toEqual({
			session_idle_seconds: 2700,
			login_lockout_seconds: 300
		});
		expect(toSettings(values, ['remember_days'])).toEqual({ remember_me_seconds: 604800 });
	});

	test('the allow list goes back without blank entries', () => {
		const values = { ...toValues(saved), console_allow_from: [' 192.0.2.0/24 ', '', '2001:db8::1'] };
		expect(toSettings(values, ['console_allow_from'])).toEqual({
			console_allow_from: ['192.0.2.0/24', '2001:db8::1']
		});
	});
});

describe('the Sign-in tab of Settings', () => {
	test('is a tab with its own address and sentence', () => {
		expect(TABS).toContain('signin');
		expect(parseTab('SignIn')).toBe('signin');
		expect(tabSearch('signin')).toBe('?tab=signin');
		expect(placeHref('signin', 'require-second-factor')).toBe(
			'/admin/settings/security#require-second-factor'
		);
		expect(tabDescKey('signin')).toBe('settings.page.signin_desc');
		expect(tabSearch('general')).toBe('');
	});
});
