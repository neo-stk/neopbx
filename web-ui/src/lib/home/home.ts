/**
 * Admin Home presentation logic without a DOM: human-readable copy for every
 * attention condition, first-run setup step and recent audit entry, plus the
 * set of live events that trigger a refresh.
 */

import { OTHER_ACTIVE_KEY } from '#lib/system/system.ts';
import { CALL_RECORD_ERROR_KEY } from '#lib/logs/call-records.ts';
import type {
	ConsoleHome,
	HomeActivityItem,
	HomeAttentionItem,
	HomeSetupGuide,
	HomeSetupStep,
	SetupStepKey
} from '#lib/api/home.ts';
import {
	LANGUAGE_FORMATS,
	formatBytes,
	formatDate,
	formatDateTime,
	formatLocale,
	formatNumber,
	formatPercent,
	formatWords
} from '#lib/i18n/format.ts';
import { i18n, t, tn } from '#lib/i18n/i18n.svelte.ts';
import { lineWords, sinceKey } from '#lib/lines/lines.ts';
import { AUDIT_AREA_KEY } from '#lib/people/labels.ts';
import { auditArea } from '#lib/people/people.ts';

/** The detail of the site_emergency_line item by the line's state (P156a) */
const SITE_LINE_DETAIL = {
	none: 'home.att_site_line_detail_none',
	off: 'home.att_site_line_detail_off',
	down: 'home.att_site_line_detail_down'
} as const;

/** The detail of the meeting_recordings_failed item by the last one's reason */
const MEETING_FAILED_KEY: Record<string, string> = {
	disk_full: 'home.att_meeting_failed_disk_full',
	not_writable: 'home.att_meeting_failed_not_writable',
	drive_away: 'home.att_meeting_failed_drive_away'
};

export interface AttentionCopy {
	title: string;
	detail: string;
	actionLabel: string;
}

export interface SetupStepCopy {
	title: string;
	description: string;
	actionLabel: string;
}

/** Live event types that change what Admin Home shows */
const RELOAD_TYPES = new Set([
	'call.started',
	'call.ended',
	'device.registration',
	'trunk.state',
	'pbx.link',
	'settings.readings',
	'voicemail.message_created',
	'voicemail.message_deleted',
	'voicemail.box_updated',
	'app_enrolment.redeemed',
	'resync'
]);

export function reloadsHome(type: string): boolean {
	return RELOAD_TYPES.has(type);
}

/**
 * Live event types that can change the attention items, and so the count
 * beside Home in the sidebar. Calls only move the live calls figure, so
 * they do not reload the count on every Admin page.
 */
export function changesHomeAttention(type: string): boolean {
	return RELOAD_TYPES.has(type) && !type.startsWith('call.');
}

/** Key of the first undone setup step (the only one that gets the primary action) */
export function nextSetupStepKey(setup: HomeSetupGuide): SetupStepKey | null {
	return setup.steps.find((step) => !step.done)?.key ?? null;
}

/** How many visible summary figures exist for the current admin */
export function visibleFigureCount(home: ConsoleHome): number {
	let n = 0;
	if (home.figures.people) n++;
	if (home.figures.lines) n++;
	if (home.figures.live_calls) n++;
	if (home.figures.version) n++;
	return n;
}

function parseCount(raw: string | undefined): number {
	const n = Number.parseInt(raw ?? '0', 10);
	return Number.isFinite(n) && n > 0 ? n : 0;
}

function diskDetail(d: Record<string, string>): string {
	const pct = Number.parseInt(d.free_percent ?? '0', 10);
	const safePct = Number.isFinite(pct) && pct >= 0 ? pct : 0;
	const freeBytes = Number.parseInt(d.free_bytes ?? '', 10);
	const totalBytes = Number.parseInt(d.total_bytes ?? '', 10);
	if (Number.isFinite(freeBytes) && freeBytes >= 0 && Number.isFinite(totalBytes) && totalBytes > 0) {
		return `${t('system.storage.free_of', {
			free: formatBytes(freeBytes),
			total: formatBytes(totalBytes)
		})} (${formatPercent(safePct)}).`;
	}
	return t('home.att_disk_detail', { percent: formatNumber(safePct) });
}

/** The files that are missing, by their folder in the media folder */
const FILES_AWAY_TITLE: Record<string, string> = {
	recordings: 'home.att_files_recordings_title',
	fax: 'home.att_files_fax_title',
	meetings: 'home.att_files_meetings_title',
	'voicemail/greetings': 'home.att_files_greetings_title',
	custom: 'home.att_files_prompts_title',
	'menu-greetings': 'home.att_files_prompts_title',
	moh: 'home.att_files_music_title',
	chat: 'home.att_files_chat_title'
};

/** What is wrong with the external address or the local networks (#156), here and after a line's connection test */
export function natProblemText(
	problem: string,
	d: { address?: string; external?: string; network?: string; names?: string }
): string {
	const values = {
		address: d.address ?? '',
		external: d.external ?? '',
		network: d.network ?? '',
		names: d.names ?? ''
	};
	switch (problem) {
		case 'external_unknown':
			return t('home.att_nat_external_unknown', values);
		case 'external_unresolved':
			return t('home.att_nat_external_unresolved', values);
		case 'external_private':
			return t('home.att_nat_external_private', values);
		case 'external_wrong':
			return t('home.att_nat_external_wrong', values);
		case 'provider_local':
			return t('home.att_nat_provider_local', values);
		case 'phones_not_local':
			return t('home.att_nat_phones_not_local', values);
		default:
			return values.address
				? t('home.att_nat_external_missing_seen', values)
				: t('home.att_nat_external_missing', values);
	}
}

