/**
 * An emergency call keeps the microphone alone until the person says that
 * they take another call too. The web caller asks that among the calls of its
 * own phone system. A page knows nothing of the calls on the others: it asks
 * here before it dials, answers or resumes, and hears only yes or no. The
 * question stands on the page with the emergency call, so that its Hang up
 * stays in reach.
 */

import type { DesktopState } from './bridge.ts';

/**
 * Shows the question on the page of `systemId` until `over`; true only for the
 * button that takes the other call. `emergency`: that is an emergency number.
 */
export type AskBeside = (systemId: string, emergency: boolean, over: AbortSignal) => Promise<boolean>;

/** How long what the person pressed still counts when the emergency call ends before their answer. */
const COUNTS_MS = 60_000;

type Answer = 'take' | 'stay' | 'emergency-over' | 'call-over' | 'replaced';

interface Open {
	systemId: string;
	callId: string;
	emergency: boolean;
	answer: Promise<Answer>;
	close: (a: Answer) => void;
}

export class EmergencyQuestion {
	private open: Open | null = null;

	constructor(
		/** What each phone system reported last; one that can't be reached has no call */
		private readonly states: () => Iterable<readonly [string, DesktopState | null]>,
		private readonly ask: AskBeside,
		private readonly now: () => number = Date.now
	) {}

	/**
	 * Whether `systemId`'s page may go on with the call `callId` ('' for one it
	 * dials, `emergency` when that is an emergency number). When the emergency
	 * call ends before the answer it may too: a call that rings and an emergency
	 * number always, anything else within a minute. The call the person turned to
	 * last has the question; one about an emergency number keeps it until it is
	 * answered, and the others wait.
	 */
	async mayTake(systemId: string, callId: string, emergency = false): Promise<boolean> {
		// The reports name no call that still rings out: that one can't be seen to end
		const known = this.live(systemId, callId);
		const always = emergency || this.rings(systemId, callId);
		const asked = this.now();
		const goesOn = (a: Answer) =>
			a === 'take' || (a === 'emergency-over' && (always || this.now() - asked < COUNTS_MS));
		for (;;) {
			if (known && !this.live(systemId, callId)) return false;
			const beside = this.emergencyBeside(systemId);
			if (!beside) return goesOn('emergency-over');
			if (emergency && !beside.talking) return true;
			const open = this.open;
			if (!open) return goesOn(await this.show(beside.systemId, systemId, known ? callId : '', emergency));
			if (callId !== '' && open.systemId === systemId && open.callId === callId)
				return goesOn(await open.answer);
			if (open.emergency) await open.answer;
			else open.close('replaced');
		}
	}

	/** After every report: the question goes when the emergency call or the call it is about is over. */
	changed(): void {
		const q = this.open;
		if (!q) return;
		if (q.callId !== '' && !this.live(q.systemId, q.callId)) q.close('call-over');
		else if (!this.emergencyBeside(q.systemId)) q.close('emergency-over');
	}

	private show(on: string, systemId: string, callId: string, emergency: boolean): Promise<Answer> {
		const over = new AbortController();
		let resolve!: (a: Answer) => void;
		const answer = new Promise<Answer>((r) => (resolve = r));
		const open: Open = {
			systemId,
			callId,
			emergency,
			answer,
			close: (a) => {
				if (this.open !== open) return;
				this.open = null;
				resolve(a);
				over.abort();
			}
		};
		this.open = open;
		this.ask(on, emergency, over.signal).then(
			(yes) => open.close(yes ? 'take' : 'stay'),
			// Nowhere to ask: an emergency number is never refused without a word
			() => open.close(emergency ? 'take' : 'stay')
		);
		return answer;
	}

	/** Whether an emergency call is up on another phone system than `systemId`. */
	up(systemId: string): boolean {
		return this.emergencyBeside(systemId) !== null;
	}

	private emergencyBeside(systemId: string): { systemId: string; talking: boolean } | null {
		let found: { systemId: string; talking: boolean } | null = null;
		for (const [id, s] of this.states())
			if (id !== systemId && s?.emergency_call && !found?.talking)
				found = { systemId: id, talking: s.emergency_call === 'talking' };
		return found;
	}

	private rings(systemId: string, callId: string): boolean {
		for (const [id, s] of this.states())
			if (id === systemId) return !!s?.ringing.some((c) => c.call_id === callId);
		return false;
	}

	private live(systemId: string, callId: string): boolean {
		for (const [id, s] of this.states())
			if (id === systemId)
				return [...(s?.ringing ?? []), ...(s?.active_calls ?? [])].some((c) => c.call_id === callId);
		return false;
	}
}
