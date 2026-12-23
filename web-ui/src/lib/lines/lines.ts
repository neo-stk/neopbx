/**
 * The logic of the Lines pages without a DOM (docs/lines.md): a line's
 * state in words and the tone it is shown in, what a connection test
 * found in one sentence, the calls of a line from the live events, and an
 * outgoing rule as a readable line. The state itself comes from the
 * server (GET /api/trunks/states, package lines), so the list, a line's
 * page and the admin home say the same. Unit tested in tests/unit/lines.
 */

import type {
	Emergency,
	EmergencyCaller,
	EmergencyRoute,
	EmergencySiteCallerID,
	OutboundRule
} from '#lib/api/callrules.ts';
import type { LineState } from '#lib/api/trunks.ts';
import type { Tone } from '#lib/util/display.ts';

/** A state's words: the label, its tone and the reason sentence ('' for none) */
export interface LineWords {
	key: string;
	tone: Tone;
	reasonKey: string;
}

const REASON_KEY: Readonly<Record<string, string>> = {
	rejected: 'lines.reason_rejected',
	not_registered: 'lines.reason_not_registered',
	unreachable: 'lines.reason_unreachable',
	host_is_local: 'lines.reason_host_is_local',
	not_checked: 'lines.reason_not_checked',
	engine_off: 'lines.reason_engine_off',
	engine_lost: 'lines.reason_engine_lost'
};

/** The words of a line's state (null while it loads) */
export function lineWords(s: Pick<LineState, 'state' | 'reason'> | null): LineWords {
	if (!s) return { key: 'lines.state_loading', tone: 'waiting', reasonKey: '' };
	switch (s.state) {
		case 'up':
			if (s.reason === 'not_checked')
				return { key: 'lines.raw_not_checked', tone: 'neutral', reasonKey: 'lines.reason_not_checked' };
			return {
				key: s.reason === 'registered' ? 'lines.state_registered' : 'lines.state_connected',
				tone: 'good',
				reasonKey: ''
			};
		case 'down':
			return { key: 'lines.state_down', tone: 'danger', reasonKey: REASON_KEY[s.reason] ?? '' };
		case 'off':
			return { key: 'lines.state_off', tone: 'neutral', reasonKey: '' };
		case 'testing':
			return { key: 'lines.state_testing', tone: 'waiting', reasonKey: '' };
		case 'no_engine':
			return {
				key: 'lines.state_no_engine',
				tone: s.reason === 'engine_lost' ? 'warning' : 'neutral',
				reasonKey: REASON_KEY[s.reason] ?? ''
			};
		default:
			return { key: 'lines.state_waiting', tone: 'waiting', reasonKey: '' };
	}
}

const HISTORY_DOWN_KEY: Readonly<Record<string, string>> = {
	rejected: 'lines.history_down_rejected',
	unreachable: 'lines.history_down_unreachable',
	not_registered: 'lines.history_down_not_registered'
};

/** A change in a line's history in words, why it went down by the same rule as its state */
export function historyKey(h: { state: string; reason: string }): string {
	if (h.state === 'up') return 'lines.history_up';
	return HISTORY_DOWN_KEY[h.reason] ?? 'lines.history_down';
}

/** The sentence of a connection test's result and its tone */
export const TEST_RESULT: Readonly<Record<string, { key: string; tone: 'ok' | 'error' | 'neutral' }>> = {
	signed_in: { key: 'lines.test_signed_in', tone: 'ok' },
	answers: { key: 'lines.test_answers', tone: 'ok' },
	not_checked: { key: 'lines.test_not_checked', tone: 'neutral' },
	engine_off: { key: 'lines.test_engine_off', tone: 'error' },
	engine_lost: { key: 'lines.test_engine_lost', tone: 'error' },
	line_off: { key: 'lines.test_line_off', tone: 'error' },
	address_unknown: { key: 'lines.test_address_unknown', tone: 'error' },
	rejected: { key: 'lines.test_rejected', tone: 'error' },
	no_answer: { key: 'lines.test_no_answer', tone: 'error' },
	still_trying: { key: 'lines.test_still_trying', tone: 'neutral' }
};

export function testWords(result: string): { key: string; tone: 'ok' | 'error' | 'neutral' } {
	return TEST_RESULT[result] ?? { key: 'lines.test_failed', tone: 'error' };
}

/**
 * The words before a line's "since" time: "since", or "since at least"
 * when the server cannot tell when the state began (it found the state
 * at its start and the event log does not say), with the same base.
 */
const SINCE_AT_LEAST: Readonly<Record<string, string>> = {
	'lines.since': 'lines.since_at_least',
	'lines.up_since': 'lines.up_since_at_least',
	'lines.down_since': 'lines.down_since_at_least'
};

export function sinceKey(
	base: 'lines.since' | 'lines.up_since' | 'lines.down_since',
	atLeast: boolean | undefined
): string {
	return atLeast ? (SINCE_AT_LEAST[base] ?? base) : base;
}