/** Folders in the media folder that take uploads, which the server refuses while their drive is away */
const UPLOAD_FOLDERS = ['voicemail/greetings', 'custom', 'menu-greetings', 'moh', 'chat'];

/** What Admin home says of a standby's witness, by its reason */
const WITNESS_KEYS = {
	suggest: ['home.att_witness_suggest_title', 'home.att_witness_suggest'],
	not_working: ['home.att_witness_not_working_title', 'home.att_witness_not_working'],
	alive: ['home.att_witness_alive_title', 'home.att_witness_alive'],
	away: ['home.att_witness_away_title', 'home.att_witness_away'],
	no_lines: ['system.standby.other_none_title', 'home.att_witness_no_lines']
} as const;

/** Plain title, detail sentence and action label for an attention item */
export function attentionCopy(item: HomeAttentionItem): AttentionCopy {
	const d = item.details;
	switch (item.kind) {
		case 'phone_config_not_loaded':
			return {
				title: t('home.att_config_title'),
				detail: t('home.att_config_detail'),
				actionLabel: t('home.att_engine_action')
			};
		case 'asterisk_outdated':
			return {
				title: t('home.att_asterisk_outdated_title'),
				detail: t('home.att_asterisk_outdated_detail'),
				actionLabel: t('home.att_engine_action')
			};
		case 'opus_missing':
			return {
				title: t('home.att_opus_missing_title'),
				detail: t('home.att_opus_missing_detail'),
				actionLabel: t('home.att_engine_action')
			};
		case 'sip_requests_limited':
			return {
				title:
					item.count > 1
						? t('home.att_sip_limited_title_many')
						: d.phone
							? t('home.att_sip_limited_title_phone', { phone: d.phone, extension: d.extension ?? '' })
							: t('home.att_sip_limited_title', { address: d.address ?? '' }),
				detail: t('home.att_sip_limited_detail'),
				actionLabel: t('home.att_sip_limited_action')
			};
		case 'address_blocked':
			return {
				title: t('home.att_blocked_title', { address: d.address ?? '', names: d.names ?? '' }),
				detail: t(d.entry ? 'home.att_blocked_detail' : 'home.att_blocked_detail_feed'),
				actionLabel: t('callrules.unblock')
			};
		case 'phone_engine_down':
			return {
				title: t('home.att_engine_down_title'),
				detail: t('home.att_engine_down_detail'),
				actionLabel: t('home.att_engine_action')
			};
		case 'phone_engine_off':
			return {
				title: t('home.att_engine_off_title'),
				detail: t('home.att_engine_off_detail'),
				actionLabel: t('home.att_engine_action')
			};
		case 'phone_login_pending':
			return {
				title: t('phones.login_pending'),
				detail: t('api_errors.pbx_login_pending'),
				actionLabel: t('home.att_engine_action')
			};
		case 'lines_down': {
			const name = d.name ?? '';
			const names = d.names ?? '';
			const title =
				item.count === 1 && name
					? t('home.att_lines_down_named', { name })
					: tn('home.att_lines_down_one', 'home.att_lines_down_other', item.count);
			// One line: why and since when, in the words of its page (lib/lines)
			const why = item.count === 1 ? lineWords({ state: 'down', reason: d.reason ?? '' }).reasonKey : '';
			const detail = why
				? `${t(why)}.${d.since ? ` ${t(sinceKey('lines.down_since', d.since_at_least === 'true'))} ${formatDateTime(d.since)}.` : ''}`
				: names
					? item.count === 1
						? t('home.att_lines_down_detail_single', { names })
						: t('home.att_lines_down_detail_many', { names })
					: t('home.att_lines_down_detail_generic');
			return { title, detail, actionLabel: t('home.att_lines_action') };
		}
		case 'lines_on_second_server': {
			const name = d.name ?? '';
			const title =
				item.count === 1 && name
					? t('home.att_lines_second_named', { name })
					: tn('home.att_lines_second_one', 'home.att_lines_second_other', item.count);
			const since =
				item.count === 1 && d.since ? ` ${t('lines.on_second_since')} ${formatDateTime(d.since)}.` : '';
			return {
				title,
				detail: t('home.att_lines_second_detail') + since,
				actionLabel: t('home.att_lines_action')
			};
		}
		case 'emergency': {
			// What an emergency call does, as the server reads the engine's order
			const gap = d.gap ?? '';
			if (gap === 'none')
				return {
					title: t('callrules.gap_none_title'),
					detail: t('lines.emergency_none'),
					actionLabel: t('home.att_emergency_action')
				};
			if (gap === 'department_trunk_off')
				return {
					title: tn(
						'home.att_emergency_dept_off_title_one',
						'home.att_emergency_dept_off_title_other',
						item.count,
						{
							department: d.department ?? ''
						}
					),
					detail: t('home.att_emergency_dept_off_detail'),
					actionLabel: t('home.att_emergency_action')
				};
			return gap === 'trunk_off'
				? {
						title: t('home.att_emergency_off_title'),
						detail: t('home.att_emergency_off_detail'),
						actionLabel: t('home.att_emergency_action')
					}
				: {
						title: t('home.att_emergency_unchosen_title'),
						detail: t('home.att_emergency_unchosen_detail'),
						actionLabel: t('home.att_emergency_action')
					};
		}
		case 'people_unreachable': {
			const offline = parseCount(d.offline);
			const noDevice = parseCount(d.no_device);
			const title = tn('home.att_people_title_one', 'home.att_people_title_other', item.count);
			let detail: string;
			if (noDevice > 0 && offline > 0) {
				detail = t('home.att_people_detail_both', {
					no_device: formatNumber(noDevice),
					offline: formatNumber(offline)
				});
			} else if (noDevice > 0) {
				detail = t('home.att_people_detail_no_device', {
					names: d.no_device_names ?? formatNumber(noDevice)
				});
			} else {
				detail = t('home.att_people_detail_offline', {
					names: d.offline_names ?? formatNumber(offline || item.count)
				});
			}
			return { title, detail, actionLabel: t('home.att_people_action') };
		}
		case 'voicemail_full': {
			const full = parseCount(d.full);
			const near = parseCount(d.nearly_full);
			const quota = d.quota ?? '';
			let title: string;
			if (full === 0 && near === 0 && quota === 'full') {
				title = t('home.att_voicemail_quota_full');
			} else if (full === 0 && near === 0 && quota === 'nearly_full') {
				title = t('home.att_voicemail_quota_near');
			} else if (full > 0) {
				title = tn('home.att_voicemail_full_one', 'home.att_voicemail_full_other', full);
			} else {
				title = tn('home.att_voicemail_near_one', 'home.att_voicemail_near_other', near || item.count);
			}
			const detail = d.names
				? t('home.att_voicemail_detail_names', { names: d.names })
				: t('home.att_voicemail_detail_generic');
			return { title, detail, actionLabel: t('home.att_voicemail_action') };
		}
		case 'live_chat_widget_full': {
			// How long the longest is full, in whole minutes (#1069)
			const title =
				item.count === 1 && d.name
					? t('home.att_live_chat_full_named', { name: d.name, duration: spelledDuration(Number(d.seconds)) })
					: tn('home.att_live_chat_full_title_one', 'home.att_live_chat_full_title_other', item.count);
			const detail =
				item.count > 1 && d.names
					? t('home.att_live_chat_full_detail_names', { names: d.names })
					: t('home.att_live_chat_full_detail');
			return { title, detail, actionLabel: t('home.att_live_chat_full_action') };
		}
		case 'phone_identity_changed':
			// One that waits for its window did not identify itself differently
			return item.count === 1 && d.name
				? {
						title: t('home.att_phone_refused_title_named', { name: d.name }),
						detail:
							d.window === 'true'
								? t('home.att_phone_cert_ended_detail', { names: d.names ?? '' })
								: t('home.att_phone_refused_detail'),
						actionLabel: t('home.att_phone_refused_action')
					}
				: {
						title: t('home.att_phone_refused_title_count', { count: formatNumber(item.count) }),
						detail: t(
							d.window === 'true'
								? 'home.att_phone_cert_ended_detail'
								: 'home.att_phone_refused_detail_names',
							{ names: d.names ?? '' }
						),
						actionLabel: t('home.att_phone_refused_action_all')
					};
		case 'phone_certificate_ended':
			return {
				title: tn('home.att_phone_cert_ended_one', 'home.att_phone_cert_ended_other', item.count),
				detail: t(
					d.required === 'true' ? 'home.att_phone_cert_ended_required' : 'home.att_phone_cert_ended_detail',
					{ names: d.names ?? '' }
				),
				actionLabel: t(
					item.count === 1 ? 'home.att_phone_refused_action' : 'home.att_phone_refused_action_all'
				)
			};
		case 'chat_archive_behind': {
			// Days behind; the last run's error only for readers with
			// backup.view, as on Chat settings (#519)
			const date = d.through ? formatDate(d.through, { style: 'long' }) : '';
			const detail =
				d.failed !== 'true'
					? t('home.att_chat_archive_detail', { date })
					: d.error
						? t('home.att_chat_archive_failed', { date, error: d.error })
						: t('home.att_chat_archive_failed_hidden', { date });
			return {
				title: tn('home.att_chat_archive_title_one', 'home.att_chat_archive_title_other', item.count),
				detail,
				actionLabel: t('home.att_chat_archive_action')
			};
		}
		case 'voicemail_archive_failed':
			return {
				title: t('home.att_voicemail_archive_title'),
				detail: d.error ?? '',
				actionLabel: t('home.att_voicemail_archive_action')
			};
		case 'fax_archive_failed':
			return {
				title: t('home.att_fax_archive_title'),
				detail: d.error ?? '',
				actionLabel: t('home.att_fax_archive_action')
			};
		case 'fax_printer_stopped':
			return {
				title: tn('home.att_fax_printer_title_one', 'home.att_fax_printer_title_other', item.count),
				detail: d.reason ? `${d.printer}: ${t(`fax.print.reason.${d.reason}`)}` : (d.printer ?? ''),
				actionLabel: item.href.includes('?fax=') ? t('fax.print.elsewhere') : t('home.att_fax_archive_action')
			};
		case 'fax_printer_left':
			return {
				title: t('home.att_fax_printer_left_title', { printer: d.printer ?? '' }),
				detail: t('home.att_fax_printer_left_detail', { computer: d.computer ?? '' }),
				actionLabel: t('home.att_fax_printer_left_action')
			};
		case 'recording_archive_failed':
			return {
				title: t('home.att_recording_archive_title'),
				detail: d.error ?? '',
				actionLabel: t('home.att_recording_full_action')
			};
		case 'recordings_not_archived': {
			const days = Math.floor((Date.now() - Date.parse(d.oldest_at ?? '')) / 86_400_000);
			return {
				title: tn('home.att_recordings_stay_title_one', 'home.att_recordings_stay_title_other', item.count),
				detail: [
					days > 0 ? t('home.att_recordings_stay_detail', { age: spelledUnit(days, 'day') }) : '',
					t('recordings.not_deleted_retry'),
					d.error ?? ''
				]
					.filter(Boolean)
					.join(' '),
				actionLabel: t('home.att_backup_action')
			};
		}
		case 'files_without_entry':
			return {
				title: tn('home.att_found_title_one', 'home.att_found_title_other', item.count),
				detail: t('home.att_found_detail', { date: formatDate(d.kept_until ?? '') }),
				actionLabel: t('home.att_backup_action')
			};
		case 'recordings_not_deleted':
			return {
				title: tn('home.att_recordings_kept_title_one', 'home.att_recordings_kept_title_other', item.count),
				detail: `${t('recordings.not_deleted_retry')} ${d.error ?? ''}`.trim(),
				actionLabel: t('home.att_recordings_kept_action')
			};
		case 'backup_target_away':
			return {
				title: t('home.att_target_away_title'),
				detail: [
					t('home.att_target_away_detail', { targets: d.targets ?? '' }),
					d.backups === 'true' ? t('home.att_target_away_backups') : '',
					t('home.att_target_new_place', { files: d.files ?? '' })
				]
					.filter(Boolean)
					.join(' '),
				actionLabel: t('home.att_backup_action')
			};
		case 'backup_target_moved':
			return {
				title: t('home.att_target_moved_title', { target: d.target ?? '' }),
				detail: `${t('home.att_target_moved_detail', { was: d.was ?? '', place: d.place ?? '' })} ${t('home.att_target_new_place', { files: d.files ?? '' })}`,
				actionLabel: t('home.att_backup_action')
			};
		case 'backup_targets_same_place':
			return {
				title: t('home.att_same_place_title', { targets: d.targets ?? '' }),
				detail: t('home.att_same_place_detail'),
				actionLabel: t('home.att_backup_action')
			};
		case 'backup_target_other_server':
			return {
				title: t('home.att_target_other_title', { targets: d.targets ?? '' }),
				detail: t('home.att_target_other_detail'),
				actionLabel: t('home.att_backup_action')
			};
		case 'meeting_recordings_lost':
			return {
				title: tn('home.att_meeting_lost_title_one', 'home.att_meeting_lost_title_other', item.count),
				detail: t('home.att_meeting_lost_detail'),
				actionLabel: t('home.att_disk_action')
			};
		case 'meeting_recordings_cut':
			return {
				title: tn('home.att_meeting_cut_title_one', 'home.att_meeting_cut_title_other', item.count),
				detail: t('home.att_meeting_cut_detail'),
				actionLabel: t('home.att_disk_action')
			};
		case 'meeting_recordings_failed':
			return {
				title: tn('home.att_meeting_failed_title_one', 'home.att_meeting_failed_title_other', item.count),
				detail: t(MEETING_FAILED_KEY[d.reason ?? ''] ?? 'home.att_meeting_failed_unknown'),
				actionLabel: t('home.att_disk_action')
			};
		case 'standby_sync_failed':
			return {
				title: t('home.att_standby_sync_title'),
				detail: `${
					d.backup_created_at
						? t('home.att_standby_sync_from', { date: formatDate(d.backup_created_at, { style: 'long' }) })
						: t('home.att_standby_sync_none')
				} ${d.error ?? ''}`.trim(),
				actionLabel: t('home.att_standby_sync_action')
			};
		case 'standby_takeover_unfinished':
			return {
				title: t('home.att_takeover_title'),
				detail:
					`${t('home.att_takeover_detail', { date: formatDateTime(d.since ?? ''), rule: t('system.standby.auto') })} ${d.error ?? ''}`.trim(),
				actionLabel: t('home.att_standby_sync_action')
			};
		case 'standby_other_active': {
			const [title, detail] =
				OTHER_ACTIVE_KEY[(d.state ?? '') as keyof typeof OTHER_ACTIVE_KEY] ?? OTHER_ACTIVE_KEY.both_active;
			return {
				title: t(title),
				detail: t(detail, { date: formatDateTime(d.since ?? '') }),
				actionLabel: t('home.att_standby_sync_action')
			};
		}
		case 'standby_witness': {
			const [title, detail] =
				WITNESS_KEYS[(d.reason ?? '') as keyof typeof WITNESS_KEYS] ?? WITNESS_KEYS.away;
			return {
				title: t(title),
				detail: `${t(detail, { rule: t('system.standby.witness') })} ${d.error ?? ''}`.trim(),
				actionLabel: t('home.att_standby_sync_action')
			};
		}
		case 'malware_check_failing':
			return {
				title: t('home.att_malware_check_title'),
				detail:
					`${t('home.att_malware_check_detail', { date: formatDateTime(d.since ?? '') })} ${d.error ?? ''}`.trim(),
				actionLabel: t('home.att_chat_archive_action')
			};
		case 'voicemail_wrong_pins':
			return {
				title: t('home.att_voicemail_pins_title'),
				detail: t('home.att_voicemail_pins_detail', { names: d.names ?? formatNumber(item.count) }),
				actionLabel: t('home.att_voicemail_action')
			};
		case 'call_flow_messages_capped':
			return {
				title: tn('home.att_flow_messages_title_one', 'home.att_flow_messages_title_other', item.count),
				detail: t('home.att_flow_messages_detail', { names: d.names ?? formatNumber(item.count) }),
				actionLabel: t('home.att_flow_messages_action')
			};
		case 'backup_failed': {
			const detail = d.target
				? t('home.att_backup_failed_target', { target: d.target })
				: t('home.att_backup_failed_detail');
			return {
				title: t('home.att_backup_failed_title'),
				detail: `${detail} ${d.error ?? ''}`.trim(),
				actionLabel: t('home.att_backup_action')
			};
		}
		case 'backup_overdue':
			return {
				title: t('home.att_backup_overdue_title'),
				detail: t('home.att_backup_overdue_detail'),
				actionLabel: t('home.att_backup_action')
			};
		case 'disk_full':
			return {
				title: t('home.att_disk_full_title'),
				detail: diskDetail(d),
				actionLabel: t('home.att_disk_action')
			};
		case 'disk_low':
			return {
				title: t('home.att_disk_low_title'),
				detail: diskDetail(d),
				actionLabel: t('home.att_disk_action')
			};
		case 'certificate_expired':
			return {
				title: t('home.att_cert_expired_title'),
				detail: d.host
					? t('home.att_cert_expired_host', { host: d.host })
					: t('home.att_cert_expired_detail'),
				actionLabel: t('home.att_cert_action')
			};
		case 'certificate_expiring': {
			const days = Number.parseInt(d.days ?? '0', 10);
			const title =
				Number.isFinite(days) && days > 0
					? tn('home.att_cert_expiring_one', 'home.att_cert_expiring_other', days)
					: t('home.att_cert_expiring_today');
			const detail = d.host
				? t('home.att_cert_expiring_host', { host: d.host })
				: t('home.att_cert_expiring_detail');
			return { title, detail, actionLabel: t('home.att_cert_action') };
		}
		case 'directory_certificate_expiring':
			return {
				title: t(d.ended === 'true' ? 'home.att_directory_cert_ended' : 'home.att_directory_cert_title'),
				detail: t('home.att_directory_cert_detail', { host: d.host ?? '' }),
				actionLabel: t('home.att_directory_held_action')
			};
		case 'recording_storage_full':
			return {
				title: t('home.att_recording_full_title'),
				detail: t(d.reason === 'disk' ? 'home.att_recording_full_disk' : 'home.att_recording_full_quota'),
				actionLabel: t('home.att_recording_full_action')
			};
		case 'call_flow_messages_lost':
			return {
				title: tn('home.att_messages_lost_title_one', 'home.att_messages_lost_title_other', item.count),
				detail: t('home.att_messages_lost_detail'),
				actionLabel: t('home.att_messages_lost_action')
			};
		case 'clock_wrong':
			return {
				title: t('home.att_clock_title'),
				detail: t('home.att_clock_detail', { seconds: formatNumber(Number(d.seconds ?? 0)) }),
				actionLabel: t('home.att_disk_action')
			};
		case 'mail_failing': {
			const failed = parseCount(d.failed);
			const retrying = parseCount(d.retrying);
			const detail =
				failed > 0
					? tn('home.att_mail_failed_one', 'home.att_mail_failed_other', failed)
					: tn('home.att_mail_retrying_one', 'home.att_mail_retrying_other', retrying || item.count);
			return {
				title: t('home.att_mail_title'),
				detail,
				actionLabel: t('home.att_mail_action')
			};
		}
		case 'number_emergency':
			return {
				title: tn('home.att_number_emergency_title_one', 'home.att_number_emergency_title_other', item.count),
				detail: t('home.att_number_emergency_detail', { numbers: d.numbers ?? d.number ?? '' }),
				actionLabel: t('home.att_emergency_action')
			};
		case 'dial_code_emergency':
			return {
				title: tn('home.att_dial_code_title_one', 'home.att_dial_code_title_other', item.count),
				detail: tn('home.att_dial_code_detail_one', 'home.att_dial_code_detail_other', item.count, {
					codes: d.codes ?? d.code ?? ''
				}),
				actionLabel: t('home.att_dial_codes_action')
			};
		case 'emergency_line_caller_id':
			return {
				title: tn(
					'home.att_emergency_caller_id_title_one',
					'home.att_emergency_caller_id_title_other',
					item.count,
					{
						line: d.line ?? ''
					}
				),
				detail: d.department
					? t('home.att_emergency_caller_id_detail_department', { department: d.department })
					: t('home.att_emergency_caller_id_detail'),
				actionLabel: t('home.att_emergency_caller_id_action')
			};
		case 'site_emergency_line':
			return {
				title: tn('home.att_site_line_title_one', 'home.att_site_line_title_other', item.count, {
					site: d.site ?? ''
				}),
				detail: t(SITE_LINE_DETAIL[d.line_state as keyof typeof SITE_LINE_DETAIL] ?? SITE_LINE_DETAIL.none, {
					department: d.department ?? '',
					line: d.line ?? '',
					numbers: formatWords((d.numbers ?? '').split(', ').filter(Boolean))
				}),
				actionLabel: t('home.att_emergency_action')
			};
		case 'site_own_line':
			return {
				title: tn('home.att_own_line_title_one', 'home.att_own_line_title_other', item.count, {
					site: d.site ?? ''
				}),
				detail: t(d.line_state === 'refused' ? 'home.att_own_line_refused' : 'home.att_own_line_silent'),
				actionLabel: t('sites.open')
			};
		case 'rtp_blocked_port':
			return {
				title: t('home.att_rtp_blocked_title'),
				detail: t('home.att_rtp_blocked_detail', { start: d.start ?? '', end: d.end ?? '' }),
				actionLabel: t('home.att_rtp_blocked_action')
			};
		case 'nat_address':
			return {
				title:
					d.problem === 'external_unresolved' ? t('home.att_nat_unresolved_title') : t('home.att_nat_title'),
				detail: natProblemText(d.problem ?? '', d),
				actionLabel: t('home.att_nat_action')
			};
		case 'line_addresses_cut':
			return {
				title: t('home.att_line_addresses_title'),
				detail: t('home.att_line_addresses_detail', { names: d.names ?? '' }),
				actionLabel: t('home.att_lines_action')
			};
		case 'bridge_without_limit':
			return {
				title: t('home.att_bridge_limit_title'),
				detail: t('home.att_bridge_limit_detail', { names: d.names ?? '' }),
				actionLabel: t('home.att_bridge_limit_action')
			};
		case 'plain_http_open':
			return {
				title: t('home.att_plain_http_title'),
				detail: t('home.att_plain_http_detail', { port: d.port ?? '' }),
				actionLabel: t('home.att_plain_http_action')
			};
		case 'devices_without_tls':
			return {
				title: tn('home.att_devices_without_tls_one', 'home.att_devices_without_tls_other', item.count),
				detail:
					d.cause === 'restart'
						? t('home.att_devices_without_tls_restart')
						: t('home.att_devices_without_tls_off'),
				actionLabel: d.cause === 'restart' ? t('home.att_engine_action') : t('home.att_cert_action')
			};
		case 'handsets_differ':
			return {
				title: t('home.att_handsets_differ_title'),
				detail: t('home.att_handsets_differ_detail', { names: d.names ?? '' }),
				actionLabel: t('home.att_handsets_differ_action')
			};
		case 'certificate_waits_for_phones':
			return {
				title: tn('home.att_certificate_waits_one', 'home.att_certificate_waits_other', item.count),
				detail: t('home.att_certificate_waits_detail'),
				actionLabel: t('home.att_cert_action')
			};
		case 'phones_not_back':
			return {
				title: tn('home.att_phones_away_one', 'home.att_phones_away_other', item.count),
				detail:
					d.late === 'true'
						? t('home.att_phones_away_detail_late', { names: d.names ?? '' })
						: t('home.att_phones_away_detail'),
				actionLabel: t('home.att_phone_refused_action_all')
			};
		case 'phones_without_authority':
			return {
				title: tn(
					'home.att_phones_without_authority_one',
					'home.att_phones_without_authority_other',
					item.count
				),
				detail: t('home.att_phones_without_authority_detail'),
				actionLabel: t('home.att_phone_refused_action_all')
			};
		case 'phones_cannot_check':
			return {
				title: tn('home.att_phones_cannot_check_one', 'home.att_phones_cannot_check_other', item.count),
				detail:
					d.cause === 'missing'
						? t('home.att_phones_cannot_check_missing')
						: t('home.att_phones_cannot_check_model'),
				actionLabel: t('home.att_cert_action')
			};
		case 'phone_maker_authority_ending': {
			const ended = d.ended === 'true';
			const values = { maker: d.maker ?? '', date: formatDate(d.ends ?? '', { style: 'long' }) };
			if (d.newer === 'true')
				return {
					title: tn('home.att_maker_phones_one', 'home.att_maker_phones_other', item.count, values),
					detail: t('home.att_maker_phones_detail', { ...values, names: d.names ?? '' }),
					actionLabel: t('home.att_phone_refused_action_all')
				};
			return {
				title: ended
					? t('home.att_maker_authority_ended', values)
					: t('home.att_maker_authority_title', values),
				detail: [
					t(ended ? 'home.att_maker_authority_ended_detail' : 'home.att_maker_authority_detail', values),
					d.required === 'true' ? t('home.att_maker_authority_required') : '',
					d.names ? t('home.att_maker_authority_names', { names: d.names }) : ''
				]
					.filter(Boolean)
					.join(' '),
				actionLabel: t('home.att_update_action')
			};
		}
		case 'appliance_security_updates':
			return {
				title: tn(
					'home.att_appliance_security_title_one',
					'home.att_appliance_security_title_other',
					item.count,
					{
						since: formatDateTime(d.since)
					}
				),
				detail: t('home.att_appliance_security_detail'),
				actionLabel: t('home.att_appliance_updates_action')
			};
		case 'appliance_restart_waiting':
			return {
				title: t('home.att_appliance_restart_title', { packages: d.packages ?? '' }),
				detail:
					d.allowed === 'true'
						? t('home.att_appliance_restart_detail_waited', { since: formatDateTime(d.since) })
						: t('home.att_appliance_restart_detail_off'),
				actionLabel: t('home.att_appliance_updates_action')
			};
		case 'appliance_clock_not_synced':
			return {
				title: t('home.att_appliance_clock_title'),
				detail: t('home.att_appliance_clock_detail'),
				actionLabel: t('home.att_appliance_updates_action')
			};
		case 'appliance_backup_on_vm_only':
			return {
				title: t('home.att_appliance_backup_title'),
				detail: t('home.att_appliance_backup_detail'),
				actionLabel: t('home.att_appliance_backup_action')
			};
		case 'appliance_update_rolled_back':
			return {
				title: t('home.att_appliance_rolled_back_title', { to: d.to ?? '' }),
				detail: t('home.att_appliance_rolled_back_detail', { from: d.from ?? '' }),
				actionLabel: t('home.att_appliance_updates_action')
			};
		case 'music_unreadable':
			return {
				title: t('home.att_music_title'),
				detail: t('home.att_music_detail', { path: d.path ?? '' }),
				actionLabel: t('home.att_music_action')
			};
		case 'sound_packs_missing':
			return {
				title: t('home.att_sound_packs_title'),
				detail: t('home.att_sound_packs_detail', { packs: d.packs ?? '' }),
				actionLabel: t('home.att_recordings_action')
			};
		case 'call_records_not_written': {
			const dropped = Number(d.dropped ?? 0);
			return {
				title: t('home.att_call_records_title'),
				detail:
					dropped > 0
						? t('home.att_call_records_dropped', { count: dropped })
						: t('home.att_call_records_failing', {
								waiting: d.waiting ?? '',
								reason: t(CALL_RECORD_ERROR_KEY[d.error ?? ''] ?? 'call_records.err_connect_failed')
							}),
				actionLabel: t('home.att_call_records_action')
			};
		}
		case 'call_settings_old':
			return {
				title: t('home.att_call_settings_title', { since: formatDateTime(d.since ?? '') }),
				detail: t(d.reason === 'timeout' ? 'home.att_call_settings_timeout' : 'home.att_call_settings_error'),
				actionLabel: ''
			};
		case 'lookup_sign_in_needed':
			return {
				title: t('home.att_lookup_sign_in_title', { names: d.names ?? '' }),
				detail: t('home.att_lookup_sign_in_detail'),
				actionLabel: t('home.att_lookup_sign_in_action')
			};
		case 'recordings_behind':
			return {
				title: t('home.att_recordings_title'),
				detail: t('home.att_recordings_detail'),
				actionLabel: t('home.att_recordings_action')
			};
		case 'recordings_without_call':
			return {
				title: t('home.att_recordings_lost_title'),
				detail: t('home.att_recordings_lost_detail'),
				actionLabel: t('home.att_recordings_lost_action')
			};
		case 'files_away':
			return {
				title: t(FILES_AWAY_TITLE[d.area ?? d.folder ?? ''] ?? 'home.att_files_voicemail_title'),
				detail: t(
					d.area === 'meetings'
						? 'home.att_files_meetings_detail'
						: UPLOAD_FOLDERS.includes(d.folder ?? '')
							? 'home.att_files_upload_detail'
							: 'home.att_files_detail',
					{ folder: d.folder ?? '', file: d.file ?? '' }
				),
				actionLabel: t('home.att_disk_action')
			};
		case 'recordings_waiting':
			return {
				title: tn(
					'home.att_recordings_waiting_title_one',
					'home.att_recordings_waiting_title_other',
					item.count
				),
				detail: d.error
					? `${t('home.att_recordings_waiting_failed')} ${d.error}`
					: t('home.att_recordings_waiting_detail'),
				actionLabel: t('home.att_disk_action')
			};
		case 'files_waiting':
			return {
				title: tn('home.att_files_waiting_title_one', 'home.att_files_waiting_title_other', item.count),
				detail: d.error
					? `${t('home.att_files_waiting_failed')} ${d.error}`
					: t('home.att_files_waiting_detail'),
				actionLabel: t('home.att_disk_action')
			};
		case 'rtp_too_small':
			return {
				title: t('home.att_rtp_small_title'),
				detail: t('home.att_rtp_small_detail', { calls: d.calls ?? '', limits: d.limits ?? '' }),
				actionLabel: t('home.att_rtp_blocked_action')
			};
		case 'update_ready':
			return {
				title: t('home.att_update_title', { available: d.available ?? '' }),
				detail: t('home.att_update_detail', { current: d.current ?? '' }),
				actionLabel: t('home.att_update_action')
			};
		case 'emails_unconfirmed':
			return {
				title: tn('home.att_emails_unconfirmed_one', 'home.att_emails_unconfirmed_other', item.count),
				detail: t('home.att_emails_unconfirmed_detail'),
				actionLabel: t('home.att_accounts_action')
			};
		case 'emails_duplicate':
			return {
				title: tn('home.att_emails_duplicate_one', 'home.att_emails_duplicate_other', item.count),
				detail: t('home.att_emails_duplicate_detail'),
				actionLabel: t('home.att_accounts_action')
			};
		case 'directory_accounts_disabled':
			return {
				title: tn('home.att_directory_disabled_one', 'home.att_directory_disabled_other', item.count),
				detail: t('home.att_directory_disabled_detail'),
				actionLabel: t('home.att_accounts_action')
			};
		case 'directory_accounts_unchecked':
			return {
				title: tn('home.att_directory_unchecked_one', 'home.att_directory_unchecked_other', item.count),
				detail: t('home.att_directory_unchecked_detail', { hours: formatNumber(parseCount(d.hours)) }),
				actionLabel: t('home.att_accounts_action')
			};
		case 'directory_check_held':
			return {
				title: t('home.att_directory_held_title'),
				detail: t('home.att_directory_held_detail', {
					gone: formatNumber(item.count),
					accounts: formatNumber(parseCount(d.accounts))
				}),
				actionLabel: t('home.att_directory_held_action')
			};
	}
}

