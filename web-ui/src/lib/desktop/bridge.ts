/**
 * The NeoPBX desktop app (apps/desktop) shows this web caller in its
 * window and puts a small bridge into the page as window.neopbxDesktop.
 * Through it the app asks the page to dial (a tel: or callto: link, the
 * shortcut, the tray), controls calls (answer, decline, hangup, hold),
 * forwards tray status changes, multi-system snapshots and OS lifecycle
 * events (suspend/resume/network/DND), and receives the phone's full
 * state (calls, status, unread badges, recent numbers). In a browser
 * there is no bridge and nothing here runs; older minimal v1 bridges
 * without the optional methods keep working too.
 *
 * The bridge is the app's; this file only checks its shape and maps the
 * softphone's snapshot to what the app takes. docs/apps.md lists the
 * bridge's functions; the app validates every value again.
 */

import type { BesideAnswer } from '#lib/softphone/softphone.ts';
import type { CallSnapshot, Snapshot } from '#lib/softphone/types.ts';
import { pictureUrl } from '#lib/state/avatars.svelte.ts';

export const USER_STATUSES = ['available', 'away', 'dnd', 'custom_1', 'custom_2'] as const;
export type UserStatus = (typeof USER_STATUSES)[number];
const USER_STATUS_SET = new Set<string>(USER_STATUSES);

export interface DialRequest {
	/** Digits with an optional + in front, * and # */
	number: string;
	/** Call at once (the shortcut); otherwise put the number in the field */
	call: boolean;
}

export type CallActionKind = 'answer' | 'decline' | 'hangup' | 'hold';

export interface CallAction {
	action: CallActionKind;
	call_id: string;
}

export interface RingingCall {
	call_id: string;
	number: string;
	name: string;
	/** A colleague's profile picture on this server (/api/users/<id>/avatar?v=...): the app shows it on its notification */
	picture?: string;
}

export interface RecentNumber {
	number: string;
	name: string;
}

export interface StatusNames {
	custom_1: string;
	custom_2: string;
}

export type TrayStatus = 'ready' | 'connecting' | 'offline' | 'in_call' | 'ringing' | 'unread';

export interface SystemSummary {
	id: string;
	name: string;
	active: boolean;
	status: TrayStatus;
	in_call: boolean;
	ringing_count: number;
	unread_count: number;
}

export interface SystemsSnapshot {
	activeId: string;
	systems: SystemSummary[];
}

export type SystemLifecycleEvent =
	| { type: 'suspend' }
	| { type: 'resume' }
	| { type: 'lock-screen' }
	| { type: 'unlock-screen' }
	| { type: 'network'; online: boolean }
	| { type: 'dnd'; quiet: boolean };

export interface DesktopState {
	/** The softphone's registration state (docs/web-caller.md) */
	registration: string;
	/** A call is up that is not ringing */
	in_call: boolean;
	/** The calls ringing here, newest last */
	ringing: RingingCall[];
	/** Live calls that are not ringing or ended, newest last */
	active_calls?: RingingCall[];
	/**
	 * An emergency call is up here: it still rings, or somebody has answered it. The app doesn't put this page's
	 * call on hold then for a call on another phone system, and asks the person first
	 */
	emergency_call?: 'ringing' | 'talking';
	user_status?: UserStatus;
	status_names?: StatusNames;
	missed_calls?: number;
	unread_voicemails?: number;
	unread_chats?: number;
	recent_numbers?: RecentNumber[];
}

/** Optional non-softphone fields reported alongside the softphone snapshot. */
export interface DesktopStateExtras {
	user_status?: UserStatus;
	status_names?: StatusNames;
	missed_calls?: number;
	unread_voicemails?: number;
	unread_chats?: number;
	recent_numbers?: RecentNumber[];
}

/** A printout of the app's fax printer: its pages as one TIFF of fax pages (image/tiff) */
export interface FaxPrintout {
	id: string;
	name: string;
	pages: number;
	file: Uint8Array;
}

