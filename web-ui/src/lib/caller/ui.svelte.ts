/**
 * What the caller's screens share beyond the softphone (lib/webcaller/caller.svelte.ts):
 * what is typed in the field, the open sheet, the short notice, who or
 * what was picked from a list, whether the call is shown large, a transfer
 * that asks first, recordings, and since when a call is on hold or
 * reconnecting. The layout starts it once and every screen reads it.
 *
 *   ui.type('2'); await ui.dial(ui.number);
 *   ui.openSheet('transfer', button);     // a sheet next to its control
 */

import { ApiError } from '#lib/api/client.ts';
import { liveCalls, transferCall } from '#lib/api/calls.ts';
import type { MoveTarget } from '#lib/api/owndevices.ts';
import type { Message } from '#lib/api/voicemail.ts';
import { t } from '#lib/i18n/i18n.svelte.ts';
import { formatClock } from '#lib/i18n/format.ts';
import { END_KEY, ERROR_KEY, NOTICE_KEY } from '#lib/softphone/labels.ts';
import type { BesideAnswer } from '#lib/softphone/softphone.ts';
import {
	SoftphoneError,
	StayedInCall,
	type CallSnapshot,
	type EndReason,
	type Snapshot
} from '#lib/softphone/types.ts';
import { readPref, writePref } from '#lib/util/storage.ts';
import { caller } from '#lib/webcaller/caller.svelte.ts';
import { isEmergency } from './emergency-call.ts';
import { parked } from './parked.svelte.ts';
import { engineCallFor } from '#lib/webcaller/callmatch.ts';
import { appendKey, cleanNumber, pasted } from '#lib/webcaller/dial.ts';
import type { Party } from './party.ts';
import { viewport } from './viewport.svelte.ts';

/** The sheets of the caller, one at a time */
export type SheetKind = 'transfer' | 'add' | 'audio' | 'keypad' | 'me' | 'more' | 'system' | 'move' | 'reply';
/** They act on one call and close when another one is the current one */
const CALL_SHEETS: readonly SheetKind[] = ['transfer', 'add', 'keypad', 'move'];

/** What was picked from a list: it fills the side beside the list, on a phone the page */
export type Selection =
	{ kind: 'party'; party: Party; editing?: boolean } | { kind: 'voicemail'; message: Message };

/** Why nobody joined the call (AddState of the live calls) */
const ADD_FAILED_KEY = {
	'': 'supervisor.live_add_unavailable',
	no_answer: 'supervisor.live_add_no_answer',
	busy: 'supervisor.live_add_busy',
	declined: 'supervisor.live_add_declined',
	unavailable: 'supervisor.live_add_unavailable',
	failed: 'supervisor.live_add_unavailable'
} as const;

/** Calls that are up: not ringing here and not over */
export function upCalls(s: Snapshot | null): CallSnapshot[] {
	return s?.calls.filter((c) => c.state !== 'ended' && c.state !== 'ringing_in') ?? [];
}

/** Calls that ring here */
export function ringingCalls(s: Snapshot | null): CallSnapshot[] {
	return s?.calls.filter((c) => c.state === 'ringing_in') ?? [];
}

/** A copy of a record without some keys */
function without<T>(rec: Record<string, T>, ...ids: string[]): Record<string, T> {
	return Object.fromEntries(Object.entries(rec).filter(([k]) => !ids.includes(k)));
}

/** The per-browser mark that the first run (the audio test) is done */
export const FIRST_RUN_PREF = 'neopbx_caller_first_run';

/** How long Mute and Hang up rest after an emergency call took another call's place on the screen */
const TOOK_PLACE_MS = 500;

/** The open question of askBeside; `other` is the call it is about, null for one the person dials */
interface Question {
	emergency: string;
	other: string | null;
	emergencyNumber: boolean;
	answer: (a: BesideAnswer) => void;
	/** The person sees it now */
	shown?: () => void;
}

