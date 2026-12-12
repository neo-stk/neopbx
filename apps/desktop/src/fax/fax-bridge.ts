/**
 * The main process's side of the bridge's printout calls (preload.ts:
 * onFaxPrintouts, takeFaxPrintout, faxPrintoutDone, discardFaxPrintouts).
 * Every call first asks which phone system's page made it (main.ts,
 * validatedBridgeHost: the main frame of that system's window, on that
 * system's own origin, checked at the moment of the call). A frame, another
 * origin or another window gets nothing and changes nothing, and the page
 * never names the system.
 *
 * Taking and discarding waiting printouts are the person's clicks (Open,
 * "Add its pages to this fax", Discard). The preload answers them only with
 * the page's transient user activation; the main process cannot see that,
 * so it adds what it can see: the system's window is on screen (shown and
 * not minimized). A printout made now still opens without a click: the app
 * pushes it (onFaxPrintouts), the page never asks for it.
 */

import type { IpcMainEvent, IpcMainInvokeEvent } from 'electron';
import { CHANNEL } from '../bridge.ts';
import type { PrintoutForPage, PrintoutsEvent } from './fax-handoff.ts';

export interface FaxBridgeIpc {
	handle(channel: string, fn: (e: IpcMainInvokeEvent) => unknown): void;
	on(channel: string, fn: (e: IpcMainEvent, ...a: unknown[]) => void): void;
}

export interface FaxBridgeTarget {
	handoff: {
		listen(systemId: string): Promise<PrintoutsEvent>;
		unlisten(systemId: string): void;
		take(systemId: string): Promise<PrintoutForPage | null>;
		discard(systemId: string): Promise<number>;
	};
	pageDone(systemId: string, ids: unknown, result: unknown): Promise<boolean>;
}

type Sender = IpcMainInvokeEvent['sender'];

/**
 * @param systemOf the phone system whose page sent the call, null for
 *   anything else
 * @param onScreen whether that page's window is on screen now
 */
export function registerFaxBridge(
	ipc: FaxBridgeIpc,
	systemOf: (e: IpcMainInvokeEvent | IpcMainEvent) => string | null,
	target: () => FaxBridgeTarget | null,
	onScreen: (e: IpcMainInvokeEvent | IpcMainEvent) => boolean
): void {
	// One navigation listener per window, however often its page listens
	const watched = new WeakSet<Sender>();
	ipc.handle(CHANNEL.faxPrintoutListen, async (e) => {
		const id = systemOf(e);
		const t = target();
		if (!id || !t) return null;
		if (!watched.has(e.sender)) {
			watched.add(e.sender);
			// A page that navigates listens again when it is back
			e.sender.on('did-navigate', () => target()?.handoff.unlisten(id));
		}
		return t.handoff.listen(id).catch(() => null);
	});
	// The web caller went away without a navigation (its layout unmounted)
	ipc.on(CHANNEL.faxPrintoutUnlisten, (e) => {
		const id = systemOf(e);
		if (id) target()?.handoff.unlisten(id);
	});
	ipc.handle(CHANNEL.faxPrintoutTake, async (e) => {
		const id = systemOf(e);
		const t = target();
		if (!id || !t || !onScreen(e)) return null;
		return t.handoff.take(id).catch(() => null);
	});
	ipc.handle(CHANNEL.faxPrintoutDiscard, async (e) => {
		const id = systemOf(e);
		const t = target();
		if (!id || !t || !onScreen(e)) return 0;
		return t.handoff.discard(id).catch(() => 0);
	});
	ipc.on(CHANNEL.faxPrintoutDone, (e, ids, result) => {
		const id = systemOf(e);
		const t = target();
		if (id && t) void t.pageDone(id, ids, result);
	});
}
