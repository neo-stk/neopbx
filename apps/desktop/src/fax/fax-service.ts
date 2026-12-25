/**
 * Print to fax in the Electron app (docs/desktop-fax.md): printouts to the
 * web caller's fax sender (fax-handoff.ts) and the notifications. The printer itself is the program neopbx-fax-printer
 * (fax-printer-link.ts): it takes the printouts, holds them and their
 * pages, and puts the printer into the system when the app asks. The app
 * asks for it while the setting is on, the administrator's policy allows
 * it, and at least one phone system has the person signed in with a fax
 * box to send from; when every system says signed out or no box, the app
 * asks for it to go. A system that cannot be reached changes nothing.
 *
 * What a native app must provide to take this over: start the program and
 * read its first line, follow its events, hand a printout's TIFF to its
 * fax sender (offering the ones that waited, never sending them by
 * itself), drop the printout once the sender sent it or was closed, and
 * say how the fax went.
 */

import { Notification } from 'electron';
import fs from 'node:fs';
import path from 'node:path';
import type { T } from '../strings.ts';
import { FaxApiError, FaxClient, faxDone, faxLink, type Fetch, type SentFax } from './fax-client.ts';
import { PrintoutHandoff, readPrintoutDone, type PrintoutsEvent } from './fax-handoff.ts';
import { PrinterLink, programVersion, runProgram, type PrinterEvent, type PrinterStatus, type Waiting } from './fax-printer-link.ts';
import { faxSetupFailure, type FaxPrinterStatus, type FaxSystemView } from './fax-view.ts';

export type { FaxPrinterStatus };

export const PRINTER_NAME = 'NeoPBX Fax';

export interface FaxSystem {
	id: string;
	name: string;
	origin: string;
}

export interface FaxDeps {
	dataDir: string;
	program: string;
	/** The printer program's arguments after its folder: --manage=false, --media=letter, --icons=DIR */
	programArgs: string[];
	/** Windows: has the program start at the person's sign-in with these arguments, or no more (null); elsewhere the program does it itself. */
	startAtSignIn?: (args: string[] | null) => void;
	tr: () => T;
	systems: () => FaxSystem[];
	fetchFor: (systemId: string) => Fetch | null;
	offline: (systemId: string) => boolean;
	showSystem: (systemId: string, path: string) => void;
	openSettings: () => void;
	/** Opens the window that adds a phone system */
	addSystem: () => void;
	icon: () => Electron.NativeImage;
	info: (event: string, detail?: string) => void;
	warn: (event: string, detail?: string) => void;
	settingOn: () => boolean;
	policyAllows: () => boolean;
	quiet: () => boolean;
	/** "Open NeoPBX when something is printed" (P94); undefined where the printer at sign-in is not offered */
	background?: () => boolean;
	/**
	 * Linux and macOS: the queue's port stays the account's for the whole
	 * session (P145), so the program at sign-in runs whatever the setting
	 * says, and the setting only decides whether a print opens the app.
	 */
	keepsPort?: boolean;
	secret: { load: () => string; save: (secret: string) => void };
	/** The phone system whose window is on screen, '' for none */
	activeSystem: () => string;
	/** Shows a system's window, also from the tray, without loading it again */
	bringUp: (systemId: string) => void;
	/** Tells the web caller of a system about printouts (the bridge's onFaxPrintouts) */
	toPage: (systemId: string, e: PrintoutsEvent) => void;
	/** How many printouts the printer holds changed (the tray's line) */
	printoutsChanged?: (count: number) => void;
}

interface Tracked {
	systemId: string;
	faxId: string;
	number: string;
	boxId: string;
	pages: number;
	since: number;
}

/** Fax errors and the line that says how to go on (the reasons are the server's texts, fax.error.*). */
const FIX: Record<string, string> = {
	busy: 'desktop.fax_fix_later',
	no_answer: 'desktop.fax_fix_later',
	unavailable: 'desktop.fax_fix_later',
	hung_up: 'desktop.fax_fix_later',
	timeout: 'desktop.fax_fix_later',
	call_limit: 'desktop.fax_fix_later',
	fax_failed: 'desktop.fax_fix_not_fax',
	unknown_number: 'desktop.fax_fix_number',
	recipient_invalid: 'desktop.fax_fix_number',
	barred: 'desktop.fax_fix_admin',
	blocked: 'desktop.fax_fix_admin',
	refused: 'desktop.fax_fix_admin',
	no_route: 'desktop.fax_fix_admin',
	no_extension: 'desktop.fax_fix_admin',
	trunks_failed: 'desktop.fax_fix_lines',
	failed: 'desktop.fax_fix_lines'
};

