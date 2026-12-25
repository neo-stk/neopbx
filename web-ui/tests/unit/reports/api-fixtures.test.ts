// @vitest-environment node
/**
 * The reports pages' fixtures (tests/fixtures/reports, recorded from a
 * seeded server) have exactly the shapes of
 * neopbx-server/openapi/openapi.json, and the console's schemas read them.
 */
import * as v from 'valibot';
import { describe, expect, test } from 'vitest';
import { CallRecordOutput, EventPage, LogSettings } from '../../../src/lib/api/logs.ts';
import {
	ReportDefinitionPage,
	ReportFilters,
	ReportResult,
	ReportRunPage,
	ReportSchedulePage
} from '../../../src/lib/api/reports.ts';
import { answerSchema, check, fixtureOf } from '../helpers/openapi.ts';

const fixture = fixtureOf('reports');

const CASES: [string, string, string, v.GenericSchema][] = [
	['definitions', 'get', '/api/reports', ReportDefinitionPage],
	['filters', 'get', '/api/reports/filters', ReportFilters],
	['queue-performance', 'get', '/api/reports/{id}', ReportResult],
	['abandoned', 'get', '/api/reports/{id}', ReportResult],
	['by-direction', 'get', '/api/reports/{id}', ReportResult],
	['schedules', 'get', '/api/report-schedules', ReportSchedulePage],
	['runs', 'get', '/api/report-schedules/{id}/runs', ReportRunPage],
	['events', 'get', '/api/event-log', EventPage],
	['log-settings', 'get', '/api/settings/logs', LogSettings],
	['call-records', 'get', '/api/settings/call-records', CallRecordOutput]
];

describe('the fixtures of the reports pages', () => {
	test.each(CASES)('%s has the shape of %s %s in openapi.json', (name, method, route) => {
		expect(check(answerSchema(method, route), fixture(name))).toEqual([]);
	});

	test.each(CASES)('the console reads %s', (name, _m, _r, schema) => {
		const body = fixture(name) as { data: unknown };
		expect(v.safeParse(schema, body.data).success).toBe(true);
	});

	test('a report answers its columns, its rows and its totals', () => {
		const r = v.parse(ReportResult, (fixture('queue-performance') as { data: unknown }).data);
		expect(r.columns.map((c) => c.key)).toContain('handled_percent');
		expect(r.items.find((row) => row.queue === '700')?.received).toBe(48);
		expect(r.totals?.received).toBe(48);
	});
});
