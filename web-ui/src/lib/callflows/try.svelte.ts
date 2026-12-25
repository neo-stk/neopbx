/** The call being tried (try.ts): the answers so far, what they led to, and the question it stands at */
import {
	getFlow,
	getVersion,
	testFlow,
	type FlowDocument,
	type FlowNode,
	type Run
} from '#lib/api/callflows.ts';
import { ApiError } from '#lib/api/client.ts';
import { t } from '#lib/i18n/i18n.svelte.ts';
import { firstOf } from './group.ts';
import { scriptOf, upTo, type Answer, type Ask, type Caller, type Seen } from './try.ts';

const stepsOf = (doc: FlowDocument) => firstOf(doc.nodes, (n) => n.id);

export class TryCall {
	caller = $state<Caller>({ number: '+493023125017', did: '', when: '', source: 'draft' });
	given = $state.raw<readonly Answer[]>([]);
	events = $state.raw<readonly Seen[]>([]);
	ask = $state.raw<Ask | null>(null);
	/** The whole call, once nothing is open any more */
	run = $state.raw<Run | null>(null);
	/** The call shown sent its requests for real */
	live = $state(false);
	busy = $state(false);
	error = $state('');
	#turn = 0;
	/** The published steps of the flows this one runs, read once */
	#others: Record<string, ReadonlyMap<string, FlowNode>> = {};
	readonly #flow: () => string;
	readonly #doc: (source: Caller['source']) => FlowDocument;

	constructor(flow: () => string, doc: (source: Caller['source']) => FlowDocument) {
		this.#flow = flow;
		this.#doc = doc;
	}

	/** Whether an event happened in the flow tried, not in one it runs */
	own(e: Seen): boolean {
		return e.flow === this.#flow();
	}

	node(e: Seen): FlowNode | undefined {
		return this.own(e)
			? this.#doc(this.caller.source).nodes.find((n) => n.id === e.node_id)
			: this.#others[e.flow]?.get(e.node_id);
	}

	start(): Promise<void> {
		return this.#play([]);
	}

	answer(a: Answer): Promise<void> {
		return this.#play([...this.given, a]);
	}

	/** Takes the last answer back; after a call with real requests, that call */
	back(): Promise<void> {
		return this.#play(this.live ? this.given : this.given.slice(0, -1));
	}

	/**
	 * The same call once more with its requests sent for real. Only ever on
	 * request and in one go: a call played answer by answer runs again from
	 * its start each time and would send them each time.
	 */
	forReal(): Promise<void> {
		return this.#play(this.given, true);
	}

	async #play(given: readonly Answer[], live = false): Promise<void> {
		const turn = ++this.#turn;
		this.busy = true;
		this.error = '';
		try {
			const run = await testFlow(this.#flow(), this.caller.source, scriptOf(this.caller, given, live));
			await this.#learn(run);
			if (turn !== this.#turn) return;
			const flows = firstOf([[this.#flow(), stepsOf(this.#doc(this.caller.source))] as const], (x) => x[0]);
			const steps = (id: string) => flows.get(id)?.[1] ?? this.#others[id];
			const seen = upTo(run.events, { get: steps }, this.#flow(), given, live);
			this.given = given;
			this.live = live;
			this.events = live ? seen.all : seen.events;
			this.ask = live ? null : seen.ask;
			this.run = this.ask ? null : run;
		} catch (err) {
			if (turn === this.#turn)
				this.error = err instanceof ApiError ? err.message : t('callflows.test_failed');
		} finally {
			if (turn === this.#turn) this.busy = false;
		}
	}

	/** Reads the flows the call went into, so their questions are asked too */
	async #learn(run: Run): Promise<void> {
		for (const e of run.events) {
			const id = e.event === 'end' ? /^sub_flow: (\S+)/.exec(e.detail)?.[1] : undefined;
			if (!id || this.#others[id]) continue;
			try {
				const { published_version } = await getFlow(id);
				const { document } = await getVersion(id, published_version);
				this.#others[id] = stepsOf(document);
			} catch {
				// Out of reach for this person: its steps are gone through by their kinds
			}
		}
	}

	stop(): void {
		this.#turn++;
		this.busy = false;
		this.live = false;
		this.given = [];
		this.events = [];
		this.ask = null;
		this.run = null;
	}
}