/** A printout to open in the fax sender now, and how many wait since when (RFC 3339, '' for none) */
export interface FaxPrintoutsEvent {
	open: FaxPrintout | null;
	waiting: number;
	since: string;
}

/** The bridge's members for printouts (lib/fax/printouts.svelte.ts, docs/desktop-fax.md) */
export interface FaxPrintoutsBridge {
	onFaxPrintouts?(listener: (e: FaxPrintoutsEvent) => void): () => void;
	takeFaxPrintout?(): Promise<FaxPrintout | null>;
	faxPrintoutDone?(ids: string[], result: { sent: boolean; faxId?: string }): void;
	/** Discard on the waiting printouts (a click): they go for good; how many went */
	discardFaxPrintouts?(): Promise<number>;
}

/** The question to show beside this page's emergency call, about a call on another phone system */
export interface BesideQuestion {
	id: number;
}

export interface DesktopBridge extends FaxPrintoutsBridge {
	readonly version: 1;
	/** The computer's name, which names the app's device on the server (docs/own-devices.md). */
	readonly deviceName?: string;
	onDial(listener: (req: DialRequest) => void): () => void;
	onCallAction(listener: (action: CallAction) => void): () => void;
	reportState(state: DesktopState): void;
	getSystems?(): Promise<SystemsSnapshot>;
	onSystemsChange?(listener: (snapshot: SystemsSnapshot) => void): () => void;
	switchSystem?(id: string): Promise<boolean>;
	openSystemsManager?(): void;
	onStatusChange?(listener: (status: UserStatus) => void): () => void;
	onSystemEvent?(listener: (event: SystemLifecycleEvent) => void): () => void;
	getSystemQuiet?(): Promise<boolean>;
	/**
	 * Whether the page may turn to a call ('' for one it dials): 'stay' when the person stays in an emergency
	 * call on another phone system, 'unasked' when they could not be asked. Not for an emergency number
	 */
	mayTakeCall?(callId: string): Promise<'go' | 'stay' | 'unasked'>;
	/** The person dials an emergency number, which waits for nobody */
	emergencyDialled?(): void;
	getBesideQuestion?(): Promise<BesideQuestion | null>;
	onBesideQuestion?(listener: (question: BesideQuestion | null) => void): () => void;
	/**
	 * The page has the question on its screen, and whether the person can see the page, again when that changes.
	 * Without this within a second it counts as not asked, and after 20 seconds out of sight too
	 */
	besideQuestionShown?(id: number, inSight: boolean): void;
	answerBesideQuestion?(id: number, take: boolean): void;
}

/** The desktop app's bridge, or null in a browser or with a bridge of another shape. */
export function desktopBridge(w: unknown = globalThis): DesktopBridge | null {
	const b = (w as { neopbxDesktop?: unknown }).neopbxDesktop as Partial<DesktopBridge> | undefined;
	if (!b || typeof b !== 'object' || b.version !== 1) return null;
	if (
		typeof b.onDial !== 'function' ||
		typeof b.onCallAction !== 'function' ||
		typeof b.reportState !== 'function'
	)
		return null;
	return b as DesktopBridge;
}

