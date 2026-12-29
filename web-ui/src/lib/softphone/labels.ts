/**
 * The language key and status tone of every softphone state, so every page
 * that shows the softphone says the same. Keys are written out so the
 * language check finds them.
 */

import type {
	CallState,
	EndReason,
	ErrorCode,
	EmergencyNoticeCode,
	MicrophoneState,
	NoticeCode,
	QualityLevel,
	QualityReason,
	RegistrationState
} from './types.ts';

type Tone = 'good' | 'waiting' | 'neutral' | 'warning' | 'danger';

export const REGISTRATION_LABEL: Record<RegistrationState, { key: string; tone: Tone }> = {
	off: { key: 'softphone.registration.off', tone: 'neutral' },
	other_tab: { key: 'softphone.registration.other_tab', tone: 'neutral' },
	fetching_credentials: { key: 'softphone.registration.fetching_credentials', tone: 'waiting' },
	connecting: { key: 'softphone.registration.connecting', tone: 'waiting' },
	registering: { key: 'softphone.registration.registering', tone: 'waiting' },
	registered: { key: 'softphone.registration.registered', tone: 'good' },
	reconnecting: { key: 'softphone.registration.reconnecting', tone: 'warning' },
	failed: { key: 'softphone.registration.failed', tone: 'danger' }
};

export const CALL_LABEL: Record<CallState, { key: string; tone: Tone }> = {
	dialing: { key: 'softphone.call.dialing', tone: 'waiting' },
	ringing_out: { key: 'softphone.call.ringing_out', tone: 'waiting' },
	ringing_in: { key: 'softphone.call.ringing_in', tone: 'warning' },
	connecting: { key: 'softphone.call.connecting', tone: 'waiting' },
	active: { key: 'softphone.call.active', tone: 'good' },
	held: { key: 'softphone.call.held', tone: 'neutral' },
	remote_held: { key: 'softphone.call.remote_held', tone: 'neutral' },
	recovering: { key: 'softphone.call.recovering', tone: 'warning' },
	ended: { key: 'softphone.call.ended', tone: 'neutral' }
};

export const MICROPHONE_LABEL: Record<MicrophoneState, { key: string; tone: Tone }> = {
	unknown: { key: 'softphone.microphone.unknown', tone: 'neutral' },
	asking: { key: 'softphone.microphone.asking', tone: 'waiting' },
	granted: { key: 'softphone.microphone.granted', tone: 'good' },
	denied: { key: 'softphone.microphone.denied', tone: 'danger' },
	unavailable: { key: 'softphone.microphone.unavailable', tone: 'danger' }
};

export const ERROR_KEY: Record<ErrorCode, string> = {
	no_extension: 'softphone.error.no_extension',
	device_disabled: 'softphone.error.device_disabled',
	device_removed: 'softphone.error.device_removed',
	signed_out: 'softphone.error.signed_out',
	viewing_as: 'softphone.error.viewing_as',
	replaced: 'softphone.error.replaced',
	registration_refused: 'softphone.error.registration_refused',
	unsupported_browser: 'softphone.error.unsupported_browser',
	microphone_denied: 'softphone.error.microphone_denied',
	microphone_unavailable: 'softphone.error.microphone_unavailable',
	camera_denied: 'softphone.error.camera_denied',
	camera_unavailable: 'softphone.error.camera_unavailable',
	network: 'softphone.error.network',
	emergency_unavailable: 'softphone.error.emergency_unavailable',
	device_limit: 'softphone.error.device_limit',
	server: 'softphone.error.server'
};

/** Trying again changes nothing about these. */
export const NO_RETRY: readonly ErrorCode[] = ['no_extension', 'unsupported_browser', 'viewing_as'];

/** What the call screen tells the person for a moment (#2356): the apps' words. */
export const NOTICE_KEY: Record<NoticeCode, string> = {
	hangup_not_sent: 'caller.call.hangup_not_sent',
	hangup_sent: 'caller.call.hangup_sent',
	action_not_sent: 'caller.call.action_not_sent'
};

export const EMERGENCY_NOTICE_KEY: Record<EmergencyNoticeCode, string> = {
	emergency_may_not_be_out: 'caller.call.emergency_may_not_be_out',
	emergency_not_placed: 'caller.call.emergency_not_placed'
};

export const END_KEY: Record<EndReason, string> = {
	local: 'softphone.end.local',
	remote: 'softphone.end.remote',
	busy: 'softphone.end.busy',
	declined: 'softphone.end.declined',
	not_found: 'softphone.end.not_found',
	unavailable: 'softphone.end.unavailable',
	no_answer: 'softphone.end.no_answer',
	answered_elsewhere: 'softphone.end.answered_elsewhere',
	transferred: 'softphone.end.transferred',
	moved: 'softphone.end.moved',
	network: 'softphone.end.network',
	microphone: 'softphone.end.microphone',
	failed: 'softphone.end.failed'
};

export const QUALITY_LABEL: Record<QualityLevel, string> = {
	good: 'softphone.quality.good',
	fair: 'softphone.quality.fair',
	poor: 'softphone.quality.poor'
};

export const QUALITY_REASON_KEY: Record<QualityReason, string> = {
	packet_loss: 'softphone.quality_reason.packet_loss',
	latency: 'softphone.quality_reason.latency',
	jitter: 'softphone.quality_reason.jitter',
	no_audio: 'softphone.quality_reason.no_audio'
};

/** "Poor connection: high packet loss", or the level alone when there is no reason. */
export function qualityLine(
	q: { level: QualityLevel; reason: QualityReason | null },
	t: (key: string, vars?: Record<string, string>) => string
): string {
	const level = t(QUALITY_LABEL[q.level]);
	return q.reason ? t('softphone.quality.line', { level, reason: t(QUALITY_REASON_KEY[q.reason]) }) : level;
}
