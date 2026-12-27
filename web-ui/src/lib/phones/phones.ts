/**
 * Logic of the desk phone pages without DOM: reading a MAC address that
 * was typed or scanned, the state a phone is in, the words for the fetch
 * log's reasons and for what each vendor leaves unconfirmed, and the
 * list's view in the address. The language keys are literal here so the
 * language test finds them.
 */

import type { DeskPhone, DeskSetup, FetchReason, Phone, PhoneFetch, PhoneModel } from '#lib/api/phones.ts';

/**
 * The MAC address in what a person typed or a barcode scanner sent:
 * twelve hex digits with or without separators, also inside a longer
 * text such as "MAC: 00-04-13-AA-BB-01" or "S/N 1234 MAC 000413AABB01".
 * Returns it as aa:bb:cc:dd:ee:ff, or null when there is none or more
 * than one.
 */
export function readMAC(input: string): string | null {
	const text = input.trim().toLowerCase();
	if (!text) return null;
	const plain = text.replace(/[:\-.\s]/g, '');
	let hex: string | null = /^[0-9a-f]{12}$/.test(plain) ? plain : null;
	if (!hex) {
		const found = [
			...text.matchAll(
				/(?<![0-9a-f])(?:[0-9a-f]{2}[:-]){5}[0-9a-f]{2}(?![0-9a-f])|(?<![0-9a-f])[0-9a-f]{12}(?![0-9a-f])/g
			)
		].map((m) => m[0].replace(/[:-]/g, ''));
		const unique = [...new Set(found)];
		if (unique.length !== 1) return null;
		hex = unique[0] ?? null;
		if (!hex) return null;
	}
	if (hex === '000000000000' || hex === 'ffffffffffff') return null;
	return (hex.match(/../g) ?? []).join(':');
}

/**
 * The countries a phone maker has call progress tones for, over all makers
 * (the tones of provisioning/vendors/<vendor>/vendor.json). One a phone's
 * own maker lacks shows as a warning in the list of phones.
 */
export const TONE_COUNTRIES: readonly string[] =
	'AT BE CH CZ DE DK ES FI FR GB GR HU IT NL NO PL PT SE US'.split(' ');

export type PhoneStateKey =
	| 'phones.state_no_device'
	| 'phones.state_window'
	| 'phones.state_window_bound'
	| 'phones.state_never'
	| 'phones.state_fetched';

/** What the list and the phone's page say about a phone, and the tone of it */
export function phoneState(p: Phone, now: number): { key: PhoneStateKey; tone: string } {
	if (!p.device_id) return { key: 'phones.state_no_device', tone: 'warning' };
	const open = p.window_until !== null && Date.parse(p.window_until) > now;
	if (open && p.window_address) return { key: 'phones.state_window_bound', tone: 'waiting' };
	if (open && !p.last_fetch) return { key: 'phones.state_window', tone: 'waiting' };
	if (!p.last_fetch) return { key: 'phones.state_never', tone: 'neutral' };
	return { key: 'phones.state_fetched', tone: 'good' };
}

/** Whether a change gave the phone a new URL: it, or a handset of the base, moved to another device */
export function newURL(before: Phone, after: Phone): boolean {
	if (before.device_id && before.device_id !== after.device_id) return true;
	return before.handsets.some((h) => {
		const now = after.handsets.find((x) => x.slot === h.slot);
		return !!now && now.device_id !== h.device_id;
	});
}

/** The sentence for each reason of the fetch log */
export const REASON_KEY: Record<FetchReason, string> = {
	config: 'phones.reason_config',
	authority: 'phones.reason_authority',
	bootstrap: 'phones.reason_bootstrap',
	placeholder: 'phones.reason_placeholder',
	address_locked: 'phones.reason_address_locked',
	rate_limited: 'phones.reason_rate_limited',
	unknown_phone: 'phones.reason_unknown_phone',
	wrong_token: 'phones.reason_wrong_token',
	unknown_file: 'phones.reason_unknown_file',
	user_agent_mismatch: 'phones.reason_user_agent_mismatch',
	mac_mismatch: 'phones.reason_mac_mismatch',
	certificate_invalid: 'phones.reason_certificate_invalid',
	certificate_required: 'phones.reason_certificate_required',
	needs_https: 'phones.reason_needs_https',
	first_contact: 'phones.reason_first_contact',
	not_ready: 'phones.reason_not_ready',
	identity_changed: 'phones.reason_identity_changed',
	window_closed: 'phones.reason_window_closed',
	untrusted_proxy: 'phones.reason_untrusted_proxy',
	tls_refused: 'phones.reason_tls_refused',
	phonebook: 'phones.reason_phonebook',
	error: 'phones.reason_error'
};

/** The sentence for a line of the fetch log; an expired certificate has its own, as a reset does not help */
export function reasonOf(f: Pick<PhoneFetch, 'reason' | 'certificate'>): string {
	return f.reason === 'certificate_required' && ['expired', 'authority_expired'].includes(f.certificate)
		? 'phones.reason_certificate_ended'
		: REASON_KEY[f.reason];
}

/** The device certificate of each fetch, in words */
export const CERTIFICATE_KEY: Record<PhoneFetch['certificate'], string> = {
	verified: 'phones.cert_verified',
	none: 'phones.cert_none',
	unknown: 'phones.cert_unknown',
	authority_expired: 'phones.cert_authority_expired',
	expired: 'phones.cert_expired',
	invalid: 'phones.cert_invalid'
};

