/**
 * The person's live calls on all their devices, as this device sees them
 * (docs/own-devices.md): which call is on another device ("In a call on
 * Desk phone. Take it here"), taking such a call here, moving a call of
 * this device to another one, and how each move goes. Framework-free like
 * the softphone; the web caller's state module puts its snapshot into
 * Svelte state, the tests drive it with fakes.
 *
 *   const own = new OwnCalls(deps, phone);
 *   own.subscribe((s) => render(s.elsewhere));
 *   await own.refresh();                  // after each call event of the console's socket
 *   own.event(ev);                        // call.move events
 *   await own.take(callId);               // this device rings and answers by itself
 *   await own.back(callId);               // a call of the page before this one
 *   await own.move(sipCallId, { device_id: '14' });
 */

import type { CallMove, MoveTarget, OwnCall } from '#lib/api/owndevices.ts';
import type { CallSnapshot, Snapshot } from './types.ts';

export interface OwnCallsDeps {
	list(): Promise<OwnCall[]>;
	move(callId: string, target: MoveTarget): Promise<CallMove>;
	take(callId: string, deviceId: string, back?: boolean): Promise<CallMove>;
}

/** The part of the softphone this module drives. */
export interface OwnCallsPhone {
	snapshot(): Snapshot;
	expectTake(callId: string, ms?: number, emergency?: boolean, failed?: (err: unknown) => void): void;
	hadCall(call: { id: string; sip_call_id?: string | undefined }): boolean;
	cancelTake(callId: string): void;
	markMoving(id: string, moving: boolean): void;
}

export interface OwnCallsSnapshot {
	/** Every live call of the person. */
	calls: OwnCall[];
	/** Answered calls on another device of the person, which this one may take. */
	elsewhere: OwnCall[];
	/** Answered calls the page before this one had on this device, the one to go back to first: it was loaded anew. */
	lost: OwnCall[];
	/** The newest move of each call, by the engine's call id. */
	moves: Record<string, CallMove>;
	/** Why this page could not answer a lost call, by the engine's call id. */
	why: Record<string, unknown>;
	/** The list could not be read the last time. */
	failed: boolean;
}

function digits(s: string): string {
	return s.replace(/[^0-9]/g, '');
}

/** The digits without an international or national prefix. */
function national(s: string): string {
	const d = digits(s);
	return d.startsWith('00') ? d.slice(2) : d.startsWith('0') ? d.slice(1) : d;
}

/** Two ways of writing one number (as callmatch.ts compares them). */
export function sameNumber(a: string, b: string): boolean {
	const x = national(a);
	const y = national(b);
	if (!x || !y) return false;
	if (x === y) return true;
	if (x.length < 6 || y.length < 6) return false;
	return x.endsWith(y) || y.endsWith(x);
}

export class OwnCalls {
	private deps: OwnCallsDeps;
	private phone: OwnCallsPhone;
	private calls: OwnCall[] = [];
	private moves: Record<string, CallMove> = {};
	private failed = false;
	private why: Record<string, unknown> = {};
	private listeners = new Set<(s: OwnCallsSnapshot) => void>();
	private generation = 0;
	/** The lost calls this page went back to by itself: once each. */
	private tried = new Set<string>();
	/** How many lost calls the last snapshot had. */
	private shownLost = 0;

	constructor(deps: OwnCallsDeps, phone: OwnCallsPhone) {
		this.deps = deps;
		this.phone = phone;
	}

	private deviceId(): string | null {
		return this.phone.snapshot().device_id;
	}

	snapshot(): OwnCallsSnapshot {
		const mine = this.deviceId();
		return {
			calls: this.calls,
			elsewhere: this.calls.filter(
				(c) => c.state === 'talking' && c.device_id !== '' && c.device_id !== mine && !c.emergency
			),
			lost: this.lost(),
			moves: { ...this.moves },
			why: { ...this.why },
			failed: this.failed
		};
	}

