/**
 * Admin Home (GET /api/console/home): needs-attention items, summary figures,
 * recent audit activity and the first-run setup guide, shaped by the signed-in
 * admin's permissions and department scope. Shapes match openapi.json
 * (ConsoleHome).
 */

import * as v from 'valibot';
import { api, wrapped } from './client.ts';

export const HOME_MODES = ['running', 'setup'] as const;
export type HomeMode = (typeof HOME_MODES)[number];

export const ATTENTION_SEVERITIES = ['critical', 'warning'] as const;
export type AttentionSeverity = (typeof ATTENTION_SEVERITIES)[number];

export const ATTENTION_KINDS = [
	'phone_engine_down',
	'phone_engine_off',
	'phone_login_pending',
	'lines_down',
	'lines_on_second_server',
	'emergency',
	'people_unreachable',
	'voicemail_full',
	'backup_failed',
	'backup_overdue',
	'disk_full',
	'disk_low',
	'certificate_expired',
	'certificate_expiring',
	'directory_certificate_expiring',
	'recording_storage_full',
	'call_flow_messages_lost',
	'clock_wrong',
	'mail_failing',
	'update_ready',
	'emails_unconfirmed',
	'emails_duplicate',
	'directory_accounts_disabled',
	'directory_check_held',
	'directory_accounts_unchecked',
	'rtp_blocked_port',
	'nat_address',
	'line_addresses_cut',
	'bridge_without_limit',
	'rtp_too_small',
	'outside_calls_without_department',
	'music_unreadable',
	'sound_packs_missing',
	'call_records_not_written',
	'lookup_sign_in_needed',
	'recordings_behind',
	'recordings_without_call',
	'files_away',
	'recordings_waiting',
	'files_waiting',
	'meeting_recordings_lost',
	'meeting_recordings_cut',
	'meeting_recordings_failed',
	'call_flow_messages_capped',
	'call_flow_numbers_internal',
	'dial_code_emergency',
	'number_emergency',
	'phone_config_not_loaded',
	'site_emergency_line',
	'site_own_line',
	'asterisk_outdated',
	'asterisk_update',
	'opus_missing',
	'sip_requests_limited',
	'address_blocked',
	'emergency_line_caller_id',
	'plain_http_open',
	'devices_without_tls',
	'handsets_differ',
	'certificate_waits_for_phones',
	'phones_not_back',
	'phones_without_authority',
	'phones_cannot_check',
	'phone_maker_authority_ending',
	'appliance_security_updates',
	'appliance_restart_waiting',
	'appliance_clock_not_synced',
	'appliance_backup_on_vm_only',
	'appliance_update_rolled_back',
	'live_chat_widget_full',
	'chat_archive_behind',
	'voicemail_archive_failed',
	'fax_archive_failed',
	'fax_printer_stopped',
	'fax_printer_left',
	'recording_archive_failed',
	'recordings_not_archived',
	'recordings_not_deleted',
	'files_without_entry',
	'backup_target_away',
	'backup_target_moved',
	'backup_targets_same_place',
	'backup_target_other_server',
	'standby_sync_failed',
	'standby_takeover_unfinished',
	'malware_check_failing',
	'voicemail_wrong_pins',
	'phone_identity_changed',
	'phone_certificate_ended',
	'call_settings_old'
] as const;
export type AttentionKind = (typeof ATTENTION_KINDS)[number];

export const SETUP_STEP_KEYS = ['connect_line', 'add_numbers', 'add_people', 'route_calls'] as const;
export type SetupStepKey = (typeof SETUP_STEP_KEYS)[number];

export const HomeAttentionItem = v.object({
	kind: v.picklist(ATTENTION_KINDS),
	severity: v.picklist(ATTENTION_SEVERITIES),
	count: v.number(),
	href: v.string(),
	details: v.record(v.string(), v.string())
});
export type HomeAttentionItem = v.InferOutput<typeof HomeAttentionItem>;

export const HomePeopleFigure = v.object({
	reachable: v.number(),
	count: v.number(),
	href: v.string()
});
export type HomePeopleFigure = v.InferOutput<typeof HomePeopleFigure>;

export const HomeLinesFigure = v.object({
	registered: v.number(),
	count: v.number(),
	href: v.string()
});
export type HomeLinesFigure = v.InferOutput<typeof HomeLinesFigure>;

export const HomeLiveCallsFigure = v.object({
	count: v.number(),
	href: v.string()
});
export type HomeLiveCallsFigure = v.InferOutput<typeof HomeLiveCallsFigure>;

export const HomeVersionFigure = v.object({
	current: v.string(),
	available: v.nullable(v.string()),
	href: v.string()
});
export type HomeVersionFigure = v.InferOutput<typeof HomeVersionFigure>;

export const HomeFigures = v.object({
	people: v.nullable(HomePeopleFigure),
	lines: v.nullable(HomeLinesFigure),
	live_calls: v.nullable(HomeLiveCallsFigure),
	version: v.nullable(HomeVersionFigure)
});
export type HomeFigures = v.InferOutput<typeof HomeFigures>;

export const HomeActivityItem = v.object({
	id: v.string(),
	at: v.string(),
	actor_name: v.string(),
	action: v.string(),
	target_type: v.string(),
	target_id: v.string(),
	summary: v.string()
});
export type HomeActivityItem = v.InferOutput<typeof HomeActivityItem>;

export const HomeSetupStep = v.object({
	key: v.picklist(SETUP_STEP_KEYS),
	done: v.boolean(),
	href: v.string(),
	summary: v.string()
});
export type HomeSetupStep = v.InferOutput<typeof HomeSetupStep>;

export const HomeSetupGuide = v.object({
	done: v.number(),
	count: v.number(),
	steps: v.array(HomeSetupStep)
});
export type HomeSetupGuide = v.InferOutput<typeof HomeSetupGuide>;

export const ConsoleHome = v.object({
	mode: v.picklist(HOME_MODES),
	server_name: v.string(),
	/** The company the first run asked for (the default department's name); "" without one */
	company: v.string(),
	attention: v.array(HomeAttentionItem),
	figures: HomeFigures,
	recent_activity: v.nullable(v.array(HomeActivityItem)),
	setup: HomeSetupGuide
});
export type ConsoleHome = v.InferOutput<typeof ConsoleHome>;

export function getConsoleHome(signal?: AbortSignal): Promise<ConsoleHome> {
	return api(wrapped(ConsoleHome), '/api/console/home', { signal });
}
