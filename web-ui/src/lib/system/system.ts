/**
 * The System page's logic without the DOM (unit tested): which tab an
 * address opens, what the update status says, the words of a disk and an
 * area, the extra recipients of the notifications, the changed texts of a
 * mail and what the standby server says.
 */

import type {
	AlertTopicKey,
	AreaKey,
	MailTemplateText,
	ServerClock,
	Standby,
	StorageArea,
	UpdateStatus
} from '#lib/api/system.ts';

export const TABS = ['updates', 'storage', 'alerts', 'mail', 'advanced', 'standby'] as const;
export type TabId = (typeof TABS)[number];

export const TAB_KEY: Readonly<Record<TabId, string>> = {
	updates: 'system.tab_updates',
	storage: 'system.tab_storage',
	alerts: 'system.tab_alerts',
	mail: 'system.tab_mail',
	advanced: 'system.tab_advanced',
	standby: 'system.tab_standby'
};

/** ?tab= to a tab: anything else is Updates */
export function parseTab(raw: string | null | undefined): TabId {
	const name = String(raw ?? '').toLowerCase();
	return (TABS as readonly string[]).includes(name) ? (name as TabId) : 'updates';
}

/** The address of a part of Backup and updates (the old System tabs) */
export function tabHref(tab: TabId): string {
	return `/admin/settings/backup#system-${tab === 'mail' ? 'mail-texts' : tab}`;
}

type Tone = 'good' | 'waiting' | 'neutral' | 'warning' | 'danger';

export interface Said {
	key: string;
	vars?: Record<string, string>;
	tone: Tone;
}

/** The sentence at the top of the Updates tab */
export function updateSummary(s: UpdateStatus): Said {
	if (s.state === 'restarting') return { key: 'system.updates.restarting', tone: 'waiting' };
	if (s.progress)
		return { key: STEP_KEY[s.progress.step], vars: { version: s.progress.version }, tone: 'waiting' };
	if (s.state === 'downloading' && s.available)
		return { key: STEP_KEY.download, vars: { version: s.available.version }, tone: 'waiting' };
	if (s.state === 'requested')
		return { key: 'system.updates.requested', vars: { version: s.requested_version }, tone: 'waiting' };
	if (s.check_error === 'update_bad_signature')
		return { key: 'system.updates.bad_signature', tone: 'danger' };
	if (s.check_error) return { key: 'system.updates.check_failed', tone: 'warning' };
	if (s.available)
		return { key: 'system.updates.available', vars: { version: s.available.version }, tone: 'warning' };
	if (!s.checked_at) return { key: 'system.updates.not_checked', tone: 'neutral' };
	return { key: 'system.updates.up_to_date', tone: 'good' };
}

/** Whether installs are handed to a host update service rather than swapped in-process */
export function usesUpdateService(s: Pick<UpdateStatus, 'install_kind' | 'command'>): boolean {
	return (
		s.install_kind === 'native' ||
		s.install_kind === 'appliance' ||
		(s.install_kind === 'docker' && !s.command)
	);
}

/** Confirmation message key before starting an install */
export function installConfirmKey(s: Pick<UpdateStatus, 'install_kind' | 'command'>): string {
	if (s.install_kind === 'appliance' || (s.install_kind === 'docker' && !s.command)) {
		return 'system.updates.install_appliance_message';
	}
	if (s.install_kind === 'native') {
		return 'system.updates.install_native_message';
	}
	return 'system.updates.install_message';
}

export const OUTCOME_KEY: Readonly<Record<'installed' | 'rolled_back' | 'failed' | 'went_back', string>> = {
	installed: 'system.updates.outcome_installed',
	rolled_back: 'system.updates.outcome_rolled_back',
	failed: 'system.updates.outcome_failed',
	went_back: 'system.updates.outcome_went_back'
};

/** What the VM image's update service does now */
export const STEP_KEY: Readonly<Record<'download' | 'check' | 'backup' | 'install' | 'go_back', string>> = {
	download: 'system.updates.step_download',
	check: 'system.updates.step_check',
	backup: 'system.updates.step_backup',
	install: 'system.updates.step_install',
	go_back: 'system.updates.step_go_back'
};

export const CHANNEL_KEY: Readonly<Record<'stable' | 'prerelease', string>> = {
	stable: 'system.updates.channel_stable',
	prerelease: 'system.updates.channel_prerelease'
};