	/**
	 * A page that is loaded anew loses its calls, and the server keeps them for a
	 * moment (docs/web-caller.md, "After a reload"). The emergency service comes
	 * first, also when it may be calling back, then the call the person talked in,
	 * then the newest.
	 */
	private lost(): OwnCall[] {
		const s = this.phone.snapshot();
		if (!s.device_id || s.registration !== 'registered') return [];
		return this.calls
			.filter(
				(c) =>
					c.state === 'talking' && c.device_id === s.device_id && c.kind !== 'fax' && !this.phone.hadCall(c)
			)
			.sort(
				(a, b) =>
					Number(b.emergency) - Number(a.emergency) ||
					Number(!!b.may_be_callback) - Number(!!a.may_be_callback) ||
					Number(a.on_hold) - Number(b.on_hold) ||
					b.started_at.localeCompare(a.started_at)
			);
	}

	/** The softphone changed: a lost call that is back is lost no more. */
	phoneChanged(): void {
		if (this.shownLost !== this.lost().length) this.emit();
	}

	/** Goes back to a lost call by itself, unless the person is in another one. */
	private comeBack() {
		const [call] = this.lost();
		if (!call || this.tried.has(call.id)) return;
		const busy = this.phone.snapshot().calls.some((c) => c.state !== 'ended' && c.state !== 'ringing_in');
		if (busy && !call.emergency) return;
		this.tried.add(call.id);
		void this.back(call.id).catch(() => undefined);
	}

	subscribe(fn: (s: OwnCallsSnapshot) => void): () => void {
		this.listeners.add(fn);
		fn(this.snapshot());
		return () => this.listeners.delete(fn);
	}

	private emit() {
		const s = this.snapshot();
		this.shownLost = s.lost.length;
		for (const fn of this.listeners) fn(s);
	}

	/** Reads the person's live calls again; a slower answer never replaces a newer one. */
	async refresh(): Promise<void> {
		const gen = ++this.generation;
		try {
			const calls = await this.deps.list();
			if (gen !== this.generation) return;
			this.calls = calls;
			this.failed = false;
			this.moves = Object.fromEntries(
				Object.entries(this.moves).filter(([id]) => calls.some((c) => c.id === id))
			);
		} catch {
			if (gen !== this.generation) return;
			this.failed = true;
		}
		this.emit();
		this.comeBack();
	}

	/**
	 * The engine's call for a call of this device's softphone: the live call
	 * on this device whose other side has the softphone call's number, or
	 * the only one on this device.
	 */
	engineCallOf(call: CallSnapshot): OwnCall | null {
		const mine = this.deviceId();
		if (!mine) return null;
		const here = this.calls.filter((c) => c.device_id === mine);
		const hits = here.filter((c) => sameNumber(c.remote.extension || c.remote.number, call.remote.number));
		if (hits.length === 1) return hits[0] ?? null;
		return here.length === 1 && hits.length === 0 ? (here[0] ?? null) : null;
	}

	/** The engine's call for a call ringing at this device's softphone. */
	ringingEngineCallOf(call: CallSnapshot): OwnCall | null {
		const mine = this.deviceId();
		const allRinging = this.calls.filter(
			(c) =>
				c.device_id === '' &&
				(c.state === 'ringing' || (c.state === 'routing' && c.ringing_device_ids.length > 0))
		);
		const here = mine
			? allRinging.filter((c) => c.ringing_device_ids.length === 0 || c.ringing_device_ids.includes(mine))
			: allRinging;
		const pool = here.length > 0 ? here : allRinging;
		const hits = pool.filter((c) => sameNumber(c.remote.extension || c.remote.number, call.remote.number));
		if (hits.length === 1) return hits[0] ?? null;
		return pool.length === 1 && hits.length === 0 ? (pool[0] ?? null) : null;
	}