class CallerUi {
	/** What is typed in the field (on a phone on the keypad): a number or a name */
	number = $state('');
	/** The key typed on the keyboard just now, for the pressed look */
	pressed = $state<string | null>(null);
	/** Tones sent in the current call */
	dtmf = $state('');
	/** The running call fills the page (on a phone the screen) instead of its bar */
	large = $state(false);
	/** A call rang while the person was typing: it shows as a row, so nothing covers what they write */
	quietRing = $state(false);
	selected = $state.raw<Selection | null>(null);
	/** The open sheet; `call` is the call it is about, for the sheets of a call */
	sheet = $state.raw<{ kind: SheetKind; anchor: HTMLElement | null; call?: string } | null>(null);
	/** The ringing call the Reply sheet writes to */
	replyTarget = $state.raw<CallSnapshot | null>(null);
	notice = $state('');
	/** Why the last call failed, shown under the field until the next key, call or click */
	failure = $state('');
	/** A transfer that asks first: the call that waits, and the call to the target */
	consult = $state.raw<{ original: string; consult: string } | null>(null);
	/** Since when a call records, by the softphone's call id (ms) */
	recordingSince = $state.raw<Record<string, number>>({});
	/** Since when a call is on hold or reconnecting, by call id (ms) */
	heldSince = $state.raw<Record<string, number>>({});
	recoveringSince = $state.raw<Record<string, number>>({});
	/** The microphone is blocked and the person tried to call: say what to do */
	micPrompt = $state(false);
	/** The microphone is being turned on for a call that goes without it */
	micBusy = $state(false);
	/**
	 * The web caller was registered on this page (the connection may go
	 * down since), and the field says that an emergency number can't go out
	 * now (#1904). Kept here, since the field mounts anew when the layout
	 * changes.
	 */
	wasRegistered = $state(false);
	emergencyDownShown = $state(false);
	firstRun = $state(false);
	/** The person turned to another call beside their emergency call: do they take it? */
	question = $state.raw<Question | null>(null);
	/** A second Escape within 2 seconds hangs up */
	escapeAt = $state(0);
	/** Calls on other devices being taken here right now, by engine call id */
	taking = $state.raw<Record<string, boolean>>({});
	/** Error from a failed take request, by engine call id */
	takeErrors = $state.raw<Record<string, string>>({});

	private noticeTimer: ReturnType<typeof setTimeout> | null = null;
	private pressTimer: ReturnType<typeof setTimeout> | null = null;
	private seen = new Map<string, string>();
	/** The softphone's last notice this screen saw, null before the first snapshot. */
	private deviceGone = '';
	private noticeSeq: number | null = null;
	/** The softphone shows an emergency notice, and what was said meanwhile. */
	private emergencyShown = false;
	private noticeBehind = '';

	/** Shows the short notice near the bottom, gone after 2.8 seconds */
	say(text: string): void {
		if (!text) return;
		// An emergency notice stays until closed; the last other one waits behind it
		if (this.emergencyShown) {
			this.noticeBehind = text;
			return;
		}
		this.notice = text;
		if (this.noticeTimer) clearTimeout(this.noticeTimer);
		this.noticeTimer = setTimeout(() => (this.notice = ''), 2800);
	}

	/** The words of a softphone or server error */
	errorText(err: unknown): string {
		if (err instanceof StayedInCall) return '';
		if (err instanceof SoftphoneError) {
			// Say which it is: no microphone, or another program holds it
			if (err.microphone === 'missing') return t('softphone.error.microphone_missing');
			if (err.microphone === 'busy') return t('softphone.error.microphone_busy');
			return t(ERROR_KEY[err.code]);
		}
		if (err instanceof ApiError && err.message) return err.message;
		return t('webcaller.call_failed');
	}

	startFirstRun(): void {
		this.firstRun = readPref(FIRST_RUN_PREF) !== 'done';
	}

	finishFirstRun(): void {
		writePref(FIRST_RUN_PREF, 'done');
		this.firstRun = false;
	}

	/* The field */

	type(key: string): void {
		this.failure = '';
		if (this.number.length >= 32) return;
		this.number = key === '+' ? (this.number ? this.number : '+') : appendKey(this.number, key);
		this.flash(key);
	}

	typeLetter(ch: string): void {
		this.failure = '';
		if (this.number.length < 32) this.number += ch;
	}

	erase(): void {
		this.failure = '';
		this.number = this.number.slice(0, -1);
	}

	paste(text: string): void {
		this.failure = '';
		this.number = pasted('', text).slice(0, 32);
	}

	flash(key: string): void {
		this.pressed = key;
		if (this.pressTimer) clearTimeout(this.pressTimer);
		this.pressTimer = setTimeout(() => (this.pressed = null), 140);
	}

