/**
 * The extension pages' logic without DOM: the list's view in the address,
 * CSV in 3CX's layout both ways, the softphone QR text, "Add several", the
 * preview of a bulk change and which accounts an extension may link to.
 */
import { describe, expect, test } from 'vitest';
import type { DID, Extension } from '../../../src/lib/api/extensions.ts';
import type { User } from '../../../src/lib/api/users.ts';
import { byEmail, linkable } from '../../../src/lib/extensions/accounts.ts';
import { itemsToMake, previewRows, problemText } from '../../../src/lib/extensions/bulk.ts';
import {
	EXPORT_COLUMNS,
	e164,
	extensionsCsv,
	matchDID,
	parseCsv,
	planImport,
	splitName,
	toCsv
} from '../../../src/lib/extensions/csv.ts';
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

const params = (s: string) => new URLSearchParams(s);
const t = (key: string, p?: Record<string, string | number>) => (p ? `${key} ${JSON.stringify(p)}` : key);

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
	show_number: 'department',
	ring_seconds: 0,
	devices: 0,
	created_at: '2026-12-05T09:00:00.000Z',
	updated_at: '2026-12-05T09:00:00.000Z',
	...over
});

const did = (id: string, number: string, dest: string | null = null, department = '1'): DID => ({
	id,
	number,
	trunk_id: '1',
	department_id: department,
	name: '',
	destination: dest ? { kind: 'extension', id: dest } : null,
	schedule_id: '',
	closed_destination: null,
	break_destination: null,
	holiday_destination: null,
	created_at: '2026-12-05T09:00:00.000Z',
	updated_at: '2026-12-05T09:00:00.000Z',
	fax_detection: null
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
	test('reads quotes, doubled quotes, CRLF, a byte order mark and semicolons', () => {
		expect(
			parseCsv(
				String.fromCharCode(0xfeff) + 'Number,FirstName\r\n200,"Fernhill, ""Clara"""\r\n\r\n201,Jonas\n'
			)
		).toEqual([
			['Number', 'FirstName'],
			['200', 'Fernhill, "Clara"'],
			['201', 'Jonas']
		]);
		expect(parseCsv('Number;FirstName\n200;Clara')).toEqual([
			['Number', 'FirstName'],
			['200', 'Clara']
		]);
		expect(parseCsv('a,b\n"line\nbreak",x')).toEqual([
			['a', 'b'],
			['line\nbreak', 'x']
		]);
	});

	test('writes fields that need quotes with them, and what it writes reads back', () => {
		const rows = [
			['Number', 'FirstName'],
			['200', 'Fernhill, "Clara"']
		];
		const text = toCsv(rows);
		expect(text).toBe('Number,FirstName\r\n200,"Fernhill, ""Clara"""\r\n');
		expect(parseCsv(text)).toEqual(rows);
	});

	test('splits a name as 3CX keeps it and reads numbers as 3CX writes them', () => {
		expect(splitName('  Clara   von Fernhill ')).toEqual(['Clara', 'von Fernhill']);
		expect(splitName('Lager')).toEqual(['Lager', '']);
		expect(e164('+49 30 23125001')).toBe('+493023125001');
		expect(e164('0049 (30) 23125-001')).toBe('+493023125001');
		expect(e164('030 23125001')).toBe('03023125001');
	});

	test('matches a DID exactly, by a 3CX mask, or not at all when two fit', () => {
		const dids = [did('1', '+493023125001'), did('2', '+493023125002'), did('3', '+493023135002')];
		expect(matchDID('+49 30 23125001', dids)?.id).toBe('1');
		expect(matchDID('*493023125002', dids)?.id).toBe('2');
		expect(matchDID('23125002', dids)?.id).toBe('2');
		expect(matchDID('5002', dids)).toBeNull();
		expect(matchDID('12', dids)).toBeNull();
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
					show_number: 'never'
				})
			],
			{
				departmentName: () => 'Fernhill IT',
				email: (id) => (id === '4' ? 'l.brandt@fernhill.example' : ''),
				dids: (id) => (id === '7' ? ['+493023125000', '+493023125009'] : [])
			}
		);
		const rows = parseCsv(text);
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
			'department'
		]);
		expect(rows[2]?.slice(6)).toEqual(['Fernhill IT', '1', 'internal', '', '20', 'never']);
	});

	test('writes names a spreadsheet would run as formulas as text, and reads them back', () => {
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
		const row = parseCsv(text)[1];
		expect(row?.slice(1, 7)).toEqual([
			`'=HYPERLINK("http://example.com")`,
			`'-1`,
			`'=x@fernhill.example`,
			'+493023125000',
			'',
			`'@Sales`
		]);
		const plan = planImport(parseCsv(text), {
			departments: [{ id: '3', name: '@Sales' }],
			defaultDepartment: '1',
			accounts: new Map([['=x@fernhill.example', { id: '4', name: 'X' }]]),
			dids: []
		});
		expect(plan.rows[0]?.item).toMatchObject({
			name: '=HYPERLINK("http://example.com") -1',
			department_id: '3',
			account_id: '4',
			outbound_caller_id: '+493023125000'
		});
		expect(
			planImport(parseCsv("Number,FirstName\n200,'Clara"), {
				departments: [],
				defaultDepartment: '1',
				accounts: new Map(),
				dids: []
			}).rows[0]?.item.name
		).toBe("'Clara");
	});

	test('plans an import: departments, accounts by address, DIDs, and what keeps a row out', () => {
		const table = parseCsv(
			[
				'Number,FirstName,LastName,EmailAddress,OutboundCallerID,DID,Department,Disabled,MAC,BLF',
				'210,Meeting,room,,+49 30 23125001,+493023125001:+493099999999,Support,1,0011,x',
				'211,,,l.brandt@fernhill.example,,,,,,',
				',No,number,,,,,,,',
				'212,Store,,,,,Nowhere,,,'
			].join('\n')
		);
		const plan = planImport(table, {
			departments: [
				{ id: '1', name: 'Fernhill IT' },
				{ id: '2', name: 'Support' }
			],
			defaultDepartment: '1',
			accounts: new Map([['l.brandt@fernhill.example', { id: '4', name: 'Lea Brandt' }]]),
			dids: [did('9', '+493023125001')]
		});
		expect(plan.ignored).toEqual(['MAC', 'BLF']);
		expect(plan.noNumberColumn).toBe(false);
		const [room, lea, none, store] = plan.rows;
		expect(room).toMatchObject({
			line: 2,
			usable: true,
			department: 'Support',
			item: {
				number: '210',
				name: 'Meeting room',
				department_id: '2',
				outbound_caller_id: '+493023125001',
				enabled: false
			}
		});
		expect(room?.dids.map((d) => d.id)).toEqual(['9']);
		expect(room?.problems).toEqual([{ code: 'did_unknown', entry: '+493099999999' }]);
		expect(lea).toMatchObject({
			usable: true,
			person: 'Lea Brandt',
			department: 'Fernhill IT',
			item: { name: 'Lea Brandt', account_id: '4' }
		});
		expect(none?.usable).toBe(false);
		expect(none?.problems).toEqual([{ code: 'no_number' }]);
		expect(store?.usable).toBe(false);
		expect(store?.problems).toEqual([{ code: 'department_unknown', name: 'Nowhere' }]);
	});

	test('says when the file has no Number column', () => {
		const plan = planImport(parseCsv('FirstName\nClara'), {
			departments: [],
			defaultDepartment: '1',
			accounts: new Map(),
			dids: []
		});
		expect(plan.noNumberColumn).toBe(true);
		expect(plan.rows[0]?.usable).toBe(false);
	});
});

