/**
 * The app's side of the printer program neopbx-fax-printer
 * (neopbx-server/faxprinter, docs/desktop-fax.md): starts it, reads the
 * port and the token of its channel from its first line of output, and
 * talks to it on the loopback address. The program ends when the app goes
 * (its standard input closes). Everything of the printer is the program's:
 * the IPP printer, the secret, the printer in the system, the printouts
 * and their pages. The app shows them and sends them.
 */

import { execFile, spawn, type ChildProcess } from 'node:child_process';
import crypto, { createHash } from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';

export interface PrinterStatus {
	pending?: number;
	state: 'ready' | 'missing' | 'needs-admin' | 'no-spooler' | 'off' | 'failed' | 'cancelled' | 'stuck' | 'kept' | 'port-taken' | 'set-up-again';
	name?: string;
	message?: string;
	/** A new secret for the printer's address ("" when it was dropped), to keep in the system's key store */
	secret?: string;
	secret_changed?: boolean;
	waiting?: Waiting;
	/** The program at sign-in: printouts the program before it held when it ended, until taken */
	lost?: number;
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
	/** ended: the program at sign-in no longer proves itself on its port; the app finds it again */
	type: 'printouts' | 'refused' | 'ended';
	/** foreign: a print of another account was taken out of the account's queue (Windows, P146) */
	reason?: 'unreadable' | 'too_many_pages' | 'full' | 'foreign';
	name?: string;
	max?: number;
}

/**
 * Asks the program at a port to prove it knows the channel's token
 * (/app/proof, HMAC of a fresh nonce) before anything is sent with it.
 */
export async function provesToken(port: number, token: string): Promise<boolean> {
	const nonce = crypto.randomBytes(16).toString('hex');
	try {
		const response = await fetch(`http://127.0.0.1:${port}/app/proof?nonce=${nonce}`, { signal: AbortSignal.timeout(3000), redirect: 'error' });
		if (!response.ok) return false;
		const answer = (await response.json()) as { proof?: unknown };
		const want = crypto.createHmac('sha256', token).update(`neopbx-fax-printer proof\n${nonce}`).digest('hex');
		return typeof answer.proof === 'string' && answer.proof.length === want.length && crypto.timingSafeEqual(Buffer.from(answer.proof), Buffer.from(want));
	} catch {
		return false;
	}
}

/**
 * Runs one of the program's commands (background on|off) and answers
 * whether it went well, or why not: elevated, not installed (macOS), or
 * another computer of the account runs the printer with this folder.
 */