	/** Places a call to a number or a name's number; says why when it cannot */
	async dial(input: string): Promise<boolean> {
		this.failure = '';
		// A number, or an emergency number the server reads in a form the
		// field would refuse (112p4, "112 ext 5"): the softphone sends the
		// bare number (P158a (5))
		const n = cleanNumber(input) ?? (caller.phone?.phone.dialTargetOf(input.trim()) || null);
		if (!n) {
			this.say(t('webcaller.number_needed'));
			return false;
		}
		try {
			const here = await caller.place(n);
			if (here === null) {
				const device = caller.myDevices.find((d) => d.id === caller.choice.device);
				this.say(t('caller.dial.rings_on', { device: device?.name ?? '' }));
			}
			this.number = '';
			this.dtmf = '';
			// Never closes it: a call without the microphone has opened large by now
			if (viewport.layout === 'phone') this.large = true;
			this.micPrompt = false;
			return true;
		} catch (err) {
			if (
				err instanceof SoftphoneError &&
				(err.code === 'microphone_denied' || err.code === 'microphone_unavailable')
			) {
				this.micPrompt = true;
				return false;
			}
			this.say(this.errorText(err));
			return false;
		}
	}

	/* Calls */

	/**
	 * Asks whether the person takes another call beside their emergency call
	 * (Softphone.askBeside). One question is open at a time, the newest. Only
	 * an emergency number does not give way to another call.
	 */
	askBeside(emergency: string, other: string | null, emergencyNumber: boolean): Promise<BesideAnswer> {
		if (this.question?.emergencyNumber && !emergencyNumber) return Promise.resolve('stay');
		this.question?.answer('stay');
		// A sheet would keep the question and the emergency call's Hang up out of reach
		this.closeSheet();
		return new Promise((resolve) => {
			let answered = false;
			this.question = {
				emergency,
				other,
				emergencyNumber,
				// Once: the screen of an answered question goes later, and must not take the next one with it
				answer: (a) => {
					if (answered) return;
					answered = true;
					this.question = null;
					resolve(a);
				}
			};
		});
	}

	/**
	 * The same question for a call on another phone system, which the desktop
	 * app asks about. `shown` once a screen has it. Null when the page's own
	 * question about an emergency number is open. `close` ends it from there.
	 */
	askBesideElsewhere(
		emergency: string,
		shown: () => void
	): { answer: Promise<BesideAnswer>; close: () => void } | null {
		if (this.question?.emergencyNumber) return null;
		const answer = this.askBeside(emergency, null, false);
		const mine = this.question;
		if (mine) mine.shown = shown;
		return { answer, close: () => mine?.answer('stay') };
	}

	tone(key: string): void {
		const c = caller.phone?.currentCall;
		if (!c) return;
		try {
			caller.phone?.phone.sendDTMF(c.id, key);
			this.dtmf = (this.dtmf + key).slice(-24);
			this.flash(key);
		} catch {
			/* a key the pad does not have */
		}
	}

	/** The call that took another one's place in the bar on the server's word, and when */
	private took = { id: '', at: 0 };
	/** The calls of the last snapshot, and whether each was an emergency call */
	private knew = new Map<string, boolean>();
	private barHad: string | null = null;

	/** Mute and Hang up were meant for the call that was there a moment ago */
	private justTook(id: string | null): boolean {
		// Not by the time of day, which may be set back
		return id === this.took.id && performance.now() - this.took.at < TOOK_PLACE_MS;
	}

	private noteTakenPlace(s: Snapshot): void {
		const c = s.calls.find((x) => x.id === s.current);
		const before = this.barHad;
		const stands = s.calls.some((x) => x.id === before && x.state !== 'ended');
		if (c && c.id !== before && stands && c.emergency && this.knew.get(c.id) === false)
			this.took = { id: c.id, at: performance.now() };
		this.barHad = s.current;
		this.knew = new Map(s.calls.map((x) => [x.id, x.emergency]));
	}

	/** Mutes or unmutes a call, the current one unless told otherwise */
	toggleMute(call?: CallSnapshot | null): void {
		const p = caller.phone;
		if (p && !this.justTook(call?.id ?? p.snapshot.current))
			p.phone.setMuted(!(call ?? p.snapshot).muted, call?.id);
	}

	toggleHold(call: CallSnapshot): void {
		const p = caller.phone;
		if (!p) return;
		if (call.state === 'held') p.phone.resume(call.id);
		else p.phone.hold(call.id);
	}

