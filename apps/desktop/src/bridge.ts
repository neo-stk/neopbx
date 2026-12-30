/**
 * The bridge between the web caller and the desktop app (docs/apps.md): the
 * IPC channels, message shapes and strict validators. Both the preload and the
 * main process validate every message so an unexpected shape or untrusted
 * sender changes nothing.
 *
 *   page -> app   reportState(state)      phone state, active calls, status, counts, recents
 *   page -> app   getSystems()            list of configured systems (names/status only)
 *   page -> app   switchSystem(id)        bring another configured system to the front
 *   page -> app   openSystemsManager()    open settings to add or manage phone systems
 *   page -> app   getSystemQuiet()        whether OS do not disturb / focus mode is active
 *   app -> page   onDial(listener)        a number to call or put into the dial field
 *   app -> page   onCallAction(listener)  answer, decline, hangup or hold
 *   app -> page   onSystemsChange(fn)     updated list and active system
 *   app -> page   onStatusChange(fn)      user picked a new status from the tray menu
 *   app -> page   onSystemEvent(fn)       suspend, resume, lock, unlock, network, dnd
 *   app -> page   onFaxPrintouts(fn)      a printout to open in the fax sender, and how many wait
 *   page -> app   takeFaxPrintout()       the next waiting printout, for the same fax
 *   page -> app   faxPrintoutDone(ids, r) the sender sent them or was closed
 */

import { isPicturePath } from './pictures.ts';
import { SYSTEM_ID_RE, type SystemsSnapshot, type SystemSummary } from './systems.ts';
import type { TrayStatus } from './tray-model.ts';

export const CHANNEL = {
	state: 'neopbx:state',
	dial: 'neopbx:dial',
	callAction: 'neopbx:call-action',
	mayTakeCall: 'neopbx:may-take-call',
	besideGet: 'neopbx:beside-get',
	besideChange: 'neopbx:beside-change',
	besideAnswer: 'neopbx:beside-answer',
	systemsGet: 'neopbx:systems-get',
	systemsChange: 'neopbx:systems-change',
	systemsSwitch: 'neopbx:systems-switch',
	systemsManage: 'neopbx:systems-manage',
	statusChange: 'neopbx:status-change',
	systemEvent: 'neopbx:system-event',
	systemQuietGet: 'neopbx:system-quiet-get',
	incomingShow: 'neopbx:incoming-show',
	incomingAction: 'neopbx:incoming-action',
	linkShow: 'neopbx:link-show',
	linkAction: 'neopbx:link-action',
	hidDevices: 'neopbx:hid-devices',
	hidPick: 'neopbx:hid-pick',
	screenSources: 'neopbx:screen-sources',
	screenPick: 'neopbx:screen-pick',
	offlineInfo: 'neopbx:offline-info',
	offlineRetry: 'neopbx:offline-retry',
	offlineSettings: 'neopbx:offline-settings',
	faxPrintout: 'neopbx:fax-printout',
	faxPrintoutListen: 'neopbx:fax-printout-listen',
	faxPrintoutTake: 'neopbx:fax-printout-take',
	faxPrintoutDone: 'neopbx:fax-printout-done',
	faxPrintoutUnlisten: 'neopbx:fax-printout-unlisten',
	faxPrintoutDiscard: 'neopbx:fax-printout-discard'
} as const;

/** A printout for the web caller's fax sender (fax/fax-handoff.ts) */
export interface FaxPrintout {
	id: string;
	name: string;
	pages: number;
	/** The pages as the receiver gets them: one TIFF of fax pages (image/tiff) */
	file: Uint8Array;
}

/** A printout to open now, and the ones that wait (how many, since when) */
export interface FaxPrintoutsEvent {
	open: FaxPrintout | null;
	waiting: number;
	/** RFC 3339, '' for none */
	since: string;
}

/**
 * Taking or discarding waiting printouts needs a click of the person, and
 * one click allows one call (#1550). The page's transient user activation
 * lasts seconds, so a script on the page could spend one click on every
 * waiting printout; this counts the clicks themselves. The preload runs
 * before the page's scripts, so its listener on the window comes first and
 * a page cannot stop it; a click a script makes is not trusted. A button
 * pressed with Enter or Space fires a trusted click too.
 */
