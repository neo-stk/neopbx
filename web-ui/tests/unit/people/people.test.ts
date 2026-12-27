// @vitest-environment node
import fs from 'node:fs';
import path from 'node:path';
import * as v from 'valibot';
import { describe, expect, test } from 'vitest';
import { RolePage, PermissionCatalog } from '../../../src/lib/api/roles.ts';
import {
	PERMISSION_KEY,
	PERMISSION_SECTION,
	SECTION_KEY,
	BUILT_IN_ROLES
} from '../../../src/lib/people/labels.ts';
import {
	accountStatus,
	assignableRoles,
	changedOnly,
	keepEdits,
	auditArea,
	auditViewFromParams,
	auditViewSearch,
	detailRows,
	deviceOf,
	groupPermissions,
	membershipLine,
	permissionDiff,
	rangeProblem,
	roleKeyOf,
	roleName,
	sortRoles,
	systemRoleChoices,
	tokenExpiry,
	tokenState,
	undoPermissions,
	userViewFromParams,
	userViewSearch
} from '../../../src/lib/people/people.ts';
import rolesFixture from '../../fixtures/accounts/roles.json';
import catalogFixture from '../../fixtures/accounts/permissions.json';

const roles = v.parse(RolePage, rolesFixture.data).items;
const catalog = v.parse(PermissionCatalog, catalogFixture.data);
const t = (key: string) => `[${key}]`;
const server = path.resolve(__dirname, '../../../../neopbx-server');

