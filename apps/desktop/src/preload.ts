/**
 * The bridge the web caller sees as window.neopbxDesktop (docs/apps.md).
 * Exposed only in the top-level frame of this window's assigned phone system
 * origin: subframes, other phone systems and identity provider sign-in pages
 * receive nothing. Every value is validated here and again in the main process.
 *
 * When a system window shows the built-in unreachable page
 * (neopbx-app://pages/offline.html), a separate narrow window.neopbxOffline
 * API is exposed for retry and opening settings only.
 */

import { contextBridge, ipcRenderer } from 'electron';
import {
	CHANNEL,
	clickGate,
	deviceNameHint,
	readBesideQuestion,
	readCallAction,
	readCallId,
	readFaxPrintout,
	readFaxPrintoutsEvent,
	readDial,
	readState,
	readSystemEvent,
	readSystemId,
	readSystemsSnapshot,
	readUserStatus,
	type BesideQuestion,
	type CallAction,
	type DialRequest,
	type FaxPrintout,
	type FaxPrintoutsEvent,
	type SystemLifecycleEvent,
	type UserStatus
} from './bridge.ts';
import type { Turn } from './emergency-question.ts';
import type { SystemsSnapshot } from './systems.ts';

const server =
	process.argv.find((a) => a.startsWith('--neopbx-server='))?.slice('--neopbx-server='.length) ?? '';
const isTopFrame = window === window.top;

const deviceName = deviceNameHint(
	process.argv.find((a) => a.startsWith('--neopbx-device-name='))?.slice('--neopbx-device-name='.length) ?? ''
);

