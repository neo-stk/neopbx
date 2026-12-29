/**
 * Unified draft model for Settings > Backup and updates.
 * Combines backup schedule (backup.run), the update channel and daily look
 * (server.config), storage thresholds (server.config), system alert
 * notifications (server.config) and standby server settings
 * (backup.restore) into one SettingsDraft with one Save bar.
 */

import type { BackupSchedule } from '#lib/api/backups.ts';
import type {
	AlertSettings,
	CHANNELS,
	ROLES,
	Standby,
	StorageReport,
	UpdateStatus
} from '#lib/api/system.ts';
import { scheduleValues, type ScheduleValues } from '#lib/backups/backups.ts';

export type StandbyRole = (typeof ROLES)[number];

export interface BackupDraftValues {
	[key: string]: unknown;
	sched_enabled: boolean;
	sched_frequency: ScheduleValues['frequency'];
	sched_time: string;
	sched_weekday: number;
	sched_keep_count: number;
	sched_keep_days: number;
	sched_leave_out: string[];
	sched_target_ids: string[];
	sched_passphrase: string;
	sched_remove_passphrase: boolean;
	upd_channel: (typeof CHANNELS)[number];
	upd_check_enabled: boolean;
	stor_low_free_percent: number;
	stor_full_free_percent: number;
	alert_topics: Record<string, boolean>;
	alert_to_admins: boolean;
	alert_addresses: string;
	alert_interval_minutes: number;
	standby_role: StandbyRole;
	standby_active_url: string;
	standby_target_id: string;
	standby_sync_minutes: number;
	standby_probe_seconds: number;
	standby_failures_to_take_over: number;
	standby_auto_take_over: boolean;
	standby_witness: boolean;
	standby_hook: string;
	standby_passphrase: string;
}

export function buildBackupDraftValues(parts: {
	schedule: BackupSchedule | null;
	updates?: UpdateStatus | null;
	storage: StorageReport | null;
	alerts: AlertSettings | null;
	standby: Standby | null;
}): BackupDraftValues {
	const sc = scheduleValues(parts.schedule);
	const topics = parts.alerts ? Object.fromEntries(parts.alerts.topics.map((x) => [x.key, x.on])) : {};
	return {
		sched_enabled: sc.enabled,
		sched_frequency: sc.frequency,
		sched_time: sc.time,
		sched_weekday: sc.weekday,
		sched_keep_count: sc.keep_count,
		sched_keep_days: sc.keep_days,
		sched_leave_out: sc.leave_out,
		sched_target_ids: sc.target_ids,
		sched_passphrase: '',
		sched_remove_passphrase: false,
		upd_channel: parts.updates?.channel ?? 'stable',
		upd_check_enabled: parts.updates?.check_enabled ?? true,
		stor_low_free_percent: parts.storage?.thresholds.low_free_percent ?? 15,
		stor_full_free_percent: parts.storage?.thresholds.full_free_percent ?? 5,
		alert_topics: topics,
		alert_to_admins: parts.alerts?.to_admins ?? true,
		alert_addresses: parts.alerts?.addresses.join('\n') ?? '',
		alert_interval_minutes: parts.alerts?.interval_minutes ?? 60,
		standby_role: parts.standby?.role ?? 'active',
		standby_active_url: parts.standby?.active_url ?? '',
		standby_target_id: parts.standby?.target_id ?? '',
		standby_sync_minutes: parts.standby?.sync_minutes ?? 15,
		standby_probe_seconds: parts.standby?.probe_seconds ?? 30,
		standby_failures_to_take_over: parts.standby?.failures_to_take_over ?? 6,
		standby_auto_take_over: parts.standby?.auto_take_over ?? false,
		standby_witness: parts.standby?.witness ?? true,
		standby_hook: parts.standby?.hook ?? '',
		standby_passphrase: ''
	};
}

export function extractScheduleValues(v: BackupDraftValues): ScheduleValues {
	return {
		enabled: v.sched_enabled,
		frequency: v.sched_frequency,
		time: v.sched_time,
		weekday: v.sched_weekday,
		keep_count: v.sched_keep_count,
		keep_days: v.sched_keep_days,
		leave_out: [...v.sched_leave_out],
		target_ids: [...v.sched_target_ids],
		passphrase: v.sched_passphrase,
		remove_passphrase: v.sched_remove_passphrase
	};
}
