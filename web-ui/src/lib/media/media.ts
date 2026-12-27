/**
 * The logic of Settings › Media and the music on hold page, without DOM:
 * the flat values the settings draft edits, the change a save sends, the
 * order of codecs, the ICE address pairs and the labels' keys.
 */

import type {
	ICEHostCandidate,
	MediaProfile,
	MediaSettings,
	MediaSettingsIn,
	MusicClass,
	Target
} from '#lib/api/media.ts';
import { TARGETS } from '#lib/api/media.ts';

/** The name of each device kind and of trunks */
export const TARGET_KEY: Readonly<Record<Target, string>> = {
	desk_phone: 'media.target_desk_phone',
	web: 'media.target_web',
	app: 'media.target_app',
	adapter: 'media.target_adapter',
	sip: 'media.target_sip',
	trunk: 'media.target_trunk'
};

/** The name of each codec as people know it */
export const CODEC_KEY: Readonly<Record<string, string>> = {
	opus: 'media.codec_opus',
	g722: 'media.codec_g722',
	alaw: 'media.codec_alaw',
	ulaw: 'media.codec_ulaw',
	gsm: 'media.codec_gsm',
	g729: 'media.codec_g729'
};

export const MODE_KEY: Readonly<Record<string, string>> = {
	off: 'media.mode_off',
	optional: 'media.mode_optional',
	required: 'media.mode_required'
};

export const DTMF_KEY: Readonly<Record<string, string>> = {
	rfc4733: 'media.dtmf_rfc4733',
	inband: 'media.dtmf_inband',
	info: 'media.dtmf_info',
	auto: 'media.dtmf_auto',
	auto_info: 'media.dtmf_auto_info'
};

export const NAT_KEY: Readonly<Record<string, string>> = {
	auto: 'media.nat_auto',
	off: 'media.nat_off',
	ice: 'media.nat_ice'
};

export const HELD_KEY: Readonly<Record<string, string>> = {
	device: 'media.held_device',
	trunk: 'media.held_trunk'
};

/** The values the settings draft edits: one field per target and setting, and the rest. */
export type MediaValues = Record<string, string | string[] | boolean>;

/** The ways web callers and apps can reach the TURN server. */
export const TURN_TRANSPORTS = ['udp', 'tcp', 'tls'] as const;
export const TURN_TRANSPORT_KEY: Readonly<Record<(typeof TURN_TRANSPORTS)[number], string>> = {
	udp: 'media.turn_udp',
	tcp: 'media.turn_tcp',
	tls: 'media.turn_tls'
};

export const FIELDS = ['codecs', 'srtp', 'tls', 'dtmf', 'nat'] as const;
export type ProfileField = (typeof FIELDS)[number];

export const field = (target: Target, f: ProfileField) => `${target}_${f}`;

/** An ICE address pair as the list shows it: "192.168.1.10 = 203.0.113.10" */
export function iceEntry(c: ICEHostCandidate): string {
	return `${c.local} = ${c.public}`;
}

const IPV4 = /^(25[0-5]|2[0-4]\d|1?\d?\d)(\.(25[0-5]|2[0-4]\d|1?\d?\d)){3}$/;

/** Reads "local = public"; null when one is no IPv4 address */
export function parseICEEntry(entry: string, keepLocal: boolean): ICEHostCandidate | null {
	const [local, pub, ...rest] = entry.split('=').map((s) => s.trim());
	if (rest.length || !local || !pub || !IPV4.test(local) || !IPV4.test(pub)) return null;
	return { local, public: pub, keep_local: keepLocal };
}

/** A host name or address with an optional port; empty is fine */
export function serverOk(v: string): boolean {
	return !v || /^[A-Za-z0-9.-]{1,253}(:\d{1,5})?$/.test(v.trim());
}

export function mediaValues(s: MediaSettings | null): MediaValues {
	const v: MediaValues = {};
	for (const t of TARGETS) {
		const p = s?.kinds[t];
		v[field(t, 'codecs')] = p ? [...p.codecs] : [];
		v[field(t, 'srtp')] = p?.srtp ?? '';
		v[field(t, 'tls')] = p?.tls ?? '';
		v[field(t, 'dtmf')] = p?.dtmf ?? '';
		v[field(t, 'nat')] = p?.nat ?? '';
	}
	v.stun_server = s?.stun_server ?? '';
	v.turn_server = s?.turn_server ?? '';
	v.turn_username = s?.turn_username ?? '';
	v.turn_password = '';
	v.turn_secret = '';
	v.turn_transports = [...(s?.turn_transports ?? ['udp', 'tcp'])];
	v.turn_tls_server = s?.turn_tls_server ?? '';
	v.ice_hosts = (s?.ice_host_candidates ?? []).map(iceEntry);
	v.ice_keep_local = (s?.ice_host_candidates ?? []).some((c) => c.keep_local);
	v.tone_zone = s?.tone_zone ?? '';
	return v;
}

