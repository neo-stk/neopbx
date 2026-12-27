// @vitest-environment node
/**
 * The extension pages' logic without DOM: the list's view in the address,
 * the CSV export in 3CX's layout, the softphone QR text, "Add several", the
 * preview of a bulk change and which accounts an extension may link to.
 */
import { describe, expect, test } from 'vitest';
import type { Extension } from '../../../src/lib/api/extensions.ts';
import type { User } from '../../../src/lib/api/users.ts';
import { byEmail, linkable } from '../../../src/lib/extensions/accounts.ts';
import { itemsToMake, previewRows } from '../../../src/lib/extensions/bulk.ts';
import { EXPORT_COLUMNS, extensionsCsv, splitName, toCsv } from '../../../src/lib/extensions/csv.ts';
import { defaultTransport, softphoneKind, transportsFor } from '../../../src/lib/extensions/labels.ts';
import { serverAddress, severalItems, softphoneUri } from '../../../src/lib/extensions/sip.ts';
import {
	extensionQuery,
	extensionViewFromParams,
	extensionViewSearch,
	filtered,
	planViewFromParams,
	planViewSearch
} from '../../../src/lib/extensions/view.ts';

/** Written rows, for files whose cells hold no comma or line end */
const lines = (csv: string) =>
	csv
		.trimEnd()
		.split('\r\n')
		.map((l) => l.split(',').map((c) => c.replace(/^"(.*)"$/, '$1').replaceAll('""', '"')));

const params = (s: string) => new URLSearchParams(s);

const ext = (over: Partial<Extension>): Extension => ({
	id: '1',
	number: '200',
	department_id: '1',
	account_id: null,
	account_name: '',
	name: 'Clara Fernhill',
	enabled: true,
	outbound_caller_id: '',
	emergency_caller_id: '',
	outbound_calls: 'all',
	hide_in_phonebook: false,
	recording_mail: false,
	recording_transcripts: 'server',
	voicemail_transcripts: 'server',
	prompt_set_id: '',
	show_number: 'department',
	forwarded_caller: 'server',
	ring_seconds: 0,
	devices: 0,
	created_at: '2026-12-05T09:00:00.000Z',
	updated_at: '2026-12-05T09:00:00.000Z',
	...over
});

describe('the extension list in the address', () => {
	test('reads every filter and leaves out what does not read', () => {
		expect(extensionViewFromParams(params('q=%20Lea%20&department=3&status=off&link=none&page=2'))).toEqual({
			q: 'Lea',
			department: '3',
			status: 'off',
			link: 'none',
			page: 2
		});
		expect(extensionViewFromParams(params('department=x&status=maybe&link=all&page=-1'))).toEqual({
			q: '',
			department: '',
			status: '',
			link: '',
			page: 1
		});
	});

	test('writes only what is not the default and turns it into the server query', () => {
		const v = { q: '20', department: '', status: 'on' as const, link: 'person' as const, page: 3 };
		expect(extensionViewSearch(v)).toBe('?q=20&status=on&link=person&page=3');
		expect(extensionViewSearch({ ...v, q: '', status: '', link: '', page: 1 })).toBe('');
		expect(filtered(v)).toBe(true);
		expect(filtered({ ...v, q: '', status: '', link: '' })).toBe(false);
		expect(extensionQuery(v, 50)).toEqual({
			q: '20',
			department_id: '',
			enabled: 'true',
			linked: 'true',
			limit: 50,
			offset: 100
		});
		expect(extensionQuery({ ...v, status: 'off', link: 'none', page: 1 }, 50)).toMatchObject({
			enabled: 'false',
			linked: 'false',
			offset: 0
		});
	});

	test('the number plan keeps its department, search and page', () => {
		const v = planViewFromParams(params('department=2&q=30&page=4'));
		expect(v).toEqual({ department: '2', q: '30', page: 4 });
		expect(planViewSearch(v)).toBe('?department=2&q=30&page=4');
		expect(planViewSearch({ department: '', q: '', page: 1 })).toBe('');
	});
});

