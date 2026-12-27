/**
 * Dial codes in the console's words (#323): the name of each feature a
 * code starts and what it does. The status codes take the status's own
 * word, and the names an admin gave the two own statuses.
 */
import type { ForwardCase, StatusNames, StatusValue } from '#lib/api/forwarding.ts';
import { CASE_KEY, STATUS_KEY, statusLabel } from '#lib/forwarding/forwarding.ts';

/** The name and the description of every feature that is no status */
export const FEATURE_KEYS: Record<string, { name: string; what: string }> = {
	'status.dnd_toggle': { name: 'dialcodes.f_dnd_toggle', what: 'dialcodes.w_dnd_toggle' },
	pickup: { name: 'dialcodes.f_pickup', what: 'dialcodes.w_pickup' },
	'call.take': { name: 'dialcodes.f_take', what: 'dialcodes.w_take' },
	park: { name: 'supervisor.live_park', what: 'dialcodes.w_park_call' },
	'park.retrieve': { name: 'dialcodes.f_park', what: 'dialcodes.w_park' },
	'voicemail.menu': { name: 'dialcodes.f_voicemail_menu', what: 'dialcodes.w_voicemail_menu' },
	'voicemail.leave': { name: 'dialcodes.f_voicemail_leave', what: 'dialcodes.w_voicemail_leave' },
	'monitor.listen': { name: 'dialcodes.f_listen', what: 'dialcodes.w_listen' },
	'monitor.whisper': { name: 'dialcodes.f_whisper', what: 'dialcodes.w_whisper' },
	'monitor.barge': { name: 'dialcodes.f_barge', what: 'dialcodes.w_barge' },
	hotdesk: { name: 'server.nav.hot_desking', what: 'dialcodes.w_hotdesk' },
	intercom: { name: 'paging.intercom_title', what: 'dialcodes.w_intercom' },
	'officehours.open': { name: 'dialcodes.f_hours_open', what: 'dialcodes.w_hours_open' },
	'officehours.closed': { name: 'dialcodes.f_hours_closed', what: 'dialcodes.w_hours_closed' },
	'officehours.resume': { name: 'dialcodes.f_hours_resume', what: 'dialcodes.w_hours_resume' }
};

/** The office hours codes that are on, '' for one that is off (#395) */
export function hoursCodes(codes: readonly { feature: string; code: string; enabled: boolean }[]): {
	open: string;
	closed: string;
	resume: string;
} {
	const of = (feature: string) => {
		const c = codes.find((x) => x.feature === feature);
		return c?.enabled ? c.code : '';
	};
	return { open: of('officehours.open'), closed: of('officehours.closed'), resume: of('officehours.resume') };
}

function statusOf(feature: string): StatusValue | null {
	const s = feature.startsWith('status.') ? feature.slice('status.'.length) : '';
	return s in STATUS_KEY ? (s as StatusValue) : null;
}

/** The case of a call forward's code and whether the code switches it off */
function forwardOf(feature: string): { key: string; off: boolean } | null {
	const m = /^forward\.(all|no_answer|busy)(_off)?$/.exec(feature);
	return m ? { key: CASE_KEY[m[1] as ForwardCase], off: !!m[2] } : null;
}

/** The feature's name in the console's words, '' for a feature it has none for */
export function featureName(
	feature: string,
	names: StatusNames | null,
	t: (key: string, params?: Record<string, string>) => string
): string {
	const status = statusOf(feature);
	if (status) return statusLabel(status, names, t);
	const forward = forwardOf(feature);
	if (forward)
		return t(forward.off ? 'dialcodes.f_forward_off' : 'dialcodes.f_forward', { case: t(forward.key) });
	const keys = FEATURE_KEYS[feature];
	return keys ? t(keys.name) : '';
}

/** What dialling the feature's code does */
export function featureWhat(
	feature: string,
	names: StatusNames | null,
	t: (key: string, params?: Record<string, string>) => string
): string {
	const status = statusOf(feature);
	if (status) return t('dialcodes.w_status', { status: statusLabel(status, names, t) });
	const forward = forwardOf(feature);
	if (forward) return t(forward.off ? 'dialcodes.w_forward_off' : 'dialcodes.w_forward');
	const keys = FEATURE_KEYS[feature];
	return keys ? t(keys.what) : '';
}

/** A code with its feature's name where the console has one: "*31 (Away)" */
export function dialCodeLabel(
	c: { code: string; feature: string },
	names: StatusNames | null,
	t: (key: string, params?: Record<string, string>) => string
): string {
	const name = featureName(c.feature, names, t);
	return name ? `${c.code} (${name})` : c.code;
}