describe('the words for the account model follow the server', () => {
	test('every permission of auth/permissions.go has a text and its section, and no other', () => {
		const src = fs.readFileSync(path.join(server, 'auth/permissions.go'), 'utf8');
		const rows = [...src.matchAll(/\{"([a-z.]+)", "([a-z_]*)", (?:true|false), "/g)].map((m) => [m[1], m[2]]);
		expect(rows.length).toBeGreaterThan(60);
		expect(Object.keys(PERMISSION_KEY).sort()).toEqual(rows.map((r) => r[0]).sort());
		expect(Object.entries(PERMISSION_SECTION).sort()).toEqual([...rows].sort());
	});

	test('every panel section of console/access/nav.go has a name, in the same order', () => {
		const src = fs.readFileSync(path.join(server, 'console/access/nav.go'), 'utf8');
		const block = src.slice(src.indexOf('var sections = []section{'), src.indexOf('var sectionByKey'));
		const keys = [...block.matchAll(/\{"([a-z_]+)", "/g)].map((m) => m[1]);
		expect(Object.keys(SECTION_KEY)).toEqual(keys);
	});

	test('the recorded catalog has the same permissions', () => {
		expect(catalog.permissions.map((p) => p.name).sort()).toEqual(Object.keys(PERMISSION_KEY).sort());
	});
});

describe('roles', () => {
	test("a role's name: the server's, a built-in role's words, else the key", () => {
		expect(roleName('night_shift', roles, t)).toBe('Night shift');
		expect(roleName('manager', [], t)).toBe('[server.roles.manager]');
		expect(roleName('gone', [], t)).toBe('gone');
		expect(roleName('', roles, t)).toBe('');
	});

	test('the roles offered are department roles below the own rank; the owner gets them all', () => {
		expect(assignableRoles(roles, { role: 'manager', isOwner: false }).map((r) => r.key)).toEqual([
			'group_admin',
			'night_shift',
			'receptionist',
			'user'
		]);
		expect(assignableRoles(roles, { role: 'owner', isOwner: true }).map((r) => r.key)).toEqual([
			'manager',
			'group_admin',
			'night_shift',
			'receptionist',
			'user'
		]);
		expect(assignableRoles(roles, { role: 'user', isOwner: false })).toEqual([]);
	});

	test('without the role list the built-in department roles are offered', () => {
		expect(assignableRoles([], { role: 'system_admin', isOwner: false }).map((r) => r.key)).toEqual([
			'manager',
			'group_admin',
			'receptionist',
			'user'
		]);
	});

	test('system role choices: none, the built-in ones, then custom system roles', () => {
		expect(systemRoleChoices(roles)).toEqual(['', 'owner', 'system_admin']);
	});

	test('built-in roles first in their order, custom roles after', () => {
		const shuffled = [...roles].reverse();
		expect(sortRoles(shuffled).map((r) => r.key)).toEqual([...BUILT_IN_ROLES, 'night_shift']);
	});

	test("a custom role's key from its name", () => {
		expect(roleKeyOf('Night shift lead')).toBe('night_shift_lead');
		expect(roleKeyOf('  Größe & Co. ')).toBe('groe_co');
		expect(roleKeyOf('Ünïcödé')).toBe('unicode');
		expect(roleKeyOf('  ')).toBe('');
	});

	test('a key the server takes from any name (#149)', () => {
		const valid = /^[a-z][a-z0-9_]{1,39}$/;
		expect(roleKeyOf('1st line')).toBe('role_1st_line');
		expect(roleKeyOf('A')).toBe('role_a');
		for (const name of ['1st line', 'A', 'مدير الفرع', '值班主管', 'Ομάδα', '!!!', 'x'.repeat(60)]) {
			expect(roleKeyOf(name), name).toMatch(valid);
		}
		// The same name gives the same key, another name another one
		expect(roleKeyOf('值班主管')).toBe(roleKeyOf('值班主管'));
		expect(roleKeyOf('值班主管')).not.toBe(roleKeyOf('客服主管'));
	});
});

describe('permissions', () => {
	test('grouped by section in the console order, the ones of no section last', () => {
		const groups = groupPermissions(catalog);
		expect(groups[0]?.section).toBe('users');
		expect(groups.at(-1)?.section).toBe('');
		expect(groups.at(-1)?.permissions.map((p) => p.name)).toEqual([
			'presence.view',
			'status.edit',
			'forwarding.edit',
			'discord.use',
			'metrics.view'
		]);
		expect(groups.flatMap((g) => g.permissions).length).toBe(catalog.permissions.length);
	});

	test('limited to a ceiling, empty groups left out', () => {
		const groups = groupPermissions(catalog, ['account.view', 'audit.view']);
		expect(groups.map((g) => g.section)).toEqual(['users', 'audit']);
	});

	test('the difference of two lists', () => {
		expect(permissionDiff(['a', 'b'], ['b', 'c'])).toEqual({ added: ['c'], removed: ['a'] });
	});

	test('Undo puts each changed permission back', () => {
		const now = ['account.view', 'queue.edit'];
		const changes = [
			{ field: 'queue.edit', fromValue: false },
			{ field: 'audit.view', fromValue: true }
		];
		expect(undoPermissions(now, changes)).toEqual(['account.view', 'audit.view']);
	});
});

describe('accounts', () => {
	test('status word and tone', () => {
		expect(accountStatus({ status: 'active' })).toEqual({ tone: 'good', key: 'users.status_active' });
		expect(accountStatus({ status: 'disabled' })).toEqual({ tone: 'warning', key: 'users.status_disabled' });
	});

	test('memberships in one line', () => {
		expect(
			membershipLine({
				memberships: [
					{ department_id: '2', department_name: 'Vertrieb', role: 'manager', role_label: 'Manager' },
					{ department_id: '3', department_name: 'Support', role: 'user', role_label: 'User' }
				]
			})
		).toBe('Vertrieb (Manager), Support (User)');
	});

	test('the list view in the address and back', () => {
		const view = userViewFromParams(new URLSearchParams('q=+lena+&status=disabled&department=3&page=2'));
		expect(view).toEqual({ q: 'lena', status: 'disabled', department: '3', page: 2 });
		expect(userViewSearch(view)).toBe('?q=lena&status=disabled&department=3&page=2');
		expect(userViewSearch({ q: '', status: '', department: '', page: 1 })).toBe('');
	});

	test('unknown values in the address are left out', () => {
		expect(userViewFromParams(new URLSearchParams('status=locked&department=x&page=-3'))).toEqual({
			q: '',
			status: '',
			department: '',
			page: 1
		});
	});

	test('browser and system from a user agent', () => {
		expect(deviceOf('Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0')).toEqual({
			browser: 'Firefox',
			system: 'Linux'
		});
		expect(
			deviceOf(
				'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0 Safari/537.36 Edg/140.0'
			)
		).toEqual({ browser: 'Edge', system: 'Windows' });
		expect(
			deviceOf(
				'Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 Version/18.0 Safari/604.1'
			)
		).toEqual({ browser: 'Safari', system: 'iOS' });
		expect(
			deviceOf(
				'Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) CriOS/142.0.0.0 Mobile/15E148 Safari/604.1'
			)
		).toEqual({ browser: 'Chrome', system: 'iOS' });
		expect(deviceOf('Python-urllib/3.12')).toEqual({ browser: '', system: '' });
	});
});

describe('tokens', () => {
	const now = Date.parse('2026-12-05T10:00:00.000Z');
	test('works, ended or revoked', () => {
		expect(tokenState({ revoked_at: null, expires_at: null }, now)).toBe('active');
		expect(tokenState({ revoked_at: null, expires_at: '2026-12-05T09:59:59.000Z' }, now)).toBe('expired');
		expect(tokenState({ revoked_at: '2026-12-01T00:00:00.000Z', expires_at: null }, now)).toBe('revoked');
	});

	test('the end of a new token', () => {
		expect(tokenExpiry(30, now)).toBe('2027-01-04T10:00:00.000Z');
		expect(tokenExpiry(0, now)).toBeNull();
	});
});

describe('audit log', () => {
	test('the view in the address and back', () => {
		const view = auditViewFromParams(
			new URLSearchParams('area=account&target_type=account&target_id=7&from=2026-12-01&to=bad&page=3')
		);
		expect(view).toEqual({
			area: 'account',
			actor: '',
			targetType: 'account',
			targetId: '7',
			from: '2026-12-01',
			to: '',
			page: 3
		});
		expect(auditViewSearch(view)).toBe(
			'?area=account&target_type=account&target_id=7&from=2026-12-01&page=3'
		);
	});

	test('the area of an action', () => {
		expect(auditArea('account.created')).toBe('account');
		expect(auditArea('setup')).toBe('setup');
	});

	test('details as sorted rows, nested values as JSON', () => {
		expect(detailRows({ to: 'owner', from: '', list: ['a', 'b'], n: 3, none: null })).toEqual([
			{ name: 'from', value: '' },
			{ name: 'list', value: '["a","b"]' },
			{ name: 'n', value: '3' },
			{ name: 'none', value: '' },
			{ name: 'to', value: 'owner' }
		]);
	});
});

describe('number ranges', () => {
	test('both ends or neither, digits, the same length, in order', () => {
		expect(rangeProblem('', '')).toBeNull();
		expect(rangeProblem('200', '299')).toBeNull();
		expect(rangeProblem('200', '')).toBe('both');
		expect(rangeProblem('2a0', '299')).toBe('digits');
		expect(rangeProblem('300', '299')).toBe('order');
		// The server refuses ends of different lengths (access.ErrNumberRange)
		expect(rangeProblem('900', '1000')).toBe('length');
		expect(rangeProblem('1000', '999')).toBe('length');
	});
});

describe('changedOnly', () => {
	test('keeps only the members whose value changed', () => {
		const before = { name: 'Sales', published: true, number_range_start: '200', number_range_end: '299' };
		expect(changedOnly(before, { ...before, name: 'Sales team' })).toEqual({ name: 'Sales team' });
		expect(changedOnly(before, { ...before })).toEqual({});
		expect(changedOnly(before, { ...before, published: false, number_range_end: '298' })).toEqual({
			published: false,
			number_range_end: '298'
		});
	});
});

describe('keepEdits', () => {
	test('takes the fresh values and keeps only the fields the person edited', () => {
		const was = { first_name: 'Ben', email: 'ben@fernhill.example', profile: { ring: 20 } };
		const mine = { first_name: 'Benjamin', email: 'ben@fernhill.example', profile: { ring: 30 } };
		const fresh = { first_name: 'Ben', email: 'b.schulz@fernhill.example', profile: { ring: 20 } };
		expect(keepEdits(fresh, mine, was)).toEqual({
			first_name: 'Benjamin',
			email: 'b.schulz@fernhill.example',
			profile: { ring: 30 }
		});
	});

	test('without edits it is the fresh copy', () => {
		const was = { number: '301' };
		expect(keepEdits({ number: '305' }, { ...was }, was)).toEqual({ number: '305' });
	});
});
