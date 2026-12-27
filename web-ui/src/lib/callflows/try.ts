/**
 * A call tried against the simulated phone system, played as it goes. The
 * server takes a whole script and answers with the whole call, so each
 * answer the person gives runs the call again with the longer script, and
 * the part they see ends at the first question nobody has answered yet: a
 * key the flow waits for, the office hours, a queue, a lookup, another
 * system's answer. The same script always gives the same call.
 */
import type { FlowNode, Script, TraceEvent } from '#lib/api/callflows.ts';

export type AskKind =
	| 'menu'
	| 'input'
	| 'record'
	| 'speech'
	| 'hours'
	| 'queue'
	| 'lookup'
	| 'request'
	| 'extension'
	| 'discord';

export interface Ask {
	kind: AskKind;
	node: FlowNode;
}

export type Answer =
	| { kind: 'keys'; keys: string }
	/** What the caller does at a recording: speaks and stays, stays silent, or speaks and hangs up */
	| { kind: 'record'; how: 'speak' | 'silent' | 'hang_up' }
	| { kind: 'speech'; heard: string }
	| { kind: 'hours'; id: string; state: 'open' | 'closed' | 'break' | 'holiday' | '' }
	| { kind: 'queue'; id: string; look: 'free' | 'busy' | 'nobody' }
	| { kind: 'lookup'; node: string; found: boolean }
	| { kind: 'request'; node: string; status: number; body: string; fail: boolean }
	| { kind: 'extension'; id: string; state: string }
	| { kind: 'discord'; node: string; end: string };

export interface Caller {
	number: string;
	did: string;
	when: string;
	source: 'draft' | 'published';
}

const QUEUE_LOOK = {
	free: { free: 1, logged_in: 1 },
	busy: { free: 0, logged_in: 1 },
	nobody: { free: 0, logged_in: 0 }
} as const;

const text = (v: unknown) => (typeof v === 'string' ? v : '');

/** The question a step asks when the call reaches it, unless an answer covers it already; each request, lookup and Discord channel takes an answer of its own */
function askOf(node: FlowNode, given: readonly Answer[], live: boolean, times: number): Ask | null {
	const c = node.config;
	const has = (f: (a: Answer) => boolean) => given.some(f);
	switch (node.type) {
		case 'office_hours':
			return has((a) => a.kind === 'hours' && a.id === text(c.schedule_id)) ? null : { kind: 'hours', node };
		case 'queue_status':
			return has((a) => a.kind === 'queue' && a.id === text(c.queue_id)) ? null : { kind: 'queue', node };
		case 'lookup':
			return given.filter((a) => a.kind === 'lookup' && a.node === node.id).length >= times
				? null
				: { kind: 'lookup', node };
		case 'http_request':
			return live || given.filter((a) => a.kind === 'request' && a.node === node.id).length >= times
				? null
				: { kind: 'request', node };
		case 'discord':
			return given.filter((a) => a.kind === 'discord' && a.node === node.id).length >= times
				? null
				: { kind: 'discord', node };
		case 'extension_status':
			return has((a) => a.kind === 'extension' && a.id === text(c.extension_id))
				? null
				: { kind: 'extension', node };
		case 'speech_input':
			return has((a) => a.kind === 'speech') ? null : { kind: 'speech', node };
		default:
			return null;
	}
}

/** An event with the flow it happened in: the one tried, or one it runs */
export type Seen = TraceEvent & { flow: string };

/** The steps of each flow a call can be in, by flow id */
export type Flows = { get(id: string): ReadonlyMap<string, FlowNode> | undefined };

/**
 * How many of the answers a step that waits for keys takes, as the engine
 * counts them: a menu asks again after a wrong key and after none, an input
 * after none. open: it still waits when the answers run out.
 */
function takes(node: FlowNode, answers: readonly Answer[]): { taken: number; open: boolean } {
	const c = node.config;
	const options = Array.isArray(c.options) ? (c.options as string[]) : null;
	const stop = text(c.stop_key);
	let nothing = 0;
	let wrong = 0;
	for (const [i, a] of answers.entries()) {
		const keys = a.kind === 'keys' ? a.keys : '';
		const left = { taken: i + 1, open: false };
		if (node.type === 'record') return left;
		const empty = !keys || (node.type === 'input' && !!stop && keys.startsWith(stop));
		if (empty) {
			if (++nothing > (Number(c.repeats) || 0)) return left;
		} else if (node.type === 'input' || !options || options.includes(keys.charAt(0))) return left;
		else if (++wrong >= (Number(c.max_invalid) || 3)) return left;
	}
	return { taken: answers.length, open: true };
}

