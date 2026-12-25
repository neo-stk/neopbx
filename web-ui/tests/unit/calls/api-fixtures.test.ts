// @vitest-environment node
/**
 * The call pages' fixtures (tests/fixtures/calls, recorded from a seeded
 * server whose Asterisk is simulated) have exactly the shapes of
 * neopbx-server/openapi/openapi.json, so the browser tests and the unit
 * tests never run on a shape the server does not send.
 */
import { describe, expect, test } from 'vitest';
import { answerSchema, check, fixtureOf } from '../helpers/openapi.ts';

const fixture = fixtureOf('calls');

const CASES: [string, string, string][] = [
	['calls', 'get', '/api/calls'],
	['call', 'get', '/api/calls/{id}'],
	['call-answered', 'get', '/api/calls/{id}'],
	['live', 'get', '/api/calls/live'],
	['filters', 'get', '/api/calls/filters'],
	['overview', 'get', '/api/overview'],
	['overview-user', 'get', '/api/overview'],
	['supervisor-live', 'get', '/api/supervisor/live'],
	['supervisor-live-people', 'get', '/api/supervisor/live/people'],
	['queue-missed', 'get', '/api/me/queue-missed']
];

describe('the fixtures of the call pages', () => {
	test.each(CASES)('%s has the shape of %s %s in openapi.json', (name, method, route) => {
		expect(check(answerSchema(method, route), fixture(name))).toEqual([]);
	});
});