	/** The softphone's call that is the engine's call `id`, matched by number. */
	private sipCallOf(id: string): CallSnapshot | null {
		const oc = this.calls.find((c) => c.id === id);
		if (!oc) return null;
		const live = this.phone.snapshot().calls.filter((c) => c.state !== 'ended' && c.state !== 'ringing_in');
		const hits = live.filter((c) => sameNumber(oc.remote.extension || oc.remote.number, c.remote.number));
		if (hits.length === 1) return hits[0] ?? null;
		return live.length === 1 ? (live[0] ?? null) : null;
	}

	/** A message of the console's events socket: call.move says how a move goes. */
	event(ev: { type: string; move?: unknown }): void {
		if (ev.type !== 'call.move' || !ev.move || typeof ev.move !== 'object') return;
		const m = ev.move as CallMove;
		if (typeof m.call_id !== 'string' || typeof m.state !== 'string') return;
		this.moves = { ...this.moves, [m.call_id]: m };
		const mine = this.deviceId();
		if (mine && m.from_device_id === mine) {
			// This device hands the call on: when the engine hangs it up
			// here, the call moved; when the move failed, it stays.
			const sip = this.sipCallOf(m.call_id);
			if (sip) this.phone.markMoving(sip.id, m.state !== 'failed');
		}
		if (mine && m.take && m.to_device_id === mine && m.state === 'failed') this.phone.cancelTake(m.call_id);
		this.emit();
	}

	/** Takes a call of another device here: this device rings and answers by itself. */
	async take(callId: string): Promise<CallMove> {
		const mine = this.deviceId();
		if (!mine) throw new Error('owncalls: this device has no id yet');
		this.phone.expectTake(callId);
		try {
			const m = await this.deps.take(callId, mine);
			this.moves = { ...this.moves, [callId]: m };
			this.emit();
			return m;
		} catch (err) {
			this.phone.cancelTake(callId);
			throw err;
		}
	}

	/** Goes back to a call the page before this one had: this device rings and answers by itself. */
	async back(callId: string): Promise<CallMove> {
		const mine = this.deviceId();
		if (!mine) throw new Error('owncalls: this device has no id yet');
		const emergency = this.calls.some((c) => c.id === callId && c.emergency);
		// The page knows before the server says so that it could not answer, maybe
		// before the server says that it rings
		let failed = false;
		const set = (m: CallMove) => {
			this.moves = { ...this.moves, [callId]: failed ? { ...m, state: 'failed' } : m };
			this.emit();
		};
		this.why = { ...this.why, [callId]: undefined };
		this.phone.expectTake(callId, undefined, emergency, (err) => {
			failed = true;
			this.why[callId] = err;
			const m = this.moves[callId];
			if (m) set(m);
		});
		try {
			const m = await this.deps.take(callId, mine, true);
			set(m);
			return m;
		} catch (err) {
			this.phone.cancelTake(callId);
			throw err;
		}
	}

	/** Moves a call of this device's softphone to another device of the person, or the mobile. */
	async move(call: CallSnapshot, target: MoveTarget): Promise<CallMove> {
		// The list may lag behind the call: read it once more before giving up.
		if (!this.engineCallOf(call)) await this.refresh();
		const oc = this.engineCallOf(call);
		if (!oc)
			throw Object.assign(new Error('owncalls: the phone system does not know this call yet'), {
				code: 'call_not_found'
			});
		this.phone.markMoving(call.id, true);
		try {
			const m = await this.deps.move(oc.id, target);
			this.moves = { ...this.moves, [oc.id]: m };
			this.emit();
			return m;
		} catch (err) {
			this.phone.markMoving(call.id, false);
			throw err;
		}
	}

	/** The newest move of a call of this device's softphone, if one is known. */
	moveOf(call: CallSnapshot): CallMove | null {
		const oc = this.engineCallOf(call);
		return oc ? (this.moves[oc.id] ?? null) : null;
	}
}