export class FaxService {
	private readonly d: FaxDeps;
	private readonly link: PrinterLink;
	private eligible = new Map<string, 'yes' | 'no' | 'unknown'>();
	/** Each system's state at the last look: why a printout cannot be opened there */
	private states = new Map<string, FaxSystemView['state']>();
	private status: FaxPrinterStatus = { state: 'off' };
	private tracked: Tracked[] = [];
	private trackTimer: NodeJS.Timeout | null = null;
	private refreshTimer: NodeJS.Timeout | null = null;
	/** The look that runs, and whether another was asked for meanwhile */
	private refreshing: Promise<void> | null = null;
	private refreshAgain: { removeAsAdmin: boolean } | null = null;
	private toldNeedsAdmin = false;
	private toldStuck = false;
	/** Whether this run already looked for a printer left in the system from before */
	private outChecked = false;
	private pendingSecret: string | undefined;
	private backgroundFailure: FaxPrinterStatus | null = null;
	private resuming = false;
	private printoutsChanged = false;
	private readingPrintouts = false;
	private readRetry: ReturnType<typeof setTimeout> | null = null;
	private retryDelay = 500;
	private draining = false;
	private quitting = false;
	private resumeRetry: ReturnType<typeof setTimeout> | null = null;
	private resumeAttempt: Promise<void> | null = null;
	private readonly notes = new Set<Notification>();
	/** Printouts go to the web caller's sender where the page listens (fax-handoff.ts) */
	readonly handoff: PrintoutHandoff;

	constructor(d: FaxDeps) {
		this.d = d;
		this.handoff = new PrintoutHandoff({
			printouts: () => this.link.printouts().catch((err) => {
				this.retryRead();
				throw err;
			}),
			tiff: async (id) => (await this.link.tiff(id)) ?? Buffer.alloc(0),
			drop: (id) => this.link.drop(id),
			activeSystem: d.activeSystem,
			bringUp: d.bringUp,
			toPage: d.toPage,
			sent: (systemId, faxId, pages) => this.followSent(systemId, faxId, pages),
			waiting: (count, systemId) => this.noteWaiting(count, systemId),
			unreadable: () => this.notify(PRINTER_NAME, this.d.tr()('desktop.fax_unreadable')),
			total: (count) => {
				this.d.printoutsChanged?.(count);
				// Signed out of every system, the program stayed for its printouts: they are gone now
				if (count === 0 && this.draining && this.link.running) this.retryRead();
				else if (count === 0 && this.link.running && this.link.background !== this.atSignIn()) void this.refresh();
			}
		});
		this.link = new PrinterLink(d.program, path.join(d.dataDir, 'fax-printer'), d.programArgs, (e) => this.onEvent(e), d.info, () => this.pendingSecret ?? d.secret.load());
	}

	/** Says once, ever, that the move waits; the printer's folder keeps that it was said, only once it was shown. */
	private tellMoveOnce(name: string): void {
		const dir = path.join(this.d.dataDir, 'fax-printer');
		const told = path.join(dir, 'move-asked');
		if (fs.existsSync(told)) return;
		if (!this.notify(this.d.tr()('desktop.fax_settings_title'), this.d.tr()('desktop.fax_state_move', { name }), () => this.d.openSettings())) return;
		try {
			fs.mkdirSync(dir, { recursive: true });
			fs.writeFileSync(told, '');
		} catch {
			/* said again at the next start */
		}
	}

	private setUpAgainTold(): string {
		return path.join(this.d.dataDir, 'fax-printer', 'set-up-again-told');
	}

	/** Says once that the printer waits for an administrator's set-up (P146b); kept until it is ready again. */
	private tellSetUpAgainOnce(): void {
		const told = this.setUpAgainTold();
		if (fs.existsSync(told)) return;
		if (!this.notify(this.d.tr()('desktop.fax_settings_title'), this.d.tr()('desktop.fax_state_set_up_again'), () => this.d.openSettings())) return;
		try {
			fs.mkdirSync(path.dirname(told), { recursive: true });
			fs.writeFileSync(told, '');
		} catch {
			/* said again at the next start */
		}
	}

