// @vitest-environment node
import { describe, expect, it } from 'vitest';
import type { ReportDefinition } from '#lib/api/reports.ts';
import {
	cellText,
	groupedReports,
	peopleColumns,
	periodOf,
	presetOf,
	recordChoices,
	reportQuery,
	reportViewFromParams,
	reportViewSearch,
	shownParams,
	totalsRow
} from '#lib/reports/view.ts';
import { fixtureOf } from '../helpers/openapi.ts';

const def: ReportDefinition = {
	id: 'queue_sla',
	group: 'queues',
	group_name: 'Queues',
	name: 'SLA',
	list: false,
	params: [
		{ name: 'department_id', label: 'Department', choices: [] },
		{ name: 'queue_id', label: 'Queue', choices: [] },
		{ name: 'sla_seconds', label: 'SLA time (s)', choices: [] }
	],
	columns: [
		{ key: 'queue_id', label: 'Queue', type: 'text' },
		{ key: 'queue', label: 'Queue', type: 'text' },
		{ key: 'calls', label: 'Calls', type: 'count' }
	]
};

const week = (w: number, y: number) => `W${w}/${y}`;
const fixture = fixtureOf('reports');

describe('the view in the address', () => {
	it('reads what it knows and leaves out what does not read', () => {
		const v = reportViewFromParams(
			new URLSearchParams('report=queue_sla&from=2026-12-01&to=yesterday&queue_id=7&page=3&colour=red')
		);
		expect(v).toEqual({
			report: 'queue_sla',
			from: '2026-12-01',
			to: '',
			params: { queue_id: '7' },
			page: 3
		});
		expect(reportViewFromParams(new URLSearchParams('report=DROP TABLE')).report).toBe('');
	});

	it('writes only what is set, so a link shows the same report', () => {
		const v = {
			report: 'queue_sla',
			from: '2026-12-01',
			to: '2026-12-07',
			params: { queue_id: '7', sla_seconds: '' },
			page: 1
		};
		const search = reportViewSearch(v);
		expect(search).toBe('?report=queue_sla&from=2026-12-01&to=2026-12-07&queue_id=7');
		expect(reportViewFromParams(new URLSearchParams(search))).toEqual({ ...v, params: { queue_id: '7' } });
	});

	it('sends the filters the report takes and the last seven days by default', () => {
		const q = reportQuery(
			{ report: 'queue_sla', from: '', to: '', params: { queue_id: '7', direction: 'inbound' }, page: 1 },
			def,
			'Europe/Berlin'
		);
		expect(q.queue_id).toBe('7');
		expect(q.direction).toBeUndefined();
		expect(q.time_zone).toBe('Europe/Berlin');
		expect(q.from && q.to && q.from < q.to).toBe(true);
		expect(shownParams(def)).toEqual(['department_id', 'queue_id', 'sla_seconds']);
	});
});

describe('periods', () => {
	it('works out each preset from today', () => {
		expect(periodOf('today', '2026-12-09')).toEqual({ from: '2026-12-09', to: '2026-12-09' });
		expect(periodOf('yesterday', '2026-12-01')).toEqual({ from: '2026-11-30', to: '2026-11-30' });
		expect(periodOf('last_7_days', '2026-12-09')).toEqual({ from: '2026-12-03', to: '2026-12-09' });
		expect(periodOf('this_month', '2026-12-09')).toEqual({ from: '2026-12-01', to: '2026-12-09' });
		expect(periodOf('last_month', '2026-03-15')).toEqual({ from: '2026-02-01', to: '2026-02-28' });
		expect(periodOf('last_month', '2026-01-15')).toEqual({ from: '2025-12-01', to: '2025-12-31' });
	});

	it('names the preset of a period, else custom', () => {
		expect(presetOf('', '', '2026-12-09')).toBe('last_7_days');
		expect(presetOf('2026-11-01', '2026-11-30', '2026-12-09')).toBe('last_month');
		expect(presetOf('2026-11-02', '2026-11-30', '2026-12-09')).toBe('custom');
	});
});

describe('cells', () => {
	it('writes each type for people', () => {
		expect(cellText('count', 1234, {}, week)).toMatch(/1.234|1,234/);
		expect(cellText('duration_ms', 125000, {}, week)).toMatch(/2.*5/);
		expect(cellText('percent', 33.3, {}, week)).toMatch(/33[.,]3/);
		expect(cellText('word', 'inbound', { inbound: 'Inbound' }, week)).toBe('Inbound');
		expect(cellText('word', 'other', {}, week)).toBe('other');
		expect(cellText('period', '2026-W50', {}, week)).toBe('W50/2026');
		expect(cellText('count', null, {}, week)).toBe('');
		expect(cellText('weekday', 7, {}, week)).toMatch(/Sun/);
		expect(cellText('weekday', 1, {}, week)).toMatch(/Mon/);
	});

	it('rounds a duration to the nearest second, as the PDF and CSV do', () => {
		// The same values as reports/value_test.go reads in a PDF: "0:14", "0:53"
		expect(cellText('duration_ms', 13600, {}, week)).toMatch(/^14\s*sec/);
		expect(cellText('duration_ms', 13400, {}, week)).toMatch(/^13\s*sec/);
		const abandoned = fixture('abandoned') as { data: { totals: { wait_ms: number } } };
		expect(abandoned.data.totals.wait_ms).toBe(52998);
		expect(cellText('duration_ms', abandoned.data.totals.wait_ms, {}, week)).toMatch(/^53\s*sec/);
	});

	it('shows no ids, and puts the totals label into the first column without a total', () => {
		expect(peopleColumns(def.columns).map((c) => c.key)).toEqual(['queue', 'calls']);
		const row = totalsRow({ queue: null, calls: 12 }, peopleColumns(def.columns), 'Total');
		expect(row).toEqual({ queue: 'Total', calls: 12 });
		expect(totalsRow(null, def.columns, 'Total')).toBeNull();
	});

	it('names records with their number', () => {
		const filters = {
			departments: [{ id: '2', name: 'Support', number: '' }],
			extensions: [{ id: '5', name: 'Mira Novak', number: '300' }],
			queues: [],
			trunks: [],
			ring_groups: [],
			ivr_menus: [],
			inbound_rules: [{ id: '7', name: 'Partners', number: '+493023125101' }],
			tags: ['VIP']
		};
		expect(recordChoices(filters, 'extension_id')).toEqual([{ value: '5', label: '300 Mira Novak' }]);
		expect(recordChoices(filters, 'department_id')).toEqual([{ value: '2', label: 'Support' }]);
		expect(recordChoices(filters, 'direction')).toEqual([]);
		expect(recordChoices(filters, 'inbound_rule_id')).toEqual([
			{ value: '7', label: '+493023125101 Partners' }
		]);
		expect(recordChoices(filters, 'tag')).toEqual([{ value: 'VIP', label: 'VIP' }]);
	});

	it('groups the catalogue in its order', () => {
		const g = groupedReports([
			def,
			{ ...def, id: 'calls_by_hour', group: 'calls', group_name: 'Calls' },
			{ ...def, id: 'queue_team' }
		]);
		expect(g.map((x) => [x.group, x.reports.length])).toEqual([
			['queues', 2],
			['calls', 1]
		]);
	});
});