/** Plain title, current status/description and action button label for one setup step */
export function setupStepCopy(step: HomeSetupStep): SetupStepCopy {
	switch (step.key) {
		case 'connect_line':
			return {
				title: t('home.step_connect_line_title'),
				description: step.done
					? step.summary
						? t('home.step_connect_line_done', { name: step.summary })
						: t('home.step_connect_line_done_generic')
					: t('home.step_connect_line_desc'),
				actionLabel: step.done ? t('home.step_connect_line_edit') : t('home.step_connect_line_action')
			};
		case 'add_numbers': {
			const count = parseCount(step.summary);
			return {
				title: t('home.step_add_numbers_title'),
				description:
					step.done && count > 0
						? tn('home.step_add_numbers_done_one', 'home.step_add_numbers_done_other', count)
						: t('home.step_add_numbers_desc'),
				actionLabel: step.done ? t('home.step_add_numbers_edit') : t('home.step_add_numbers_action')
			};
		}
		case 'add_people': {
			const count = parseCount(step.summary);
			return {
				title: t('home.step_add_people_title'),
				description:
					step.done && count > 0
						? tn('home.step_add_people_done_one', 'home.step_add_people_done_other', count)
						: t('home.step_add_people_desc'),
				actionLabel: step.done ? t('home.step_add_people_edit') : t('home.step_add_people_action')
			};
		}
		case 'route_calls':
			return {
				title: t('home.step_route_calls_title'),
				description: step.done ? t('home.step_route_calls_done') : t('home.step_route_calls_desc'),
				actionLabel: step.done ? t('home.step_route_calls_edit') : t('home.step_route_calls_action')
			};
	}
}

