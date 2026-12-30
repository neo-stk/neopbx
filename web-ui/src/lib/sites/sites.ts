/**
 * The logic of the remote sites pages, without DOM: the words and tone of a
 * gateway's state, the words of a refusal, the checks of the gateway's
 * settings before they go to the server, and which devices a site may
 * take.
 */

import type { Device } from '#lib/api/extensions.ts';
import type { Extension } from '#lib/api/extensions.ts';
import { t } from '#lib/i18n/i18n.svelte.ts';
import type { LineState, RefusalReason, Site, SiteCountries, SiteState } from '#lib/api/sites.ts';
import type { SiteLineTest } from '#lib/api/sites.ts';

export const STATE_KEY: Readonly<Record<SiteState, string>> = {
	connected: 'sites.state_connected',
	disconnected: 'sites.state_disconnected',
	not_paired: 'sites.state_not_paired',
	off: 'sites.state_off'
};

export const STATE_TONE: Readonly<Record<SiteState, 'good' | 'danger' | 'waiting' | 'neutral'>> = {
	connected: 'good',
	disconnected: 'danger',
	not_paired: 'waiting',
	off: 'neutral'
};

export const TRANSPORT_KEY: Readonly<Record<'quic' | 'websocket', string>> = {
	quic: 'sites.via_quic',
	websocket: 'sites.via_websocket'
};

export const REASON_KEY: Readonly<Record<RefusalReason, string>> = {
	device_not_of_site: 'sites.reason_device_not_of_site',
	no_device: 'sites.reason_no_device',
	auth_user_mismatch: 'sites.reason_auth_user_mismatch',
	device_disabled: 'sites.reason_device_disabled',
	malformed: 'sites.reason_malformed'
};

export const KIND_KEY: Readonly<Record<string, string>> = {
	desk_phone: 'extensions.kind_desk_phone',
	adapter: 'extensions.kind_adapter',
	sip: 'extensions.kind_sip',
	web: 'extensions.kind_web',
	app: 'extensions.kind_app'
};

export const LOG_LEVEL_KEY: Readonly<Record<'error' | 'info' | 'debug', string>> = {
	error: 'sites.log_error',
	info: 'sites.log_info',
	debug: 'sites.log_debug'
};

export const LINE_KEY: Readonly<Record<LineState, string>> = {
	ok: 'sites.line_ok',
	silent: 'sites.line_silent',
	refused: 'sites.line_refused',
	unknown: 'sites.line_unknown',
	outdated_gateway: 'sites.line_outdated'
};

export const LINE_TONE: Readonly<Record<LineState, 'good' | 'danger' | 'waiting' | 'neutral'>> = {
	ok: 'good',
	silent: 'danger',
	refused: 'danger',
	unknown: 'neutral',
	outdated_gateway: 'waiting'
};

/** What the last test call over a site's own line came to, as a language key */
export function lineTestKey(test: Pick<SiteLineTest, 'outcome' | 'reason' | 'status'>): string {
	if (!test.outcome) return 'sites.line_test_running';
	if (test.outcome === 'answered') return 'sites.line_test_answered';
	if (test.reason === 'busy') return 'sites.line_test_busy';
	return test.status ? 'sites.line_test_refused' : 'sites.line_test_failed';
}

export interface LineForm {
	address: string;
	port: string;
	/** The device asks for a password */
	login: boolean;
	user: string;
	calls: string;
}

/** The language key of each field of the line that does not hold; the server has the last word */
export function lineErrors(f: LineForm): Partial<Record<keyof LineForm, string>> {
	const out: Partial<Record<keyof LineForm, string>> = {};
	const address = f.address.trim();
	if (!/^(\d{1,3}\.){3}\d{1,3}$/.test(address) && !/^[\da-f:.]*:[\da-f:.]*$/i.test(address)) {
		out.address = 'sites.line_address_invalid';
	}
	if (!portOk(f.port)) out.port = 'sites.port_invalid';
	if (f.login && !/^\S+$/.test(f.user.trim())) out.user = 'sites.line_user_invalid';
	const calls = Number(f.calls.trim());
	if (!/^\d{1,2}$/.test(f.calls.trim()) || calls < 1 || calls > 30) out.calls = 'sites.line_calls_invalid';
	return out;
}

/** A port as typed: 1 to 65535, or 0 when the port may be off */
export function portOk(text: string, zeroOff = false): boolean {
	const s = text.trim();
	if (!/^\d{1,5}$/.test(s)) return false;
	const n = Number(s);
	return (zeroOff && n === 0) || (n >= 1 && n <= 65535);
}

/** The audio ports as typed: "20000-20999", above 1023, at least four ports from the first even one on */
export function rangeOk(text: string): boolean {
	const m = /^\s*(\d{1,5})\s*-\s*(\d{1,5})\s*$/.exec(text);
	if (!m) return false;
	const lo = Number(m[1]);
	const hi = Number(m[2]);
	return lo >= 1024 && hi <= 65535 && hi - (lo + (lo % 2)) >= 3;
}

export interface SettingsForm {
	sip_port: string;
	media_ports: string;
	provisioning_port: string;
	provisioning_http_port: string;
}

/**
 * The language key of each setting that does not hold, as the server checks
 * them. The audio ports the site has already, savedPorts, may stay.
 */
