// @vitest-environment node
import * as v from 'valibot';
import { expect, test } from 'vitest';
import { wrapped } from '../../../src/lib/api/client.ts';
import { Relay } from '../../../src/lib/api/mobile-push.ts';
import { fixtureOf } from '../helpers/openapi.ts';

const schema = wrapped(Relay);
const settings = v.parse(schema, fixtureOf('settings')('push-relay'));

test('rejects unknown modes and an omitted failure count', () => {
	expect(v.safeParse(schema, { success: true, data: { ...settings, mode: 'other' } }).success).toBe(false);
	const withoutFailures = structuredClone(settings);
	Reflect.deleteProperty(withoutFailures.delivery, 'failed');
	expect(v.safeParse(schema, { success: true, data: withoutFailures }).success).toBe(false);
});