const ADDED_VERBS = new Set([
	'created',
	'added',
	'registered',
	'uploaded',
	'enrolled',
	'imported',
	'paired',
	'issued'
]);
const REMOVED_VERBS = new Set(['deleted', 'removed', 'revoked', 'purged', 'cleared', 'unpaired']);
const UPDATED_VERBS = new Set([
	'updated',
	'changed',
	'set',
	'edited',
	'saved',
	'enabled',
	'disabled',
	'assigned',
	'reordered',
	'renamed',
	'configured',
	'departments_set',
	'members_set',
	'permissions_set',
	'locked',
	'unlocked',
	'blocked',
	'unblocked',
	'paused',
	'resumed',
	'rotated',
	'reset',
	'moved',
	'copied'
]);
const RAN_VERBS = new Set([
	'completed',
	'succeeded',
	'finished',
	'started',
	'restored',
	'tested',
	'checked',
	'installed',
	'reloaded',
	'run',
	'sent',
	'exported',
	'backed_up',
	'verified',
	'synced',
	'applied'
]);

/** Human-readable one-line sentence for a recent audit log entry */
export function activityHeadline(item: HomeActivityItem): string {
	return activityLine(item).title;
}

/**
 * The sentence of an entry, with the thing's name in it when the entry has
 * one ("Mira Novak added Praxis Dr. Albrecht to Phonebook"), and the line
 * under it: the summary, only when the sentence does not hold it already.
 */