	private forgetSetUpAgain(): void {
		try {
			fs.rmSync(this.setUpAgainTold(), { force: true });
		} catch {
			/* said once more the next time */
		}
	}

	async start(): Promise<void> {
		this.refreshTimer = setInterval(() => void this.refresh(), 10 * 60_000);
		this.refreshTimer.unref();
		await this.refresh();
	}

	stop(): void {
		this.clearRetry();
		this.clearResumeRetry();
		if (this.refreshTimer) clearInterval(this.refreshTimer);
		if (this.trackTimer) clearInterval(this.trackTimer);
		this.link.stop();
	}

	async confirmQuit(ask: (count: number | null) => Promise<boolean>): Promise<boolean> {
		this.quitting = true;
		this.clearResumeRetry();
		if (this.resumeAttempt) await this.resumeAttempt;
		// The program at sign-in keeps its printouts when the app goes: nothing to ask
		if (!this.link.running || this.link.background) return true;
		let counts: { listed: number; pending: number } | null = null;
		try {
			counts = await this.link.quit('pause');
		} catch (err) {
			// The program did not answer, or answers as another version does: how many wait is not known, not none
			this.d.warn('fax.quit_failed', (err as Error).message.slice(0, 200));
		}
		try {
			if (counts && counts.listed + counts.pending === 0) return true;
			if (await ask(counts ? counts.listed + counts.pending : null)) {
				if (counts) await this.link.quit('discard');
				return true;
			}
		} catch (err) {
			this.d.warn('fax.quit_failed', (err as Error).message.slice(0, 200));
		}
		this.quitting = false;
		await this.resumeAfterQuit(500);
		if (this.link.running) this.retryRead();
		return false;
	}

	private clearResumeRetry(): void {
		if (this.resumeRetry) clearTimeout(this.resumeRetry);
		this.resumeRetry = null;
	}

	private async resumeAfterQuit(delay: number): Promise<void> {
		if (!this.link.running || this.quitting) {
			this.clearResumeRetry();
			return;
		}
		try {
			await this.link.quit('resume');
			this.clearResumeRetry();
		} catch (err) {
			this.d.warn('fax.resume_failed', (err as Error).message.slice(0, 200));
			if (this.quitting || !this.link.running) return;
			this.resumeRetry = setTimeout(() => {
				this.resumeAttempt = this.resumeAfterQuit(Math.min(delay * 2, 15_000));
			}, delay);
			this.resumeRetry.unref();
		}
	}

	printerStatus(): FaxPrinterStatus {
		if (this.resumeRetry && this.status.state === 'ready') return { state: 'busy' };
		if (this.status.state === 'ready' && this.backgroundFailure && this.atSignIn() && this.pendingSecret === undefined) return this.backgroundFailure;
		return this.pendingSecret === undefined ? this.status : { state: 'storage-error' };
	}

	/**
	 * Asks every system whether the person may send faxes there, then has the
	 * printer put in or taken out. A call while a look runs (a sign-in while
	 * the sign-out still waits for the program to end) looks again once that
	 * one is done, and resolves after it.
	 */
	refresh(removeAsAdmin = false): Promise<void> {
		if (this.refreshing) {
			this.refreshAgain = { removeAsAdmin: (this.refreshAgain?.removeAsAdmin ?? false) || removeAsAdmin };
			return this.refreshing;
		}
		this.refreshing = (async () => {
			let next: { removeAsAdmin: boolean } | null = { removeAsAdmin };
			while (next) {
				await this.look(next.removeAsAdmin);
				next = this.refreshAgain;
				this.refreshAgain = null;
			}
		})().finally(() => {
			this.refreshing = null;
		});
		return this.refreshing;
	}

	private async look(removeAsAdmin: boolean): Promise<void> {
		try {
			const next = new Map<string, 'yes' | 'no' | 'unknown'>();
			const states = new Map<string, FaxSystemView['state']>();
			await Promise.all(
				this.d.systems().map(async (s) => {
					const v = await this.loadSystem(s);
					states.set(s.id, v.state);
					next.set(s.id, v.state === 'ready' ? 'yes' : v.state === 'offline' || v.state === 'loading' ? 'unknown' : 'no');
				})
			);
			this.eligible = next;
			this.states = states;
			await this.apply(false, removeAsAdmin);
		} catch (e) {
			this.d.warn('fax.refresh_failed', String((e as Error).message).slice(0, 200));
		}
	}

