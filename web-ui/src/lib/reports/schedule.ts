/**
 * The scheduled reports' logic without a DOM: the form of a schedule, its
 * checks, the body it sends, how often it goes out in words, and the tone
 * of a run's status.
 */

import type { Frequency, ReportFormat, ReportRun, ReportSchedule, ScheduleBody } from '#lib/api/reports.ts';

export interface ScheduleForm {
	name: string;
	report_id: string;
	params: Record<string, string>;
	format: ReportFormat;
	frequency: Frequency;
	hour: number;
	weekday: number;
	month_day: number;
	time_zone: string;
	enabled: boolean;
	recipient_ids: string[];
}

/** The form of a schedule, or of a new one for a report with its filters and the reader as recipient */
export function scheduleFormFrom(
	s: ReportSchedule | null,
	start: { report_id: string; params: Record<string, string>; recipient: string; name: string }
): ScheduleForm {
	if (s) {
		return {
			name: s.name,
			report_id: s.report_id,
			params: { ...s.params },
			format: s.format,
			frequency: s.frequency,
			hour: s.hour,
			weekday: s.weekday,
			month_day: s.month_day,
			time_zone: s.time_zone,
			enabled: s.enabled,
			recipient_ids: s.recipients.map((r) => r.account_id)
		};
	}
	return {
		name: start.name,
		report_id: start.report_id,
		params: { ...start.params },
		format: 'pdf',
		frequency: 'weekly',
		hour: 7,
		weekday: 1,
		month_day: 1,
		time_zone: '',
		enabled: true,
		recipient_ids: start.recipient ? [start.recipient] : []
	};
}

/** What is wrong with a form, as language keys by field */
export function scheduleProblems(f: ScheduleForm): Record<string, string> {
	const out: Record<string, string> = {};
	if (!f.name.trim() || f.name.trim().length > 120) out.name = 'reports.schedule_name_required';
	if (!f.report_id) out.report_id = 'reports.schedule_report_required';
	if (f.recipient_ids.length === 0) out.recipient_ids = 'reports.schedule_recipients_required';
	if (f.recipient_ids.length > 50) out.recipient_ids = 'reports.schedule_recipients_too_many';
	if (f.frequency === 'hourly' && f.recipient_ids.length > 10) {
		out.recipient_ids = 'api_errors.report_schedule_hourly_recipients';
	}
	if (!Number.isInteger(f.hour) || f.hour < 0 || f.hour > 23) out.hour = 'reports.schedule_hour_invalid';
	if (f.frequency === 'monthly' && (!Number.isInteger(f.month_day) || f.month_day < 1 || f.month_day > 28)) {
		out.month_day = 'reports.schedule_month_day_invalid';
	}
	return out;
}

/** The body a form sends: all of it for a new schedule, the changes for one that exists */
export function scheduleBodyFrom(f: ScheduleForm, s: ReportSchedule | null): ScheduleBody {
	const full: ScheduleBody = {
		name: f.name.trim(),
		report_id: f.report_id,
		params: f.params,
		format: f.format,
		frequency: f.frequency,
		hour: f.hour,
		weekday: f.weekday,
		month_day: f.month_day,
		time_zone: f.time_zone,
		enabled: f.enabled,
		recipient_ids: f.recipient_ids
	};
	if (!s) return full;
	const out: ScheduleBody = {};
	const before = scheduleFormFrom(s, { report_id: '', params: {}, recipient: '', name: '' });
	const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);
	for (const key of Object.keys(full) as (keyof ScheduleBody)[]) {
		const now = full[key];
		const was = key === 'name' ? before.name : before[key as keyof ScheduleForm];
		if (!same(now, was)) (out as Record<string, unknown>)[key] = now;
	}
	return out;
}

const WHEN_KEY: Readonly<Record<Frequency, string>> = {
	hourly: 'reports.frequency_hourly',
	daily: 'reports.when_daily',
	weekly: 'reports.when_weekly',
	monthly: 'reports.when_monthly'
};

/**
 * How often a schedule goes out, as a language key with its values:
 * every hour, daily at an hour, weekly on a weekday, monthly on a day
 */
export function whenKey(s: Pick<ReportSchedule, 'frequency' | 'hour' | 'weekday' | 'month_day'>): {
	key: string;
	weekday: number;
	day: number;
	hour: number;
} {
	return {
		key: WHEN_KEY[s.frequency],
		weekday: s.weekday % 7,
		day: s.month_day,
		hour: s.hour
	};
}

/** The tone of a run's status */
export function runTone(status: ReportRun['status'] | ''): 'good' | 'danger' | 'warning' | 'neutral' {
	if (status === 'sent') return 'good';
	if (status === 'failed') return 'danger';
	if (status === 'skipped') return 'warning';
	return 'neutral';
}

/** The language keys of a run's status and of why a run sent nothing */
export const RUN_STATUS_KEY: Readonly<Record<string, string>> = {
	sent: 'reports.run_sent',
	failed: 'reports.run_failed',
	skipped: 'reports.run_skipped',
	empty: 'reports.run_empty'
};

export const RUN_ERROR_KEY: Readonly<Record<string, string>> = {
	owner_gone: 'reports.run_error_owner_gone',
	owner_no_permission: 'reports.run_error_owner_no_permission',
	mail_not_configured: 'reports.run_error_mail_not_configured',
	no_recipients: 'reports.run_error_no_recipients',
	recipients_failed: 'reports.run_error_recipients_failed',
	report_failed: 'reports.run_error_report_failed',
	report_not_found: 'reports.run_error_report_failed'
};

export const FREQUENCY_KEY: Readonly<Record<Frequency, string>> = {
	hourly: 'reports.frequency_hourly',
	daily: 'reports.frequency_daily',
	weekly: 'reports.frequency_weekly',
	monthly: 'reports.frequency_monthly'
};
