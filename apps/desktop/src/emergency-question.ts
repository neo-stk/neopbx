/**
 * An emergency call keeps the microphone alone until the person says that
 * they take another call too. The web caller asks that among the calls of its
 * own phone system. A page knows nothing of the calls on the others: it asks
 * here before it dials, answers or resumes. The question stands on the page
 * with the emergency call, so that its Hang up stays in reach. An emergency
 * number never waits for any of this: its page only says so (`numberDialled`).
 */

import type { DesktopState } from './bridge.ts';

/** Go on with the call, leave everything as it is, or it could not be asked now. */
export type Turn = 'go' | 'stay' | 'unasked';

/**
 * Shows the question on the page of `systemId` until `over`. The page says
 * with `shown` that the person sees it; true only for the button that takes
 * the other call.
 */
export type AskBeside = (systemId: string, shown: () => void, over: AbortSignal) => Promise<boolean>;

/** How long a page has to show the question. One that hangs or crashed never does. */
export const SHOWN_WITHIN_MS = 1_000;
/** How long a page may not ask again after the person said no. */
export const QUIET_AFTER_NO_MS = 3_000;
/** How long what the person pressed still counts when the emergency call ends before their answer. */
const COUNTS_MS = 60_000;

type Answer = 'take' | 'stay' | 'emergency-over' | 'call-over' | 'replaced' | 'unasked';

/** The call the question is about: the last one the person turned to. */
interface Subject {
	systemId: string;
	/** '' for one its page dials or the reports don't name */
	callId: string;
	answer: Promise<Answer>;
	resolve: (a: Answer) => void;
}

export class EmergencyQuestion {
	private open: { on: string; subject: Subject; end: () => void } | null = null;
	private readonly quietUntil = new Map<string, number>();

	constructor(
		/** What each phone system reported last; one that can't be reached has no call */
		private readonly states: () => Iterable<readonly [string, DesktopState | null]>,
		private readonly ask: AskBeside,
		private readonly now: () => number = Date.now
	) {}

	/**
	 * Whether `systemId`'s page may go on with the call `callId` ('' for one it
	 * dials). When the emergency call ends before the answer it may too: a call
	 * that rings always, anything else within a minute.
	 */
	async mayTake(systemId: string, callId: string): Promise<Turn> {
		const on = this.emergencyBeside(systemId);
		if (on === null) return 'go';
		if (this.now() < (this.quietUntil.get(systemId) ?? 0)) return 'unasked';
		const rings = this.calls(systemId, 'ringing').includes(callId);
		// The reports name no call that still rings out: that one can't be seen to end
		const known = rings || this.calls(systemId, 'active_calls').includes(callId) ? callId : '';
		const asked = this.now();
		const said = await this.about(on, systemId, known).answer;
		if (said === 'stay') this.quietUntil.set(systemId, this.now() + QUIET_AFTER_NO_MS);
		if (said === 'unasked') return 'unasked';
		return said === 'take' || (said === 'emergency-over' && (rings || this.now() - asked < COUNTS_MS))
			? 'go'
			: 'stay';
	}

	/** The person dialled an emergency number on `systemId`: it goes out whatever is asked, and the question goes. */
	numberDialled(systemId: string): void {
		if (this.open?.on !== systemId) this.close('replaced');
	}

	/** After every report: the question goes when the emergency call or the call it is about is over. */
	changed(): void {
		if (!this.open) return;
		const { on, subject } = this.open;
		const live = [
			...this.calls(subject.systemId, 'ringing'),
			...this.calls(subject.systemId, 'active_calls')
		];
		if (subject.callId !== '' && !live.includes(subject.callId)) this.close('call-over');
		else if (this.emergencyBeside(subject.systemId) === null) this.close('emergency-over');
		else if (!this.hasEmergency(on)) this.close('unasked');
	}

	/** Whether an emergency call is up on another phone system than `systemId`. */
	up(systemId: string): boolean {
		return this.emergencyBeside(systemId) !== null;
	}

	/** One question at a time: an open one is about the new call from now on, and does not show again. */
	private about(on: string, systemId: string, callId: string): Subject {
		const open = this.open;
		const same = open?.subject.systemId === systemId && open.subject.callId === callId;
		if (open && same && callId !== '') return open.subject;
		const subject = { systemId, callId } as Subject;
		subject.answer = new Promise((resolve) => (subject.resolve = resolve));
		if (open && open.on !== systemId) {
			open.subject.resolve('replaced');
			open.subject = subject;
		} else {
			this.close('replaced');
			this.show(on, subject);
		}
		return subject;
	}

	private show(on: string, subject: Subject): void {
		const over = new AbortController();
		const late = setTimeout(() => mine('unasked'), SHOWN_WITHIN_MS);
		const open = {
			on,
			subject,
			end: () => {
				clearTimeout(late);
				over.abort();
			}
		};
		const mine = (a: Answer) => {
			if (this.open === open) this.close(a);
		};
		this.open = open;
		this.ask(on, () => clearTimeout(late), over.signal).then(
			(yes) => mine(yes ? 'take' : 'stay'),
			() => mine('unasked')
		);
	}

	private close(a: Answer): void {
		const open = this.open;
		if (!open) return;
		this.open = null;
		open.end();
		open.subject.resolve(a);
	}

	/** The phone system with an emergency call beside `systemId`, first one that somebody has answered. */
	private emergencyBeside(systemId: string): string | null {
		let found: string | null = null;
		for (const [id, s] of this.states()) {
			if (id === systemId || !s?.emergency_call) continue;
			if (s.emergency_call === 'talking') return id;
			found ??= id;
		}
		return found;
	}

	private hasEmergency(systemId: string): boolean {
		for (const [id, s] of this.states()) if (id === systemId) return !!s?.emergency_call;
		return false;
	}

	private calls(systemId: string, list: 'ringing' | 'active_calls'): string[] {
		for (const [id, s] of this.states()) if (id === systemId) return (s?.[list] ?? []).map((c) => c.call_id);
		return [];
	}
}