	/** Reads one system: signed in, the boxes, the limits. */
	private async loadSystem(s: FaxSystem): Promise<FaxSystemView> {
		const view: FaxSystemView = { id: s.id, name: s.name, state: 'loading', boxes: [], maxPages: 50, maxBytes: 20 * 1024 * 1024 };
		const fetch = this.d.fetchFor(s.id);
		if (!fetch || this.d.offline(s.id)) view.state = 'offline';
		else {
			const c = new FaxClient(s.origin, fetch);
			try {
				const auth = await c.authState();
				if (!auth.signedIn) view.state = 'signed-out';
				else {
					const [boxes, limits] = await Promise.all([c.boxes(), c.limits()]);
					view.boxes = boxes;
					view.maxPages = limits.max_pages;
					view.maxBytes = limits.max_upload_bytes;
					view.state = boxes.length ? 'ready' : 'no-box';
				}
			} catch (e) {
				view.state = e instanceof FaxApiError && e.status === 401 ? 'signed-out' : 'offline';
			}
		}
		return view;
	}

	/** Whether the printer program is the one at sign-in: on Linux and macOS always (P145), else by the setting. */
	private atSignIn(): boolean {
		return !!this.d.background && (!!this.d.keepsPort || this.d.background());
	}

	/** Tells the program at sign-in whether a print opens the app, or waits in it for the next start. */
	private async tellMode(): Promise<void> {
		if (!this.d.keepsPort || !this.link.background) return;
		await this.link.setMode(this.d.background?.() ?? true).catch((err: Error) => this.d.warn('fax.mode_not_set', err.message.slice(0, 200)));
	}

	private get printerDir(): string {
		return path.join(this.d.dataDir, 'fax-printer');
	}

	/**
	 * Connects to the printer program: with "Take printouts while NeoPBX is
	 * closed" the one that runs from the account's sign-in (turned on and
	 * started when it is not there, and replaced by this app's build when it
	 * holds no printout), otherwise one that ends with the app.
	 */
	private async connect(atSignIn = true): Promise<boolean> {
		// The program at sign-in proves itself before the app uses it again (P149)
		if (this.link.running && (await this.link.proven())) return true;
		this.backgroundFailure = null;
		if (this.atSignIn() && atSignIn) {
			if (await this.link.attach()) {
				const mine = programVersion(this.d.program);
				if (!mine || mine === this.link.agentVersion || this.link.held.length > 0) return true;
				// Another build, holding nothing: this app's own takes over
				if (!(await this.link.quitAgent())) return true;
			}
			const started = await runProgram(this.d.program, ['background', 'on', '--from-stdin', '--dir', this.printerDir, ...this.d.programArgs], this.pendingSecret ?? this.d.secret.load());
			if (started === 'elevated') {
				this.d.warn('fax.background_elevated');
				this.backgroundFailure = { state: 'background-elevated' };
				return this.link.start();
			}
			// Another computer of the account runs the printer with this folder (a roaming home)
			if (typeof started === 'object') {
				this.d.warn('fax.background_elsewhere');
				this.backgroundFailure = { state: 'elsewhere', host: started.elsewhere };
				return false;
			}
			// macOS: the app runs from its disk image or a temporary place; the entry comes at a start from
			// Applications, and until then the printer ends with the app
			if (started === 'not-installed') {
				this.d.info('fax.background_not_installed');
				return this.link.start();
			}
			if (started) this.d.startAtSignIn?.(['run', '--background', '--dir', this.printerDir, ...this.d.programArgs.filter((a) => /^--(media|icons)=/.test(a))]);
			if (started && await this.link.attach()) return true;
			if (started) {
				// It runs, and what answers on its port does not prove itself: nothing is sent there, and the
				// program at sign-in stays on (P149)
				this.d.warn('fax.port_taken');
				this.backgroundFailure = { state: 'port-taken' };
				return false;
			}
			this.d.warn('fax.background_failed');
			this.backgroundFailure = { state: 'storage-error' };
			await this.backgroundOff();
		}
		if (this.d.background && (await this.link.attach())) {
			if (!atSignIn || this.link.held.length || !(await this.link.quitAgent())) return true;
			await this.backgroundOff();
		}
		return this.link.start();
	}

