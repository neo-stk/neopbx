/**
 * Printouts of the desktop app's fax printer for the fax sender
 * (docs/desktop-fax.md). The app hands them in through its own bridge
 * (window.neopbxDesktop, only in the app's window of this server): a
 * printout made now opens the sender with its pages; printouts that waited
 * while the app was closed or the person signed out are offered with how
 * many and since when, and open only when the person asks. Nothing reaches
 * this from a URL, a message of another page or a global a page could call.
 *
 * A printout can come from any program on the computer: its pages are a
 * file like an upload of a stranger's, and the server's preview and limits
 * judge it as any file.
 */

import type { FaxPrintout, FaxPrintoutsBridge, FaxPrintoutsEvent } from '#lib/desktop/bridge.ts';

/** The pages of a printout as the file the sender takes */
export function printoutFile(p: FaxPrintout): File {
	// No path, no control characters: a name a program printed under
	const plain = [...p.name].map((c) => (c < ' ' || '\\/:*?"<>|'.includes(c) ? ' ' : c)).join('');
	// "letter.pdf" is now fax pages: the printed file's own type goes
	const bare = plain
		.replace(/\s+/g, ' ')
		.trim()
		.replace(/\.[A-Za-z0-9]{1,5}$/, '');
	const name = (bare.trim() || 'Printout').slice(0, 120);
	return new File([p.file.slice()], `${name}.tif`, { type: 'image/tiff' });
}

export class FaxPrintouts {
	/** The printouts in the open sender, by their ids */
	held = $state.raw<string[]>([]);
	/** Printouts that wait besides them */
	waiting = $state(0);
	/** When the oldest waiting one was printed (RFC 3339), '' for none */
	since = $state('');
	/** A printout for a sender that is open already: it joins that fax */
	pending = $state.raw<File[]>([]);
	private bridge: FaxPrintoutsBridge | null = null;
	/** Which printout each file the sender got stands for */
	private readonly printoutOf = new WeakMap<File, string>();

	/**
	 * @param open opens the sender with these files, on whatever tab the
	 *   page shows
	 * @param offered says that printouts wait, once when they are first
	 *   offered
	 */
	constructor(
		private readonly open: (files: File[]) => void,
		private readonly offered: (count: number, since: string) => void = () => undefined
	) {}

	/** Listens to the desktop app; nothing in a browser or an app without printouts */
	start(bridge: FaxPrintoutsBridge | null): () => void {
		if (!bridge || typeof bridge.onFaxPrintouts !== 'function') return () => undefined;
		this.bridge = bridge;
		const off = bridge.onFaxPrintouts((e) => this.hear(e));
		return () => {
			off();
			if (this.bridge === bridge) this.bridge = null;
		};
	}

	/** In the desktop app with its fax printer */
	get available(): boolean {
		return !!this.bridge;
	}

	hear(e: FaxPrintoutsEvent): void {
		const before = this.waiting;
		this.waiting = e.waiting;
		this.since = e.since;
		if (e.open && this.held.includes(e.open.id)) {
			// The layout listens again while its sender still has these pages
		} else if (e.open) {
			this.held = [e.open.id];
			this.open([this.fileOf(e.open)]);
		} else if (!this.held.length && e.waiting > 0 && before === 0) {
			this.offered(e.waiting, e.since);
		}
	}

	/**
	 * The oldest waiting printout: it opens the sender, or joins the fax the
	 * sender holds ("Add its pages to this fax"). Its file, or null.
	 */
	async take(): Promise<File | null> {
		const p = await this.bridge?.takeFaxPrintout?.();
		if (!p) return null;
		this.held = [...this.held, p.id];
		this.waiting = Math.max(0, this.waiting - 1);
		if (!this.waiting) this.since = '';
		return this.fileOf(p);
	}

	private fileOf(p: FaxPrintout): File {
		const f = printoutFile(p);
		this.printoutOf.set(f, p.id);
		return f;
	}

	/** Opens the sender with the oldest waiting printout */
	async openWaiting(): Promise<void> {
		const f = await this.take();
		if (f) this.open([f]);
	}

	/** Discard on the waiting row: the waiting printouts go for good, the sender's stay; how many went */
	async discard(): Promise<number> {
		const n = (await this.bridge?.discardFaxPrintouts?.()) ?? 0;
		if (n) {
			this.waiting = 0;
			this.since = '';
		}
		return n;
	}

	/**
	 * The sender sent the fax with [files] (and the fax's id): the app lets go
	 * of the printouts still in it. One the person took out of the fax did not
	 * go out and waits again, as all do after Close without Send.
	 */
	done(sent: boolean, faxId = '', files: readonly File[] = []): void {
		const ids = this.held;
		if (!ids.length) return;
		this.held = [];
		const inFax = new Set(files.map((f) => this.printoutOf.get(f)));
		const gone = sent ? ids.filter((id) => inFax.has(id)) : [];
		if (gone.length) this.bridge?.faxPrintoutDone?.(gone, faxId ? { sent, faxId } : { sent });
		else this.bridge?.faxPrintoutDone?.(ids, { sent: false });
	}
}