export function clickGate(
	win: { addEventListener(type: 'click', fn: (e: { isTrusted: boolean }) => void, capture: boolean): void },
	active: () => boolean
): () => boolean {
	let unused = false;
	win.addEventListener('click', (e) => (unused ||= e.isTrusted), true);
	return () => {
		if (!unused || !active()) return false;
		unused = false;
		return true;
	};
}

/** A printout from the main process, checked before the page sees it */
export function readFaxPrintout(v: unknown): FaxPrintout | null {
	if (!v || typeof v !== 'object') return null;
	const o = v as Record<string, unknown>;
	if (typeof o.id !== 'string' || !/^[A-Za-z0-9_-]{1,64}$/.test(o.id)) return null;
	if (typeof o.name !== 'string' || o.name.length > 200) return null;
	if (!Number.isInteger(o.pages) || (o.pages as number) < 1 || (o.pages as number) > 1000) return null;
	if (!(o.file instanceof Uint8Array) || o.file.length === 0 || o.file.length > 200 * 1024 * 1024)
		return null;
	return { id: o.id, name: o.name, pages: o.pages as number, file: o.file };
}

/** The printouts' news from the main process, checked */
export function readFaxPrintoutsEvent(v: unknown): FaxPrintoutsEvent | null {
	if (!v || typeof v !== 'object') return null;
	const o = v as Record<string, unknown>;
	const open = o.open === null ? null : readFaxPrintout(o.open);
	if (o.open !== null && !open) return null;
	if (!Number.isInteger(o.waiting) || (o.waiting as number) < 0 || (o.waiting as number) > 1000) return null;
	if (typeof o.since !== 'string' || (o.since !== '' && Number.isNaN(Date.parse(o.since)))) return null;
	return { open, waiting: o.waiting as number, since: o.since };
}

export const USER_STATUSES = ['available', 'away', 'dnd', 'custom_1', 'custom_2'] as const;
export type UserStatus = (typeof USER_STATUSES)[number];
const USER_STATUS_SET = new Set<string>(USER_STATUSES);

export interface DialRequest {
	number: string;
	call: boolean;
}

export type CallActionKind = 'answer' | 'decline' | 'hangup' | 'hold';

export interface CallAction {
	action: CallActionKind;
	call_id: string;
}

export interface IncomingWindowAction {
	action: 'answer' | 'decline';
	call_id: string;
	system_id: string;
}