export function settingsErrors(
	f: SettingsForm,
	savedPorts?: string
): Partial<Record<keyof SettingsForm, string>> {
	const out: Partial<Record<keyof SettingsForm, string>> = {};
	if (!portOk(f.sip_port)) out.sip_port = 'sites.port_invalid';
	if (f.media_ports !== savedPorts && !rangeOk(f.media_ports)) out.media_ports = 'sites.range_invalid';
	if (!portOk(f.provisioning_port, true)) out.provisioning_port = 'sites.port_off_invalid';
	if (!portOk(f.provisioning_http_port, true)) out.provisioning_http_port = 'sites.port_off_invalid';
	if (Object.keys(out).length) return out;
	const sip = Number(f.sip_port);
	const prov = Number(f.provisioning_port);
	const http = Number(f.provisioning_http_port);
	if (prov && prov === sip) out.provisioning_port = 'sites.ports_clash';
	if (http && (http === sip || http === prov)) out.provisioning_http_port = 'sites.ports_clash';
	return out;
}

/** A device a site may take, with what the chooser shows */
export interface DeviceChoice {
	id: string;
	number: string;
	label: string;
	kind: string;
}

/**
 * The devices a site may take: desk phones, adapters and SIP devices of
 * the site's department (every department for a site without one), by
 * extension number. Web callers and apps connect on their own.
 */
export function deviceChoices(
	devices: readonly Pick<Device, 'id' | 'name' | 'kind' | 'extension_id' | 'department_id'>[],
	extensions: readonly Pick<Extension, 'id' | 'number' | 'name'>[],
	site: Pick<Site, 'department_id'>
): DeviceChoice[] {
	const ext = new Map(extensions.map((e) => [e.id, e]));
	return devices
		.filter((d) => d.kind !== 'web' && d.kind !== 'app')
		.filter((d) => !site.department_id || d.department_id === site.department_id)
		.map((d) => {
			const e = ext.get(d.extension_id);
			return {
				id: d.id,
				number: e?.number ?? '',
				label: e ? `${e.number} ${e.name}, ${d.name}` : d.name,
				kind: d.kind
			};
		})
		.sort(
			(a, b) =>
				a.number.localeCompare(b.number, undefined, { numeric: true }) || a.label.localeCompare(b.label)
		);
}

/** The gateway machine in one line: host, version and architecture, as far as known */
export function gatewayParts(
	site: Pick<Site, 'gateway_host' | 'gateway_version' | 'gateway_arch'>
): string[] {
	return [site.gateway_host, site.gateway_version, site.gateway_arch].filter((s) => s !== '');
}

/** The emergency numbers of a site's country ("" for the server's) */
export function emergencyNumbersOf(countries: SiteCountries, country: string): string[] {
	if (!country || country === countries.server_country) return countries.server_emergency_numbers;
	return countries.items.find((c) => c.country === country)?.emergency_numbers ?? [];
}

/**
 * What a save changes about the countries of sites, for the sheet to
 * confirm first (P156b, P156c). "move": an existing site moved into a
 * department whose sites have another country takes theirs. "country":
 * a country set on a site goes to every site of its department. null
 * when no site's country changes.
 */
export interface CountryChange {
	kind: 'move' | 'country';
	/** The sites whose country changes, the saved one first */
	sites: string[];
	country: string;
	lost: string[];
	gained: string[];
}

export function countryChange(
	countries: SiteCountries | null,
	before: { country: string; department_id: string | null } | null,
	after: { name: string; country: string; department_id: string },
	others: { name: string; country: string }[]
): CountryChange | null {
	if (!countries || !before || before.country === after.country) return null;
	const old = emergencyNumbersOf(countries, before.country);
	const now = emergencyNumbersOf(countries, after.country);
	const lost = old.filter((n) => !now.includes(n));
	const gained = now.filter((n) => !old.includes(n));
	// No department is null on a site and '' in the form
	if ((before.department_id ?? '') !== (after.department_id ?? '')) {
		return { kind: 'move', sites: [after.name], country: after.country, lost, gained };
	}
	return {
		kind: 'country',
		sites: [after.name, ...others.filter((o) => o.country !== after.country).map((o) => o.name)],
		country: after.country,
		lost,
		gained
	};
}

type OnTheLAN = Pick<Site, 'gateway_lan_address' | 'settings'>;

/** An IPv6 address needs brackets before a port */
const host = (address: string) => (address.includes(':') ? `[${address}]` : address);

/** Where the phones in the office register: the gateway's address on the LAN and its SIP port */
export function phonesConnectTo(s: OnTheLAN): string {
	return `${host(s.gateway_lan_address)}:${s.settings.sip_port}`;
}

/** Where they fetch their files, through the gateway (docs/sbc.md, "Provisioning") */
export function provisioningURL(s: OnTheLAN): string {
	return `https://${host(s.gateway_lan_address)}:${s.settings.provisioning_port}/provisioning/mac/`;
}

/** What keeps the sites' port closed, what that means and what to do */
export function portProblemText(p: { port: number | string; code: string; by: string }): string {
	const port = String(p.port);
	const why =
		p.code !== 'taken'
			? t('sites.port_refused', { port })
			: p.by
				? t('sites.port_taken_by', { by: p.by, port })
				: t('sites.port_taken', { port });
	return `${why} ${t('sites.port_until')}`;
}
