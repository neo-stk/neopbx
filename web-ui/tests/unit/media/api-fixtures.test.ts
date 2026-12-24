// @vitest-environment node
/**
 * The fixtures of the bridges, media settings and music on hold pages
 * (tests/fixtures/media, recorded from a seeded server with the sample
 * company Fernhill IT) have exactly the shapes of openapi.json, and the
 * console reads each of them through the schema its page uses.
 */
import fs from 'node:fs';
import path from 'node:path';
import * as v from 'valibot';
import { describe, expect, test } from 'vitest';
import { wrapped } from '../../../src/lib/api/client.ts';
import { Bridge, BridgePage, BridgeStatus } from '../../../src/lib/api/bridges.ts';
import {
	ICEServers,
	MediaOverridePage,
	MediaSettings,
	MusicClassPage,
	MusicClassWithFiles,
	MusicDepartmentPage
} from '../../../src/lib/api/media.ts';
import { answerSchema, check, fixtureOf } from '../helpers/openapi.ts';

const root = path.resolve(__dirname, '../../..');
const fixture = fixtureOf('media');

const CASES: [string, string, string, v.GenericSchema][] = [
	['settings', 'get', '/api/media/settings', MediaSettings],
	['overrides', 'get', '/api/media/overrides', MediaOverridePage],
	['ice-servers', 'get', '/api/media/ice-servers', ICEServers],
	['classes', 'get', '/api/music/classes', MusicClassPage],
	['class', 'get', '/api/music/classes/{name}', MusicClassWithFiles],
	['departments', 'get', '/api/music/departments', MusicDepartmentPage],
	['bridges', 'get', '/api/bridges', BridgePage],
	['bridge', 'get', '/api/bridges/{id}', Bridge],
	['bridge-status', 'get', '/api/bridges/{id}/status', BridgeStatus]
];

describe('the fixtures of the bridges, media and music on hold pages', () => {
	test.each(CASES)('%s has the shape of %s %s in openapi.json', (name, method, route) => {
		expect(check(answerSchema(method, route), fixture(name))).toEqual([]);
	});

	test.each(CASES)('%s reads through the console schema', (name, _method, _route, schema) => {
		const parsed = v.safeParse(wrapped(schema), fixture(name));
		expect(parsed.issues?.map((i) => `${v.getDotPath(i)}: ${i.message}`) ?? []).toEqual([]);
	});

	test('every fixture file is checked', () => {
		const files = fs
			.readdirSync(path.join(root, 'tests/fixtures/media'))
			.map((f) => f.replace(/\.json$/, ''))
			.sort();
		expect(files).toEqual(CASES.map((c) => c[0]).sort());
	});

	test('a bridge mode the console does not know fails both schemas', () => {
		const b = structuredClone(fixture('bridge')) as { data: { mode: string } };
		b.data.mode = 'carrier';
		expect(v.safeParse(wrapped(Bridge), b).success).toBe(false);
		expect(check(answerSchema('get', '/api/bridges/{id}'), b as never)).not.toEqual([]);
	});
});