	hangup(call: CallSnapshot): void {
		if (this.justTook(call.id)) return;
		const seconds = call.answered_at ? Math.floor((Date.now() - call.answered_at) / 1000) : null;
		caller.phone?.phone.hangup(call.id);
		this.sheet = null;
		if (seconds !== null)
			this.say(t('caller.call.ended_after', { time: formatClock(seconds, { pad: true }) }));
	}

	async answer(call: CallSnapshot): Promise<void> {
		try {
			await caller.phone?.phone.answer(call.id);
			if (viewport.layout === 'phone' && !this.quietRing) this.large = true;
		} catch (err) {
			this.say(this.errorText(err));
		}
	}

	decline(call: CallSnapshot): void {
		caller.phone?.phone.hangup(call.id);
		if (this.sheet?.kind === 'reply') this.closeSheet();
		this.say(t('caller.incoming.declined'));
	}

	/** Opens the Reply sheet for a ringing call */
	openReply(call: CallSnapshot, anchor: HTMLElement | null): void {
		this.replyTarget = call;
		this.openSheet('reply', anchor);
	}

	/** Diverts a ringing call straight to the person's enabled voicemail box */
	async sendToVoicemail(call: CallSnapshot): Promise<void> {
		try {
			await caller.sendToVoicemail(call);
			if (this.sheet?.kind === 'reply') this.closeSheet();
			this.say(t('caller.incoming.sent_voicemail'));
		} catch (err) {
			this.say(this.errorText(err));
		}
	}

	/** Sends a short reply message to the caller and declines the ringing call */
	async replyToCall(call: CallSnapshot, body: string): Promise<boolean> {
		const text = body.trim();
		if (!text) return false;
		try {
			await caller.replyToCall(call, text);
			this.closeSheet();
			this.say(t('caller.incoming.replied'));
			return true;
		} catch (err) {
			this.say(this.errorText(err));
			return false;
		}
	}

	/** Nobody is handed the emergency service, and it is handed to nobody: says so for a call with it */
	private refusedEmergency(...calls: CallSnapshot[]): boolean {
		if (!calls.some(isEmergency)) return false;
		this.say(t('api_errors.call_is_emergency'));
		return true;
	}

	/** An emergency call that went out without the microphone (P84) gets it now */
	async turnOnMicrophone(id: string): Promise<void> {
		this.micBusy = true;
		try {
			await caller.phone?.phone.turnOnMicrophone(id);
		} catch (err) {
			// Blocked, no microphone or in use by another program
			this.say(this.errorText(err));
		} finally {
			this.micBusy = false;
		}
	}

	/** Transfer now: the call goes to the number at once */
	sendNow(call: CallSnapshot, number: string, name: string): void {
		if (this.refusedEmergency(call)) return;
		try {
			caller.phone?.phone.blindTransfer(call.id, number);
			this.say(
				t('caller.transfer.sent', {
					name: caller.nameOf(call.remote.number, call.remote.name) || call.remote.number,
					target: name || number
				})
			);
		} catch (err) {
			this.say(this.errorText(err));
		}
	}

	/**
	 * Has the phone system ring somebody to join the call, without a call
	 * from here first: it rings a colleague in do not disturb when the
	 * emergency service may be on the call.
	 */
	async addPerson(call: CallSnapshot, number: string, name: string): Promise<void> {
		try {
			await caller.addPerson(call, number, (reason) => this.say(t(ADD_FAILED_KEY[reason], { name })));
			this.say(t('caller.add.ringing', { name }));
		} catch (err) {
			this.say(this.errorText(err));
		}
	}

	/** Ask first: the call waits on hold while the target is called */
	async askFirst(call: CallSnapshot, number: string): Promise<void> {
		if (this.refusedEmergency(call)) return;
		try {
			const id = await caller.dial(number);
			this.consult = { original: call.id, consult: id };
		} catch (err) {
			this.say(this.errorText(err));
		}
	}

