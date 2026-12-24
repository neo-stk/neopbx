import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { afterEach, describe, expect, it, vi } from 'vitest';

vi.mock('electron', () => ({ Notification: { isSupported: () => false } }));
const ran: string[][] = [];
let elevated = false;
let notInstalled = false;
let elsewhere = '';
vi.mock('../../src/fax/fax-printer-link.ts', async (original) => ({
	...(await original<typeof import('../../src/fax/fax-printer-link.ts')>()),
	runProgram: async (_program: string, args: string[]) => {
		ran.push(args);
		if (elevated && args[1] === 'on') return 'elevated';
		if (notInstalled && args[1] === 'on') return 'not-installed';
		if (elsewhere && args[1] === 'on') return { elsewhere };
		return true;
	}
}));
const { FaxService } = await import('../../src/fax/fax-service.ts');
const { PrinterLink } = await import('../../src/fax/fax-printer-link.ts');

afterEach(() => {
	vi.restoreAllMocks();
	ran.length = 0;
	elevated = false;
	notInstalled = false;
	elsewhere = '';
});

function service(signedIn: boolean, toPage = vi.fn(), background = () => true, keepsPort = false) {
	const dataDir = fs.mkdtempSync(path.join(os.tmpdir(), 'fax-background-'));
	return new FaxService({
		dataDir,
		program: path.join(dataDir, 'no-program'),
		programArgs: [],
		tr: () => ((k: string) => k) as never,
		systems: () => (signedIn ? [{ id: 'a', name: 'Fernhill IT', origin: 'http://127.0.0.1:1' }] : []),
		fetchFor: () => async (url) => Response.json({ success: true, data: url.endsWith('/auth/state')
			? { signed_in: signedIn } : { items: [{ id: '1', name: 'Office' }] } }),
		offline: () => false,
		showSystem: () => undefined,
		openSettings: () => undefined,
		addSystem: () => undefined,
		activeSystem: () => 'a',
		bringUp: vi.fn(),
		toPage,
		secret: { load: () => 'saved', save: vi.fn() },
		icon: () => ({}) as never,
		info: () => undefined,
		warn: () => undefined,
		settingOn: () => true,
		policyAllows: () => true,
		quiet: () => true,
		background,
		keepsPort
	});
}