/** How a "since" shows: the time alone on its own day, else the date and time */
export function sinceKind(value: string, now: Date = new Date()): 'time' | 'dateTime' {
	const at = new Date(value);
	return at.toDateString() === now.toDateString() ? 'time' : 'dateTime';
}

/** The live events that change a line's state: the page loads the states again */
export function changesState(type: string): boolean {
	return type === 'trunk.state' || type === 'trunk.testing' || type === 'pbx.link' || type === 'resync';
}

/**
 * The states with a line's calls from a trunk.calls or trunk.state event;
 * the same list when the event is about no line it holds.
 */
export function withCalls(states: readonly LineState[], event: Record<string, unknown>): LineState[] {
	const trunk = event.trunk as { id?: unknown; calls_up?: unknown } | undefined;
	if (!trunk || typeof trunk.id !== 'string' || typeof trunk.calls_up !== 'number') return [...states];
	const id = trunk.id;
	const calls = trunk.calls_up;
	let changed = false;
	const out = states.map((s) => {
		if (s.trunk_id !== id || s.calls_up === calls) return s;
		changed = true;
		return { ...s, calls_up: calls };
	});
	return changed ? out : [...states];
}

/** An outgoing rule as a sentence: which numbers, and the lines they go out over */
export function ruleSentence(
	r: Pick<OutboundRule, 'prefix' | 'trunk_ids'>,
	lineName: (id: string) => string,
	t: (key: string, values?: Record<string, string>) => string
): string {
	const lines = r.trunk_ids.map(lineName).join(t('lines.rule_then'));
	if (!r.trunk_ids.length)
		return r.prefix ? t('lines.rule_no_line_prefix', { prefix: r.prefix }) : t('lines.rule_no_line_any');
	return r.prefix
		? t('lines.rule_sentence_prefix', { prefix: r.prefix, lines })
		: t('lines.rule_sentence_any', { lines });
}

type Translate = (key: string, values?: Record<string, string>) => string;
type TranslateCount = (one: string, other: string, count: number, values?: Record<string, string>) => string;

/**
 * The lines of an emergency route as a phrase, in the engine's order: each
 * line by name, and lines the person may not see in their place, several
 * in a row counted as one ("Main line, then 2 lines you cannot see").
 */
export function emergencyLinesText(
	route: Pick<EmergencyRoute, 'lines'>,
	lineName: (id: string) => string,
	t: Translate,
	tn: TranslateCount
): string {
	const parts: string[] = [];
	let hidden = 0;
	const flush = () => {
		if (hidden) parts.push(tn('lines.emergency_hidden_one', 'lines.emergency_hidden_other', hidden));
		hidden = 0;
	};
	for (const hop of route.lines) {
		if (!hop.trunk_id) {
			hidden++;
			continue;
		}
		flush();
		const line = lineName(hop.trunk_id);
		// The line's second server (#213): right after it, or first while
		// the line runs on it
		parts.push(
			hop.second_server === 'first'
				? t('lines.emergency_second_first', { line })
				: hop.second_server === 'after'
					? t('lines.emergency_second_after', { line })
					: line
		);
	}
	flush();
	return parts.join(t('lines.rule_then'));
}

/**
 * What a route says about other companies' lines (multi-company mode): ''
 * when it takes none, else that it takes them last, or only them when the
 * caller's company has no line that is on, and that the emergency service
 * may then see that line's number.
 */
export function emergencyLastResortText(
	route: Pick<EmergencyRoute, 'lines'>,
	lineName: (id: string) => string,
	t: Translate,
	tn: TranslateCount
): string {
	const last = route.lines.filter((h) => h.last_resort);
	if (!last.length) return '';
	if (last.length === route.lines.length) return t('lines.emergency_other_companies_only');
	return tn('lines.emergency_last_resort_one', 'lines.emergency_last_resort_other', last.length, {
		lines: emergencyLinesText({ lines: last }, lineName, t, tn)
	});
}

/**
 * The lines of a route with outgoing calls off: the call takes them only
 * when every other line failed, or, when every line has them off, still
 * takes them (#1997). '' when there are none.
 */
export function emergencyOutgoingOffText(
	route: Pick<EmergencyRoute, 'lines'>,
	lineName: (id: string) => string,
	t: Translate,
	tn: TranslateCount
): string {
	const off = route.lines.filter((h) => h.outgoing_off);
	if (!off.length) return '';
	// No line with outgoing calls on: emergency calls still go out over these
	if (off.length === route.lines.length) return t('lines.emergency_outgoing_off_all');
	return tn('lines.emergency_outgoing_off_one', 'lines.emergency_outgoing_off_other', off.length, {
		lines: emergencyLinesText({ lines: off }, lineName, t, tn)
	});
}

/**
 * The lines of a route that cannot send the emergency caller ID, chosen
 * before that was refused: their calls show the line's own number (P42a).
 * '' when every line sends it.
 */
