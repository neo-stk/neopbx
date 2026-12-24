// @vitest-environment node
/**
 * The fixtures of the trunk, number and call rule pages
 * (tests/fixtures/calling, answers recorded from a seeded server) have
 * exactly the shapes of openapi.json, and the console reads each through
 * the schema its page uses. A shape that leaves the server's, or a schema
 * that no longer reads the answer, fails here.
 */
import fs from 'node:fs';
import path from 'node:path';
import * as v from 'valibot';
import { describe, expect, test } from 'vitest';
import {
	BlockedNumberPage,
	CallingSettings,
	CountryPlanPage,
	DryRun,
	Emergency,
	InboundRulePage,
	OutboundRulePage,
	RefusedRangePage
} from '../../../src/lib/api/callrules.ts';
import { wrapped } from '../../../src/lib/api/client.ts';
import {
	DIDList,
	DIDPage,
	DestinationOptionPage,
	Provider,
	ProviderPage,
	Trunk,
	LineStatePage,
	TrunkEventPage,
	TrunkPage,
	TrunkStatus,
	TrunkTest
} from '../../../src/lib/api/trunks.ts';
import { answerSchema, check, fixtureOf } from '../helpers/openapi.ts';

const fixture = fixtureOf('calling');

const CASES: [string, string, string, v.GenericSchema][] = [
	['trunks', 'get', '/api/trunks', TrunkPage],
	['trunk', 'get', '/api/trunks/{id}', Trunk],
	['trunk-status', 'get', '/api/trunks/{id}/status', TrunkStatus],
	['line-states', 'get', '/api/trunks/states', LineStatePage],
	['trunk-test', 'post', '/api/trunks/{id}/test', TrunkTest],
	['trunk-history', 'get', '/api/trunks/{id}/history', TrunkEventPage],
	['providers', 'get', '/api/providers', ProviderPage],
	['provider', 'get', '/api/providers/{id}', Provider],
	['dids', 'get', '/api/dids', DIDPage],
	['did-range', 'post', '/api/dids/range', DIDList],
	['destinations', 'get', '/api/destinations', DestinationOptionPage],
	['inbound-rules', 'get', '/api/inbound-rules', InboundRulePage],
	['outbound-rules', 'get', '/api/outbound-rules', OutboundRulePage],
	['dry-run', 'post', '/api/outbound-rules/dry-run', DryRun],
	['dry-run-emergency', 'post', '/api/emergency/dry-run', DryRun],
	['blocked-numbers', 'get', '/api/blocked-numbers', BlockedNumberPage],
	['refused-ranges', 'get', '/api/refused-ranges', RefusedRangePage],
	['emergency', 'get', '/api/emergency', Emergency],
	['calling-settings', 'get', '/api/calling/settings', CallingSettings],
	['countries', 'get', '/api/calling/countries', CountryPlanPage]
];

describe('the fixtures of the trunk, number and call rule pages', () => {
	test.each(CASES)('%s has the shape of %s %s in openapi.json', (name, method, route) => {
		expect(check(answerSchema(method, route), fixture(name))).toEqual([]);
	});

	test.each(CASES)('%s reads through the console schema', (name, _method, _route, schema) => {
		const parsed = v.safeParse(wrapped(schema), fixture(name));
		expect(parsed.issues?.map((i) => `${v.getDotPath(i)}: ${i.message}`) ?? []).toEqual([]);
	});

	test('every fixture file is checked', () => {
		const files = fs
			.readdirSync(path.resolve(__dirname, '../../fixtures/calling'))
			.map((f) => f.replace(/\.json$/, ''))
			.sort();
		expect(files).toEqual([...new Set(CASES.map((c) => c[0]))].sort());
	});

	test('a trunk without its departments leaves the shape and the schema', () => {
		const t = structuredClone(fixture('trunk')) as { data: Record<string, unknown> };
		delete t.data.departments;
		expect(check(answerSchema('get', '/api/trunks/{id}'), t as never)).toContain(
			'$.data.departments: missing'
		);
		expect(v.safeParse(wrapped(Trunk), t).success).toBe(false);
	});
});
