// @vitest-environment node
import * as v from 'valibot';
import { describe, expect, test } from 'vitest';
import { MailSettings, OutboxPage } from '../../../src/lib/api/mail.ts';
import {
	checkAddress,
	checkPort,
	kindText,
	outboxStatus,
	toChange,
	toValues
} from '../../../src/lib/settings/tabs/mail.ts';
import { checkPublicUrl } from '../../../src/lib/settings/tabs/general.ts';
import { TABS, placeHref, tabAllowed } from '../../../src/lib/settings/tabs.ts';
import settings from '../../fixtures/mail/mail-settings.json';
import outbox from '../../fixtures/mail/outbox.json';

const saved = v.parse(MailSettings, settings.data);

describe('Settings › Mail values', () => {
	test('the answer fills the form, and a default port stays empty', () => {
		const values = toValues(saved);
		expect(values).toMatchObject({
			host: 'smtp.fernhill.example',
			port: '',
			security: 'starttls',
			username: 'telefonanlage',
			password: '',
			from_address: 'telefonanlage@fernhill.example',
			token_created: false,
			new_sign_in: true
		});
		expect(toValues({ ...saved, port: 2525 }).port).toBe('2525');
		expect(toValues(null)).toMatchObject({ host: '', security: 'starttls', new_sign_in: true });
	});

	test('a save sends the password only when one was typed', () => {
		const values = toValues(saved);
		expect(toChange(values)).not.toHaveProperty('password');
		expect(toChange({ ...values, password: 'new secret' }).password).toBe('new secret');
	});

	test('a save sends every setting, the port as a number and the switches as notices', () => {
		const change = toChange({
			...toValues(saved),
			host: ' smtp.example.com ',
			port: ' 465 ',
			security: 'tls'
		});
		expect(change).toEqual({
			host: 'smtp.example.com',
			port: 465,
			security: 'tls',
			username: 'telefonanlage',
			from_address: 'telefonanlage@fernhill.example',
			from_name: 'Fernhill IT',
			notices: {
				new_sign_in: true,
				password_changed: true,
				second_factor_changed: true,
				token_created: false
			}
		});
		expect(toChange({ ...toValues(saved), port: '' }).port).toBe(0);
	});

	test('a port and a sender address are checked before the server sees them', () => {
		expect(checkPort('')).toBe('');
		expect(checkPort('587')).toBe('');
		expect(checkPort('0')).toBe('settings.mail.port_invalid');
		expect(checkPort('70000')).toBe('settings.mail.port_invalid');
		expect(checkPort('5x')).toBe('settings.mail.port_invalid');
		expect(checkAddress('pbx@fernhill.example')).toBe('');
		expect(checkAddress('Fernhill <pbx@fernhill.example>')).toBe('settings.mail.address_invalid');
		expect(checkAddress('pbx')).toBe('settings.mail.address_invalid');
	});
});

describe('the outbox', () => {
	test('the recorded answer reads, and each status has its words and tone', () => {
		const page = v.parse(OutboxPage, outbox.data);
		expect(page.items.map((e) => outboxStatus(e))).toEqual([
			{ key: 'settings.mail.status_failed', tone: 'danger' },
			{ key: 'settings.mail.status_pending', tone: 'waiting' },
			{ key: 'settings.mail.status_sent', tone: 'good' }
		]);
	});

	test('a kind the page knows is named, another is shown as it is', () => {
		const t = (key: string) => `[${key}]`;
		expect(kindText('password_reset', t)).toBe('[settings.mail.kind_password_reset]');
		expect(kindText('voicemail', t)).toBe('voicemail');
	});
});

describe('the Mail tab and the console address', () => {
	test('Mail is a tab for server.config only', () => {
		expect(TABS).toContain('mail');
		expect(tabAllowed('mail', () => false)).toBe(false);
		expect(tabAllowed('mail', (p) => p === 'server.config')).toBe(true);
		expect(tabAllowed('mail', (p) => p === 'integration.view')).toBe(false);
		expect(placeHref('mail', 'mail-host')).toBe('/admin/settings/mail#mail-host');
	});

	test('the console address takes a scheme and a host, nothing after it', () => {
		expect(checkPublicUrl('')).toBe('');
		expect(checkPublicUrl('https://pbx.fernhill.example')).toBe('');
		expect(checkPublicUrl('https://pbx.fernhill.example:8443/')).toBe('');
		expect(checkPublicUrl('https://pbx.fernhill.example/console')).toBe('settings.public_url_invalid');
		expect(checkPublicUrl('ftp://pbx.fernhill.example')).toBe('settings.public_url_invalid');
		expect(checkPublicUrl('pbx.fernhill.example')).toBe('settings.public_url_invalid');
	});
});
