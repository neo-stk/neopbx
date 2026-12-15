/**
 * The app's side of the printer program neopbx-fax-printer
 * (neopbx-server/faxprinter, docs/desktop-fax.md): starts it, reads the
 * port and the token of its channel from its first line of output, and
 * talks to it on the loopback address. The program ends when the app goes
 * (its standard input closes). Everything of the printer is the program's:
 * the IPP printer, the secret, the printer in the system, the printouts
 * and their pages. The app shows them and sends them.
 */

import { spawn, type ChildProcess } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';

export interface PrinterStatus {
	pending?: number;
	state: 'ready' | 'missing' | 'needs-admin' | 'no-spooler' | 'off' | 'failed' | 'cancelled' | 'stuck' | 'kept';
	name?: string;
	message?: string;
	/** A new secret for the printer's address ("" when it was dropped), to keep in the system's key store */
	secret?: string;
	secret_changed?: boolean;
	waiting?: Waiting;
	/** Windows: the printer works and still writes into the earlier folder until an administrator moves it (P140b) */
	move?: boolean;
}

/** What waited in the system's print queue when the program started. */
export type Waiting = { count: number; since?: string };

export interface PrintoutView {
	id: string;
	name: string;
	pages: number;
	bytes: number;
	received_at: string;
	offer_only?: boolean;
	queued_at?: string;
}

export interface PrinterEvent {
	type: 'printouts' | 'refused';
	/** foreign: a print of another account was taken out of the account's queue (Windows, P146) */
	reason?: 'unreadable' | 'too_many_pages' | 'full' | 'foreign';
	name?: string;
	max?: number;
}

/** Where the program is: next to the packaged app, or built for development (node build-fax-printer.ts). */
export function programPath(o: { packaged: boolean; resources: string; appDir: string; env: NodeJS.ProcessEnv; platform: NodeJS.Platform; arch: string }): string {
	const exe = o.platform === 'win32' ? 'neopbx-fax-printer.exe' : 'neopbx-fax-printer';
	if (o.env.NEOPBX_FAX_PRINTER) return o.env.NEOPBX_FAX_PRINTER;
	if (o.packaged) return path.join(o.resources, 'fax-printer', exe);
	const os = o.platform === 'win32' ? 'win' : o.platform === 'darwin' ? 'mac' : 'linux';
	return path.join(o.appDir, 'build', 'fax-printer', `${os}-${o.arch}`, exe);
}

export class PrinterLink {
	pending = 0;
	private child: ChildProcess | null = null;
	private base = '';
	private token = '';
	private stopping = false;
	private wasRegistered = false;
	private waitingAtStart: Waiting | null = null;
	private lostAtStart = 0;
	private events: AbortController | null = null;

	constructor(
		private readonly program: string,
		private readonly dir: string,
		private readonly args: string[],
		private readonly onEvent: (e: PrinterEvent) => void,
		private readonly log: (event: string, detail?: string) => void,
		/** The secret of the printer's address the app keeps, handed over at start on standard input */
		private readonly secret: () => string = () => ''
	) {}

	get running(): boolean {
		return !!this.child && !!this.base;
	}

	/** What waited in the system's print queue for the printer when the program started. */
	/** How many printouts the program before this one held when it ended, once: 0 after the first read. */
	takeLost(): number {
		const lost = this.lostAtStart;
		this.lostAtStart = 0;
		return lost;
	}

	get waiting(): Waiting | null {
		return this.waitingAtStart;
	}

	/** Whether the printer was in the system when the program started (its state file says so). */
	get registered(): boolean {
		return this.wasRegistered;
	}

	/** Starts the program and waits for its first line. */
	async start(): Promise<boolean> {
		if (this.running) return true;
		if (!fs.existsSync(this.program)) {
			this.log('fax.program_missing');
			return false;
		}
		this.stopping = false;
		fs.mkdirSync(this.dir, { recursive: true, mode: 0o700 });
		const child = spawn(this.program, ['run', '--dir', this.dir, ...this.args], { stdio: ['pipe', 'pipe', 'pipe'], windowsHide: true });
		this.child = child;
		// The first line: the secret, never in an argument
		child.stdin?.write(`${JSON.stringify({ secret: this.secret() })}\n`);
		child.stderr?.on('data', (d: Buffer) => this.log('fax.program_says', d.toString('utf8').trim().slice(0, 2000)));
		child.on('exit', (code) => {
			this.log('fax.program_ended', `code=${code}`);
			if (this.child !== child) return;
			this.child = null;
			this.base = '';
			this.events?.abort();
		});
		const hello = await new Promise<{ port: number; token: string; registered: boolean; waiting: Waiting | null; lost: number } | null>((resolve) => {
			let buf = '';
			const timer = setTimeout(() => resolve(null), 20_000);
			child.stdout?.on('data', (d: Buffer) => {
				buf += d.toString('utf8');
				const nl = buf.indexOf('\n');
				if (nl < 0) return;
				clearTimeout(timer);
				try {
					const v = JSON.parse(buf.slice(0, nl)) as { port?: unknown; token?: unknown; registered?: unknown; waiting?: { count?: unknown; since?: unknown }; lost?: unknown };
					const w = v.waiting;
					const waiting = w?.count === 0 ? { count: 0 } : w && typeof w.count === 'number' && w.count > 0 && typeof w.since === 'string' ? { count: w.count, since: w.since } : null;
					const lost = typeof v.lost === 'number' && Number.isInteger(v.lost) && v.lost > 0 ? v.lost : 0;
					resolve(typeof v.port === 'number' && typeof v.token === 'string' ? { port: v.port, token: v.token, registered: v.registered === true, waiting, lost } : null);
				} catch {
					resolve(null);
				}
			});
			child.on('exit', () => resolve(null));
		});
		if (!hello) {
			child.kill();
			return false;
		}
		this.wasRegistered = hello.registered;
		this.waitingAtStart = hello.waiting;
		this.lostAtStart = hello.lost;
		this.base = `http://127.0.0.1:${hello.port}/app`;
		this.token = hello.token;
		void this.listen();
		return true;
	}