/**
 * The sentence for each code of a vendor's "unconfirmed" list
 * (provisioning.UnconfirmedCodes on the server). A code the console does
 * not know yet is left out rather than shown raw.
 */
export const UNCONFIRMED_KEY: Record<string, string> = {
	user_agent_mac: 'phones.unconfirmed_user_agent_mac',
	bootstrap_reboot: 'phones.unconfirmed_bootstrap_reboot',
	device_ca_missing: 'phones.unconfirmed_device_ca_missing',
	self_signed_trust: 'phones.unconfirmed_self_signed_trust',
	redirect_answers: 'phones.unconfirmed_redirect_answers',
	pnp_next_to_asterisk: 'phones.unconfirmed_pnp_next_to_asterisk',
	user_agent_firmware: 'phones.unconfirmed_user_agent_firmware',
	device_certificate_mac: 'phones.unconfirmed_device_certificate_mac',
	phonebook_paging: 'phones.unconfirmed_phonebook_paging',
	sha1_certificates: 'phones.unconfirmed_sha1_certificates',
	redirect_not_built: 'phones.unconfirmed_redirect_not_built',
	user_agent_form: 'phones.unconfirmed_user_agent_form',
	common_files: 'phones.unconfirmed_common_files',
	notify_events: 'phones.unconfirmed_notify_events',
	first_contact_switch: 'phones.unconfirmed_first_contact_switch',
	notify_auth: 'phones.unconfirmed_notify_auth',
	redirect_partner: 'phones.unconfirmed_redirect_partner',
	tls_versions: 'phones.unconfirmed_tls_versions'
};

export function unconfirmedKeys(codes: readonly string[]): string[] {
	return codes.map((c) => UNCONFIRMED_KEY[c]).filter((k): k is string => !!k);
}

/** The model's name, or its id while the catalogue has not come */
export function modelName(id: string, models: readonly PhoneModel[]): string {
	return models.find((m) => m.id === id)?.name ?? id;
}

export const TABS = ['phones', 'found', 'models', 'log', 'settings'] as const;
export type PhonesTab = (typeof TABS)[number];

export interface PhonesView {
	tab: PhonesTab;
	search: string;
	/** How the phones are set up, '' for both */
	setup: '' | DeskSetup;
	vendor: string;
	page: number;
}

export type RegistrationKey =
	'phones.registered' | 'phones.not_registered' | 'phones.registration_unknown' | 'phones.login_pending';

/** Whether a desk phone is registered now, as the list says it */
export function registrationState(p: Pick<DeskPhone, 'registration' | 'login_change_pending'>): {
	key: RegistrationKey;
	tone: string;
} {
	if (p.login_change_pending) return { key: 'phones.login_pending', tone: 'warning' };
	if (p.registration === 'online') return { key: 'phones.registered', tone: 'good' };
	if (p.registration === 'offline') return { key: 'phones.not_registered', tone: 'warning' };
	return { key: 'phones.registration_unknown', tone: 'neutral' };
}

/** The page of a desk phone: a provisioned one's own, else the by-hand values of its device */
export function deskPhonePath(p: Pick<DeskPhone, 'phone_id' | 'device_id'>): string | null {
	if (p.phone_id) return `/admin/devices/phones/${encodeURIComponent(p.phone_id)}`;
	if (p.device_id) return `/admin/devices/phones/by-hand/${encodeURIComponent(p.device_id)}`;
	return null;
}

/** The view of /phones from its address: ?tab=&q=&setup=&vendor=&page= */
export function phonesViewFromParams(params: { get(name: string): string | null }): PhonesView {
	const tab = params.get('tab') ?? '';
	const page = Number(params.get('page'));
	const vendor = params.get('vendor') ?? '';
	return {
		tab: (TABS as readonly string[]).includes(tab) ? (tab as PhonesTab) : 'phones',
		search: params.get('q')?.trim() ?? '',
		setup:
			params.get('setup') === 'automatic' || params.get('setup') === 'manual'
				? (params.get('setup') as DeskSetup)
				: '',
		vendor: /^[a-z0-9]{1,32}$/.test(vendor) ? vendor : '',
		page: Number.isInteger(page) && page > 1 ? page : 1
	};
}

/** The address search of a view, empty values left out */
export function phonesViewSearch(v: PhonesView): string {
	const p = new URLSearchParams();
	if (v.tab !== 'phones') p.set('tab', v.tab);
	if (v.search) p.set('q', v.search);
	if (v.setup) p.set('setup', v.setup);
	if (v.vendor) p.set('vendor', v.vendor);
	if (v.page > 1) p.set('page', String(v.page));
	const s = p.toString();
	return s ? `?${s}` : '';
}

/**
 * The device's keys a model cannot hold: those past its key capacity (its
 * own keys and every expansion module). The server leaves them out of the
 * phone's file, so the page says so before a switch or a model change
 * (#1151).
 */
export function keysPastCapacity<K extends { position: number }>(
	keys: readonly K[],
	model: Pick<PhoneModel, 'key_capacity'> | null
): K[] {
	if (!model) return [];
	return keys.filter((k) => k.position > model.key_capacity);
}
