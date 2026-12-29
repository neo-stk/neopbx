// @vitest-environment node
import { describe, expect, test } from 'vitest';
import {
	buildSecurityDraftValues,
	changedFieldsWithPrefix,
	extractPrefixed
} from '../../../src/routes/(console)/admin/settings/security/security-draft.ts';
import {
	buildBackupDraftValues,
	extractScheduleValues
} from '../../../src/routes/(console)/admin/settings/backup/backup-draft.ts';

describe('security-draft', () => {
	test('prefixes all five setting domains and extracts only changed keys per domain', () => {
		const values = buildSecurityDraftValues({
			account: null,
			ldap: null,
			password: {
				min_length: 12,
				require_mixed_case: true,
				require_digit: true,
				require_symbol: false,
				refuse_common: true,
				refuse_username: true
			},
			protection: null,
			limits: null
		});
		expect(values.pwd_min_length).toBe(12);
		expect(values.pwd_require_digit).toBe(true);
		expect(
			changedFieldsWithPrefix(['acct_idle_minutes', 'pwd_min_length', 'lim_max_call_minutes'], 'acct_')
		).toEqual(['idle_minutes']);
		expect(changedFieldsWithPrefix(['acct_idle_minutes', 'pwd_min_length'], 'ldap_')).toEqual([]);
		const extracted = extractPrefixed<{ min_length: number; require_digit: boolean }>('pwd_', values);
		expect(extracted.min_length).toBe(12);
		expect(extracted.require_digit).toBe(true);
	});
});

describe('backup-draft', () => {
	test('combines schedule, storage, alerts and standby with safe defaults and extracts schedule round-trip', () => {
		const values = buildBackupDraftValues({
			schedule: {
				revision: 'saved',
				enabled: true,
				frequency: 'weekly',
				time: '03:15',
				weekday: 2,
				keep_count: 14,
				keep_days: 30,
				leave_out: ['recordings'],
				target_ids: ['t1'],
				passphrase_set: true,
				next_run_at: '2026-12-10T03:15:00.000Z',
				time_zone: 'Europe/Berlin'
			},
			storage: null,
			alerts: null,
			standby: null
		});
		expect(values.sched_enabled).toBe(true);
		expect(values.sched_frequency).toBe('weekly');
		expect(values.stor_low_free_percent).toBe(15);
		expect(values.standby_role).toBe('active');
		const sched = extractScheduleValues(values);
		expect(sched.leave_out).toEqual(['recordings']);
		expect(sched.target_ids).toEqual(['t1']);
		expect(sched.time).toBe('03:15');
	});
});