/** The profile of a target as the values hold it */
export function profileOf(v: MediaValues, t: Target): MediaProfile {
	return {
		codecs: [...((v[field(t, 'codecs')] as string[]) ?? [])],
		srtp: v[field(t, 'srtp')] as MediaProfile['srtp'],
		tls: v[field(t, 'tls')] as MediaProfile['tls'],
		dtmf: v[field(t, 'dtmf')] as MediaProfile['dtmf'],
		nat: v[field(t, 'nat')] as MediaProfile['nat']
	};
}

/**
 * What a save sends for the changed fields: whole profiles of the targets
 * a field of changed, the server values that changed, a password or
 * secret only when one was typed.
 */
export function mediaChange(v: MediaValues, changed: readonly string[]): MediaSettingsIn {
	const out: MediaSettingsIn = {};
	for (const t of TARGETS) {
		if (FIELDS.some((f) => changed.includes(field(t, f)))) (out.kinds ??= {})[t] = profileOf(v, t);
	}
	for (const k of ['stun_server', 'turn_server', 'turn_username', 'turn_tls_server', 'tone_zone'] as const) {
		if (changed.includes(k)) out[k] = String(v[k]).trim();
	}
	if (changed.includes('turn_transports')) {
		// In the order of TURN_TRANSPORTS, whatever order they were ticked in
		const on = v.turn_transports as string[];
		out.turn_transports = TURN_TRANSPORTS.filter((x) => on.includes(x));
	}
	for (const k of ['turn_password', 'turn_secret'] as const) {
		if (changed.includes(k) && v[k] !== '') out[k] = String(v[k]);
	}
	if (changed.includes('ice_hosts') || changed.includes('ice_keep_local')) {
		const keep = !!v.ice_keep_local;
		out.ice_host_candidates = (v.ice_hosts as string[])
			.map((e) => parseICEEntry(e, keep))
			.filter((c): c is ICEHostCandidate => c !== null);
	}
	return out;
}

/** Moves a codec one place up (-1) or down (+1) in the chosen list */
export function moveCodec(list: readonly string[], codec: string, by: -1 | 1): string[] {
	const out = [...list];
	const i = out.indexOf(codec);
	const j = i + by;
	const a = out[i];
	const b = out[j];
	if (i < 0 || a === undefined || b === undefined) return out;
	out[i] = b;
	out[j] = a;
	return out;
}

/** Adds a codec at the end, or takes it out */
export function toggleCodec(list: readonly string[], codec: string, on: boolean): string[] {
	const rest = list.filter((c) => c !== codec);
	return on ? [...rest, codec] : rest;
}

/** The warnings of one target, for the group that sets it */
export function warningsFor(s: MediaSettings | null, t: Target): MediaSettings['warnings'] {
	return (s?.warnings ?? []).filter((w) => w.target === t);
}

// Music on hold.

/** The words of what plays a class: the default, departments and queues by name, other parts as they come */
export function usageText(
	c: Pick<MusicClass, 'in_use'>,
	departments: ReadonlyMap<string, string>,
	labels: {
		default: string;
		department: (name: string) => string;
		queue: (name: string) => string;
		discord: (name: string) => string;
		flow: (name: string) => string;
	}
): string[] {
	return c.in_use.map((u) => {
		if (u === 'default') return labels.default;
		const at = u.indexOf(':');
		const kind = at < 0 ? u : u.slice(0, at);
		const rest = at < 0 ? '' : u.slice(at + 1);
		if (kind === 'department' && rest) return labels.department(departments.get(rest) ?? rest);
		if (kind === 'queue' && rest) return labels.queue(rest);
		if (kind === 'discord_channel' && rest) return labels.discord(rest);
		if (kind === 'call_flow' && rest) return labels.flow(rest);
		return u;
	});
}

/** A class name as the server takes it */
export function classNameOk(name: string): boolean {
	return /^[a-z0-9][a-z0-9_-]{0,39}$/.test(name) && name !== 'general' && !name.startsWith('class-');
}

/** Moves a file one place up or down in the order of ids */
export function moveFile(ids: readonly string[], id: string, by: -1 | 1): string[] {
	return moveCodec(ids, id, by);
}

/** What each setting does, under its label */
export const HELP_KEY: Readonly<Record<'srtp' | 'tls' | 'dtmf' | 'nat', string>> = {
	srtp: 'media.srtp_help',
	tls: 'media.tls_help',
	dtmf: 'media.dtmf_help',
	nat: 'media.nat_help'
};

/** What the settings of each target are for */
export const DESC_KEY: Readonly<Record<Target, string>> = {
	desk_phone: 'media.desc_desk_phone',
	web: 'media.desc_web',
	app: 'media.desc_app',
	adapter: 'media.desc_adapter',
	sip: 'media.desc_sip',
	trunk: 'media.desc_trunk'
};