export const KIND_KEY: Readonly<Record<'binary' | 'native' | 'docker' | 'appliance', string>> = {
	binary: 'system.updates.kind_binary',
	native: 'system.updates.kind_native',
	docker: 'system.updates.kind_docker',
	appliance: 'system.updates.kind_appliance'
};

export const DISK_TONE: Readonly<Record<'ok' | 'low' | 'full', Tone>> = {
	ok: 'good',
	low: 'warning',
	full: 'danger'
};
export const DISK_KEY: Readonly<Record<'ok' | 'low' | 'full', string>> = {
	ok: 'system.storage.disk_ok',
	low: 'system.storage.disk_low',
	full: 'system.storage.disk_full'
};

export const AREA_KEY: Readonly<Record<AreaKey, string>> = {
	database: 'system.storage.area_database',
	recordings: 'system.storage.area_recordings',
	voicemail: 'system.storage.area_voicemail',
	fax: 'system.storage.area_fax',
	chat_files: 'system.storage.area_chat_files',
	backups: 'system.storage.area_backups',
	prompts: 'system.storage.area_prompts',
	call_journal: 'system.storage.area_call_journal',
	event_log: 'system.storage.area_event_log'
};

/** How long an area keeps its data, as a key and its values */
export function retentionSaid(a: StorageArea): { key: string; vars?: Record<string, number> } {
	if (a.retention_days === null) return { key: 'system.storage.retention_none' };
	if (a.key === 'backups') {
		const count = a.retention_count ?? 0;
		if (count > 0 && a.retention_days > 0)
			return { key: 'system.storage.retention_backups', vars: { count, days: a.retention_days } };
		if (count > 0) return { key: 'system.storage.retention_backups_count', vars: { count } };
	}
	if (a.retention_days === 0) return { key: 'system.storage.retention_forever' };
	return { key: 'system.storage.retention_days', vars: { days: a.retention_days } };
}

/** Each topic's label, and a hint only where the label alone does not say what the mail is about */
export const TOPIC_KEY: Readonly<Record<AlertTopicKey, { label: string; hint?: string }>> = {
	trunk_down: { label: 'system.alerts.topic_trunk_down' },
	asterisk: { label: 'system.alerts.topic_asterisk', hint: 'system.alerts.topic_asterisk_hint' },
	disk: { label: 'system.alerts.topic_disk' },
	recording_storage: {
		label: 'system.alerts.topic_recording_storage',
		hint: 'system.alerts.topic_recording_storage_hint'
	},
	clock: { label: 'system.alerts.topic_clock' },
	certificate: { label: 'system.alerts.topic_certificate' },
	backup_failed: {
		label: 'system.alerts.topic_backup_failed',
		hint: 'system.alerts.topic_backup_failed_hint'
	},
	attack: { label: 'system.alerts.topic_attack', hint: 'system.alerts.topic_attack_hint' },
	updates: { label: 'system.alerts.topic_updates', hint: 'system.alerts.topic_updates_hint' },
	failover: { label: 'system.alerts.topic_failover', hint: 'system.alerts.topic_failover_hint' },
	accounts: { label: 'system.alerts.topic_accounts', hint: 'system.alerts.topic_accounts_hint' }
};

export const CLOCK_KEY = {
	ok: 'system.clock.ok',
	wrong: 'system.clock.wrong',
	unknown: 'system.clock.unknown',
	off: 'system.clock.off'
} as const;
export const CLOCK_TONE = { ok: 'good', wrong: 'danger', unknown: 'neutral', off: 'neutral' } as const;

/** How many seconds a wrong clock is off, with at most one digit after the point */
export function secondsOff(c: ServerClock): number {
	return Math.round(Math.abs(c.offset_ms ?? 0) / 100) / 10;
}

/** The extra recipients typed one per line or separated by commas, each once */
export function parseAddresses(text: string): string[] {
	const out: string[] = [];
	for (const part of text.split(/[\s,;]+/)) {
		const a = part.trim();
		if (a && !out.some((x) => x.toLowerCase() === a.toLowerCase())) out.push(a);
	}
	return out;
}

/** A rough check of an address, the server checks it again */
export function looksLikeAddress(a: string): boolean {
	return /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(a);
}

/**
 * The templates the list names by a title of their own: the texts every
 * mail shares; the live chat's, which holds two mails (the visitor's
 * message to the company and the transcript to the visitor, #653); and a
 * forwarded fax, whose subject is the same as a received fax's.
 */
const TEMPLATE_TITLE: Readonly<Record<string, string>> = {
	common: 'system.mail.template_common',
	live_chat: 'system.mail.template_live_chat',
	fax_forwarded: 'system.mail.template_fax_forwarded'
};

