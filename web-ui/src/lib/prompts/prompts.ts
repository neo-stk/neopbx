/** The logic of a prompt set's page without DOM. */

import type { CataloguePrompt } from '#lib/api/prompts.ts';

/** The catalogue's groups (prompts/catalogue.json) by the console's words for them */
export const GROUP_KEY: Readonly<Record<string, string>> = {
	general: 'chat.settings.tab_general',
	unavailable: 'voicemail.greeting_unavailable',
	error: 'phones.syslog_errors',
	emergency: 'calls.direction_emergency',
	hours: 'audit.area_schedule',
	ivr: 'server.nav.menus',
	directory: 'ivr.action_dial_by_name',
	queue: 'audit.area_queue',
	voicemail: 'audit.area_voicemail',
	status: 'caller.settings.status_forwarding',
	park: 'audit.area_parking',
	conference: 'audit.area_conference',
	meeting: 'audit.area_meeting',
	discord: 'discord.title',
	recording: 'callflows.type.record_call',
	flow: 'audit.area_call_flow',
	tone: 'phones.tones',
	say: 'prompt_sets.group_say'
};

/** What a prompt says: its plain form, or the form for many; a tone's key */
export function spoken(p: Pick<CataloguePrompt, 'key' | 'texts'>): string {
	const of = (form: string) => p.texts.find((x) => x.form === form)?.text;
	return (of('') ?? of('other') ?? p.texts[0]?.text) || p.key;
}

/** How many of a prompt's sounds the set has recordings for */
export function recorded(p: Pick<CataloguePrompt, 'sounds'>): { own: number; all: number } {
	return { own: p.sounds.filter((s) => s.source === 'custom').length, all: p.sounds.length };
}
