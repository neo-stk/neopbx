// @vitest-environment node
import { describe, expect, test } from 'vitest';
import {
	applyBootstrap,
	canWrite,
	clearSession,
	sectionWritable,
	session
} from '#lib/state/session.svelte.ts';
import { bootstrap, type BootInput } from '../helpers/boot.ts';

describe('the console while viewing as someone', () => {
	const boot = (impersonation: BootInput['impersonation']) =>
		bootstrap({
			user: { username: 'olga', role: 'user' },
			permissions: ['extension.view', 'extension.edit'],
			is_owner: false,
			impersonation
		});

	test('offers no write: the server refuses them all', () => {
		applyBootstrap(boot(null));
		expect(canWrite('extension.edit')).toBe(true);
		expect(sectionWritable()).toBe(true);
		applyBootstrap(
			boot({
				admin_username: 'sam',
				admin_display_name: 'Sam Example',
				reason: 'r',
				started_at: '2026-12-05T09:00:00.000Z',
				expires_at: '2026-12-05T09:15:00.000Z',
				can_extend: true,
				server_now: '2026-12-05T09:00:00.000Z',
				left_out: ['recording.view']
			})
		);
		expect(session.impersonation?.admin_username).toBe('sam');
		expect(session.impersonation?.expires_at).toBe(Date.parse('2026-12-05T09:15:00.000Z'));
		expect(canWrite('extension.edit')).toBe(false);
		expect(sectionWritable()).toBe(false);
		clearSession();
		expect(session.impersonation).toBeNull();
	});
});
