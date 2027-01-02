/**
 * The words of a number's path ("what happens when someone calls") without
 * a DOM: which lines a path has (always, or open hours and outside them,
 * with breaks and holidays when they differ), what each step says, and
 * where in the console each part is changed. The server computes the steps
 * (docs/incoming-paths.md); this only names them. Unit tested in
 * tests/unit/incoming.
 */

import type { IncomingPath, IncomingStep } from '#lib/api/incoming.ts';
import { phoneText } from '#lib/i18n/phone.ts';
import { joinParts } from '#lib/i18n/parts.ts';
import { languageName } from '#lib/i18n/format.ts';

/** A translation function: t from i18n.svelte.ts, or a stand-in in tests */
export type Translate = (key: string, values?: Record<string, string | number>) => string;

/** How a step is drawn: the destination in full, a quiet later step, a warning, an outage */
export type Tone = 'main' | 'subtle' | 'warn' | 'danger';

export interface PathNode {
	text: string;
	tone: Tone;
}

export interface PathBranch {
	key: string;
	text: string;
}

export type Condition = 'always' | 'open' | 'closed' | 'break' | 'holiday';

export interface PathRow {
	cond: Condition;
	first: PathNode;
	/** A menu's keys, when the person sees the menu */
	branches: PathBranch[];
	/** What happens when nobody answers the first step */
	next: PathNode | null;
}

/** The words of the conditions */
export const CONDITION_KEY: Readonly<Record<Condition, string>> = {
	always: 'incoming.cond_always',
	open: 'incoming.cond_open',
	closed: 'incoming.cond_closed',
	break: 'incoming.cond_break',
	holiday: 'incoming.cond_holiday'
};

/** The word of a destination kind, for a destination the person may not see */
export const KIND_WORD: Readonly<Record<string, string>> = {
	extension: 'incoming.kind_extension',
	ring_group: 'incoming.kind_ring_group',
	queue: 'incoming.kind_queue',
	ivr_menu: 'incoming.kind_ivr_menu',
	voicemail: 'incoming.kind_voicemail',
	call_flow: 'incoming.kind_call_flow',
	fax: 'incoming.kind_fax',
	conference_room: 'incoming.kind_conference_room',
	discord_channel: 'incoming.kind_discord_channel',
	route_point: 'incoming.kind_route_point',
	paging_group: 'incoming.kind_paging_group'
};

/** What a step is called in the line */
export function stepText(s: IncomingStep, t: Translate): string {
	const kindWord = () => {
		const k = KIND_WORD[s.kind];
		return k ? t(k) : s.kind;
	};
	if (s.hidden) return t('incoming.step_hidden', { kind: kindWord() });
	const name = s.name || s.number;
	switch (s.kind) {
		case 'end':
			return t('incoming.step_end');
		case 'refuse':
			return t(
				s.reason === 'line_off'
					? 'incoming.step_line_off'
					: s.reason === 'not_set'
						? 'incoming.step_not_set'
						: 'incoming.step_refused'
			);
		case 'hang_up':
			return t('incoming.step_hang_up');
		case 'repeat':
			return t('incoming.step_repeat');
		case 'dial_by_name':
			return t('ivr.action_dial_by_name');
		case 'back':
			return t('incoming.step_back');
		case 'language':
			return t('incoming.step_language', { language: languageName(s.name, s.name) });
		case 'personal_voicemail':
			return t('incoming.step_personal_voicemail', { name });
		case 'my_mobile':
			return t('incoming.step_mobile', { name });
		case 'external_number':
			return t('incoming.step_external', { number: phoneText(s.number) });
		case 'voicemail':
			return t('incoming.step_shared_voicemail', { name });
		case 'fax':
			return t('incoming.step_fax', { name });
		case 'ivr_menu':
			return name || kindWord();
	}
	if (!s.name && !s.number) return kindWord();
	if (s.name && s.number && s.name !== s.number)
		return t('incoming.step_named', { name: s.name, number: s.number });
	return name;
}