	stop(): void {
		this.stopping = true;
		this.events?.abort();
		// Closing its standard input ends the program
		this.child?.stdin?.end();
		this.child = null;
		this.base = '';
	}

	private async call(p: string, init: RequestInit = {}): Promise<Response> {
		if (!this.base) throw new Error('the fax printer is not running');
		return fetch(`${this.base}${p}`, {
			...init,
			headers: { Authorization: `Bearer ${this.token}`, ...(init.headers ?? {}) },
			signal: init.signal ?? AbortSignal.timeout(p === '/printer' && init.method === 'POST' ? 300_000 : 30_000)
		});
	}

	/** Follows the program's events until it ends. */
	private async listen(): Promise<void> {
		while (this.base && !this.stopping) {
			const ac = new AbortController();
			this.events = ac;
			try {
				const res = await this.call('/events', { signal: ac.signal });
				const reader = res.body!.getReader();
				let buf = '';
				for (;;) {
					const { value, done } = await reader.read();
					if (done) break;
					buf += Buffer.from(value).toString('utf8');
					let i: number;
					while ((i = buf.indexOf('\n\n')) >= 0) {
						const chunk = buf.slice(0, i);
						buf = buf.slice(i + 2);
						const data = chunk.split('\n').find((l) => l.startsWith('data: '));
						if (!data) continue;
						try {
							this.onEvent(JSON.parse(data.slice(6)) as PrinterEvent);
						} catch {
							/* not an event */
						}
					}
				}
			} catch {
				/* the program ended or restarts */
			}
			await new Promise((r) => setTimeout(r, 1000));
		}
	}

	async status(): Promise<PrinterStatus> {
		const res = await this.call('/printer');
		return (await res.json()) as PrinterStatus;
	}

	/**
	 * Puts the printer into the system (want) or takes it out; admin with the
	 * system's admin prompt; keep at a sign-out leaves a printer the account
	 * may not take out itself (an administrator added it).
	 */
	async apply(want: boolean, admin = false, keep = false): Promise<PrinterStatus> {
		const res = await this.call('/printer', { method: 'POST', body: JSON.stringify({ want, admin, keep }), headers: { 'Content-Type': 'application/json' } });
		return (await res.json()) as PrinterStatus;
	}

	async printouts(): Promise<PrintoutView[]> {
		const res = await this.call('/printouts');
		if (!res.ok) throw new Error(`Could not read the printouts: HTTP ${res.status}`);
		const pending = res.headers.get('X-NeoPBX-Pending');
		const list = await res.json();
		if (!Array.isArray(list) || !pending || !/^\d+$/.test(pending)) throw new Error('Invalid printer list');
		this.pending = Number(pending);
		return list as PrintoutView[];
	}

	async quit(action: 'pause' | 'resume' | 'discard'): Promise<{ pending: number; listed: number }> {
		const res = await this.call('/quit', { method: 'POST', body: JSON.stringify({ action }), headers: { 'Content-Type': 'application/json' } });
		if (!res.ok) throw new Error(`Could not pause the printer: HTTP ${res.status}`);
		const counts = (await res.json()) as { pending: number; listed: number };
		if (![counts.pending, counts.listed].every((count) => Number.isSafeInteger(count) && count >= 0)) throw new Error('Invalid printer counts');
		return counts;
	}

	async tiff(id: string): Promise<Buffer | null> {
		if (!/^[a-f0-9]{16}$/.test(id)) return null;
		const res = await this.call(`/printouts/${id}/fax.tif`);
		return res.ok ? Buffer.from(await res.arrayBuffer()) : null;
	}

	async drop(id: string): Promise<void> {
		if (/^[a-f0-9]{16}$/.test(id)) await this.call(`/printouts/${id}`, { method: 'DELETE' });
	}
}
