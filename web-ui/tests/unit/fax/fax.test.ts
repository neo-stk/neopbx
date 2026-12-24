// @vitest-environment node
/**
 * Words of faxes and boxes (src/lib/fax/fax.ts) and the fax settings as
 * the settings page edits them. The list, the reader, the progress and
 * the sender are the web caller's shared parts, tested in
 * tests/unit/caller.
 */
import { describe, expect, test } from 'vitest';
import { boxGroups, errorKey, mailList } from '../../../src/lib/fax/fax.ts';
import type { FaxMailSettings, FaxSettings } from '../../../src/lib/api/fax.ts';
import {
	ADVANCED_FIELDS,
	badDomain,
	domainList,
	faxChange,
	faxValues,
	mailChange,
	mailNeedsPassword,
	notDefault
} from '../../../src/lib/settings/tabs/fax-values.ts';

describe('words of faxes and boxes', () => {
	test('error codes have their own text, unknown ones the general one', () => {
		expect(errorKey('')).toBe('');
		expect(errorKey('busy')).toBe('fax.error.busy');
		expect(errorKey('something_new')).toBe('fax.error.failed');
	});

	test('mail addresses split on lines, commas and semicolons', () => {
		expect(mailList(' a@example.com\nb@example.com, c@example.com;;\n')).toEqual([
			'a@example.com',
			'b@example.com',
			'c@example.com'
		]);
	});
});

describe('the order of boxes in lists and pickers', () => {
	const box = (id: string, kind: 'user' | 'department' | 'shared', name: string) => ({ id, kind, name });
	// A server of 200 people: their own boxes would bury the few others
	const people = Array.from({ length: 200 }, (_, i) => box(`u${i}`, 'user', `Person ${i}`));
	// As GET /api/fax/boxes answers them: departments, teams, people, each by name
	const boxes = [
		box('d1', 'department', 'Accounting'),
		box('d2', 'department', 'Sales'),
		box('s1', 'shared', 'Invoices'),
		...people,
		box('u-tina', 'user', 'Tina Müller')
	];
	const ids = (bs: { id: string }[]) => bs.map((b) => b.id);

	test('department boxes, then team boxes; the people apart', () => {
		const g = boxGroups(boxes);
		expect(ids(g.shared)).toEqual(['d1', 'd2', 's1']);
		expect(g.people).toHaveLength(201);
	});

	test("the box in use comes first, a person's too", () => {
		expect(ids(boxGroups(boxes, '', 'u-tina').shared)).toEqual(['u-tina', 'd1', 'd2', 's1']);
		expect(ids(boxGroups(boxes, '', 'u-tina').people)).not.toContain('u-tina');
	});

	test("keeps the server's order of names, also for names outside ASCII (#1556)", () => {
		// The server puts Zentrale before Ärger (#1515); the browser's locale order would not
		const g = boxGroups([
			box('d1', 'department', 'Zentrale'),
			box('d2', 'department', 'Ärger'),
			box('s1', 'shared', 'Zoll'),
			box('s2', 'shared', 'Éditions')
		]);
		expect(ids(g.shared)).toEqual(['d1', 'd2', 's1', 's2']);
	});

	test("a person's name finds their box, without accents or case", () => {
		const g = boxGroups(boxes, 'tina mull');
		expect(ids(g.people)).toEqual(['u-tina']);
		expect(g.shared).toEqual([]);
		expect(ids(boxGroups(boxes, 'SAL').shared)).toEqual(['d2']);
	});
});

describe('the fax settings', () => {
	test('forwarding: any address by default, its domains as typed, its limits under Advanced', () => {
		const v = faxValues(null);
		expect([v.forward, v.forward_domains, v.forward_addresses, v.forwards_per_hour]).toEqual([
			'any',
			'',
			5,
			20
		]);
		const typed = {
			...v,
			forward: 'domains' as const,
			forward_domains: ' Fernhill-IT.de\n@example.com, example.com\n\n'
		};
		expect(faxChange(typed, ['forward', 'forward_domains'])).toEqual({
			forward: 'domains',
			forward_domains: ['fernhill-it.de', 'example.com']
		});
		expect(
			faxValues({ forward: 'domains', forward_domains: ['a.de', 'b.de'] } as FaxSettings).forward_domains
		).toBe('a.de\nb.de');
		expect(notDefault({ ...v, forwards_per_hour: 50 }, ADVANCED_FIELDS)).toEqual(['forwards_per_hour']);
		expect(ADVANCED_FIELDS).not.toContain('forward');
	});

	test('a domain list names its first entry that is no domain, as the server checks it', () => {
		expect(domainList('a.de b.de;a.de')).toEqual(['a.de', 'b.de']);
		expect(badDomain('fernhill-it.de\nmail.example.com')).toBe('');
		expect(badDomain('fernhill-it.de\nlocalhost')).toBe('localhost');
		expect(badDomain('-bad.de')).toBe('-bad.de');
		expect(badDomain('bad-.de')).toBe('bad-.de');
		expect(badDomain('a..de')).toBe('a..de');
		expect(badDomain('ex_ample.com')).toBe('ex_ample.com');
	});

	test('values show the largest file in MB and give it back in bytes', () => {
		const v = faxValues(null);
		expect(v.max_upload_mb).toBe(20);
		expect(v.resolution).toBe('fine');
		expect(faxChange({ ...v, max_upload_mb: 5, attempts: 4 }, ['max_upload_mb', 'attempts'])).toEqual({
			max_upload_bytes: 5_000_000,
			attempts: 4
		});
	});
});

describe('the settings of mail to fax', () => {
	const saved: FaxMailSettings = {
		enabled: true,
		host: 'imap.example.com',
		port: 993,
		security: 'tls',
		username: 'fax@example.com',
		password_set: true,
		folder: 'INBOX',
		address: 'fax@example.com',
		number_in: 'address',
		authserv_id: 'mx.example.com',
		secrets: true,
		cover: true,
		max_per_hour: 20,
		poll_seconds: 60,
		delete: true,
		last_poll_at: null,
		last_error: ''
	};

	test('each PATCH gets only its own fields', () => {
		const v = { ...faxValues(null, saved), attempts: 4, mail_max_per_hour: 9, mail_enabled: false };
		const fields = ['attempts', 'mail_max_per_hour', 'mail_enabled'] as const;
		expect(faxChange(v, fields)).toEqual({ attempts: 4 });
		expect(mailChange(v, fields)).toEqual({ max_per_hour: 9, enabled: false });
	});

	test('an empty password keeps the stored one', () => {
		const v = faxValues(null, saved);
		expect(v.mail_password).toBe('');
		expect(mailChange(v, ['mail_password'])).toEqual({});
		expect(mailChange({ ...v, mail_password: 'new-one' }, ['mail_password'])).toEqual({
			password: 'new-one'
		});
	});

	test('a new server needs the password again', () => {
		const v = faxValues(null, saved);
		expect(mailNeedsPassword(v, saved)).toBe(false);
		expect(mailNeedsPassword({ ...v, mail_host: 'imap.example.net' }, saved)).toBe(true);
		expect(mailNeedsPassword({ ...v, mail_username: 'other@example.com' }, saved)).toBe(true);
		expect(mailNeedsPassword({ ...v, mail_port: 143 }, saved)).toBe(true);
		expect(mailNeedsPassword({ ...v, mail_host: 'imap.example.net', mail_password: 'typed' }, saved)).toBe(
			false
		);
		expect(
			mailNeedsPassword({ ...v, mail_host: 'imap.example.net' }, { ...saved, password_set: false })
		).toBe(false);
	});
});
