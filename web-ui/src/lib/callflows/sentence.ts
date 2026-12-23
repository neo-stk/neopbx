/**
 * Each step of a flow as one sentence in plain words, with its settings in
 * it ("Put the call through to Support line (600)"), what it says as a
 * second line, and each way on as the words that head its branch ("If
 * they press 1"). No DOM: the page passes the names it knows (prompts by
 * what they say, destinations, office hours, extensions) and a translation
 * function, so tests run without the app. Keys built from a word at run
 * time are tables of literal keys, so the language test finds them.
 */

import type { FlowNode } from '#lib/api/callflows.ts';

export type Translate = (key: string, values?: Record<string, string | number>) => string;

/** What the page knows to name things by */
export interface Names {
	/** A catalogue prompt's text in the reader's language, by key */
	prompt: (key: string) => string | undefined;
	/** A destination's name and number, by kind and id */
	destination: (kind: string, id: string) => string | undefined;
	/** Office hours by id */
	schedule: (id: string) => string | undefined;
	/** An extension's number and name, by id */
	extension: (id: string) => string | undefined;
	/** A weekday's short name, 1 for Monday */
	weekday: (day: number) => string;
	/** A list of words joined as the language does ("a, b and c") */
	list: (items: string[]) => string;
	/** A list of choices joined as the language does ("a, b or c") */
	either: (items: string[]) => string;
	/** A language's name in the reader's language, by code */
	language: (code: string) => string;
}

interface Item {
	prompt?: string;
	vars?: Record<string, string>;
	text?: string;
	recording?: string;
}

const str = (v: unknown) => (typeof v === 'string' ? v : '');

/** A message's text on one line, cut after 80 characters */
function clipped(text: string): string {
	const line = text.replace(/\s+/g, ' ').trim();
	return line.length > 80 ? `${line.slice(0, 79)}…` : line;
}

/** The words of the built-in values, for templates in sentences */
const VALUE_KEY: Readonly<Record<string, string>> = {
	'caller.number': 'callflows.story.value.caller_number',
	'caller.name': 'callflows.story.value.caller_name',
	'caller.original': 'callflows.story.value.caller_original',
	'call.did': 'callflows.story.value.call_did',
	'call.id': 'callflows.story.value.call_id',
	'call.language': 'callflows.story.value.call_language',
	'call.seconds': 'callflows.story.value.call_seconds'
};

/**
 * A template as a person reads it (#1015): {{caller.number}} becomes "the
 * caller's number", a variable its name, without the braces.
 */
export function readable(text: string, t: Translate): string {
	return text.replace(/\{\{\s*([^}]*?)\s*\}\}/g, (_, x: string) => {
		const key = VALUE_KEY[x];
		return key ? t(key) : x;
	});
}
const num = (v: unknown) => (typeof v === 'number' ? v : 0);
const arr = <T>(v: unknown): T[] => (Array.isArray(v) ? (v as T[]) : []);

/** A prompt's text with its placeholders shown as {name}; the key when the text is unknown */
function promptText(key: string, names: Names): string {
	return names.prompt(key) ?? key;
}