export function activityLine(item: HomeActivityItem): { title: string; sub: string } {
	const areaCode = auditArea(item.action);
	const areaKey = AUDIT_AREA_KEY[areaCode];
	const area = areaKey ? t(areaKey) : areaCode.replaceAll('_', ' ');
	const dot = item.action.indexOf('.');
	const verb = dot >= 0 ? item.action.slice(dot + 1) : '';
	const actor = item.actor_name.trim() || t('home.activity_system');
	const name = item.summary.trim();
	const said = (key: string, plainKey: string) =>
		name
			? { title: t(key, { actor, area, name }), sub: '' }
			: { title: t(plainKey, { actor, area }), sub: '' };

	if (verb === 'failed' || verb.endsWith('_failed')) {
		return { title: t('home.activity_failed', { area }), sub: name };
	}
	if (ADDED_VERBS.has(verb) || verb.endsWith('_created') || verb.endsWith('_added')) {
		return said('home.activity_added_named', 'home.activity_added');
	}
	if (REMOVED_VERBS.has(verb) || verb.endsWith('_deleted') || verb.endsWith('_removed')) {
		return said('home.activity_removed_named', 'home.activity_removed');
	}
	if (UPDATED_VERBS.has(verb) || verb.endsWith('_updated') || verb.endsWith('_changed')) {
		return said('home.activity_updated_named', 'home.activity_updated');
	}
	if (RAN_VERBS.has(verb)) {
		return { title: t('home.activity_ran', { actor, area }), sub: name };
	}
	return said('home.activity_changed_named', 'home.activity_changed');
}