	/**
	 * Completes a transfer that asked first: the waiting caller and the
	 * target talk, and this phone leaves both. With the call engine it goes
	 * through POST /api/calls/{id}/transfer (an attended transfer the engine
	 * carries out); without it the softphone sends a REFER with Replaces.
	 */
	async completeTransfer(): Promise<void> {
		const c = this.consult;
		const p = caller.phone;
		if (!c || !p) return;
		const original = p.snapshot.calls.find((x) => x.id === c.original);
		const consult = p.snapshot.calls.find((x) => x.id === c.consult);
		if (!original || !consult) return;
		if (this.refusedEmergency(original, consult)) return;
		const label = {
			name: caller.nameOf(original.remote.number, original.remote.name) || original.remote.number,
			target: caller.nameOf(consult.remote.number, consult.remote.name) || consult.remote.number
		};
		try {
			const device = caller.deviceId;
			if (caller.profile?.features.transfer && device) {
				const live = (await liveCalls()).items;
				const a = engineCallFor(original, live, device);
				const b = engineCallFor(consult, live, device);
				if (!a || !b) throw new ApiError('', 404, { code: 'call_not_found' });
				await transferCall(a, { call_id: b });
			} else {
				p.phone.attendedTransfer(c.original, c.consult);
			}
			this.consult = null;
			this.say(t('caller.transfer.done', label));
		} catch (err) {
			this.say(
				err instanceof ApiError && err.status === 404 ? t('webcaller.merge_not_found') : this.errorText(err)
			);
		}
	}

	/** Swaps to the call on hold */
	swap(to: CallSnapshot): void {
		caller.phone?.phone.switchTo(to.id);
	}

	/** Joins the two calls into one with all three (the engine) */
	async join(first: CallSnapshot, second: CallSnapshot): Promise<void> {
		try {
			await caller.merge(first, second);
			this.consult = null;
			this.say(
				t('caller.call.joined', {
					name: caller.nameOf(second.remote.number, second.remote.name) || second.remote.number
				})
			);
		} catch (err) {
			this.say(
				err instanceof ApiError && err.status === 404 ? t('webcaller.merge_not_found') : this.errorText(err)
			);
		}
	}

	/** Parks the call on the first free slot and says where it waits */
	async park(call: CallSnapshot): Promise<void> {
		if (this.refusedEmergency(call)) return;
		const name = caller.nameOf(call.remote.number, call.remote.name) || call.remote.number;
		try {
			const pc = await caller.park(call);
			await parked.load();
			const slot = parked.items.find((p) => p.slot_id === pc.slot_id);
			// Without the slot (the list failed, or the call was taken back at once) the sentence names none
			this.say(
				slot
					? t('supervisor.live_parked_done', { caller: name, slot: parked.slotOf(slot) })
					: t('caller.park.parked', { name })
			);
		} catch (err) {
			this.say(err instanceof ApiError && err.message ? err.message : t('supervisor.live_park_failed'));
		}
	}

	async toggleRecord(call: CallSnapshot): Promise<void> {
		const on = !this.recordingSince[call.id];
		try {
			const recording = await caller.record(call, on);
			this.recordingSince = recording
				? { ...this.recordingSince, [call.id]: this.recordingSince[call.id] ?? Date.now() }
				: without(this.recordingSince, call.id);
		} catch (err) {
			this.say(
				err instanceof ApiError && err.status === 404 && err.code === 'call_not_found'
					? t('webcaller.call.record_not_found')
					: this.errorText(err)
			);
		}
	}

	/** Moves a call of this device to another device of the person, or the mobile */
	async moveCall(call: CallSnapshot, target: MoveTarget): Promise<void> {
		try {
			await caller.moveCall(call, target);
		} catch (err) {
			this.say(err instanceof ApiError && err.message ? err.message : t('webcaller.move.failed'));
		}
	}

	/** Takes a call of another device here; this device rings and answers by itself */
	async takeHere(callId: string, device: string): Promise<void> {
		this.taking = { ...this.taking, [callId]: true };
		this.takeErrors = without(this.takeErrors, callId);
		try {
			await caller.takeHere(callId);
		} catch (err) {
			const msg =
				err instanceof ApiError && err.message
					? err.message
					: t('webcaller.elsewhere.take_failed', { device });
			this.takeErrors = { ...this.takeErrors, [callId]: msg };
			this.say(msg);
		} finally {
			this.taking = without(this.taking, callId);
		}
	}

	/** Opens the page of somebody; `editing` starts with their contact to fill in */
	open(party: Party, editing = false): void {
		this.selected = { kind: 'party', party, editing };
	}