export interface RingingCall {
	call_id: string;
	number: string;
	name: string;
	/** The caller's profile picture on the system's server, when a colleague calls (pictures.ts) */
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

export interface DesktopState {
	registration: string;
	in_call: boolean;
	/** An emergency call is up here: it still rings, or somebody has answered it */
	emergency_call?: 'ringing' | 'talking';
	ringing: RingingCall[];
	active_calls?: RingingCall[];
	user_status?: UserStatus;
	status_names?: StatusNames;
	missed_calls?: number;
	unread_voicemails?: number;
	unread_chats?: number;
	recent_numbers?: RecentNumber[];
}

export type SystemLifecycleEvent =
	| { type: 'suspend' }
	| { type: 'resume' }
	| { type: 'lock-screen' }
	| { type: 'unlock-screen' }
	| { type: 'network'; online: boolean }
	| { type: 'dnd'; quiet: boolean };

const REGISTRATION = new Set([
	'off',
	'other_tab',
	'fetching_credentials',
	'connecting',
	'registering',
	'registered',
	'reconnecting',
	'failed'
]);
const TRAY_STATUSES = new Set<string>(['ready', 'connecting', 'offline', 'in_call', 'ringing', 'unread']);
const ID = /^[A-Za-z0-9._:-]{1,128}$/;
const NUMBER = /^\+?[0-9*#]{1,32}$/;

const isObject = (v: unknown): v is Record<string, unknown> =>
	typeof v === 'object' && v !== null && !Array.isArray(v);

/** Text without control characters, at most max code points. */
const text = (v: unknown, max: number): v is string =>
	typeof v === 'string' && [...v].length <= max && !/[\u0000-\u001f\u007f]/.test(v);

const count = (v: unknown): v is number =>
	typeof v === 'number' && Number.isInteger(v) && v >= 0 && v <= 9999;

function readCallList(v: unknown): RingingCall[] | null {
	if (!Array.isArray(v) || v.length > 10) return null;
	const out: RingingCall[] = [];
	for (const r of v) {
		if (
			!isObject(r) ||
			typeof r.call_id !== 'string' ||
			!ID.test(r.call_id) ||
			!text(r.number, 64) ||
			!text(r.name, 80) ||
			(r.picture !== undefined && !isPicturePath(r.picture))
		)
			return null;
		out.push({
			call_id: r.call_id,
			number: r.number,
			name: r.name,
			...(r.picture ? { picture: r.picture } : {})
		});
	}
	return out;
}

/**
 * Whether a call answered on another phone system puts this one's call on
 * hold. An emergency call never: the person is asked before they take the
 * other one (EmergencyQuestion).
 */
export const waitsForAnother = (s: DesktopState | null): boolean => !!s?.in_call && !s.emergency_call;

/** The question beside the page's emergency call, about a call on another phone system. */
export interface BesideQuestion {
	id: number;
	/** That one is an emergency number */
	emergency: boolean;
}

/** What the page is told: the question to show, null for none. Anything malformed is none. */
export const readBesideQuestion = (v: unknown): BesideQuestion | null =>
	isObject(v) && typeof v.id === 'number' && typeof v.emergency === 'boolean'
		? { id: v.id, emergency: v.emergency }
		: null;

/** The call a page asks about: its id, '' for one it dials, and whether that is an emergency number. Null when malformed. */
export function readTurn(v: unknown): { callId: string; emergency: boolean } | null {
	if (!isObject(v) || typeof v.callId !== 'string' || typeof v.emergency !== 'boolean') return null;
	return v.callId === '' || ID.test(v.callId) ? { callId: v.callId, emergency: v.emergency } : null;
}

/** A state the page reports, or null when malformed. Copies only validated own fields. */
export function readState(v: unknown): DesktopState | null {
	if (!isObject(v) || typeof v.registration !== 'string' || !REGISTRATION.has(v.registration)) return null;
	if (typeof v.in_call !== 'boolean') return null;
	const ringing = readCallList(v.ringing);
	if (!ringing) return null;

	const out: DesktopState = {
		registration: v.registration,
		in_call: v.in_call,
		ringing
	};

	if (v.emergency_call !== undefined) {
		if (v.emergency_call !== 'ringing' && v.emergency_call !== 'talking') return null;
		out.emergency_call = v.emergency_call;
	}
	if (v.active_calls !== undefined) {
		const active = readCallList(v.active_calls);
		if (!active) return null;
		out.active_calls = active;
	}
	if (v.user_status !== undefined) {
		if (typeof v.user_status !== 'string' || !USER_STATUS_SET.has(v.user_status)) return null;
		out.user_status = v.user_status as UserStatus;
	}
	if (v.status_names !== undefined) {
		if (!isObject(v.status_names) || !text(v.status_names.custom_1, 40) || !text(v.status_names.custom_2, 40))
			return null;
		out.status_names = { custom_1: v.status_names.custom_1, custom_2: v.status_names.custom_2 };
	}
	if (v.missed_calls !== undefined) {
		if (!count(v.missed_calls)) return null;
		out.missed_calls = v.missed_calls;
	}
	if (v.unread_voicemails !== undefined) {
		if (!count(v.unread_voicemails)) return null;
		out.unread_voicemails = v.unread_voicemails;
	}
	if (v.unread_chats !== undefined) {
		if (!count(v.unread_chats)) return null;
		out.unread_chats = v.unread_chats;
	}
	if (v.recent_numbers !== undefined) {
		if (!Array.isArray(v.recent_numbers) || v.recent_numbers.length > 3) return null;
		const recents: RecentNumber[] = [];
		for (const item of v.recent_numbers) {
			if (
				!isObject(item) ||
				typeof item.number !== 'string' ||
				!NUMBER.test(item.number) ||
				!text(item.name, 80)
			)
				return null;
			recents.push({ number: item.number, name: item.name });
		}
		out.recent_numbers = recents;
	}

	return out;
}

/** A dial request for the page, or null. */
export function readDial(v: unknown): DialRequest | null {
	if (!isObject(v) || typeof v.number !== 'string' || !NUMBER.test(v.number) || typeof v.call !== 'boolean')
		return null;
	return { number: v.number, call: v.call };
}

/** A call action sent from the app to a phone system page. */
export function readCallAction(v: unknown): CallAction | null {
	if (!isObject(v) || typeof v.action !== 'string' || typeof v.call_id !== 'string') return null;
	if (v.action === 'answer' || v.action === 'decline') {
		if (!ID.test(v.call_id)) return null;
		return { action: v.action, call_id: v.call_id };
	}
	if (v.action === 'hangup' || v.action === 'hold') {
		if (v.call_id !== '' && !ID.test(v.call_id)) return null;
		return { action: v.action, call_id: v.call_id };
	}
	return null;
}

/** An answer or decline click from the app's incoming call window. */
export function readIncomingAction(v: unknown): IncomingWindowAction | null {
	if (!isObject(v)) return null;
	if (v.action !== 'answer' && v.action !== 'decline') return null;
	if (typeof v.call_id !== 'string' || !ID.test(v.call_id)) return null;
	if (typeof v.system_id !== 'string' || !SYSTEM_ID_RE.test(v.system_id)) return null;
	return { action: v.action, call_id: v.call_id, system_id: v.system_id };
}

/** Validates a system id passed across IPC. */
export function readSystemId(v: unknown): string | null {
	return typeof v === 'string' && SYSTEM_ID_RE.test(v) ? v : null;
}

/** Validates a user status value passed across IPC. */
export function readUserStatus(v: unknown): UserStatus | null {
	return typeof v === 'string' && USER_STATUS_SET.has(v) ? (v as UserStatus) : null;
}

/** Validates a lifecycle event sent from main to a phone system page. */
export function readSystemEvent(v: unknown): SystemLifecycleEvent | null {
	if (!isObject(v) || typeof v.type !== 'string') return null;
	switch (v.type) {
		case 'suspend':
		case 'resume':
		case 'lock-screen':
		case 'unlock-screen':
			return { type: v.type };
		case 'network':
			return typeof v.online === 'boolean' ? { type: 'network', online: v.online } : null;
		case 'dnd':
			return typeof v.quiet === 'boolean' ? { type: 'dnd', quiet: v.quiet } : null;
		default:
			return null;
	}
}

/** Validates a sanitized phone-systems snapshot sent to a web caller page. */
export function readSystemsSnapshot(v: unknown): SystemsSnapshot | null {
	if (!isObject(v) || typeof v.activeId !== 'string' || !Array.isArray(v.systems) || v.systems.length > 50)
		return null;
	if (v.activeId !== '' && !SYSTEM_ID_RE.test(v.activeId)) return null;
	const systems: SystemSummary[] = [];
	for (const item of v.systems) {
		if (
			!isObject(item) ||
			typeof item.id !== 'string' ||
			!SYSTEM_ID_RE.test(item.id) ||
			!text(item.name, 60) ||
			typeof item.active !== 'boolean' ||
			typeof item.status !== 'string' ||
			!TRAY_STATUSES.has(item.status) ||
			typeof item.in_call !== 'boolean' ||
			!count(item.ringing_count) ||
			!count(item.unread_count)
		)
			return null;
		systems.push({
			id: item.id,
			name: item.name,
			active: item.active,
			status: item.status as TrayStatus,
			in_call: item.in_call,
			ringing_count: item.ringing_count,
			unread_count: item.unread_count
		});
	}
	return { activeId: v.activeId, systems };
}

/**
 * The computer's name as the web caller may send it to name its device:
 * letters, digits, dots, dashes and underscores, at most 40, the first
 * label of a dotted name.
 */
export function deviceNameHint(host: string): string {
	const first = host.split('.')[0] ?? '';
	return first.replace(/[^A-Za-z0-9_-]/g, '').slice(0, 40);
}