/** A number the app may ask for or accept as a recent redial: checked again. */
export function isDialable(n: unknown): n is string {
	return typeof n === 'string' && /^\+?[0-9*#]{1,32}$/.test(n);
}

const DESKTOP_CALL_ID = /^[A-Za-z0-9._:-]{1,128}$/;
const ANSWERED_CALL_STATES = new Set(['active', 'held', 'remote_held', 'recovering']);

/**
 * Encodes a softphone call id (RFC 3261 Call-IDs often contain '@' or exceed
 * 128 chars) into the [A-Za-z0-9._:-]{1,128} grammar apps/desktop accepts.
 */
export function safeCallId(id: string): string {
	if (DESKTOP_CALL_ID.test(id)) return id;
	let h = 2166136261;
	let clean = '';
	for (let i = 0; i < id.length; i++) {
		h = Math.imul(h ^ id.charCodeAt(i), 16777619) >>> 0;
		const ch = id.charAt(i);
		clean += /[A-Za-z0-9._-]/.test(ch) ? ch : '_';
	}
	const suffix = ':' + h.toString(36);
	return `c:${clean.slice(0, 126 - suffix.length)}${suffix}`;
}

/** Whether a value is a known user status enum value. */
export function isUserStatus(v: unknown): v is UserStatus {
	return typeof v === 'string' && USER_STATUS_SET.has(v);
}

/**
 * Text for the app: control characters become spaces and the text is cut
 * to max characters, because the app refuses a whole report with a longer
 * text or a control character in it.
 */
function plain(text: string, max: number): string {
	// eslint-disable-next-line no-control-regex
	return [...text.replace(/[\u0000-\u001f\u007f]/g, ' ')].slice(0, max).join('');
}

function clampCount(v: number | undefined): number | undefined {
	if (typeof v !== 'number' || !Number.isFinite(v)) return undefined;
	return Math.min(9999, Math.max(0, Math.trunc(v)));
}

function sanitizeRecents(list: RecentNumber[] | undefined): RecentNumber[] | undefined {
	if (!list) return undefined;
	const seen = new Set<string>();
	const out: RecentNumber[] = [];
	for (const item of list) {
		if (!item || !isDialable(item.number) || seen.has(item.number)) continue;
		seen.add(item.number);
		out.push({ number: item.number, name: plain(item.name ?? '', 80) });
		if (out.length >= 3) break;
	}
	return out;
}

/**
 * What the app gets from a softphone snapshot and optional caller extras.
 * Names come from the lookups the web caller made. Every string, list and
 * count is bounded to what apps/desktop's readState accepts, because the
 * app discards a whole report when any field is out of bounds.
 */
export function desktopState(
	s: Snapshot,
	nameOf: (number: string, fallback: string) => string,
	extras?: DesktopStateExtras
): DesktopState {
	const ringing = s.calls
		.filter((c) => c.state === 'ringing_in')
		.slice(-10)
		.map((c) => {
			const picture = pictureUrl({ number: c.remote.number });
			return {
				call_id: safeCallId(c.id),
				number: plain(c.remote.number, 64),
				name: plain(nameOf(c.remote.number, c.remote.name), 80),
				...(picture ? { picture } : {})
			};
		});
	const in_call = s.calls.some((c) => c.state !== 'ringing_in' && c.state !== 'ended');
	const active_calls = s.calls
		.filter((c) => ANSWERED_CALL_STATES.has(c.state))
		.slice(-10)
		.map((c) => ({
			call_id: safeCallId(c.id),
			number: plain(c.remote.number, 64),
			name: plain(nameOf(c.remote.number, c.remote.name), 80)
		}));
	const out: DesktopState = {
		registration: s.registration,
		in_call,
		ringing,
		active_calls
	};
	const emergency = s.calls.filter((c) => emergencyUp(c));
	if (emergency.length)
		out.emergency_call = emergency.some((c) => c.answered_at !== null) ? 'talking' : 'ringing';
	if (extras) {
		if (isUserStatus(extras.user_status)) out.user_status = extras.user_status;
		if (extras.status_names) {
			out.status_names = {
				custom_1: plain(extras.status_names.custom_1 ?? '', 40),
				custom_2: plain(extras.status_names.custom_2 ?? '', 40)
			};
		}
		const missed = clampCount(extras.missed_calls);
		if (missed !== undefined) out.missed_calls = missed;
		const vm = clampCount(extras.unread_voicemails);
		if (vm !== undefined) out.unread_voicemails = vm;
		const chats = clampCount(extras.unread_chats);
		if (chats !== undefined) out.unread_chats = chats;
		const recents = sanitizeRecents(extras.recent_numbers);
		if (recents !== undefined) out.recent_numbers = recents;
	}
	return out;
}

/** An emergency call that is not on the person's own hold */
const emergencyUp = (c: CallSnapshot): boolean => c.emergency && c.state !== 'ended' && c.state !== 'held';

/** Two states are the same report: the page reports only changes. */
export function sameState(a: DesktopState | null, b: DesktopState): boolean {
	return a !== null && JSON.stringify(a) === JSON.stringify(b);
}

/** What connectDesktop needs from the web caller. */
export interface DesktopHost {
	/** Calls the softphone's listener with every new snapshot; returns the unsubscribe */
	subscribe(listener: (s: Snapshot) => void): () => void;
	answer(callId: string): Promise<void> | void;
	decline(callId: string): void;
	/** Ends an active call (or the current active call when callId is empty) */
	hangup?(callId: string): void;
	/** Puts an active call on hold (or the current active call when callId is empty) */
	hold?(callId: string): void;
	/** Places a call */
	dial(number: string): Promise<unknown>;
	/** Puts a number into the dial field and shows the phone page */
	prefill(number: string): void;
	nameOf(number: string, fallback: string): string;
	/** Optional extra fields (status, unread counts, recent numbers) to report with state */
	extras?(): DesktopStateExtras;
	/** Optional trigger called whenever extras() changed so state is re-reported */
	subscribeExtras?(listener: () => void): () => void;
	/** Updated multi-system snapshot from the desktop app */
	onSystems?(snapshot: SystemsSnapshot): void;
	/** User picked a new status from the desktop tray menu */
	onStatusChange?(status: UserStatus): void;
	/** Desktop OS lifecycle event (suspend, resume, lock-screen, unlock-screen, network, dnd) */
	onSystemEvent?(event: SystemLifecycleEvent): void;
	/** Whether OS Do Not Disturb / Focus is active (mute ringtone audio only) */
	onQuiet?(quiet: boolean): void;
	/** A call the app asked for could not start */
	failed?(err: unknown): void;
	/** Asks beside this page's emergency call whether the person takes a call on another phone system; null when it can't */
	askBeside?(
		emergency: string,
		shown: (inSight: boolean) => void
	): { answer: Promise<BesideAnswer>; close: () => void } | null;
}

/**
 * Connects the web caller to the desktop app's bridge: dial requests,
 * call actions, tray status changes, multi-system snapshots and OS
 * lifecycle events come in; the phone's full state goes out on every
 * change. Optional bridge methods are feature-detected so older v1
 * bridges keep working. Returns the function that disconnects.
 */
export function connectDesktop(bridge: DesktopBridge, host: DesktopHost): () => void {
	let stopped = false;
	let lastSnap: Snapshot | null = null;
	let last: DesktopState | null = null;

	function report(again = false) {
		if (stopped || !lastSnap) return;
		const next = desktopState(lastSnap, host.nameOf, host.extras?.());
		if (!again && sameState(last, next)) return;
		last = next;
		bridge.reportState(next);
	}

	const stops: (() => void)[] = [];
	const track = (off: unknown) => {
		if (typeof off === 'function') stops.push(off as () => void);
	};
	const rawCallId = (id: string): string =>
		lastSnap?.calls.find((c) => c.id === id || safeCallId(c.id) === id)?.id ?? id;

	track(
		host.subscribe((s) => {
			lastSnap = s;
			report();
		})
	);
	if (typeof host.subscribeExtras === 'function') track(host.subscribeExtras(() => report()));

	track(
		bridge.onDial((req) => {
			if (!req || !isDialable(req.number)) return;
			if (req.call) void Promise.resolve(host.dial(req.number)).catch((err: unknown) => host.failed?.(err));
			else host.prefill(req.number);
		})
	);

	track(
		bridge.onCallAction((a) => {
			if (!a || typeof a.call_id !== 'string') return;
			if (a.action === 'answer' || a.action === 'decline') {
				if (!last?.ringing.some((r) => r.call_id === a.call_id)) return;
				const target = rawCallId(a.call_id);
				if (a.action === 'answer')
					void Promise.resolve(host.answer(target)).catch((err: unknown) => host.failed?.(err));
				else host.decline(target);
				return;
			}
			if (a.action === 'hangup') {
				if (!host.hangup) return;
				if (a.call_id === '') {
					if (last?.in_call) host.hangup('');
					return;
				}
				const known =
					last?.active_calls?.some((c) => c.call_id === a.call_id) ||
					last?.ringing.some((r) => r.call_id === a.call_id);
				if (known) host.hangup(rawCallId(a.call_id));
				return;
			}
			if (a.action === 'hold') {
				if (!host.hold) return;
				// Nothing but the person's own Hold holds an emergency call. The report tells the app that there is one
				const up = lastSnap?.calls.filter(emergencyUp) ?? [];
				if (up.length && (a.call_id === '' || up.some((c) => safeCallId(c.id) === a.call_id))) {
					report(true);
					return;
				}
				if (a.call_id === '') {
					if (last?.in_call) host.hold('');
					return;
				}
				if (last?.active_calls?.some((c) => c.call_id === a.call_id)) host.hold(rawCallId(a.call_id));
			}
		})
	);

	if (typeof bridge.getSystems === 'function') {
		void bridge
			.getSystems()
			.then((snap) => {
				if (!stopped && snap && Array.isArray(snap.systems)) host.onSystems?.(snap);
			})
			.catch(() => undefined);
	}
	if (typeof bridge.onSystemsChange === 'function') {
		track(
			bridge.onSystemsChange((snap) => {
				if (snap && Array.isArray(snap.systems)) host.onSystems?.(snap);
			})
		);
	}
	if (typeof bridge.onStatusChange === 'function') {
		track(
			bridge.onStatusChange((status) => {
				if (isUserStatus(status)) host.onStatusChange?.(status);
			})
		);
	}
	if (typeof bridge.onSystemEvent === 'function') {
		track(
			bridge.onSystemEvent((ev) => {
				if (!ev || typeof ev.type !== 'string') return;
				if (ev.type === 'dnd' && typeof ev.quiet === 'boolean') host.onQuiet?.(ev.quiet);
				host.onSystemEvent?.(ev);
			})
		);
	}
	if (typeof bridge.getSystemQuiet === 'function') {
		void bridge
			.getSystemQuiet()
			.then((quiet) => {
				if (!stopped) host.onQuiet?.(quiet === true);
			})
			.catch(() => undefined);
	}

	let shown: { id: number; close: () => void } | null = null;
	const showBeside = (q: BesideQuestion | null) => {
		if (stopped || q?.id === shown?.id) return;
		shown?.close();
		shown = null;
		const emergency = lastSnap?.calls.find(emergencyUp);
		if (!q) return;
		// Over by now, which the report says
		if (!emergency) return report(true);
		// Nowhere to show it: the app hears nothing, and takes it as not asked
		const asked = host.askBeside?.(emergency.id, (inSight) => bridge.besideQuestionShown?.(q.id, inSight));
		if (!asked) return;
		shown = { id: q.id, close: asked.close };
		// When the emergency call is over first, the report says so
		void asked.answer.then((a) => {
			if (a !== 'over') bridge.answerBesideQuestion?.(q.id, a === 'take');
		});
	};
	if (typeof bridge.onBesideQuestion === 'function') track(bridge.onBesideQuestion(showBeside));
	if (typeof bridge.getBesideQuestion === 'function')
		void bridge.getBesideQuestion().then(showBeside, () => undefined);

	return () => {
		stopped = true;
		shown?.close();
		for (const off of stops.splice(0)) off();
	};
}
