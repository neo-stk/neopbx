// @vitest-environment node
/**
 * A box answer without `allowed` (a server from before the member) still
 * reads, so the pages fall back to the fax's state and the permissions
 * instead of failing the whole list of boxes.
 */
import { describe, expect, it } from 'vitest';
import * as v from 'valibot';
import { FaxBox } from '../../../src/lib/api/fax.ts';

const box = {
	id: '7',
	department_id: '1',
	name: 'Office fax',
	kind: 'department',
	extension_id: null,
	user_id: null,
	number: '888',
	fax_number: '',
	station_id: '',
	header: '',
	mail_to: [],
	mail_members: false,
	member_ids: [],
	automatic: true,
	unread: 0,
	created_at: '2026-12-12T10:00:00.000Z',
	updated_at: '2026-12-12T10:00:00.000Z'
};

describe('a fax box answer', () => {
	it('reads without allowed', () => {
		expect(v.safeParse(FaxBox, box).success).toBe(true);
	});

	it('reads with allowed', () => {
		const allowed = {
			read: true,
			send: false,
			retry: false,
			cancel: false,
			delete: false,
			unread: true,
			forward: false,
			print: false,
			edit: false
		};
		const got = v.parse(FaxBox, { ...box, allowed });
		expect(got.allowed).toEqual(allowed);
	});
});