/**
 * The part of a call up to its first open question. Inside a flow this one
 * runs, the steps are that flow's; one whose steps are not known is gone
 * through by the kinds of its steps.
 */
export function upTo(
	events: readonly TraceEvent[],
	flows: Flows,
	root: string,
	given: readonly Answer[],
	live: boolean
): { events: Seen[]; ask: Ask | null; all: Seen[] } {
	const pressed = given.filter((a) => a.kind === 'keys' || a.kind === 'record');
	const visits = new Map<string, number>();
	const stack = [root];
	const seen: Seen[] = events.map((e) => {
		const flow = stack[stack.length - 1] ?? root;
		const into = e.event === 'end' ? /^sub_flow: (\S+)/.exec(e.detail) : null;
		if (into?.[1]) stack.push(into[1]);
		else if (e.event === 'end' && e.detail.startsWith('went_back') && stack.length > 1) stack.pop();
		return { ...e, flow };
	});
	let used = 0;
	for (const [i, e] of seen.entries()) {
		if (e.event !== 'entered') continue;
		const known = flows.get(e.flow)?.get(e.node_id);
		const node = known ?? { id: e.node_id, type: e.type, label: '', x: 0, y: 0, config: {} };
		const times = (visits.get(node.id) ?? 0) + 1;
		visits.set(node.id, times);
		// What happens at the step before the call is at another one
		const after = seen.findIndex((x, n) => n > i && x.event === 'entered');
		const visit = [...seen.entries()].slice(i, after < 0 ? undefined : after);
		const last = (event: string, nth = -1) =>
			visit.filter(([, x]) => x.event === event && x.node_id === node.id).at(nth)?.[0];
		const ask = known ? askOf(node, given, live, times) : null;
		if (ask)
			return {
				events: seen.slice(0, (node.type === 'speech_input' ? (last('said', 0) ?? i) : i) + 1),
				ask,
				all: seen
			};
		if (!['menu', 'input', 'record'].includes(node.type)) continue;
		const { taken, open } = takes(node, pressed.slice(used));
		used += taken;
		if (!open) continue;
		// It says its prompts anew each time it waits; without any, the last key pressed is where it is
		const said = visit.filter(([, x]) => x.event === 'said' && x.node_id === node.id);
		const at = said.length ? (said[Math.min(taken, said.length - 1)]?.[0] ?? i) : (last('heard') ?? i);
		return { events: seen.slice(0, at + 1), ask: { kind: node.type as AskKind, node }, all: seen };
	}
	return { events: seen, ask: null, all: seen };
}

/** The script of a caller and the answers given so far */
export function scriptOf(caller: Caller, given: readonly Answer[], live = false): Script {
	const of = <K extends Answer['kind']>(kind: K) =>
		given.filter((a): a is Extract<Answer, { kind: K }> => a.kind === kind);
	const inputs: string[] = [];
	for (const a of given) {
		if (a.kind === 'keys') inputs.push(a.keys);
		// An empty line stays on the phone; no line left speaks and hangs up
		else if (a.kind === 'record' && a.how !== 'hang_up') inputs.push('');
	}
	return {
		caller_number: caller.number.trim() || undefined,
		did: caller.did.trim() || undefined,
		start_at: caller.when ? new Date(caller.when).toISOString() : undefined,
		inputs,
		live_requests: live,
		recordings: of('record').map((a) => (a.how === 'silent' ? 'silent' : 'speak')),
		speech: of('speech').at(-1)?.heard || undefined,
		responses: of('request').map((a) => ({ node_id: a.node, status: a.status, body: a.body, fail: a.fail })),
		lookups: of('lookup').map((a) => ({ node_id: a.node, found: a.found })),
		discord: of('discord').map((a) => ({ node_id: a.node, end: a.end })),
		hours: Object.fromEntries(of('hours').flatMap((a) => (a.state ? [[a.id, a.state]] : []))),
		queues: Object.fromEntries(of('queue').map((a) => [a.id, QUEUE_LOOK[a.look]])),
		extension_states: Object.fromEntries(of('extension').map((a) => [a.id, a.state]))
	};
}
