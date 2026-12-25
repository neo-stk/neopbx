// @vitest-environment node
/**
 * The Admin Home fixtures (tests/fixtures/home) have exactly the shape of
 * GET /api/console/home in neopbx-server/openapi/openapi.json, so unit tests
 * and fixture-mode browser tests never drift from the server contract.
 */
import { describe, expect, test } from 'vitest';
import { answerSchema, check, fixtureOf } from '../helpers/openapi.ts';

const fixture = fixtureOf('home');

describe('the fixtures of Admin Home', () => {
	test.each(['running', 'setup', 'healthy'])(
		'%s has the shape of GET /api/console/home in openapi.json',
		(name) => {
			expect(check(answerSchema('get', '/api/console/home'), fixture(name))).toEqual([]);
		}
	);
});
