// @vitest-environment node
import { describe, expect, it } from 'vitest';
import type { ReportSchedule } from '#lib/api/reports.ts';
import {
	runTone,
	scheduleBodyFrom,
	scheduleFormFrom,
	scheduleProblems,
	whenKey
} from '#lib/reports/schedule.ts';

const saved: ReportSchedule = {
	id: '3',
	department_id: '1',
	owner_id: '1',
	owner_name: 'Clara Fernhill',
	name: 'Support queue, weekly',
	report_id: 'queue_performance',
	params: { queue_id: '1' },
	format: 'pdf',
	frequency: 'weekly',
	hour: 7,
	weekday: 1,
	month_day: 1,
	time_zone: 'Europe/Berlin',
	enabled: true,
	recipients: [{ account_id: '1', name: 'Clara Fernhill', email: 'clara@fernhill.example' }],
	next_run_at: '2026-12-14T06:00:00.000Z',
	last_run_at: null,
	last_status: 'sent',
	created_at: '2026-11-20T09:00:00.000Z',
	updated_at: '2026-11-20T09:00:00.000Z'
};

describe('the schedule form', () => {
	it('starts a new schedule from the report and filters on screen, sent to the reader', () => {
		const f = scheduleFormFrom(null, {
			report_id: 'calls_by_hour',
			params: { direction: 'inbound' },
			recipient: '9',
			name: 'Calls by hour'
		});
		expect(f).toMatchObject({
			report_id: 'calls_by_hour',
			params: { direction: 'inbound' },
			recipient_ids: ['9'],
			frequency: 'weekly',
			format: 'pdf'
		});
	});

	it('goes out hourly to ten people at most', () => {
		const f = {
			...scheduleFormFrom(saved, { report_id: '', params: {}, recipient: '', name: '' }),
			frequency: 'hourly' as const,
			recipient_ids: Array.from({ length: 11 }, (_, i) => String(i))
		};
		expect(Object.keys(scheduleProblems(f))).toEqual(['recipient_ids']);
		expect(scheduleProblems({ ...f, recipient_ids: f.recipient_ids.slice(1) })).toEqual({});
		expect(whenKey({ ...saved, frequency: 'hourly' }).key).toBe('reports.frequency_hourly');
	});

	it('says what is missing', () => {
		const f = scheduleFormFrom(null, { report_id: '', params: {}, recipient: '', name: ' ' });
		expect(Object.keys(scheduleProblems(f)).sort()).toEqual(['name', 'recipient_ids', 'report_id']);
		expect(
			scheduleProblems({
				...scheduleFormFrom(saved, { report_id: '', params: {}, recipient: '', name: '' }),
				frequency: 'monthly',
				month_day: 31
			})
		).toEqual({
			month_day: 'reports.schedule_month_day_invalid'
		});
	});

	it('sends everything for a new schedule and only the changes for one that exists', () => {
		const f = scheduleFormFrom(saved, { report_id: '', params: {}, recipient: '', name: '' });
		expect(scheduleBodyFrom(f, saved)).toEqual({});
		expect(scheduleBodyFrom({ ...f, hour: 8, recipient_ids: ['1', '4'] }, saved)).toEqual({
			hour: 8,
			recipient_ids: ['1', '4']
		});
		expect(Object.keys(scheduleBodyFrom(f, null))).toContain('report_id');
	});

	it('says how often it goes out', () => {
		expect(whenKey(saved)).toEqual({ key: 'reports.when_weekly', weekday: 1, day: 1, hour: 7 });
		expect(whenKey({ ...saved, frequency: 'weekly', weekday: 7 }).weekday).toBe(0);
		expect(whenKey({ ...saved, frequency: 'monthly' }).key).toBe('reports.when_monthly');
	});

	it('gives each run status its tone', () => {
		expect(runTone('sent')).toBe('good');
		expect(runTone('failed')).toBe('danger');
		expect(runTone('skipped')).toBe('warning');
		expect(runTone('')).toBe('neutral');
	});
});