export function emergencyHidingText(
	route: Pick<EmergencyRoute, 'lines'>,
	lineName: (id: string) => string,
	t: Translate,
	tn: TranslateCount
): string {
	const hiding = route.lines.filter((h) => h.hides_caller_id && h.trunk_id);
	if (!hiding.length) return '';
	return tn('lines.emergency_hides_caller_id_one', 'lines.emergency_hides_caller_id_other', hiding.length, {
		lines: emergencyLinesText({ lines: hiding }, lineName, t, tn)
	});
}

/** What an emergency call does, as the Emergency calls page says it */
export interface EmergencyStatement {
	/** The calls without a route of their own; '' when no line is on */
	top: string;
	/** What the top route says about other companies' lines; '' for none */
	topLastResort: string;
	/** The top route's lines with outgoing calls off, tried last; '' for none */
	topOutgoingOff: string;
	/** The top route's lines that show their own number; '' for none */
	topHiding: string;
	/** One sentence per department that has its own line or number, with what is missing */
	departments: {
		id: string;
		name: string;
		text: string;
		lastResort: string;
		outgoingOff: string;
		hiding: string;
		off: string;
	}[];
	/** The callers with a number of their own, one sentence each */
	callers: { caller: EmergencyCaller; text: string }[];
}

/**
 * The sentences of the Emergency calls page, from GET /api/emergency (the
 * engine's own decision): the route of calls without their own on top,
 * saying "unless" when departments or callers below differ, then a
 * sentence per department, then the callers with their own number.
 */
export function emergencyStatement(
	e: Pick<Emergency, 'numbers' | 'routes' | 'callers'>,
	lineName: (id: string) => string,
	departmentName: (id: string) => string,
	phone: (e164: string) => string,
	t: Translate,
	tn: TranslateCount
): EmergencyStatement {
	const numbers = e.numbers.join(t('lines.emergency_or'));
	const server = e.routes.find((r) => r.department_id === '');
	const own = e.routes.filter((r) => r.department_id !== '');
	const others = own.length > 0 || e.callers.length > 0;
	let top = '';
	if (server && server.lines.length) {
		const lines = emergencyLinesText(server, lineName, t, tn);
		const key = server.caller_id
			? others
				? 'lines.emergency_goes_number_unless'
				: 'lines.emergency_goes_number'
			: others
				? 'lines.emergency_goes_own_unless'
				: 'lines.emergency_goes_own';
		top = t(key, { numbers, lines, number: server.caller_id ? phone(server.caller_id) : '' });
	}
	return {
		top,
		topLastResort: top && server ? emergencyLastResortText(server, lineName, t, tn) : '',
		topOutgoingOff: top && server ? emergencyOutgoingOffText(server, lineName, t, tn) : '',
		topHiding: top && server ? emergencyHidingText(server, lineName, t, tn) : '',
		departments: own
			.filter((r) => r.lines.length)
			.map((r) => {
				const name = departmentName(r.department_id);
				const lines = emergencyLinesText(r, lineName, t, tn);
				return {
					id: r.department_id,
					name,
					text: r.caller_id
						? t('lines.emergency_dept_number', { department: name, lines, number: phone(r.caller_id) })
						: t('lines.emergency_dept_own', { department: name, lines }),
					lastResort: emergencyLastResortText(r, lineName, t, tn),
					outgoingOff: emergencyOutgoingOffText(r, lineName, t, tn),
					hiding: emergencyHidingText(r, lineName, t, tn),
					off: r.gap === 'trunk_off' ? t('lines.emergency_dept_off', { department: name }) : ''
				};
			}),
		callers: e.callers.map((c) => ({
			caller: c,
			text: c.device_id
				? t('lines.emergency_caller_device', {
						device: c.device_name,
						name: c.name,
						extension: c.extension,
						number: phone(c.caller_id)
					})
				: t('lines.emergency_caller_ext', {
						name: c.name,
						extension: c.extension,
						number: phone(c.caller_id)
					})
		}))
	};
}

/**
 * What an emergency call from a phone at a site shows, and why: the
 * site's own number, its department's, the server's, or each line's own
 * (#1859).
 */
export function emergencySiteCallerText(
	s: EmergencySiteCallerID,
	departmentName: (id: string) => string,
	phone: (e164: string) => string,
	t: Translate
): string {
	switch (s.source) {
		case 'site':
			return t('lines.emergency_site_caller_site', { site: s.name, number: phone(s.caller_id) });
		case 'department':
			return t('lines.emergency_site_caller_department', {
				site: s.name,
				number: phone(s.caller_id),
				department: departmentName(s.department_id)
			});
		case 'server':
			return t('lines.emergency_site_caller_server', { site: s.name, number: phone(s.caller_id) });
		default:
			return t('lines.emergency_site_caller_line', { site: s.name });
	}
}