/** A step after the first, with how the call gets there */
export function nextText(s: IncomingStep, t: Translate): string {
	const text = stepText(s, t);
	if (s.when === 'at_once') return t('incoming.next_at_once', { step: text });
	// A menu plays again before it takes the step without a key, so its wait
	// for a key is not the time until the call goes on
	if (s.when === 'no_answer' && s.after_seconds > 0)
		return t('incoming.next_after', { seconds: s.after_seconds, step: text });
	return text;
}

/** What a path depends on: other office hours, or something it cannot tell; one remark, so the line stays short */
function dependsOn(s: IncomingStep, t: Translate): string | false {
	if (s.elsewhere) return t('incoming.mark_elsewhere');
	if (!s.during) return false;
	return s.during.name ? t('incoming.mark_during', { name: s.during.name }) : t('incoming.mark_at_times');
}

/** What the line has to say about its first step: nobody there, and what the path depends on */
function marks(s: IncomingStep, t: Translate): string {
	return joinParts([
		s.offline && t(s.kind === 'queue' ? 'incoming.mark_no_agents' : 'incoming.mark_offline'),
		dependsOn(s, t)
	]);
}

function firstNode(s: IncomingStep, t: Translate): PathNode {
	const said = marks(s, t);
	const text = said ? t('incoming.step_marked', { step: stepText(s, t), marks: said }) : stepText(s, t);
	if (s.kind === 'refuse') return { text, tone: s.reason === 'line_off' ? 'danger' : 'warn' };
	return { text, tone: s.offline ? 'warn' : 'main' };
}

/** One line of a path: the first step, a menu's keys, and the step after it */
export function row(cond: Condition, steps: readonly IncomingStep[], t: Translate): PathRow {
	const [first, next] = steps;
	const branches = (first?.keys ?? []).map((k) => ({ key: k.key, text: stepText(k.step, t) }));
	return {
		cond,
		first: first ? firstNode(first, t) : { text: t('incoming.step_not_set'), tone: 'warn' },
		branches,
		// A menu shows its keys; what happens without a key is on the number's page
		next: next && !branches.length ? { text: nextText(next, t), tone: 'subtle' } : null
	};
}

/** The lines of a path: one when office hours change nothing, else open hours and outside them */
export function rows(p: IncomingPath, t: Translate): PathRow[] {
	if (!p.closed) return [row(p.schedule ? 'open' : 'always', p.open, t)];
	const out = [row('open', p.open, t), row('closed', p.closed, t)];
	if (p.break) out.push(row('break', p.break, t));
	if (p.holiday) out.push(row('holiday', p.holiday, t));
	return out;
}

/** The line as one sentence, for screen readers */
export function sentence(r: PathRow, t: Translate): string {
	const parts = [r.first.text];
	if (r.branches.length)
		parts.push(joinParts(r.branches.map((b) => t('incoming.key_sentence', { key: b.key, step: b.text }))));
	if (r.next) parts.push(r.next.text);
	return t('incoming.line_sentence', { cond: t(CONDITION_KEY[r.cond]), steps: joinParts(parts) });
}

/** What a menu key does that sends the call nowhere: play again, go back, change the language */
export function optionText(o: { action: string; language: string }, t: Translate): string {
	switch (o.action) {
		case 'repeat':
			return t('incoming.step_repeat');
		case 'dial_by_name':
			return t('ivr.action_dial_by_name');
		case 'back':
			return t('incoming.step_back');
		case 'language':
			return t('incoming.step_language', { language: languageName(o.language, o.language) });
	}
	return t('incoming.step_hang_up');
}

/** Where a destination is changed in the console, or null */
export function editHref(kind: string, id: string): string | null {
	if (!id) return null;
	const e = encodeURIComponent(id);
	switch (kind) {
		case 'ivr_menu':
			return `/admin/incoming-calls/menus/${e}`;
		case 'ring_group':
			return '/admin/incoming-calls/ring-groups';
		case 'queue':
			return '/admin/incoming-calls/queues';
		case 'call_flow':
			return `/admin/incoming-calls/call-flows/${e}`;
		case 'voicemail':
			return '/admin/incoming-calls/voicemail';
		case 'fax':
			return '/supervisor/calls/faxes?tab=boxes';
		case 'extension':
			return `/admin/people/extensions/${e}`;
	}
	return null;
}