/** A template's name in the list: its own title, else its mail's subject, else its name */
export function templateTitle(m: { name: string; subject: string }, t: (key: string) => string): string {
	const key = TEMPLATE_TITLE[m.name];
	return key ? t(key) : m.subject || m.name;
}

/** The last part of a text's key: what the text is in its mail ("subject", "lead") */
export function textName(key: string): string {
	return key.slice(key.lastIndexOf('.') + 1);
}

/**
 * A text's label in the sheet: its kind ("Opening", "Button") when it is the
 * only one of its kind in the mail, else the kind and the first words of its
 * default text, so a person tells two openings apart by what they say and
 * never by their key (#643). A {placeholder} in those words shows as "…".
 */
export function textLabel(
	text: { key: string; default: string },
	all: readonly { key: string }[],
	t: (key: string, vars?: Record<string, string>) => string
): string {
	const kind = t(textKind(text.key));
	if (all.filter((x) => textKind(x.key) === textKind(text.key)).length < 2) return kind;
	const words = text.default
		.replace(/\{[a-z_]+\}/g, '…')
		.split(/\s+/)
		.filter(Boolean);
	const first = words.slice(0, 6).join(' ') + (words.length > 6 ? '…' : '');
	return first ? t('system.mail.text_label', { kind, name: first }) : kind;
}

/** The kind of a text by its name, for its label: subject, lead, button, fact, greeting, footer or other */
export function textKind(key: string): string {
	const n = textName(key);
	// The live chat's two mails name their subjects by the mail (#653)
	if (n.startsWith('subject') || n === 'offline_subject' || n === 'transcript_subject') {
		return 'system.mail.text_subject';
	}
	if (n.startsWith('lead')) return 'system.mail.text_lead';
	if (n === 'action' || n === 'open_console') return 'system.mail.text_button';
	if (n.startsWith('fact')) return 'system.mail.text_fact';
	if (n.startsWith('greeting')) return 'system.mail.text_greeting';
	if (n.startsWith('footer')) return 'system.mail.text_footer';
	return 'system.mail.text_other';
}

/** The texts whose draft differs from what is saved; "" takes a change back */
export function changedTexts(
	saved: readonly MailTemplateText[],
	draft: Readonly<Record<string, string>>
): Record<string, string> {
	const out: Record<string, string> = {};
	for (const t of saved) {
		const next = (draft[t.key] ?? t.text).trim() === t.default.trim() ? '' : (draft[t.key] ?? t.text);
		if (next !== t.text) out[t.key] = next;
	}
	return out;
}

/** {variables} a text uses that its default does not have */
export function unknownVariables(text: string, allowed: readonly string[]): string[] {
	const out: string[] = [];
	for (const m of text.matchAll(/\{([a-z_]+)\}/g)) {
		const name = m[1] ?? '';
		if (!allowed.includes(name) && !out.includes(name)) out.push(name);
	}
	return out;
}

/** What the settings and Admin home say of another active server, by its state */
export const OTHER_ACTIVE_KEY = {
	stepped_back: ['system.standby.other_back_title', 'system.standby.other_back'],
	both_active: ['system.standby.other_both_title', 'system.standby.other_both'],
	no_lines: ['system.standby.other_none_title', 'system.standby.other_none']
} as const;

export const ACTIVE_TONE: Readonly<Record<'up' | 'down' | 'unknown', Tone>> = {
	up: 'good',
	down: 'danger',
	unknown: 'neutral'
};
export const ACTIVE_KEY: Readonly<Record<'up' | 'down' | 'unknown', string>> = {
	up: 'system.standby.active_up',
	down: 'system.standby.active_down',
	unknown: 'system.standby.active_unknown'
};

/** The sentence at the top of the Standby tab */
export function standbySummary(s: Standby): Said {
	if (s.role === 'active')
		return s.running
			? { key: 'system.standby.summary_restart_active', tone: 'warning' }
			: { key: 'system.standby.summary_active', tone: 'neutral' };
	if (!s.running) return { key: 'system.standby.summary_restart_standby', tone: 'warning' };
	if (s.state.sync_error) return { key: 'system.standby.summary_sync_failed', tone: 'danger' };
	if (!s.state.backup_id) return { key: 'system.standby.summary_no_backup', tone: 'waiting' };
	return { key: 'system.standby.summary_ready', vars: { version: s.state.backup_version }, tone: 'good' };
}
