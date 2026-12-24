// @vitest-environment node
/**
 * The fixtures of the desk phone pages (tests/fixtures/phones, recorded
 * from a seeded server with the invented phones of Fernhill IT, the URL's
 * token and the passwords replaced) have exactly the shapes of
 * openapi.json, and the console reads each of them through the schema its
 * page uses.
 */
import fs from 'node:fs';
import path from 'node:path';
import * as v from 'valibot';
import { describe, expect, test } from 'vitest';
import { wrapped } from '../../../src/lib/api/client.ts';
import {
	Phone,
	PhoneConfig,
	PhoneFetchPage,
	PhoneModelPage,
	PhonePage,
	PhoneProvisioning,
	PhoneVendorPage,
	ProvisioningSettings
} from '../../../src/lib/api/phones.ts';
import { answerSchema, check, fixtureOf } from '../helpers/openapi.ts';

const root = path.resolve(__dirname, '../../..');
const fixture = fixtureOf('phones');

const CASES: [string, string, string, v.GenericSchema][] = [
	['phones', 'get', '/api/phones', PhonePage],
	['phone', 'get', '/api/phones/{id}', Phone],
	['phone-fetches', 'get', '/api/phones/{id}/fetches', PhoneFetchPage],
	['fetches', 'get', '/api/provisioning/fetches', PhoneFetchPage],
	['vendors', 'get', '/api/provisioning/vendors', PhoneVendorPage],
	['models', 'get', '/api/provisioning/models', PhoneModelPage],
	['settings', 'get', '/api/provisioning/settings', ProvisioningSettings],
	['config', 'get', '/api/phones/{id}/config', PhoneConfig],
	['provisioning', 'get', '/api/phones/{id}/provisioning', PhoneProvisioning]
];

describe('the fixtures of the desk phone pages', () => {
	test.each(CASES)('%s has the shape of %s %s in openapi.json', (name, method, route) => {
		expect(check(answerSchema(method, route), fixture(name))).toEqual([]);
	});

	test.each(CASES)('%s reads through the console schema', (name, _method, _route, schema) => {
		const parsed = v.safeParse(wrapped(schema), fixture(name));
		expect(parsed.issues?.map((i) => `${v.getDotPath(i)}: ${i.message}`) ?? []).toEqual([]);
	});

	test('every fixture file is checked', () => {
		const files = fs
			.readdirSync(path.join(root, 'tests/fixtures/phones'))
			.map((f) => f.replace(/\.json$/, ''))
			.sort();
		expect(files).toEqual(CASES.map((c) => c[0]).sort());
	});

	test('a fetch reason the console does not know fails its schema', () => {
		const log = structuredClone(fixture('fetches')) as { data: { items: { reason: string }[] } };
		log.data.items[0]!.reason = 'moon_phase';
		expect(v.safeParse(wrapped(PhoneFetchPage), log).success).toBe(false);
		expect(check(answerSchema('get', '/api/provisioning/fetches'), log as never)).not.toEqual([]);
	});

	test('no fixture holds a real token, and the provisioning answer no SIP password (P91)', () => {
		const text = fs.readFileSync(path.join(root, 'tests/fixtures/phones/provisioning.json'), 'utf8');
		expect(text).toContain('fixture-token-not-a-real-one');
		expect(text).not.toContain('"password"');
	});
});