describe('CSV in 3CX layout', () => {
	test('writes fields that need quotes with them', () => {
		const rows = [
			['Number', 'FirstName'],
			['200', 'Fernhill, "Clara"']
		];
		const text = toCsv(rows);
		expect(text).toBe('Number,FirstName\r\n200,"Fernhill, ""Clara"""\r\n');
	});

	test('splits a name as 3CX keeps it', () => {
		expect(splitName('  Clara   von Fernhill ')).toEqual(['Clara', 'von Fernhill']);
		expect(splitName('Lager')).toEqual(['Lager', '']);
	});

	test('exports the 3CX columns with the DIDs joined by colons', () => {
		const text = extensionsCsv(
			[
				ext({
					id: '7',
					number: '202',
					name: 'Lea Brandt',
					account_id: '4',
					outbound_caller_id: '+493023125000'
				}),
				ext({
					id: '8',
					number: '211',
					name: 'Door phone',
					enabled: false,
					outbound_calls: 'internal',
					ring_seconds: 20,
					show_number: 'never',
					forwarded_caller: 'server',
					hide_in_phonebook: true
				})
			],
			{
				departmentName: () => 'Fernhill IT',
				email: (id) => (id === '4' ? 'l.brandt@fernhill.example' : ''),
				dids: (id) => (id === '7' ? ['+493023125000', '+493023125009'] : [])
			}
		);
		const rows = lines(text);
		expect(rows[0]).toEqual([...EXPORT_COLUMNS]);
		expect(rows[1]).toEqual([
			'202',
			'Lea',
			'Brandt',
			'l.brandt@fernhill.example',
			'+493023125000',
			'+493023125000:+493023125009',
			'Fernhill IT',
			'0',
			'all',
			'',
			'0',
			'department',
			'0'
		]);
		expect(rows[2]?.slice(6)).toEqual(['Fernhill IT', '1', 'internal', '', '20', 'never', '1']);
	});

	test('writes names a spreadsheet would run as formulas as text', () => {
		const ctx = {
			departmentName: () => '@Sales',
			email: () => '=x@fernhill.example',
			dids: () => []
		};
		const text = extensionsCsv(
			[
				ext({
					name: '=HYPERLINK("http://example.com") -1',
					account_id: '4',
					outbound_caller_id: '+493023125000'
				})
			],
			ctx
		);
		const row = lines(text)[1];
		expect(row?.slice(1, 7)).toEqual([
			`'=HYPERLINK("http://example.com")`,
			`'-1`,
			`'=x@fernhill.example`,
			'+493023125000',
			'',
			`'@Sales`
		]);
	});
});

describe('the preview of Add several', () => {
	const items = ['210', '211', '212'].map((number) => ({ number, name: `Room ${number}` }));
	const verdicts = [
		{ index: 0, number: '210', ok: true, code: '', error: '' },
		{ index: 1, number: '211', ok: false, code: 'number_taken', error: 'This internal number is taken.' },
		{ index: 2, number: '212', ok: true, code: '', error: '' }
	];

	test('puts the server verdicts next to the rows and makes only the ones it would make', () => {
		expect(previewRows(items, verdicts).map((r) => [r.number, r.ok, r.note])).toEqual([
			['210', true, ''],
			['211', false, 'This internal number is taken.'],
			['212', true, '']
		]);
		expect(itemsToMake(items, verdicts).map((i) => i.number)).toEqual(['210', '212']);
	});
});

describe('Add several', () => {
	test('counts on from the first number, keeps its length and names each', () => {
		const items = severalItems('0098', 3, 'Room {number}', { department_id: '2' });
		expect(items).toEqual([
			{ department_id: '2', number: '0098', name: 'Room 0098' },
			{ department_id: '2', number: '0099', name: 'Room 0099' },
			{ department_id: '2', number: '0100', name: 'Room 0100' }
		]);
		expect(severalItems('210', 1, '  ', {})).toEqual([{ number: '210', name: '210' }]);
	});

	test('refuses what is no number or too many', () => {
		expect(severalItems('2x0', 2, 'A', {})).toBeNull();
		expect(severalItems('210', 0, 'A', {})).toBeNull();
		expect(severalItems('210', 101, 'A', {})).toBeNull();
	});
});