	/** The printer program at sign-in goes with the printer, and when the setting is off. */
	private async backgroundOff(): Promise<void> {
		if (this.link.running) await this.link.stopAndWait();
		if (this.d.background) this.d.startAtSignIn?.(null);
		if (this.d.background && (await runProgram(this.d.program, ['background', 'off', '--dir', this.printerDir])) !== true) {
			this.d.warn('fax.background_stop_failed');
			this.status = { state: 'storage-error' };
			throw new Error('fax.background_stop_failed');
		}
	}

	private async switchWhenIdle(): Promise<void> {
		if (this.link.background) {
			if (await this.link.quitAgent()) await this.backgroundOff();
			return;
		}
		const counts = await this.link.quit('pause').catch((err: Error) => {
			this.d.warn('fax.quit_failed', err.message.slice(0, 200));
			return null;
		});
		if (this.quitting) return;
		if (counts && !counts.listed && !counts.pending) {
			await this.link.stopAndWait();
		} else {
			this.resumeAttempt = this.resumeAfterQuit(500);
			await this.resumeAttempt;
		}
	}

	/** The app was opened by the printer program's link: printouts wait for it. */
	async woken(): Promise<void> {
		this.d.info('fax.woken');
		this.handoff.woken();
		const systemId = this.d.activeSystem();
		if (systemId) this.d.bringUp(systemId);
		await this.refresh();
	}

	/** Keeps the secret of the printer's address when the program made a new one or dropped it. */
	private keepSecret(st?: PrinterStatus): void {
		if (st?.secret_changed) this.pendingSecret = st.secret ?? '';
		if (this.pendingSecret === undefined) return;
		try {
			this.d.secret.save(this.pendingSecret);
			this.pendingSecret = undefined;
		} catch {
			this.d.warn('fax.secret_not_kept');
		}
	}