/**
 * A duration in whole minutes with the units written out, in the page's
 * language: "27 minutes", "1 hour 15 minutes" (en), "27 Minuten" (de).
 * The Formats setting's region counts when its language is the page's.
 */
export function spelledDuration(seconds: number): string {
	const minutes = Math.max(1, Math.round((Number.isFinite(seconds) ? seconds : 0) / 60));
	if (minutes < 60) return spelledUnit(minutes, 'minute');
	const hours = Math.floor(minutes / 60);
	const rest = minutes % 60;
	return rest ? `${spelledUnit(hours, 'hour')} ${spelledUnit(rest, 'minute')}` : spelledUnit(hours, 'hour');
}

/** A number of units written out in the page's language: "365 days" (en), "365 Tage" (de) */
export function spelledUnit(n: number, unit: 'minute' | 'hour' | 'day'): string {
	const formats = formatLocale();
	const lang = i18n.lang || 'en';
	const base = (tag: string) => tag.split('-')[0]?.toLowerCase() ?? '';
	const locale =
		base(formats) === base(lang) ? formats : (LANGUAGE_FORMATS[lang] ?? LANGUAGE_FORMATS[base(lang)] ?? lang);
	return formatNumber(n, { locale, style: 'unit', unit, unitDisplay: 'long', maximumFractionDigits: 0 });
}