	/** The call the sheets of a call are about: the one that talks here, else the first that is up */
	currentCall(): CallSnapshot | null {
		return caller.phone?.currentCall ?? upCalls(caller.phone?.snapshot ?? null)[0] ?? null;
	}

	openSheet(kind: SheetKind, anchor: HTMLElement | null): void {
		this.sheet = { kind, anchor, ...(CALL_SHEETS.includes(kind) && { call: this.currentCall()?.id }) };
	}

	closeSheet(): void {
		this.sheet = null;
		this.replyTarget = null;
	}

	/**
	 * Follows the softphone: since when calls hold or reconnect, the end of
	 * a transfer that asked first, the tones of a call that ended. The
	 * layout subscribes it to the softphone.
	 */
	follow(s: Snapshot): void {
		this.noteTakenPlace(s);
		// A notice of the softphone (#2356) shows once; one from before
		// this screen followed stays unsaid
		if (s.device_gone && s.device_gone !== this.deviceGone)
			this.say(t('softphone.device_gone', { device: s.device_gone }));
		this.deviceGone = s.device_gone;
		const seq = s.notice?.seq ?? 0;
		if (this.noticeSeq !== null && seq > this.noticeSeq && s.notice) this.say(t(NOTICE_KEY[s.notice.code]));
		this.noticeSeq = seq;
		const emergency = s.emergency_notice !== null;
		if (emergency !== this.emergencyShown) {
			this.emergencyShown = emergency;
			if (!emergency && this.noticeBehind) {
				const text = this.noticeBehind;
				this.noticeBehind = '';
				this.say(text);
			}
		}
		const now = Date.now();
		let held = this.heldSince;
		let recovering = this.recoveringSince;
		for (const c of s.calls) {
			if (this.seen.get(c.id) === c.state) continue;
			this.seen.set(c.id, c.state);
			const why = c.state === 'ended' ? failedText(c) : '';
			if (why) this.failure = why;
			held = c.state === 'held' ? { ...held, [c.id]: now } : without(held, c.id);
			recovering =
				c.state === 'recovering'
					? { ...recovering, [c.id]: recovering[c.id] ?? now }
					: without(recovering, c.id);
		}
		const gone = [...this.seen.keys()].filter((id) => !s.calls.some((c) => c.id === id));
		for (const id of gone) this.seen.delete(id);
		if (gone.length) {
			held = without(held, ...gone);
			recovering = without(recovering, ...gone);
		}
		if (held !== this.heldSince) this.heldSince = held;
		if (recovering !== this.recoveringSince) this.recoveringSince = recovering;
		const q = this.question;
		const over = (id: string) => !s.calls.some((c) => c.id === id && c.state !== 'ended');
		if (q && q.other !== null && over(q.other)) q.answer('stay');
		else if (q && over(q.emergency)) q.answer('over');
		const up = upCalls(s);
		if (!up.length) {
			this.dtmf = '';
			this.large = false;
			if (this.sheet && ['transfer', 'add', 'keypad', 'move'].includes(this.sheet.kind)) this.sheet = null;
		}
		if (
			this.sheet?.kind === 'reply' &&
			(!this.replyTarget || !ringingCalls(s).some((c) => c.id === this.replyTarget?.id))
		) {
			this.sheet = null;
			this.replyTarget = null;
		}
		const c = this.consult;
		if (c && (!up.some((x) => x.id === c.consult) || !up.some((x) => x.id === c.original)))
			this.consult = null;
		const ended = Object.keys(this.recordingSince).filter((id) => !up.some((x) => x.id === id));
		if (ended.length) this.recordingSince = without(this.recordingSince, ...ended);
	}
}

/** Ends of a call one placed that the person must hear about: it never came about */
const PLACED_FAILED: readonly EndReason[] = [
	'busy',
	'declined',
	'not_found',
	'unavailable',
	'no_answer',
	'failed'
];
/** Ends that cut any call short */
const CUT_SHORT: readonly EndReason[] = ['network', 'microphone'];

/** Why a call failed, in plain words, or '' for an end that needs no word (hung up, answered elsewhere) */
export function failedText(c: Pick<CallSnapshot, 'direction' | 'end'>): string {
	if (!c.end) return '';
	if (CUT_SHORT.includes(c.end) || (c.direction === 'outgoing' && PLACED_FAILED.includes(c.end)))
		return t(END_KEY[c.end]);
	return '';
}

export const ui = new CallerUi();