	/**
	 * Brings the printer to what the settings and the systems say; admin is
	 * the settings' one action, and removeAsAdmin turning the printer off,
	 * which asks for the admin prompt only when the account may not take it out.
	 */
	private async apply(admin: boolean, removeAsAdmin = false): Promise<void> {
		if (this.quitting) return;
		this.keepSecret();
		const v = [...this.eligible.values()];
		const allNo = v.length === 0 || v.every((x) => x === 'no');
		const any = v.includes('yes');
		if (!this.d.policyAllows() || !this.d.settingOn() || (!any && allNo)) {
			const signedOut = this.d.policyAllows() && this.d.settingOn();
			if (!this.link.running && this.status.state === 'kept' && signedOut && !admin) return;
			this.resuming = true;
			// A program at sign-in that no longer proves itself is let go, and found again below
			let checkPrinter = this.link.running && (await this.link.proven());
			if (!this.link.running && (!this.outChecked || this.status.state === 'kept')) {
				if (!(await this.connect(false))) {
					this.status = { state: 'failed', message: 'the printer program did not start' };
					return;
				}
				this.noteLost();
				checkPrinter = this.link.registered;
			}
			this.outChecked = true;
			if (checkPrinter) {
				const st = await this.link.apply(false, admin || removeAsAdmin, signedOut).catch((e: Error): PrinterStatus => ({ state: 'stuck', message: e.message }));
				if (st.secret_changed) this.keepSecret(st);
				if (st.state === 'failed') {
					this.outChecked = false;
					this.status = faxSetupFailure(st.message ?? '');
					return;
				}
				if (st.state === 'kept') {
					this.toldStuck = false;
					this.status = { state: 'kept', name: st.name ?? PRINTER_NAME };
					await this.stopWhenEmpty();
					return;
				}
				if (st.state === 'stuck') {
					// Never quietly: the printer is still there, and Settings has the one action that removes it
					const name = st.name ?? PRINTER_NAME;
					this.status = { state: 'stuck', name };
					this.d.warn('fax.printer_stuck', (st.message ?? '').slice(0, 300));
					if (!this.toldStuck) {
						this.toldStuck = true;
						this.notify(this.d.tr()('desktop.fax_settings_title'), this.d.tr()('desktop.fax_state_stuck', { name }), () => this.d.openSettings());
					}
					return;
				}
			}
			this.toldStuck = false;
			// The printer is out of the system; printouts it holds stay until they are sent or discarded
			// (offered again at the next sign-in), and only then does the program stop
			this.status = { state: !this.d.policyAllows() ? 'policy-off' : !this.d.settingOn() ? 'off' : 'signed-out' };
			if (this.link.running) await this.stopWhenEmpty();
			return;
		}
		// Only systems that cannot be reached: keep what is there
		if (!any) {
			if (this.status.state === 'off') this.status = { state: 'signed-out' };
			return;
		}
		if (this.d.background && this.link.running && this.link.background !== this.atSignIn() && this.backgroundFailure?.state !== 'background-elevated' && !this.handoff.total) {
			await this.switchWhenIdle();
			if (this.quitting) return;
		}
		const was = this.link.running;
		this.draining = false;
		this.resuming = !was || this.status.state !== 'ready';
		if (!(await this.connect())) {
			const failure = this.backgroundFailure;
			this.status = failure?.state === 'elsewhere' || failure?.state === 'port-taken' ? failure : { state: 'failed', message: 'the printer program did not start' };
			return;
		}
		this.noteLost();
		await this.tellMode();
		this.outChecked = false;
		if (!was && this.link.held.length) await this.handoff.refresh(true);
		const st: PrinterStatus = await this.link.apply(true, admin).catch((e: Error) => ({ state: 'failed' as const, message: e.message, name: undefined }));
		if (st.secret_changed) this.keepSecret(st);
		if (this.resuming && st.state === 'ready') {
			const waiting = st.waiting ?? (!was && this.link.waiting?.count ? this.link.waiting : null);
			this.handoff.programStarted(waiting);
			this.offerWaiting(waiting);
			this.resuming = false;
		}
		if (this.printoutsChanged) void this.readPrintouts();
		this.status =
			st.state === 'ready'
				? { state: 'ready', name: st.name ?? PRINTER_NAME, background: this.link.background, ...(st.move ? { move: true } : {}) }
				: st.state === 'failed'
					? faxSetupFailure(st.message ?? '')
					: st.state === 'set-up-again'
						? { state: 'set-up-again', name: st.name ?? PRINTER_NAME }
						: st.state === 'needs-admin' || st.state === 'no-spooler' || st.state === 'port-taken'
						? { state: st.state }
						: { state: 'missing' };
		if (st.state === 'needs-admin' && !admin && !this.toldNeedsAdmin) {
			this.toldNeedsAdmin = true;
			this.notify(this.d.tr()('desktop.fax_settings_title'), this.d.tr()('desktop.fax_state_needs_admin'), () => this.d.openSettings());
		}
		// The printer from before works and waits for an administrator's step (P140b): said once, ever;
		// after that Settings has the row and its action
		if (st.state === 'ready' && st.move && !admin) this.tellMoveOnce(st.name ?? PRINTER_NAME);
		// A printer others may print to waits for an administrator's step (P146b): said once when it comes
		// up, in Settings while it lasts; said again only once it was gone and comes back
		if (st.state === 'set-up-again') {
			if (!admin) this.tellSetUpAgainOnce();
		} else if (st.state === 'ready') {
			this.forgetSetUpAgain();
		}
		this.d.info('fax.printer', `state=${st.state}${st.message ? ` message=${st.message.slice(0, 300)}` : ''}`);
	}

	private offerWaiting(waiting?: Waiting | null): void {
		if (!waiting?.count || !waiting.since) return;
		const date = new Date(waiting.since).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' });
		const tr = this.d.tr();
		const text = waiting.count === 1 ? tr('desktop.fax_waited_one', { date }) : tr('desktop.fax_waited_other', { count: waiting.count, date });
		const systemId = this.d.activeSystem();
		this.notify(PRINTER_NAME, text, systemId ? () => this.d.showSystem(systemId, '/phone/fax') : undefined);
	}

	/** The settings' one action: the system's admin prompt. */
	async installAsAdmin(): Promise<FaxPrinterStatus> {
		await this.apply(true);
		return this.printerStatus();
	}

	/** The setting changed, or a system signed in or out; turned off, the printer goes, with the admin prompt if need be. */
	async settingsChanged(): Promise<FaxPrinterStatus> {
		await this.refresh(!this.d.settingOn());
		return this.printerStatus();
	}

	// ---- printouts

