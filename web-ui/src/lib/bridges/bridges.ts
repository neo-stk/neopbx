/**
 * The logic of the bridges page, without DOM: the words of a mode and a
 * link state, the other side of a bridge in one line, and the checks of
 * the form before it goes to the server.
 */

import type { Bridge, BridgeStatus } from '#lib/api/bridges.ts';
import type { MediaCodec } from '#lib/api/media.ts';

export const MODE_KEY: Readonly<Record<Bridge['mode'], string>> = {
	accept: 'bridges.mode_accept',
	register: 'bridges.mode_register',
	address: 'bridges.mode_address'
};

export const LINK_TEXT: Readonly<Record<BridgeStatus['link'], string>> = {
	up: 'bridges.link_up',
	down: 'bridges.link_down',
	unknown: 'bridges.link_unknown'
};

export const LINK_TONE: Readonly<Record<BridgeStatus['link'], 'good' | 'danger' | 'neutral'>> = {
	up: 'good',
	down: 'danger',
	unknown: 'neutral'
};

/** The codecs a new bridge starts with, in order (bridges.DefaultCodecs) */
export const DEFAULT_BRIDGE_CODECS: readonly string[] = ['opus', 'g722', 'alaw', 'ulaw'];

/** The codecs a bridge may name (bridges.Codecs) */
export const BRIDGE_CODECS: readonly MediaCodec[] = ['opus', 'g722', 'alaw', 'ulaw', 'gsm'].map((name) => ({
	name,
	transcoded: true,
	browsers: true,
	wideband: name === 'opus' || name === 'g722'
}));

/** Where the other server is: its address, or that it registers here */
export function otherSide(
	b: Pick<Bridge, 'mode' | 'host' | 'port' | 'peer_name'>,
	registersHere: string
): string {
	if (b.mode === 'accept') return registersHere;
	return b.port ? `${b.host}:${b.port}` : b.host;
}

/**
 * What calls from the bridge may reach, as a language key and its values:
 * the numbers it exposes; else the extensions, ring groups, queues, menus
 * and call flows, of the bridge's department when it is limited to one
 * (its name when the person may see it).
 */
export function reachLine(
	b: Pick<Bridge, 'exposed' | 'department_id'>,
	departmentName: (id: string) => string | undefined
): { key: string; values?: Record<string, string> } {
	if (b.exposed) return { key: 'bridges.reaches', values: { numbers: b.exposed } };
	if (b.department_id) {
		const name = departmentName(b.department_id);
		return name
			? { key: 'bridges.reaches_department', values: { department: name } }
			: { key: 'bridges.reaches_one_department' };
	}
	return { key: 'bridges.reaches_all' };
}

/** A prefix: one to four digits, not starting with 0; empty is allowed */
export function prefixOk(prefix: string): boolean {
	return prefix === '' || /^[1-9]\d{0,3}$/.test(prefix);
}

/** Numbers and ranges as 200-299,301; empty is allowed */
export function exposedOk(list: string): boolean {
	const v = list.replace(/\s/g, '');
	if (v === '') return true;
	return v.split(',').every((part) => {
		const m = /^(\d{1,8})(?:-(\d{1,8}))?$/.exec(part);
		if (!m) return false;
		const lo = m[1] ?? '';
		const hi = m[2];
		return hi === undefined || (lo.length === hi.length && lo <= hi);
	});
}

/** A host name or IP address another server can be reached at */
export function hostOk(host: string): boolean {
	const h = host.trim();
	if (!h || h.length > 253 || /^(localhost|127\.|0\.0\.0\.0|::1$)/i.test(h)) return false;
	return /^[A-Za-z0-9.:-]+$/.test(h) && !h.startsWith('.') && !h.endsWith('.');
}

/** A pairing code as NeoPBX writes it */
export function codeLooksRight(code: string): boolean {
	return /^npbx1-[A-Za-z0-9_-]{20,}$/.test(code.trim());
}

/** The number someone on this server dials to reach a number of the other side */
export function dialExample(prefix: string, number: string): string {
	return prefix + number;
}