describe('the bulk preview', () => {
	const planned = [
		{
			line: 2,
			item: { number: '210', name: 'A' },
			department: '',
			person: '',
			dids: [],
			problems: [],
			usable: true
		},
		{
			line: 3,
			item: { number: '', name: 'B' },
			department: '',
			person: '',
			dids: [],
			problems: [{ code: 'no_number' as const }],
			usable: false
		},
		{
			line: 4,
			item: { number: '210', name: 'C' },
			department: '',
			person: '',
			dids: [],
			problems: [],
			usable: true
		},
		{
			line: 5,
			item: { number: '212', name: 'D' },
			department: '',
			person: '',
			dids: [],
			problems: [],
			usable: true
		}
	];
	// The server saw only the usable rows, in order
	const verdicts = [
		{ index: 0, number: '210', ok: true, code: '', error: '' },
		{ index: 1, number: '210', ok: false, code: 'number_taken', error: 'This internal number is taken.' },
		{ index: 2, number: '212', ok: true, code: '', error: '' }
	];

	test('puts the server verdicts next to the rows that were sent', () => {
		const rows = previewRows(planned, verdicts, t);
		expect(rows.map((r) => [r.line, r.ok, r.note])).toEqual([
			[2, true, ''],
			[3, false, 'extensions.problem_no_number'],
			[4, false, 'This internal number is taken.'],
			[5, true, '']
		]);
	});

	test('makes only the rows the server would make', () => {
		expect(itemsToMake(planned, verdicts).map((r) => r.line)).toEqual([2, 5]);
	});

	test('names each problem', () => {
		expect(problemText({ code: 'department_unknown', name: 'Lab' }, t)).toBe(
			'extensions.problem_department {"name":"Lab"}'
		);
		expect(problemText({ code: 'did_unknown', entry: '+4930' }, t)).toBe(
			'extensions.problem_did {"number":"+4930"}'
		);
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

describe('the number on outside calls in CSV (#1873)', () => {
	const ctx = { departments: [], defaultDepartment: '1', accounts: new Map(), dids: [] };
	const t = (key: string, p?: Record<string, string | number>) => (p ? `${key} ${JSON.stringify(p)}` : key);

	test('reads always, never and department, and names any other value', () => {
		const plan = planImport(
			parseCsv(
				[
					'Number,FirstName,ShowNumber',
					'200,Clara,Never',
					'201,Ben,department',
					'202,Lea,',
					'203,Max,hidden'
				].join('\n')
			),
			ctx
		);
		expect(plan.rows.map((r) => r.item.show_number)).toEqual(['never', 'department', undefined, undefined]);
		expect(plan.rows[3]?.problems.map((p) => problemText(p, t))).toEqual([
			'extensions.problem_show_number {"value":"hidden"}'
		]);
	});
});