	private onEvent(e: PrinterEvent): void {
		const tr = this.d.tr();
		this.d.info('fax.event', `${e.type}${e.reason ? ` ${e.reason}` : ''}`);
		if (e.type === 'ended') {
			void this.refresh();
			return;
		}
		if (e.type === 'refused') {
			this.notify(
				PRINTER_NAME,
				e.reason === 'too_many_pages'
					? tr('desktop.fax_printout_too_many', { max: e.max ?? 200 })
					: e.reason === 'full'
						? tr('desktop.fax_refused_full')
						: e.reason === 'foreign'
							? tr('desktop.fax_refused_foreign')
							: tr('desktop.fax_unreadable')
			);
			return;
		}
		this.printoutsChanged = true;
		if (this.draining) this.retryRead();
		else void this.readPrintouts();
	}

	private clearRetry(): void {
		if (this.readRetry) clearTimeout(this.readRetry);
		this.readRetry = null;
		this.retryDelay = 500;
	}

	private retryRead(): void {
		if (this.readRetry || this.quitting || !this.link.running) return;
		this.readRetry = setTimeout(() => {
			this.readRetry = null;
			if (!this.link.running || this.quitting) return;
			if (this.draining) void this.stopWhenEmpty();
			else {
				this.printoutsChanged = true;
				void this.readPrintouts();
			}
		}, this.retryDelay);
		this.readRetry.unref();
		this.retryDelay = Math.min(this.retryDelay * 2, 15_000);
	}

	private async readPrintouts(): Promise<void> {
		if (this.readingPrintouts || this.resuming || this.quitting || this.readRetry) return;
		this.readingPrintouts = true;
		try {
			while (this.printoutsChanged && !this.resuming) {
				this.printoutsChanged = false;
				await this.handoff.refresh();
				if (!this.draining) this.clearRetry();
			}
		} catch (err) {
			this.d.warn('fax.printouts_failed', (err as Error).message.slice(0, 200));
			this.retryRead();
		} finally {
			this.readingPrintouts = false;
		}
	}

	private async stopWhenEmpty(): Promise<void> {
		this.draining = true;
		do {
			this.printoutsChanged = false;
			try {
				await this.handoff.refresh(true);
			} catch (err) {
				this.d.warn('fax.printouts_failed', (err as Error).message.slice(0, 200));
				this.retryRead();
				return;
			}
			if (!this.draining || this.quitting) return;
		} while (this.printoutsChanged);
		if (this.link.pending) {
			this.retryRead();
			return;
		}
		this.clearRetry();
		if (this.handoff.total) {
			this.d.info('fax.printouts_kept', `count=${this.handoff.total}`);
			return;
		}
		if (!this.d.background) return this.link.stop();
		// The queue stays for prints that wait in it: the program at sign-in keeps its port (P145)
		if (this.d.keepsPort && this.link.background && this.status.state === 'kept') {
			this.d.info('fax.port_kept');
			return;
		}
		if (this.link.background && !(await this.link.quitAgent())) {
			this.retryRead();
			return;
		}
		await this.backgroundOff();
	}

	/** The page's faxPrintoutDone, checked; true when it named what it held */
	pageDone(systemId: string, ids: unknown, result: unknown): Promise<boolean> {
		const r = readPrintoutDone(ids, result);
		if (!r) return Promise.resolve(false);
		this.d.info('fax.page_done', `printouts=${r.ids.length} sent=${r.sent}`);
		return this.handoff.done(systemId, r.ids, r.sent, r.faxId);
	}

	/** A fax the web caller sent from printouts: followed like one from the window */
	private followSent(systemId: string, faxId: string, pages: number): void {
		const sys = this.d.systems().find((s) => s.id === systemId);
		const fetch = sys ? this.d.fetchFor(systemId) : null;
		if (!sys || !fetch) return;
		void new FaxClient(sys.origin, fetch)
			.fax(faxId)
			.then((f) =>
				this.follow({ systemId, faxId, number: f.remote_number, boxId: f.box_id, pages: f.pages || pages, since: Date.now() }, f)
			)
			.catch(() => undefined);
	}

	// ---- following a fax

	private follow(item: Tracked, first: SentFax): void {
		this.noteFax(item, first);
		if (faxDone(first)) return;
		this.tracked.push(item);
		if (!this.trackTimer) {
			this.trackTimer = setInterval(() => void this.poll(), 10_000);
			this.trackTimer.unref();
		}
	}