describe('the SIP login of a device', () => {
	const secret = {
		id: '12',
		extension_id: '1',
		department_id: '1',
		name: 'Phone app',
		kind: 'app' as const,
		transport: 'tls' as const,
		sip_username: 'dev-12',
		emergency_caller_id: '',
		enabled: true,
		credential_expires_at: null,
		client_kind: '' as const,
		last_seen_at: null,
		created_at: '2026-12-05T09:00:00.000Z',
		updated_at: '2026-12-05T09:00:00.000Z',
		sip_password: 'a1b2c3',
		sip_server: 'pbx.fernhill.example',
		sip_port: 5061
	};

	test('writes the server with its port, an IPv6 address in brackets', () => {
		expect(serverAddress(secret)).toBe('pbx.fernhill.example:5061');
		expect(serverAddress({ sip_server: '2001:db8::5', sip_port: 5060 })).toBe('[2001:db8::5]:5060');
		expect(serverAddress({ sip_server: 'pbx.fernhill.example', sip_port: 0 })).toBe('pbx.fernhill.example');
	});

	test('puts user, password, server and transport into the QR text', () => {
		expect(softphoneUri(secret)).toBe('sip:dev-12:a1b2c3@pbx.fernhill.example:5061;transport=tls');
		expect(softphoneUri({ ...secret, sip_password: 'p@ss:w' })).toBe(
			'sip:dev-12:p%40ss%3Aw@pbx.fernhill.example:5061;transport=tls'
		);
	});

	test('offers WebSocket only to the web caller and the apps', () => {
		expect(transportsFor('desk_phone')).not.toContain('ws');
		expect(transportsFor('app')).toContain('ws');
		expect(defaultTransport('web')).toBe('ws');
		expect(defaultTransport('sip')).toBe('udp');
		expect(softphoneKind('sip')).toBe(true);
		expect(softphoneKind('desk_phone')).toBe(false);
	});
});

describe('accounts an extension may link to', () => {
	const user = (id: string, over: Partial<User> = {}): User =>
		({
			id,
			username: `u${id}`,
			display_name: `Person ${id}`,
			email: `p${id}@fernhill.example`,
			status: 'active',
			system_role: '',
			memberships: [{ department_id: '1', department_name: 'Fernhill IT', role: 'user', role_label: 'User' }],
			...over
		}) as User;

	test('active members of the department and system roles, without another extension', () => {
		const users = [
			user('1'),
			user('2', { status: 'disabled' }),
			user('3', { memberships: [] }),
			user('4', { memberships: [], system_role: 'owner' }),
			user('5')
		];
		const linked = [ext({ id: '10', account_id: '5' })];
		expect(linkable(users, '1', linked, null).map((u) => u.id)).toEqual(['1', '4']);
		// The extension being edited keeps its own account in the list
		expect(linkable(users, '1', linked, '10').map((u) => u.id)).toEqual(['1', '4', '5']);
	});

	test('finds accounts by address in any case', () => {
		const map = byEmail([user('1', { email: 'C.Fernhill@Fernhill.example' }), user('2', { email: '' })]);
		expect(map.get('c.fernhill@fernhill.example')).toEqual({ id: '1', name: 'Person 1' });
		expect(map.size).toBe(1);
	});
});

describe('the recorded answer', () => {
	test('of an account’s extension reads through the console schema', async () => {
		const v = await import('valibot');
		const { ExtensionPage } = await import('../../../src/lib/api/extensions.ts');
		const { wrapped } = await import('../../../src/lib/api/client.ts');
		const recorded = (await import('../../fixtures/extensions/extension-of-account.json')).default;
		const page = v.parse(wrapped(ExtensionPage), recorded);
		expect(page.items[0]).toMatchObject({ number: '202', account_name: 'Lea Brandt', devices: 3 });
	});
});
