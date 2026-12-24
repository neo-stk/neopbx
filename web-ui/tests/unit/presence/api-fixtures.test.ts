// @vitest-environment node
/**
 * The fixtures of the BLF and presence pages (tests/fixtures/presence,
 * recorded from a seeded server with the invented people of Fernhill IT)
 * have exactly the shapes of openapi.json, and the console reads each of
 * them through the schema its page uses.
 */
import fs from 'node:fs';
import path from 'node:path';
import * as v from 'valibot';
import { describe, expect, test } from 'vitest';
import { wrapped } from '../../../src/lib/api/client.ts';
import {
	DeviceKeys,
	KeyTargetPage,
	PresenceEntryPage,
	PresenceRules
} from '../../../src/lib/api/presence.ts';
import { answerSchema, check, fixtureOf } from '../helpers/openapi.ts';

const root = path.resolve(__dirname, '../../..');
const fixture = fixtureOf('presence');

const CASES: [string, string, string, v.GenericSchema][] = [
	['device-keys', 'get', '/api/devices/{id}/keys', DeviceKeys],
	['device-keys-set', 'put', '/api/devices/{id}/keys', DeviceKeys],
	['key-targets', 'get', '/api/devices/{id}/keys/targets', KeyTargetPage],
	['presence-rules', 'get', '/api/departments/{id}/presence', PresenceRules],
	['presence', 'get', '/api/presence', PresenceEntryPage]
];

describe('the fixtures of the presence pages', () => {
	test.each(CASES)('%s has the shape of %s %s in openapi.json', (name, method, route) => {
		expect(check(answerSchema(method, route), fixture(name))).toEqual([]);
	});

	test.each(CASES)('%s reads through the console schema', (name, _method, _route, schema) => {
		const parsed = v.safeParse(wrapped(schema), fixture(name));
		expect(parsed.issues?.map((i) => `${v.getDotPath(i)}: ${i.message}`) ?? []).toEqual([]);
	});

	test('every fixture file is checked', () => {
		const files = fs
			.readdirSync(path.join(root, 'tests/fixtures/presence'))
			.map((f) => f.replace(/\.json$/, ''))
			.sort();
		expect(files).toEqual(CASES.map((c) => c[0]).sort());
	});

	test('a key kind the console does not know fails its schema', () => {
		const keys = structuredClone(fixture('device-keys')) as { data: { keys: { kind: string }[] } };
		keys.data.keys[0]!.kind = 'door';
		expect(v.safeParse(wrapped(DeviceKeys), keys).success).toBe(false);
		expect(check(answerSchema('get', '/api/devices/{id}/keys'), keys as never)).not.toEqual([]);
	});
});