	private async poll(): Promise<void> {
		for (const item of [...this.tracked]) {
			const sys = this.d.systems().find((s) => s.id === item.systemId);
			const fetch = sys ? this.d.fetchFor(sys.id) : null;
			// Followed for a day at most: a fax that waits that long is in the list
			if (!sys || !fetch || Date.now() - item.since > 24 * 3600_000) {
				this.tracked = this.tracked.filter((x) => x !== item);
				continue;
			}
			try {
				const f = await new FaxClient(sys.origin, fetch).fax(item.faxId);
				if (faxDone(f)) {
					this.tracked = this.tracked.filter((x) => x !== item);
					this.noteFax(item, f);
				}
			} catch {
				/* the next round tries again */
			}
		}
		if (!this.tracked.length && this.trackTimer) {
			clearInterval(this.trackTimer);
			this.trackTimer = null;
		}
	}

	/** The notification of a fax's state; a click opens the fax in its box in the app (the Fax tab's ?box= and ?fax=). */
	private noteFax(item: Tracked, f: SentFax): void {
		const tr = this.d.tr();
		const title = tr('desktop.fax_note_title', { number: item.number });
		let body: string;
		if (f.status === 'sent') {
			const pages = f.pages || item.pages;
			body = pages === 1 ? tr('desktop.fax_note_sent_one') : tr('desktop.fax_note_sent', { pages });
		} else if (f.status === 'cancelled') body = tr('desktop.fax_note_cancelled');
		else if (f.status === 'failed') {
			const key = `fax.error.${f.error || 'failed'}`;
			const reason = tr(key) === key ? tr('fax.error.failed') : tr(key);
			const fix = FIX[f.error] ? tr(FIX[f.error]!) : '';
			body = [reason, fix].filter(Boolean).join(' ');
		} else body = tr('desktop.fax_note_queued');
		this.notify(title, body, () => this.d.showSystem(item.systemId, faxLink(item.boxId, item.faxId)));
		this.d.info('fax.state', `status=${f.status}${f.error ? ` error=${f.error}` : ''}`);
	}

	/**
	 * Printouts wait that were not opened: said outside the page, once per
	 * burst, with why where the app knows it. A click shows the Fax tab of
	 * the system on screen, where Open is.
	 */
	private noteWaiting(count: number, systemId: string): void {
		const tr = this.d.tr();
		const systems = this.d.systems();
		const sys = systems.find((s) => s.id === systemId) ?? systems[0];
		const one = count === 1;
		const title = one ? tr('desktop.fax_printouts_waiting_one') : tr('desktop.fax_printouts_waiting_other', { count });
		this.d.info('fax.printouts_waiting', `count=${count}`);
		if (!sys) {
			// No phone system left: one has to be added before they can go
			this.notify(title, tr(one ? 'desktop.fax_printouts_add_system_one' : 'desktop.fax_printouts_add_system_other'), () =>
				this.d.addSystem()
			);
			return;
		}
		let body = tr(one ? 'desktop.fax_printouts_open_one' : 'desktop.fax_printouts_open_other');
		const st = this.d.offline(sys.id) ? 'offline' : this.states.get(sys.id);
		if (st === 'offline') body = tr('desktop.fax_offline', { system: sys.name });
		else if (st === 'signed-out')
			body = tr(one ? 'desktop.fax_signed_out_one' : 'desktop.fax_signed_out_other', { system: sys.name });
		this.notify(title, body, () => this.d.showSystem(sys.id, '/phone/fax'));
	}

	/**
	 * Printouts the printer held when the app went away without a decision
	 * (a crash, a kill, the computer going off) are gone: said once, by count
	 * only, so the person prints them again.
	 */
	private noteLost(): void {
		const count = this.link.takeLost();
		if (count <= 0) return;
		const tr = this.d.tr();
		this.d.warn('fax.printouts_lost', `count=${count}`);
		this.notify(PRINTER_NAME, count === 1 ? tr('desktop.fax_printouts_lost_one') : tr('desktop.fax_printouts_lost_other', { count }));
	}

	/** Shows a notification: false where the system has none. */
	private notify(title: string, body: string, onClick?: () => void): boolean {
		if (!Notification.isSupported()) return false;
		const n = new Notification({ title, body, silent: this.d.quiet(), icon: this.d.icon() });
		this.notes.add(n);
		n.on('click', () => onClick?.());
		n.on('close', () => this.notes.delete(n));
		n.show();
		return true;
	}
}
