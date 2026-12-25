// @vitest-environment node
import { readFileSync } from 'node:fs';
import path from 'node:path';
import { describe, expect, test } from 'vitest';
import { SKIP_REASONS, skipReasons } from '#lib/people/confirm-skips.ts';

const en = JSON.parse(
	readFileSync(path.resolve(__dirname, '../../../../neopbx-server/console/static/files/lang/en.json'), 'utf8')
);

// "Mark addresses as confirmed" names every reason it left accounts out
// for, with how many each (#1043)
describe('skipReasons', () => {
	test('counts each reason the server gave, in a fixed order', () => {
		const got = skipReasons([
			{ code: 'owner_account' },
			{ code: 'email_confirmed_elsewhere' },
			{ code: 'email_missing' },
			{ code: 'owner_account' },
			{ code: 'something_new' }
		]);
		expect(got).toEqual([
			{ key: 'people.skip_email_confirmed_elsewhere', count: 1 },
			{ key: 'people.skip_email_missing', count: 1 },
			{ key: 'people.skip_owner_account', count: 2 },
			{ key: 'people.skip_other', count: 1 }
		]);
	});

	test('every reason of the server and the rest have a text', () => {
		const people = (en as { people: Record<string, string> }).people;
		for (const code of [...SKIP_REASONS, 'other']) expect(people[`skip_${code}`], code).toBeTruthy();
		expect(people.confirm_addresses_skipped).toBe('Not marked: {count}.');
	});
});
