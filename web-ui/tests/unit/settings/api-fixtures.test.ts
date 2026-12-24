// @vitest-environment node
/**
 * The fixtures of the settings pages and the phone system page
 * (tests/fixtures/settings, answers recorded from a seeded server, the
 * pbx ones next to a real Asterisk) have exactly the shapes of
 * openapi.json, and the console reads each through the schema its page
 * uses. A shape that leaves the server's, or a schema that no longer reads
 * the answer, fails here.
 */
import fs from 'node:fs';
import path from 'node:path';
import * as v from 'valibot';
import { describe, expect, test } from 'vitest';
import { Appearance } from '../../../src/lib/api/appearance.ts';
import { wrapped } from '../../../src/lib/api/client.ts';
import { Relay } from '../../../src/lib/api/mobile-push.ts';
import { PBXStatus } from '../../../src/lib/api/pbx.ts';
import { GeneralSettings, NetworkSaved, NetworkSettings } from '../../../src/lib/api/settings.ts';
import { answerSchema, check, fixtureOf } from '../helpers/openapi.ts';

const fixture = fixtureOf('settings');

const CASES: [string, string, string, v.GenericSchema][] = [
	['general', 'get', '/api/settings/general', GeneralSettings],
	['push-relay', 'get', '/api/settings/push-relay', Relay],
	['push-relay', 'patch', '/api/settings/push-relay', Relay],
	['network', 'get', '/api/settings/network', NetworkSettings],
	['network-saved', 'patch', '/api/settings/network', NetworkSaved],
	['appearance', 'get', '/api/settings/appearance', Appearance],
	['pbx-status-off', 'get', '/api/pbx/status', PBXStatus],
	['pbx-status-up', 'get', '/api/pbx/status', PBXStatus],
	['pbx-status-restart', 'get', '/api/pbx/status', PBXStatus]
];

describe('the fixtures of the settings and phone system pages', () => {
	test.each(CASES)('%s has the shape of %s %s in openapi.json', (name, method, route) => {
		expect(check(answerSchema(method, route), fixture(name))).toEqual([]);
	});

	test.each(CASES)('%s reads through the console schema', (name, _method, _route, schema) => {
		const parsed = v.safeParse(wrapped(schema), fixture(name));
		expect(parsed.issues?.map((i) => `${v.getDotPath(i)}: ${i.message}`) ?? []).toEqual([]);
	});

	test('every fixture file is checked', () => {
		const files = fs
			.readdirSync(path.resolve(__dirname, '../../fixtures/settings'))
			.map((f) => f.replace(/\.json$/, ''))
			.sort();
		expect(files).toEqual([...new Set(CASES.map((c) => c[0]))].sort());
	});

	test('a theme colour that is no #rrggbb leaves the shape', () => {
		const a = structuredClone(fixture('appearance')) as {
			data: { themes: { light: Record<string, string> }[] };
		};
		a.data.themes[0]!.light.bgPrimary = 'white';
		expect(check(answerSchema('get', '/api/settings/appearance'), a as never)).toEqual([
			'$.data.themes[0].light.bgPrimary: string does not match ^#[0-9a-f]{6}$'
		]);
	});
});
