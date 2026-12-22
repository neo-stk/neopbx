/**
 * The phone's own settings behind "More settings" of the phone sheet, as
 * the form holds them and as the API takes them (PhoneSettings), without
 * DOM. A setting the form leaves empty is null there.
 */
import type { PhoneSettings } from '#lib/api/phones.ts';

export interface OwnSettings {
	vlan_priority: string;
	lldp: boolean;
	phonebook_url: string;
	phonebook_name: string;
	phonebook_hours: string;
	firmware_url: string;
	firmware_version: string;
	syslog_host: string;
	syslog_port: string;
	syslog_transport: 'udp' | 'tcp' | 'tls';
	syslog_level: string;
	paging: string;
	key_transfer: PhoneSettings['key_transfer'];
}

/** The least severe level sent (RFC 5424) per choice, most to least quiet */
export const SYSLOG_LEVELS = [3, 4, 6, 7] as const;

export function ownSettingsOf(s: PhoneSettings | undefined): OwnSettings {
	const level = s?.syslog?.level ?? 6;
	return {
		vlan_priority: s?.vlan_priority ? String(s.vlan_priority) : '0',
		lldp: s?.lldp ?? true,
		phonebook_url: s?.phonebook?.url ?? '',
		phonebook_name: s?.phonebook?.name ?? '',
		phonebook_hours: String(Number(((s?.phonebook?.refresh_seconds || 21600) / 3600).toFixed(2))),
		firmware_url: s?.firmware?.url ?? '',
		firmware_version: s?.firmware?.version ?? '',
		syslog_host: s?.syslog?.host ?? '',
		syslog_port: String(s?.syslog?.port || 514),
		syslog_transport: s?.syslog?.transport || 'udp',
		syslog_level: String(SYSLOG_LEVELS.find((l) => l >= level) ?? 7),
		paging: (s?.paging ?? []).map((g) => [g.address, g.label].filter(Boolean).join(' ')).join('\n'),
		key_transfer: s?.key_transfer ?? ''
	};
}

/** The groups in "address:port name" lines; null when a line does not read */
export function readPaging(text: string): PhoneSettings['paging'] | null {
	const out: PhoneSettings['paging'] = [];
	for (const line of text.split('\n').map((l) => l.trim())) {
		if (!line) continue;
		const m = /^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3}):(\d{1,5})(?:\s+(.+))?$/.exec(line);
		if (!m) return null;
		const parts = m.slice(1, 5).map(Number);
		const port = Number(m[5]);
		if (
			(parts[0] ?? 0) < 224 ||
			(parts[0] ?? 0) > 239 ||
			parts.some((p) => p > 255) ||
			port < 1 ||
			port > 65535
		)
			return null;
		out.push({ address: `${parts.join('.')}:${port}`, label: m[6]?.trim() ?? '' });
	}
	return out;
}

export const wholeFrom = (text: string, min: number, max: number) =>
	/^\d+$/.test(text.trim()) && Number(text) >= min && Number(text) <= max;

/** The settings to save: those the model carries, the others as they were */
export function withOwnSettings(
	before: Partial<PhoneSettings>,
	v: OwnSettings,
	carries: readonly string[]
): Partial<PhoneSettings> {
	const out: Partial<PhoneSettings> = { ...before };
	const url = v.phonebook_url.trim();
	// The form shows some values the API took as the nearest it can say: one
	// nobody changed stays as it was
	const shown = ownSettingsOf(before as PhoneSettings);
	if (carries.includes('vlan')) out.vlan_priority = Number(v.vlan_priority);
	// The default (on) stays the default, not a choice of this phone
	if (carries.includes('lldp') && v.lldp !== (before.lldp ?? true)) out.lldp = v.lldp;
	if (carries.includes('phonebook'))
		out.phonebook = url
			? {
					url,
					name: v.phonebook_name.trim(),
					refresh_seconds:
						before.phonebook && v.phonebook_hours === shown.phonebook_hours
							? before.phonebook.refresh_seconds
							: Number(v.phonebook_hours) * 3600
				}
			: null;
	if (carries.includes('firmware'))
		out.firmware = v.firmware_url.trim()
			? { url: v.firmware_url.trim(), version: v.firmware_version.trim() }
			: null;
	if (carries.includes('syslog'))
		out.syslog = v.syslog_host.trim()
			? {
					host: v.syslog_host.trim(),
					port: Number(v.syslog_port),
					transport: v.syslog_transport,
					level:
						before.syslog && v.syslog_level === shown.syslog_level
							? before.syslog.level
							: Number(v.syslog_level)
				}
			: null;
	if (carries.includes('paging')) out.paging = readPaging(v.paging) ?? [];
	if (carries.includes('key_transfer')) out.key_transfer = v.key_transfer;
	return out;
}