/** A prompt's placeholders filled with its values: a quoted literal as it is, an expression as written */
function fillVars(text: string, vars: Record<string, string> | undefined): string {
	return text.replace(/\{(\w+)\}/g, (all, name: string) => {
		const v = vars?.[name]?.trim();
		if (!v) return all;
		const lit = /^(['"])(.*)\1$/.exec(v);
		return lit ? (lit[2] ?? '') : v;
	});
}

/** What a list of things to say says, quoted and joined */
export function sayText(items: unknown, names: Names, t: Translate): string {
	const parts = arr<Item>(items).map((it) => {
		if (it.text) return t('callflows.story.quote', { text: it.text });
		if (it.recording) return t('callflows.story.recording_in', { name: it.recording });
		if (it.prompt)
			return t('callflows.story.quote', { text: fillVars(promptText(it.prompt, names), it.vars) });
		return '';
	});
	return parts.filter(Boolean).join(' ');
}

function seconds(n: number, t: Translate): string {
	if (n >= 60 && n % 60 === 0) {
		const m = n / 60;
		return m === 1 ? t('callflows.story.minute') : t('callflows.story.minutes', { count: m });
	}
	return n === 1 ? t('callflows.story.second') : t('callflows.story.seconds', { count: n });
}

function host(url: string): string {
	const m = /^[a-z]+:\/\/([^/?#{}]+)/i.exec(url.trim());
	return m?.[1] ?? url;
}

/** The days of a time rule: "Mon to Fri", "Sat, Sun", "every day" */
function days(list: number[], names: Names, t: Translate): string {
	const d = [...new Set(list)].filter((x) => x >= 1 && x <= 7).sort((a, b) => a - b);
	if (!d.length || d.length === 7) return t('callflows.story.every_day');
	const first = d[0] ?? 1;
	const last = d[d.length - 1] ?? 7;
	if (d.length > 2 && last - first === d.length - 1)
		return t('callflows.story.day_range', { from: names.weekday(first), to: names.weekday(last) });
	return names.list(d.map((x) => names.weekday(x)));
}

/** One step as a sentence */
export function sentence(node: FlowNode, names: Names, t: Translate): string {
	const c = node.config;
	switch (node.type) {
		case 'start':
			return t('callflows.story.start');
		case 'play': {
			const what = sayText(c.prompts, names, t);
			return what ? t('callflows.story.play', { what }) : t('callflows.story.play_nothing');
		}
		case 'menu':
			return t('callflows.story.menu', { seconds: seconds(num(c.timeout_seconds) || 5, t) });
		case 'input': {
			const min = num(c.min_digits) || 1;
			const max = num(c.max_digits) || min;
			const variable = str(c.variable) || '…';
			if (min === max)
				return min === 1
					? t('callflows.story.input_one', { variable })
					: t('callflows.story.input_exact', { count: min, variable });
			return t('callflows.story.input', { min, max, variable });
		}
		case 'record':
			return t('callflows.story.record', {
				length: seconds(num(c.max_seconds) || 120, t),
				variable: str(c.variable) || '…'
			});
		case 'transfer': {
			if (c.target === 'number') {
				const number = str(c.number);
				return number ? t('callflows.story.transfer_number', { number }) : t('callflows.story.transfer_none');
			}
			const d = c.destination as { kind?: string; id?: string } | null;
			if (!d?.kind) return t('callflows.story.transfer_none');
			const name = names.destination(d.kind, d.id ?? '') ?? `${d.kind} ${d.id ?? ''}`.trim();
			return t('callflows.story.transfer', { name });
		}
		case 'disconnect':
			return t('callflows.story.disconnect');
		case 'speech_input':
			return t('callflows.story.speech_input', { variable: str(c.variable) || '…' });
		case 'condition':
			return t('callflows.story.condition');
		case 'date_time': {
			const times = arr<{ days?: number[]; from?: string; to?: string }>(c.times).map((r) =>
				t('callflows.story.time_rule', {
					days: days(r.days ?? [], names, t),
					from: r.from ?? '',
					to: r.to ?? ''
				})
			);
			const dates = arr<{ from?: string; to?: string }>(c.dates).map((r) =>
				r.from === r.to || !r.to
					? (r.from ?? '')
					: t('callflows.story.date_range', { from: r.from ?? '', to: r.to })
			);
			const all = [...times, ...dates].filter(Boolean);
			return all.length
				? t('callflows.story.date_time', { when: names.list(all) })
				: t('callflows.story.date_time_any');
		}
		case 'office_hours': {
			const id = str(c.schedule_id);
			return id
				? t('callflows.story.office_hours', { name: names.schedule(id) ?? id })
				: t('callflows.story.office_hours_none');
		}
		case 'set': {
			const rows = arr<{ variable?: string; value?: string }>(c.assignments).filter((a) => a.variable);
			return rows.length
				? t('callflows.story.set', {
						what: names.list(
							rows.map((a) =>
								t('callflows.story.set_one', { variable: a.variable ?? '', value: a.value ?? '' })
							)
						)
					})
				: t('callflows.story.set_nothing');
		}
		case 'loop':
			return t('callflows.story.loop', { count: num(c.count) || 1 });
		case 'log':
			return t('callflows.story.log', { message: str(c.message) });
		case 'http_request': {
			const url = str(c.url);
			return url
				? t('callflows.story.http', { method: str(c.method) || 'GET', host: host(url) })
				: t('callflows.story.http_none');
		}
		case 'lookup':
			return c.provider === 'providers'
				? t('callflows.story.lookup_providers', { number: str(c.number) || 'caller.number' })
				: t('callflows.story.lookup', { number: str(c.number) || 'caller.number' });
		case 'email': {
			const to = str(c.to);
			return to
				? t('callflows.story.email', { to: readable(to, t), subject: readable(str(c.subject), t) })
				: t('callflows.story.email_none');
		}
		case 'make_call': {
			const ext = names.extension(str(c.extension_id)) ?? '…';
			const number = readable(str(c.number), t) || '…';
			return c.when === 'now'
				? t('callflows.story.make_call_now', { number, extension: ext })
				: t('callflows.story.make_call_after', { number, extension: ext });
		}
		case 'send_sms': {
			const to = str(c.to).trim();
			const text = clipped(readable(str(c.text), t));
			if (!text) return t('callflows.story.send_sms_none');
			return to === '{{caller.number}}' || !to
				? t('callflows.story.send_sms_caller', { text })
				: t('callflows.story.send_sms', { to: readable(to, t), text });
		}
		case 'chat_post': {
			const text = clipped(readable(str(c.text), t));
			return text ? t('callflows.story.chat_post', { text }) : t('callflows.story.chat_post_none');
		}
		case 'webhook_event': {
			const event = str(c.event);
			return event ? t('callflows.story.webhook_event', { event }) : t('callflows.story.webhook_event_none');
		}
		case 'sub_flow': {
			const id = str(c.flow_id);
			return id
				? t('callflows.story.sub_flow', { name: names.destination('call_flow', id) ?? id })
				: t('callflows.story.sub_flow_none');
		}
		case 'go_back':
			return t('callflows.story.go_back');
		case 'tag_call': {
			const tag = str(c.tag).trim();
			return tag ? t('callflows.story.tag_call', { tag }) : t('callflows.story.tag_call_none');
		}
		case 'show_caller_as': {
			const name = clipped(str(c.name));
			return name ? t('callflows.story.show_caller_as', { name }) : t('callflows.story.show_caller_as_none');
		}
		case 'record_call':
			return c.record === 'no' ? t('callflows.story.record_call_no') : t('callflows.story.record_call_yes');
		case 'queue_status': {
			const id = str(c.queue_id);
			return id
				? t('callflows.story.queue_status', { name: names.destination('queue', id) ?? id })
				: t('callflows.story.queue_status_none');
		}
		case 'agent_login': {
			const id = str(c.queue_id);
			const name = id ? (names.destination('queue', id) ?? id) : '';
			if (c.action === 'logout')
				return name ? t('callflows.story.agent_logout', { name }) : t('callflows.story.agent_logout_all');
			return name ? t('callflows.story.agent_login', { name }) : t('callflows.story.agent_login_all');
		}
		case 'set_language':
			return t('callflows.story.set_language', { language: names.language(str(c.language)) });
		case 'extension_status':
			return t('callflows.story.extension_status', {
				extension: names.extension(str(c.extension_id)) ?? '…',
				variable: str(c.variable) || '…'
			});
		default:
			return node.type;
	}
}

/** What a step says, for the line under its sentence; '' when it says nothing or the sentence has it */
export function saysLine(node: FlowNode, names: Names, t: Translate): string {
	if (node.type === 'play') return '';
	if (node.type === 'http_request' || node.type === 'lookup') {
		const what = sayText(node.config.while_waiting, names, t);
		return what ? t('callflows.story.while_waiting', { what }) : '';
	}
	const what = sayText(node.config.prompts, names, t);
	return what ? t('callflows.story.says', { what }) : '';
}

/** The words that head the branch of a port */
export const WAY_KEY: Readonly<Record<string, string>> = {
	next: 'callflows.story.way.next',
	timeout: 'callflows.story.way.timeout',
	invalid: 'callflows.story.way.invalid',
	valid: 'callflows.story.way.valid',
	recorded: 'callflows.story.way.recorded',
	empty: 'callflows.story.way.empty',
	not_kept: 'callflows.story.way.not_kept',
	recognized: 'callflows.story.way.recognized',
	no_match: 'callflows.story.way.no_match',
	error: 'callflows.story.way.error',
	else: 'callflows.story.way.else',
	match: 'callflows.story.way.match',
	open: 'callflows.story.way.open',
	closed: 'callflows.story.way.closed',
	break: 'callflows.story.way.break',
	holiday: 'callflows.story.way.holiday',
	repeat: 'callflows.story.way.repeat',
	done: 'callflows.story.way.done',
	not_agent: 'callflows.story.way.not_agent',
	ok: 'callflows.story.way.ok',
	found: 'callflows.story.way.found',
	not_found: 'callflows.story.way.not_found',
	sent: 'callflows.story.way.sent',
	failed: 'callflows.story.way.failed',
	available: 'callflows.story.way.available',
	busy: 'callflows.story.way.busy',
	nobody: 'callflows.story.way.nobody',
	after_call: 'callflows.story.way.after_call'
};

/** The words of one port: a menu's key, a condition's branch, or the fixed port's words */
function wayWord(node: FlowNode, port: string, t: Translate): string {
	if (node.type === 'menu' && !(port in WAY_KEY)) return t('callflows.story.way.key', { key: port });
	if (node.type === 'sub_flow' && port === 'done') return t('callflows.story.way.went_back');
	if (node.type === 'agent_login' && port === 'done') return t('callflows.story.way.agent_done');
	if (node.type === 'condition' && !(port in WAY_KEY)) {
		const b = arr<{ id: string; label?: string; when?: string }>(node.config.branches).find(
			(x) => x.id === port
		);
		return t('callflows.story.way.when', { when: b?.label || b?.when || port });
	}
	const key = WAY_KEY[port];
	return key ? t(key) : port;
}

const upperFirst = (s: string) => s.charAt(0).toLocaleUpperCase() + s.slice(1);

/**
 * The heading of a branch: the words of its ports ("if they press 1"),
 * joined as choices when several lead to one place, first letter upper.
 */
export function wayText(node: FlowNode, ports: readonly string[], t: Translate, names: Names): string {
	if (node.type === 'menu' && ports.length > 1 && ports.every((p) => !(p in WAY_KEY)))
		return upperFirst(t('callflows.story.way.keys', { keys: names.either([...ports]) }));
	return upperFirst(names.either(ports.map((p) => wayWord(node, p, t))));
}
