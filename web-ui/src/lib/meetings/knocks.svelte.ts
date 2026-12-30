/**
 * Who waits to be let into the person's meetings while nobody who runs them
 * is there (docs/meetings.md, "Who knocks"): read once, then from the
 * meeting.knock events of the console's socket, which carry the first who
 * wait for a meeting and how many do, each time. While somebody shows, the list is read
 * again every half minute: a browser that broke off says nothing.
 */

import { answerKnock, listKnocks, type Knock } from '#lib/api/meetings.ts';
import type { ConsoleEvent } from '#lib/shell/live-events.svelte.ts';

export interface Waiting {
	/** The participant's id */
	id: string;
	name: string;
	via: 'browser' | 'phone';
	meeting: Knock;
}

export interface KnockDeps {
	list(): Promise<Knock[]>;
	answer(meeting: string, participant: string, action: 'admit' | 'deny'): Promise<unknown>;
}

export class Knocks {
	private meetings = $state.raw<Knock[]>([]);
	/** Closed by the person: they show again when they knock again, as somebody new */
	private closed = $state.raw<readonly string[]>([]);
	private deps: KnockDeps;

	constructor(deps: KnockDeps = { list: listKnocks, answer: answerKnock }) {
		this.deps = deps;
	}

	get waiting(): Waiting[] {
		return this.meetings.flatMap((meeting) =>
			meeting.waiting.filter((p) => !this.closed.includes(p.id)).map((p) => ({ ...p, meeting }))
		);
	}

	/** How many wait, with those the server only counts */
	get count(): number {
		return this.waiting.length + this.meetings.reduce((n, m) => n + m.count - m.waiting.length, 0);
	}

	async load(): Promise<void> {
		this.meetings = await this.deps.list();
	}

	/** meeting.knock, or resync after a gap; anything else is left alone */
	event(ev: ConsoleEvent): void {
		if (ev.type === 'resync') {
			void this.load().catch(() => undefined);
			return;
		}
		if (ev.type !== 'meeting.knock' || !ev.knock || typeof ev.knock !== 'object') return;
		const knock = ev.knock as Knock;
		const rest = this.meetings.filter((m) => m.meeting_id !== knock.meeting_id);
		this.meetings = knock.waiting.length ? [...rest, knock] : rest;
	}

	/** Lets somebody in or turns them away; throws the server's refusal */
	async answer(w: Waiting, action: 'admit' | 'deny'): Promise<void> {
		try {
			await this.deps.answer(w.meeting.meeting_id, w.id, action);
		} finally {
			// Refused as they had gone, or done: the list says who waits now
			await this.load().catch(() => undefined);
		}
	}

	close(): void {
		this.closed = [...this.closed, ...this.waiting.map((w) => w.id)];
	}
}