if (isTopFrame && server && location.origin === server) {
	const dialListeners = new Set<(r: DialRequest) => void>();
	const actionListeners = new Set<(a: CallAction) => void>();
	const systemsListeners = new Set<(s: SystemsSnapshot) => void>();
	const statusListeners = new Set<(s: UserStatus) => void>();
	const eventListeners = new Set<(e: SystemLifecycleEvent) => void>();
	const besideListeners = new Set<(q: BesideQuestion | null) => void>();
	const printoutListeners = new Set<(e: FaxPrintoutsEvent) => void>();
	/** A click of the person just now, not yet used for a printout (one call per click) */
	const clicked = clickGate(window, () => navigator.userActivation?.isActive === true);
	// A phone link can arrive before the web caller listens: keep the last few
	const waiting: DialRequest[] = [];

	ipcRenderer.on(CHANNEL.dial, (_e, v: unknown) => {
		const r = readDial(v);
		if (!r) return;
		if (dialListeners.size) for (const l of dialListeners) l(r);
		else if (waiting.push(r) > 3) waiting.shift();
	});
	ipcRenderer.on(CHANNEL.callAction, (_e, v: unknown) => {
		const a = readCallAction(v);
		if (a) for (const l of actionListeners) l(a);
	});
	ipcRenderer.on(CHANNEL.systemsChange, (_e, v: unknown) => {
		const snap = readSystemsSnapshot(v);
		if (snap) for (const l of systemsListeners) l(snap);
	});
	ipcRenderer.on(CHANNEL.statusChange, (_e, v: unknown) => {
		const st = readUserStatus(v);
		if (st) for (const l of statusListeners) l(st);
	});
	ipcRenderer.on(CHANNEL.besideChange, (_e, v: unknown) => {
		const q = readBesideQuestion(v);
		for (const l of besideListeners) l(q);
	});
	ipcRenderer.on(CHANNEL.faxPrintout, (_e, v: unknown) => {
		const ev = readFaxPrintoutsEvent(v);
		if (ev) for (const l of printoutListeners) l(ev);
	});
	ipcRenderer.on(CHANNEL.systemEvent, (_e, v: unknown) => {
		const ev = readSystemEvent(v);
		if (ev) for (const l of eventListeners) l(ev);
	});

	contextBridge.exposeInMainWorld('neopbxDesktop', {
		version: 1,
		deviceName,
		onDial(listener: unknown): () => void {
			if (typeof listener !== 'function') return () => undefined;
			const l = listener as (r: DialRequest) => void;
			dialListeners.add(l);
			for (const r of waiting.splice(0)) l(r);
			return () => dialListeners.delete(l);
		},
		onCallAction(listener: unknown): () => void {
			if (typeof listener !== 'function') return () => undefined;
			const l = listener as (a: CallAction) => void;
			actionListeners.add(l);
			return () => actionListeners.delete(l);
		},
		reportState(state: unknown): void {
			const s = readState(state);
			if (s) ipcRenderer.send(CHANNEL.state, s);
		},
		// Before the page dials ('') or takes one of its calls: 'stay' when the
		// person stays in an emergency call on another phone system, 'unasked'
		// when they could not be asked. Never for an emergency number
		async mayTakeCall(callId: unknown): Promise<Turn> {
			const id = readCallId(callId);
			const said: unknown = id === null ? null : await ipcRenderer.invoke(CHANNEL.mayTakeCall, id);
			return said === 'go' || said === 'stay' ? said : 'unasked';
		},
		// The person dials an emergency number, which waits for nobody
		emergencyDialled(): void {
			ipcRenderer.send(CHANNEL.emergencyDialled);
		},
		// Whether to ask here, beside this page's emergency call, for a call on
		// another phone system, and the answer
		async getBesideQuestion(): Promise<BesideQuestion | null> {
			return readBesideQuestion(await ipcRenderer.invoke(CHANNEL.besideGet));
		},
		onBesideQuestion(listener: unknown): () => void {
			if (typeof listener !== 'function') return () => undefined;
			const l = listener as (q: BesideQuestion | null) => void;
			besideListeners.add(l);
			return () => void besideListeners.delete(l);
		},
		// The page has it on its screen, and whether the person can see the page, again when that changes.
		// Without this within a second it counts as not asked, and after 20 seconds out of sight too
		besideQuestionShown(id: unknown, inSight: unknown): void {
			if (typeof id === 'number') ipcRenderer.send(CHANNEL.besideShown, id, inSight === true);
		},
		answerBesideQuestion(id: unknown, take: unknown): void {
			if (typeof id === 'number') ipcRenderer.send(CHANNEL.besideAnswer, id, take === true);
		},
		async getSystems(): Promise<SystemsSnapshot> {
			const raw: unknown = await ipcRenderer.invoke(CHANNEL.systemsGet);
			return readSystemsSnapshot(raw) ?? { activeId: '', systems: [] };
		},
		onSystemsChange(listener: unknown): () => void {
			if (typeof listener !== 'function') return () => undefined;
			const l = listener as (s: SystemsSnapshot) => void;
			systemsListeners.add(l);
			return () => systemsListeners.delete(l);
		},
		async switchSystem(id: unknown): Promise<boolean> {
			const checked = readSystemId(id);
			if (!checked) return false;
			return (await ipcRenderer.invoke(CHANNEL.systemsSwitch, checked)) === true;
		},
		openSystemsManager(): void {
			ipcRenderer.send(CHANNEL.systemsManage);
		},
		onStatusChange(listener: unknown): () => void {
			if (typeof listener !== 'function') return () => undefined;
			const l = listener as (s: UserStatus) => void;
			statusListeners.add(l);
			return () => statusListeners.delete(l);
		},
		onSystemEvent(listener: unknown): () => void {
			if (typeof listener !== 'function') return () => undefined;
			const l = listener as (e: SystemLifecycleEvent) => void;
			eventListeners.add(l);
			return () => eventListeners.delete(l);
		},
		async getSystemQuiet(): Promise<boolean> {
			return (await ipcRenderer.invoke(CHANNEL.systemQuietGet)) === true;
		},
		// Printouts of the fax printer for the web caller's fax sender: one to
		// open now, and how many wait. A new listener hears at once what its
		// sender held and what waits.
		onFaxPrintouts(listener: unknown): () => void {
			if (typeof listener !== 'function') return () => undefined;
			const l = listener as (e: FaxPrintoutsEvent) => void;
			printoutListeners.add(l);
			void ipcRenderer.invoke(CHANNEL.faxPrintoutListen).then((v: unknown) => {
				const ev = readFaxPrintoutsEvent(v);
				if (ev && printoutListeners.has(l)) l(ev);
			});
			return () => {
				// The last listener went (the web caller unmounted): the app stops counting on this page
				if (printoutListeners.delete(l) && printoutListeners.size === 0)
					ipcRenderer.send(CHANNEL.faxPrintoutUnlisten);
			};
		},
		// Open and "Add its pages to this fax": one printout per click, so a
		// script on the page cannot take waiting printouts by itself
		async takeFaxPrintout(): Promise<FaxPrintout | null> {
			if (!clicked()) return null;
			return readFaxPrintout(await ipcRenderer.invoke(CHANNEL.faxPrintoutTake));
		},
		// Discard on the waiting printouts: only from a click; how many went
		async discardFaxPrintouts(): Promise<number> {
			if (!clicked()) return 0;
			const n: unknown = await ipcRenderer.invoke(CHANNEL.faxPrintoutDiscard);
			return typeof n === 'number' && Number.isInteger(n) && n >= 0 ? n : 0;
		},
		faxPrintoutDone(ids: unknown, result: unknown): void {
			ipcRenderer.send(CHANNEL.faxPrintoutDone, ids, result);
		}
	});
} else if (
	isTopFrame &&
	location.protocol === 'neopbx-app:' &&
	location.host === 'pages' &&
	location.pathname === '/offline.html'
) {
	contextBridge.exposeInMainWorld('neopbxOffline', {
		texts: (): Promise<unknown> => ipcRenderer.invoke('neopbx:texts'),
		info: (): Promise<unknown> => ipcRenderer.invoke(CHANNEL.offlineInfo),
		onInfo(listener: unknown): () => void {
			if (typeof listener !== 'function') return () => undefined;
			const handler = (_e: unknown, v: unknown) => (listener as (info: unknown) => void)(v);
			ipcRenderer.on(CHANNEL.offlineInfo, handler);
			return () => ipcRenderer.off(CHANNEL.offlineInfo, handler);
		},
		retryNow: (): Promise<unknown> => ipcRenderer.invoke(CHANNEL.offlineRetry),
		openSettings: (): void => ipcRenderer.send(CHANNEL.offlineSettings)
	});
}
