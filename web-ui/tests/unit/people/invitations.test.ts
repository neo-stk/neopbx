// @vitest-environment node
import { describe, expect, test } from 'vitest';
import type { AppInvitation } from '../../../src/lib/api/users.ts';
import { invitationLine } from '../../../src/lib/people/invitations.ts';

const date = (time: string) => 'on ' + time.slice(0, 10);

function inv(change: Partial<AppInvitation>): AppInvitation {
	return {
		id: '4',
		state: 'open',
		created_at: '2026-12-08T09:00:00.000Z',
		expires_at: '2026-12-09T09:00:00.000Z',
		created_by: 'olivia',
		mailed: false,
		ended_at: null,
		used_via: '',
		used_ip: '',
		used_install: '',
		...change
	};
}

describe('what an invitation row says', () => {
	test('an open one says until when and can be withdrawn', () => {
		expect(invitationLine(inv({}), date)).toEqual({
			key: 'people.invitation_open',
			vars: { date: 'on 2026-12-09' },
			open: true
		});
	});

	test('a used one says when, from where and in which install', () => {
		const used = { state: 'used' as const, ended_at: '2026-12-08T10:00:00.000Z', used_ip: '198.51.100.74' };
		expect(
			invitationLine(inv({ ...used, used_via: 'app', used_install: 'NeoPBX on Pixel 9' }), date)
		).toEqual({
			key: 'people.invitation_used_app',
			vars: { date: 'on 2026-12-08', install: 'NeoPBX on Pixel 9', address: '198.51.100.74' },
			open: false
		});
		expect(invitationLine(inv({ ...used, used_via: 'browser' }), date)).toEqual({
			key: 'people.invitation_used_browser',
			vars: { date: 'on 2026-12-08', address: '198.51.100.74' },
			open: false
		});
	});

	test('one its use would refuse now says it no longer works and does not look open', () => {
		expect(invitationLine(inv({ state: 'unusable' }), date)).toEqual({
			key: 'people.invitation_unusable',
			vars: {},
			open: false
		});
	});

	test('withdrawn, replaced and expired ones cannot be withdrawn again', () => {
		for (const [state, key] of [
			['withdrawn', 'people.invitation_withdrawn'],
			['replaced', 'people.invitation_replaced'],
			['expired', 'people.invitation_expired']
		] as const) {
			const line = invitationLine(inv({ state, ended_at: '2026-12-08T11:00:00.000Z' }), date);
			expect(line.key).toBe(key);
			expect(line.open).toBe(false);
			expect(line.vars.date).toBe('on 2026-12-08');
		}
	});
});