describe('the printer at sign-in', () => {
	it('is started at sign-in by the app itself on Windows, with the paper and the icons alone', async () => {
		const entries: (string[] | null)[] = [];
		const app = service(true);
		const d = (app as unknown as { d: { startAtSignIn: (a: string[] | null) => void; programArgs: string[]; dataDir: string } }).d;
		d.startAtSignIn = (a) => entries.push(a);
		d.programArgs = ['--manage=false', '--media=letter', '--icons=/icons'];
		let attached = false;
		vi.spyOn(PrinterLink.prototype, 'attach').mockImplementation(async () => attached || !(attached = true));
		vi.spyOn(PrinterLink.prototype, 'apply').mockResolvedValue({ state: 'ready' });
		await app.refresh();
		expect(entries).toEqual([['run', '--background', '--dir', path.join(d.dataDir, 'fax-printer'), '--media=letter', '--icons=/icons']]);
	});

	it('keeps foreground printing and explains why an elevated app cannot start background printing', async () => {
		elevated = true;
		const app = service(true);
		vi.spyOn(PrinterLink.prototype, 'attach').mockResolvedValue(false);
		const start = vi.spyOn(PrinterLink.prototype, 'start').mockResolvedValue(true);
		vi.spyOn(PrinterLink.prototype, 'apply').mockResolvedValue({ state: 'ready' });
		await app.refresh();
		expect(start).toHaveBeenCalledOnce();
		expect(app.printerStatus().state).toBe('background-elevated');
		expect(ran.map((args) => args[1])).toEqual(['on']);
	});

	it('prints in the foreground without a sign-in entry while the Mac app runs from outside Applications', async () => {
		notInstalled = true;
		const app = service(true);
		vi.spyOn(PrinterLink.prototype, 'attach').mockResolvedValue(false);
		const start = vi.spyOn(PrinterLink.prototype, 'start').mockResolvedValue(true);
		vi.spyOn(PrinterLink.prototype, 'apply').mockResolvedValue({ state: 'ready' });
		await app.refresh();
		expect(start).toHaveBeenCalledOnce();
		expect(app.printerStatus().state).toBe('ready');
		// Neither turned off nor reported: the entry comes at a start from Applications
		expect(ran.map((args) => args[1])).toEqual(['on']);
	});

	it('resumes foreground printing if the pause answer was lost during a switch', async () => {
		const app = service(true);
		vi.spyOn(PrinterLink.prototype, 'running', 'get').mockReturnValue(true);
		vi.spyOn(PrinterLink.prototype, 'printouts').mockResolvedValue([]);
		vi.spyOn(PrinterLink.prototype, 'apply').mockResolvedValue({ state: 'ready' });
		const quit = vi.spyOn(PrinterLink.prototype, 'quit').mockRejectedValueOnce(new Error('timeout')).mockResolvedValue({ pending: 0, listed: 0 });
		const stop = vi.spyOn(PrinterLink.prototype, 'stopAndWait').mockResolvedValue();
		await app.settingsChanged();
		expect(quit.mock.calls).toEqual([['pause'], ['resume']]);
		expect(stop).not.toHaveBeenCalled();
	});

	it('keeps the foreground program if a print came in while enabling background printing', async () => {
		const app = service(true);
		vi.spyOn(PrinterLink.prototype, 'running', 'get').mockReturnValue(true);
		vi.spyOn(PrinterLink.prototype, 'printouts').mockResolvedValue([]);
		vi.spyOn(PrinterLink.prototype, 'apply').mockResolvedValue({ state: 'ready' });
		const quit = vi.spyOn(PrinterLink.prototype, 'quit').mockResolvedValue({ pending: 1, listed: 0 });
		const stop = vi.spyOn(PrinterLink.prototype, 'stopAndWait').mockResolvedValue();
		expect(await app.settingsChanged()).toMatchObject({ state: 'ready', background: false });
		expect(quit.mock.calls).toEqual([['pause'], ['resume']]);
		expect(stop).not.toHaveBeenCalled();
		expect(ran).toHaveLength(0);
	});

	it('says another program uses the port when the printer at sign-in runs and nothing there proves itself, and leaves it on', async () => {
		const app = service(true);
		vi.spyOn(PrinterLink.prototype, 'attach').mockResolvedValue(false);
		const start = vi.spyOn(PrinterLink.prototype, 'start').mockResolvedValue(true);
		const apply = vi.spyOn(PrinterLink.prototype, 'apply').mockResolvedValue({ state: 'ready' });
		await app.refresh();
		expect(app.printerStatus().state).toBe('port-taken');
		expect(ran.map((args) => args[1])).toEqual(['on']);
		expect(start).not.toHaveBeenCalled();
		expect(apply).not.toHaveBeenCalled();
	});

	it('says another program uses the port when the program at sign-in says so', async () => {
		const app = service(true);
		vi.spyOn(PrinterLink.prototype, 'attach').mockResolvedValue(true);
		vi.spyOn(PrinterLink.prototype, 'running', 'get').mockReturnValue(true);
		vi.spyOn(PrinterLink.prototype, 'background', 'get').mockReturnValue(true);
		vi.spyOn(PrinterLink.prototype, 'proven').mockResolvedValue(true);
		vi.spyOn(PrinterLink.prototype, 'apply').mockResolvedValue({ state: 'port-taken' });
		await app.refresh();
		expect(app.printerStatus().state).toBe('port-taken');
		expect(ran.map((args) => args[1])).not.toContain('off');
	});

	it('finds the program at sign-in again when the one it followed stopped proving itself', async () => {
		const app = service(true, vi.fn(), () => true, true);
		let attached = false;
		const attach = vi.spyOn(PrinterLink.prototype, 'attach').mockImplementation(async () => (attached = true));
		vi.spyOn(PrinterLink.prototype, 'running', 'get').mockImplementation(() => attached);
		vi.spyOn(PrinterLink.prototype, 'background', 'get').mockImplementation(() => attached);
		vi.spyOn(PrinterLink.prototype, 'proven').mockImplementation(async () => attached);
		vi.spyOn(PrinterLink.prototype, 'apply').mockResolvedValue({ state: 'ready' });
		vi.spyOn(PrinterLink.prototype, 'setMode').mockResolvedValue();
		await app.refresh();
		expect(attach).toHaveBeenCalledOnce();
		// The link let go of it (a restart with a new token, another program on its port)
		attached = false;
		(app as unknown as { onEvent(e: { type: 'ended' }): void }).onEvent({ type: 'ended' });
		await vi.waitFor(() => expect(attach).toHaveBeenCalledTimes(2));
		await vi.waitFor(() => expect(app.printerStatus().state).toBe('ready'));
		expect(ran.map((args) => args[1])).not.toContain('off');
	});

	it('with the setting off on Linux and macOS leaves the program at sign-in on its port', async () => {
		for (const keepsPort of [true, false]) {
			const app = service(true, vi.fn(), () => false, keepsPort);
			let attached = false;
			vi.spyOn(PrinterLink.prototype, 'attach').mockImplementation(async () => (attached = true));
			vi.spyOn(PrinterLink.prototype, 'running', 'get').mockImplementation(() => attached);
			vi.spyOn(PrinterLink.prototype, 'background', 'get').mockImplementation(() => attached);
			vi.spyOn(PrinterLink.prototype, 'proven').mockResolvedValue(true);
			const quit = vi.spyOn(PrinterLink.prototype, 'quitAgent').mockImplementation(async () => { attached = false; return true; });
			vi.spyOn(PrinterLink.prototype, 'start').mockResolvedValue(true);
			vi.spyOn(PrinterLink.prototype, 'apply').mockResolvedValue({ state: 'ready' });
			vi.spyOn(PrinterLink.prototype, 'setMode').mockResolvedValue();
			await app.refresh();
			expect.soft(quit, `keepsPort ${keepsPort}`).toHaveBeenCalledTimes(keepsPort ? 0 : 1);
			expect.soft(ran.map((args) => args[1]).includes('off'), `keepsPort ${keepsPort}`).toBe(!keepsPort);
			vi.restoreAllMocks();
			ran.length = 0;
		}
	});

	it('is not turned on by a start while signed out of every system, and is turned off', async () => {
		let running = false;
		vi.spyOn(PrinterLink.prototype, 'start').mockImplementation(async () => (running = true));
		vi.spyOn(PrinterLink.prototype, 'running', 'get').mockImplementation(() => running);
		vi.spyOn(PrinterLink.prototype, 'printouts').mockResolvedValue([]);
		await service(false).refresh();
		expect(ran.some((a) => a[0] === 'background' && a[1] === 'on')).toBe(false);
		expect(ran.some((a) => a[0] === 'background' && a[1] === 'off')).toBe(true);
	});

	it('offers pages held by the agent separately from a delayed CUPS delivery', async () => {
		const toPage = vi.fn();
		const app = service(true, toPage);
		const held = { id: 'one', name: 'one', pages: 1, bytes: 42, received_at: '2026-12-10T09:00:00Z', offer_only: false };
		const since = '2026-12-10T10:00:00Z';
		vi.spyOn(PrinterLink.prototype, 'printouts').mockResolvedValueOnce([]).mockResolvedValue([held]);
		vi.spyOn(PrinterLink.prototype, 'attach').mockImplementation(async function (this: InstanceType<typeof PrinterLink>) {
			this.held = [held];
			return true;
		});
		vi.spyOn(PrinterLink.prototype, 'waiting', 'get').mockReturnValue({ count: 1, since });
		vi.spyOn(PrinterLink.prototype, 'apply').mockResolvedValue({ state: 'ready' });
		await app.handoff.listen('a');
		await app.refresh();
		expect(toPage).toHaveBeenLastCalledWith('a', { open: null, waiting: 1, since: held.received_at });
		await app.handoff.changed([held, { ...held, id: 'two', offer_only: true, queued_at: since }]);
		expect(toPage).toHaveBeenLastCalledWith('a', { open: null, waiting: 2, since: held.received_at });
		expect(ran).toHaveLength(0);
	});

	it('leaves the agent holding a page alone when the setting changes', async () => {
		const app = service(true, vi.fn(), () => false);
		vi.spyOn(PrinterLink.prototype, 'running', 'get').mockReturnValue(true);
		vi.spyOn(PrinterLink.prototype, 'background', 'get').mockReturnValue(true);
		vi.spyOn(PrinterLink.prototype, 'apply').mockResolvedValue({ state: 'ready' });
		const stop = vi.spyOn(PrinterLink.prototype, 'stop');
		await app.handoff.changed([{ id: 'held', name: 'held', pages: 1, bytes: 42, received_at: '2026-12-10T09:00:00Z' }]);
		expect(await app.settingsChanged()).toMatchObject({ state: 'ready', background: true });
		expect(stop).not.toHaveBeenCalled();
		expect(ran).toHaveLength(0);
	});

	describe('on Linux and macOS, where the queue has a port (P145)', () => {
		it('runs the program at sign-in with the setting off too, and tells it that a print waits for the next start', async () => {
			const app = service(true, vi.fn(), () => false, true);
			let attached = false;
			vi.spyOn(PrinterLink.prototype, 'attach').mockImplementation(async () => attached);
			vi.spyOn(PrinterLink.prototype, 'running', 'get').mockImplementation(() => attached);
			vi.spyOn(PrinterLink.prototype, 'background', 'get').mockImplementation(() => attached);
			vi.spyOn(PrinterLink.prototype, 'printouts').mockResolvedValue([]);
			const start = vi.spyOn(PrinterLink.prototype, 'start').mockResolvedValue(true);
			vi.spyOn(PrinterLink.prototype, 'apply').mockResolvedValue({ state: 'ready' });
			const mode = vi.spyOn(PrinterLink.prototype, 'setMode').mockResolvedValue();
			ran.length = 0;
			// background on starts it: the next attach finds it
			const before = ran.length;
			vi.mocked(PrinterLink.prototype.attach).mockImplementation(async () => (attached = ran.length > before));
			await app.refresh();
			expect(ran.map((args) => args[1])).toEqual(['on']);
			expect(start).not.toHaveBeenCalled();
			expect(mode.mock.calls).toEqual([[false]]);
		});

		it('leaves the program at sign-in on its port when the queue stays for prints that wait at sign-out', async () => {
			const app = service(false, vi.fn(), () => true, true);
			vi.spyOn(PrinterLink.prototype, 'attach').mockResolvedValue(true);
			vi.spyOn(PrinterLink.prototype, 'running', 'get').mockReturnValue(true);
			vi.spyOn(PrinterLink.prototype, 'background', 'get').mockReturnValue(true);
			vi.spyOn(PrinterLink.prototype, 'registered', 'get').mockReturnValue(true);
			vi.spyOn(PrinterLink.prototype, 'printouts').mockResolvedValue([]);
			vi.spyOn(PrinterLink.prototype, 'apply').mockResolvedValue({ state: 'kept', name: 'NeoPBX Fax' });
			const quitAgent = vi.spyOn(PrinterLink.prototype, 'quitAgent').mockResolvedValue(true);
			await app.refresh();
			expect(app.printerStatus()).toEqual({ state: 'kept', name: 'NeoPBX Fax' });
			expect(quitAgent).not.toHaveBeenCalled();
			expect(ran.some((args) => args[1] === 'off')).toBe(false);
		});

		it('ends the program at sign-in once the queue is gone', async () => {
			const app = service(false, vi.fn(), () => true, true);
			vi.spyOn(PrinterLink.prototype, 'attach').mockResolvedValue(true);
			vi.spyOn(PrinterLink.prototype, 'running', 'get').mockReturnValue(true);
			vi.spyOn(PrinterLink.prototype, 'background', 'get').mockReturnValue(true);
			vi.spyOn(PrinterLink.prototype, 'registered', 'get').mockReturnValue(true);
			vi.spyOn(PrinterLink.prototype, 'printouts').mockResolvedValue([]);
			vi.spyOn(PrinterLink.prototype, 'apply').mockResolvedValue({ state: 'off' });
			const quitAgent = vi.spyOn(PrinterLink.prototype, 'quitAgent').mockResolvedValue(true);
			await app.refresh();
			expect(quitAgent).toHaveBeenCalledOnce();
			expect(ran.map((args) => args[1])).toEqual(['off']);
		});

		it('says which computer runs the printer when the folder roams with the account', async () => {
			elsewhere = 'frontdesk-02';
			const app = service(true, vi.fn(), () => true, true);
			vi.spyOn(PrinterLink.prototype, 'attach').mockResolvedValue(false);
			const start = vi.spyOn(PrinterLink.prototype, 'start').mockResolvedValue(true);
			await app.refresh();
			expect(app.printerStatus()).toEqual({ state: 'elsewhere', host: 'frontdesk-02' });
			expect(start).not.toHaveBeenCalled();
		});
	});
});
