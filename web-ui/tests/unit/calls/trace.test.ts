// @vitest-environment node
import fs from 'node:fs';
import path from 'node:path';
import { describe, expect, test } from 'vitest';
import type { CallTraceStep } from '#lib/api/calls.ts';
import { traceRows } from '#lib/calls/trace.ts';

const en = JSON.parse(
	fs.readFileSync(
		path.resolve(__dirname, '../../../../neopbx-server/console/static/files/lang/en.json'),
		'utf8'
	)
);
const openapi = JSON.parse(
	fs.readFileSync(path.resolve(__dirname, '../../../../neopbx-server/openapi/openapi.json'), 'utf8')
);
const t = (key: string) => {
	const text = key.split('.').reduce<unknown>((o, k) => (o as Record<string, unknown> | undefined)?.[k], en);
	if (typeof text !== 'string') throw new Error(`no text ${key}`);
	return text;
};
const step = (s: Partial<CallTraceStep>): CallTraceStep => ({
	at: '2026-12-04T10:00:00.000Z',
	kind: 'line',
	target_kind: '',
	target_id: '',
	target_name: '',
	hidden: false,
	result: '',
	cause: 0,
	...s
});
const say = (...steps: CallTraceStep[]) =>
	traceRows(steps, '2026-12-04T10:00:00.000Z', t).map((r) =>
		[r.at / 1000, r.what, r.name, r.result].filter((x) => x !== '').join(' | ')
	);

describe('why a call went where it went', () => {
	test('an outside call names its rule and the trunks it tried', () => {
		expect(
			say(
				step({ kind: 'dialled', result: 'outbound' }),
				step({
					kind: 'outbound_rule',
					target_kind: 'outbound_rule',
					target_id: '1',
					target_name: 'Out',
					result: 'used'
				}),
				step({ target_kind: 'trunk', target_id: '3', target_name: 'Plusnet', result: 'not_registered' }),
				step({ target_kind: 'trunk', target_id: '4', target_name: 'Telekom', result: 'outbound_off' }),
				step({
					at: '2026-12-04T10:00:04.000Z',
					target_kind: 'trunk',
					target_id: '5',
					target_name: 'easybell',
					result: 'unavailable',
					cause: 34
				})
			)
		).toEqual([
			'0 | Called number | Outbound',
			'0 | Outbound rule | Out | used',
			'0 | Trunk | Plusnet | not tried: not registered',
			'0 | Trunk | Telekom | not tried: it takes no outbound calls',
			'4 | Trunk | easybell | not reachable'
		]);
	});

	test('a call that came in on another trunk names both (#3456)', () => {
		const trunk = { kind: 'incoming_line', target_kind: 'trunk' };
		expect(
			say(
				step({ ...trunk, target_name: 'Telekom', result: 'other_line' }),
				step({ ...trunk, target_name: 'Plusnet', result: 'taken' })
			)
		).toEqual(['0 | Trunk | Telekom | a number of another trunk', '0 | Trunk | Plusnet | took the call']);
	});

	test('a destination says its kind, an outside number and a hidden one no more than that', () => {
		expect(
			say(
				step({ kind: 'number', result: 'known' }),
				step({ kind: 'hours', target_kind: 'schedule', target_name: 'Support', result: 'closed' }),
				step({ kind: 'destination', target_kind: 'queue', target_name: '600 Support' }),
				step({ kind: 'forward', target_kind: 'external_number' }),
				step({ kind: 'destination', target_kind: 'extension', hidden: true })
			)
		).toEqual([
			'0 | Office hours | Support | Closed',
			'0 | Sent to | Queue 600 Support',
			'0 | Forwarded to | Outside number',
			'0 | Sent to | Extension not visible to you'
		]);
	});

	test('every kind of step the API names has a text', () => {
		const kinds: string[] = openapi.components.schemas.CallTraceStep.properties.kind.enum;
		expect(kinds.length).toBeGreaterThan(9);
		for (const kind of kinds) expect(say(step({ kind }))[0]).not.toContain(` | ${kind}`);
	});
});