export function runProgram(program: string, args: string[], secret?: string): Promise<boolean | 'elevated' | 'not-installed' | { elsewhere: string }> {
	return new Promise((resolve) => {
		let writeFailed = false;
		const child = execFile(program, args, { timeout: 75_000, windowsHide: true }, (err, stdout) => {
			if (err?.code === 6) {
				try {
					const v = JSON.parse(String(stdout).trim().split('\n')[0] ?? '') as { host?: unknown };
					if (typeof v.host === 'string' && v.host) return resolve({ elsewhere: v.host.slice(0, 253) });
				} catch {
					/* not the program's answer */
				}
				return resolve(false);
			}
			resolve(err?.code === 4 ? 'elevated' : err?.code === 5 ? 'not-installed' : !err && !writeFailed);
		});
		child.stdin?.on('error', () => { writeFailed = true; });
		child.stdin?.end(secret === undefined ? '' : `${JSON.stringify({ secret })}\n`);
	});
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
		return (!!this.child || this.attached) && !!this.base;
	}

	private attached = false;
	/** An event stream of the program at sign-in is open: the program answers on its port while it lasts */
	private streaming = false;
	get background(): boolean {
		return this.attached;
	}
	held: PrintoutView[] = [];

	/**
	 * Follows the program that runs from the account's sign-in (P94), found
	 * by agent.json in the printer's folder: its port, its channel's token
	 * and its build. Leaving it later leaves the program running.
	 */
	async attach(): Promise<boolean> {
		if (this.running) return true;
		let info: { port?: unknown; token?: unknown; version?: unknown };
		try {
			info = JSON.parse(fs.readFileSync(path.join(this.dir, 'agent.json'), 'utf8')) as typeof info;
		} catch {
			return false;
		}
		if (typeof info.port !== 'number' || !Number.isInteger(info.port) || info.port < 1 || info.port > 65535 || typeof info.token !== 'string' || !info.token) return false;
		// The token goes only to a program that proves it knows it: an agent.json left behind names a port
		// anything may listen on
		if (!(await provesToken(info.port, info.token))) return false;
		this.base = `http://127.0.0.1:${info.port}/app`;
		this.token = info.token;
		this.agentVersion = typeof info.version === 'string' ? info.version : '';
		try {
			const status = await this.status();
			this.waitingAtStart = status.waiting ?? null;
			// The program at sign-in keeps the count of printouts lost before it until the app takes it
			this.lostAtStart = typeof status.lost === 'number' && Number.isInteger(status.lost) && status.lost > 0 ? status.lost : 0;
			this.held = await this.printouts();
		} catch {
			this.base = '';
			return false;
		}
		this.attached = true;
		this.stopping = false;
		this.wasRegistered = true;
		this.events = null;
		this.streaming = false;
		return true;
	}

	/**
	 * Whether the program at sign-in this link follows still answers on its
	 * port (P149): true while its event stream is open, else after a fresh
	 * proof. Otherwise the link lets go of it without a word sent to the
	 * port, and the app finds the program again (agent.json).
	 */
	async proven(): Promise<boolean> {
		if (!this.attached) return this.running;
		if (this.streaming) return true;
		if (this.base && (await provesToken(Number(new URL(this.base).port), this.token))) return true;
		this.letGo();
		return false;
	}

	/** Lets go of the program at sign-in that no longer proves itself: nothing of it is used. */
	private letGo(): void {
		if (!this.attached) return;
		this.log('fax.agent_gone');
		this.attached = false;
		this.streaming = false;
		this.base = '';
		this.held = [];
		this.events?.abort();
		this.events = null;
	}

	/** Whether a print opens the app (P94's setting), or waits in the program at sign-in for the next start. */
	async setMode(openApp: boolean): Promise<void> {
		if (!this.attached) return;
		const res = await this.call('/agent/mode', { method: 'POST', body: JSON.stringify({ open_app: openApp }), headers: { 'Content-Type': 'application/json' } });
		if (!res.ok) throw new Error(`the mode was not set: HTTP ${res.status}`);
	}

	/** The build of the program at sign-in this link follows. */
	agentVersion = '';

	/** Ends the program at sign-in (to run another build of it). */
	async quitAgent(): Promise<boolean> {
		if (!this.attached) return true;
		const response = await this.call('/agent/quit', { method: 'POST' });
		if (response.status === 409) {
			this.held = await this.printouts();
			return false;
		}
		if (!response.ok) throw new Error('fax.background_stop_failed');
		this.stop();
		for (let attempt = 0; attempt < 100; attempt++) {
			if (!fs.existsSync(path.join(this.dir, 'agent.json'))) return true;
			await new Promise((resolve) => setTimeout(resolve, 50));
		}
		throw new Error('fax.background_stop_failed');
	}

	async stopAndWait(): Promise<void> {
		const child = this.child;
		this.stop();
		if (!child || child.exitCode !== null || child.signalCode !== null) return;
		await new Promise<void>((resolve, reject) => {
			const timer = setTimeout(() => reject(new Error('fax.background_stop_failed')), 5000);
			child.once('exit', () => {
				clearTimeout(timer);
				resolve();
			});
		});
	}

	/** What waited in the system's print queue for the printer when the program started. */
	/** How many printouts the program before this one held when it ended, once: 0 after the first read. */
	takeLost(): number {
		const lost = this.lostAtStart;
		this.lostAtStart = 0;
		// The program at sign-in says it until the app has taken it
		if (lost > 0 && this.attached) void this.call('/lost', { method: 'POST' }).catch(() => undefined);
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
		// A program that cannot run ends here, with no 'exit'
		child.on('error', (err) => {
			this.log('fax.program_failed', (err as NodeJS.ErrnoException).code);
			if (child.pid === undefined && this.child === child) this.child = null;
		});
		child.stdin?.on('error', () => undefined);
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
			child.on('error', () => resolve(null));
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
		this.attached = false;
		this.streaming = false;
		this.held = [];
		this.agentVersion = '';
		this.events?.abort();
		// Closing its standard input ends the program
		this.child?.stdin?.end();
		this.child = null;
		this.base = '';
	}

	private async call(p: string, init: RequestInit = {}): Promise<Response> {
		if (!this.base) throw new Error('the fax printer is not running');
		// The program at sign-in proves itself before every use while no event stream of it is open: it may
		// have ended, and another program may answer on its port (P149)
		if (this.attached && !this.streaming && !(await this.proven())) {
			this.onEvent({ type: 'ended' });
			throw new Error('the fax printer is not running');
		}
		return fetch(`${this.base}${p}`, {
			...init,
			redirect: 'error',
			headers: { Authorization: `Bearer ${this.token}`, ...(init.headers ?? {}) },
			signal: init.signal ?? AbortSignal.timeout(p === '/printer' && init.method === 'POST' ? 300_000 : 30_000)
		});
	}

	/** Follows the program's events until it ends. */
	private async listen(): Promise<void> {
		while (this.base && !this.stopping) {
			// The program at sign-in proves itself before the first request and before each reconnect: once it
			// ended, another program may answer on its port, and nothing is asked of or taken from that one
			if (this.attached && !(await this.proven())) {
				this.onEvent({ type: 'ended' });
				return;
			}
			const ac = new AbortController();
			this.events = ac;
			try {
				const res = await this.call('/events', { signal: ac.signal });
				if (!res.ok || !res.body) throw new Error(`HTTP ${res.status}`);
				const reader = res.body.getReader();
				if (this.attached) this.streaming = true;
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
			// Unproven from here on: nothing is read from the port until it proves itself again
			this.streaming = false;
			if (ac.signal.aborted) return;
			await new Promise((r) => setTimeout(r, 1000));
			if (ac.signal.aborted) return;
		}
	}

	async status(): Promise<PrinterStatus> {
		const res = await this.call('/printer');
		if (!res.ok) throw new Error('the printer did not answer');
		return (await res.json()) as PrinterStatus;
	}

	/**
	 * Puts the printer into the system (want) or takes it out; admin with the
	 * system's admin prompt; keep at a sign-out leaves a printer the account
	 * may not take out itself (an administrator added it).
	 */
	async apply(want: boolean, admin = false, keep = false): Promise<PrinterStatus> {
		const res = await this.call('/printer', { method: 'POST', body: JSON.stringify({ want, admin, keep }), headers: { 'Content-Type': 'application/json' } });
		const status = (await res.json()) as PrinterStatus;
		if (this.attached && !this.events && want && status.state === 'ready') void this.listen();
		return status;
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

/** The build of a printer program file, as the program names its own (sha256, 16 hex digits). */
export function programVersion(file: string): string {
	try {
		return createHash('sha256').update(fs.readFileSync(file)).digest('hex').slice(0, 16);
	} catch {
		return '';
	}
}
