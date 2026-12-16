import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { afterEach, expect, it, vi } from 'vitest';
import { faxStateText } from '../../src/fax/fax-view.ts';
import { PrinterLink, type PrinterStatus, type PrintoutView } from '../../src/fax/fax-printer-link.ts';
import { FaxService, type FaxDeps } from '../../src/fax/fax-service.ts';

vi.mock('electron', () => ({ Notification: { isSupported: () => false } }));

afterEach(() => {
	vi.restoreAllMocks();
	vi.useRealTimers();
});

const page = (id: string): PrintoutView => ({ id, name: id, pages: 1, bytes: 42, received_at: '2026-12-10T11:00:00Z' });

function fixture() {
	const state = { signedIn: false, offline: false, enabled: true, running: false };
	const pages: PrintoutView[] = [];
	const printer = PrinterLink.prototype;
	vi.spyOn(printer, 'running', 'get').mockImplementation(() => state.running);
	vi.spyOn(printer, 'registered', 'get').mockReturnValue(true);
	vi.spyOn(printer, 'start').mockImplementation(async () => (state.running = true));
	vi.spyOn(printer, 'stop').mockImplementation(() => { state.running = false; });
	vi.spyOn(printer, 'printouts').mockImplementation(async () => [...pages]);
	vi.spyOn(printer, 'tiff').mockResolvedValue(Buffer.from('page'));
	const apply = vi.spyOn(printer, 'apply').mockImplementation(async (want, _admin, keep): Promise<PrinterStatus> => {
		if (want) return { state: 'ready' };
		return keep ? { state: 'kept' } : { state: 'off', secret_changed: true };
	});
	const deps: FaxDeps = {
		dataDir: '', program: '', programArgs: [], tr: () => (key) => key,
		systems: () => [{ id: 'office', name: 'Fernhill IT', origin: 'https://example.test' }],
		fetchFor: () => async (url) => Response.json({ success: true, data: url.endsWith('/auth/state')
			? { signed_in: state.signedIn } : { items: [{ id: '1', name: 'Office' }] } }),
		offline: () => state.offline, settingOn: () => state.enabled, policyAllows: () => true,
		activeSystem: () => 'office', quiet: () => true, secret: { load: () => '', save: vi.fn() },
		showSystem: vi.fn(), openSettings: vi.fn(), addSystem: vi.fn(), icon: vi.fn(), info: vi.fn(), warn: vi.fn(), bringUp: vi.fn(), toPage: vi.fn()
	};
	const service = new FaxService(deps);
	return { state, pages, deps, service, apply };
}

it('brings up the active system on a printer wake without opening the sender', async () => {
	const { state, service, deps } = fixture();
	state.signedIn = true;
	await service.woken();
	expect(deps.bringUp).toHaveBeenCalledWith('office');
	expect(deps.toPage).not.toHaveBeenCalled();
});

it('asks at quit only about pages that would be lost with the app', async () => {
	const { state, service } = fixture();
	state.running = true;
	await service.handoff.changed([page('held')]);
	const quit = vi.spyOn(PrinterLink.prototype, 'quit').mockResolvedValue({ listed: 1, pending: 0 });
	const ask = vi.fn().mockResolvedValue(false);
	vi.spyOn(PrinterLink.prototype, 'background', 'get').mockReturnValue(true);
	expect(await service.confirmQuit(ask)).toBe(true);
	expect(quit).not.toHaveBeenCalled();
	expect(ask).not.toHaveBeenCalled();
});

it.each([false, true])('keeps the signed-out queue offline and removes it on switch-off (held page: %s)', async (held) => {
	const { state, pages, service, apply, deps } = fixture();
	if (held) {
		pages.push(page('held'));
		await service.handoff.changed(pages);
	}
	await service.refresh();
	expect(service.printerStatus().state).toBe('kept');
	expect(state.running).toBe(held);
	state.offline = true;
	await service.refresh();
	expect.soft(service.printerStatus().state).toBe('kept');
	expect.soft(apply).toHaveBeenCalledTimes(1);
	state.enabled = false;
	expect((await service.settingsChanged()).state).toBe('off');
	expect(apply).toHaveBeenLastCalledWith(false, true, false);
	expect(deps.secret.save).toHaveBeenCalledWith('');
	expect(service.handoff.total).toBe(held ? 1 : 0);
});

it('offers a late delivery alongside the page held across sign-out', async () => {
	vi.useFakeTimers();
	const { state, pages, service, apply, deps } = fixture();
	pages.push(page('held'));
	await service.handoff.changed(pages);
	await service.refresh();
	expect(service.printerStatus().state).toBe('kept');
	await service.handoff.listen('office');
	state.signedIn = true;
	const since = '2026-12-10T09:00:00Z';
	apply.mockResolvedValueOnce({ state: 'ready', waiting: { count: 1, since } });
	await service.refresh();
	vi.advanceTimersByTime(60_000);
	pages.push({ ...page('late'), offer_only: true, queued_at: since });
	await service.handoff.changed(pages);
	expect(deps.bringUp).not.toHaveBeenCalled();
	expect(deps.toPage).toHaveBeenLastCalledWith('office', { open: null, waiting: 2, since });
});

it.each(['stuck', 'stuck with page', 'unknown hello', 'kept then no-spooler', 'empty hello'])('uses the successful activation count after %s', async (transition) => {
	vi.useFakeTimers();
	const { state, pages, service, apply, deps } = fixture();
	const held = transition === 'stuck with page' || transition === 'kept then no-spooler';
	if (held) {
		pages.push(page('held'));
		await service.handoff.changed(pages);
	}
	await service.handoff.listen('office');
	if (transition.startsWith('stuck')) {
		apply.mockResolvedValueOnce({ state: 'stuck' });
		await service.refresh();
		expect(service.printerStatus().state).toBe('stuck');
	} else if (transition === 'kept then no-spooler') {
		await service.refresh();
		state.signedIn = true;
		apply.mockResolvedValueOnce({ state: 'no-spooler' });
		await service.refresh();
		expect(service.printerStatus().state).toBe('no-spooler');
	} else if (transition === 'empty hello') {
		vi.spyOn(PrinterLink.prototype, 'waiting', 'get').mockReturnValue({ count: 0 });
	}
	state.signedIn = true;
	const since = '2026-12-10T09:00:00Z';
	const offered = vi.spyOn(service as unknown as { offerWaiting: (waiting: unknown) => void }, 'offerWaiting');
	apply.mockResolvedValueOnce({ state: 'ready', waiting: { count: 1, since } });
	await service.refresh();
	expect(offered).toHaveBeenLastCalledWith({ count: 1, since });
	vi.advanceTimersByTime(46_000);
	pages.push({ ...page('late'), offer_only: true, queued_at: since });
	await service.handoff.changed(pages);
	expect(deps.bringUp).not.toHaveBeenCalled();
	expect(deps.toPage).toHaveBeenLastCalledWith('office', { open: null, waiting: held ? 2 : 1, since });
	pages.push(page('new'));
	await service.handoff.changed(pages);
	expect(deps.bringUp).toHaveBeenCalledExactlyOnceWith('office');
});

it('buffers an event during the first enable until the waiting count is installed', async () => {
	const { state, pages, service, apply, deps } = fixture();
	state.signedIn = true;
	await service.handoff.listen('office');
	vi.spyOn(PrinterLink.prototype, 'waiting', 'get').mockReturnValue({ count: 0 });
	const since = '2026-12-10T09:00:00Z';
	const reads = vi.mocked(PrinterLink.prototype.printouts).mockClear();
	let readsDuringEnable = -1;
	apply.mockImplementationOnce(async () => {
		pages.push({ ...page('late'), offer_only: true, queued_at: since });
		service['onEvent']({ type: 'printouts' });
		await new Promise((resolve) => setImmediate(resolve));
		readsDuringEnable = reads.mock.calls.length;
		return { state: 'ready', waiting: { count: 1, since } };
	});
	await service.refresh();
	expect(readsDuringEnable).toBe(0);
	await vi.waitFor(() => expect(deps.toPage).toHaveBeenLastCalledWith('office', { open: null, waiting: 1, since }));
	expect(deps.bringUp).not.toHaveBeenCalled();
});

it('serializes a buffered empty list and a delivery before sign-out', async () => {
	const { state, pages, service, apply, deps } = fixture();
	state.signedIn = true;
	await service.handoff.listen('office');
	let release!: (list: PrintoutView[]) => void;
	const first = new Promise<PrintoutView[]>((resolve) => { release = resolve; });
	const reads = vi.mocked(PrinterLink.prototype.printouts).mockClear().mockReturnValueOnce(first);
	apply.mockImplementationOnce(async () => {
		service['onEvent']({ type: 'printouts' });
		return { state: 'ready', waiting: { count: 0 } };
	});
	await service.refresh();
	await vi.waitFor(() => expect(reads).toHaveBeenCalledTimes(1));
	pages.push({ ...page('waiting'), offer_only: true });
	for (let index = 0; index < 5; index++) service['onEvent']({ type: 'printouts' });
	await new Promise((resolve) => setImmediate(resolve));
	expect.soft(reads).toHaveBeenCalledTimes(1);
	release([]);
	await new Promise((resolve) => setImmediate(resolve));
	expect.soft(reads).toHaveBeenCalledTimes(2);
	expect.soft(service.handoff.total).toBe(1);
	state.signedIn = false;
	await service.refresh();
	expect(service.printerStatus().state).toBe('kept');
	expect(state.running).toBe(true);
	expect(deps.toPage).toHaveBeenLastCalledWith('office', { open: null, waiting: 1, since: pages[0]!.received_at });
});

it('rechecks when a delivery arrives during the final empty read', async () => {
	const { state, pages, service, deps } = fixture();
	state.signedIn = true;
	await service.refresh();
	await service.handoff.listen('office');
	state.signedIn = false;
	const reads = vi.mocked(PrinterLink.prototype.printouts).mockClear().mockImplementationOnce(async () => {
		pages.push(page('last'));
		service['onEvent']({ type: 'printouts' });
		return [];
	});
	await service.refresh();
	expect(state.running).toBe(true);
	expect(reads).toHaveBeenCalledTimes(2);
	expect(service.handoff.total).toBe(1);
	expect(deps.bringUp).not.toHaveBeenCalled();
});

it.each(['kept', 'off', 'read error'])('confirms emptiness after pausing before stopping the helper: %s', async (mode) => {
	const { state, pages, service, deps } = fixture();
	state.signedIn = true;
	await service.refresh();
	await service.handoff.listen('office');
	state.signedIn = false;
	state.enabled = mode !== 'off';
	const reads = vi.mocked(PrinterLink.prototype.printouts).mockClear();
	if (mode === 'read error') reads.mockRejectedValueOnce(new Error('unavailable'));
	else pages.push(page('not notified yet'));
	await service.refresh();
	expect(state.running).toBe(true);
	expect(reads).toHaveBeenCalledTimes(1);
	expect(deps.bringUp).not.toHaveBeenCalled();
	if (mode !== 'read error') expect(service.handoff.total).toBe(1);
	pages.length = 0;
	await service.refresh();
	expect(state.running).toBe(false);
});

it.each([true, false])('keeps pending conversions until the last list after pausing (keep: %s)', async (keep) => {
	vi.useFakeTimers();
	const { state, pages, service, deps } = fixture();
	state.signedIn = true;
	await service.refresh();
	await service.handoff.listen('office');
	state.signedIn = false;
	state.enabled = keep;
	service['link'].pending = 1;
	await service.refresh();
	expect(state.running).toBe(true);
	state.offline = true;
	pages.push(page('converted'));
	service['link'].pending = 0;
	service['onEvent']({ type: 'printouts' });
	await vi.advanceTimersByTimeAsync(1000);
	expect(service.handoff.total).toBe(1);
	expect(deps.bringUp).not.toHaveBeenCalled();
	expect(state.running).toBe(true);
	pages.length = 0;
	service['onEvent']({ type: 'printouts' });
	await vi.advanceTimersByTimeAsync(1000);
	expect(state.running).toBe(false);
});

it.each([true, false])('retries failed list reads with backoff even offline (kept: %s)', async (kept) => {
	vi.useFakeTimers();
	const { state, pages, service } = fixture();
	state.signedIn = true;
	await service.refresh();
	const reads = vi.mocked(PrinterLink.prototype.printouts).mockClear()
		.mockRejectedValueOnce(new Error('503')).mockRejectedValueOnce(new Error('503'));
	if (kept) {
		state.signedIn = false;
		await service.refresh();
	} else {
		pages.push({ ...page('missed'), offer_only: true });
		service['onEvent']({ type: 'printouts' });
	}
	state.offline = true;
	await vi.advanceTimersByTimeAsync(100);
	expect(reads).toHaveBeenCalledTimes(1);
	expect(state.running).toBe(true);
	await vi.advanceTimersByTimeAsync(400);
	expect(reads).toHaveBeenCalledTimes(2);
	await vi.advanceTimersByTimeAsync(500);
	expect(reads).toHaveBeenCalledTimes(2);
	await vi.advanceTimersByTimeAsync(500);
	expect(reads).toHaveBeenCalledTimes(3);
	expect(state.running).toBe(!kept);
	expect(service.handoff.total).toBe(kept ? 0 : 1);
	expect(service.printerStatus().state).toBe(kept ? 'kept' : 'ready');
});

it('retries the first list read when the Fax tab starts listening offline', async () => {
	vi.useFakeTimers();
	const { state, pages, deps, service } = fixture();
	state.signedIn = true;
	await service.refresh();
	state.offline = true;
	pages.push({ ...page('waiting'), offer_only: true });
	const reads = vi.mocked(PrinterLink.prototype.printouts).mockClear().mockRejectedValueOnce(new Error('503'));
	await expect(service.handoff.listen('office')).rejects.toThrow('503');
	await vi.advanceTimersByTimeAsync(500);
	expect(reads).toHaveBeenCalledTimes(2);
	expect(deps.toPage).toHaveBeenCalledWith('office', expect.objectContaining({ waiting: 1, open: null }));
});

it('asks about listed and converting jobs from the paused program and resumes on cancel', async () => {
	const { state, service, apply } = fixture();
	state.signedIn = true;
	await service.refresh();
	const actions: string[] = [];
	service['link'].quit = async (action) => {
		actions.push(action);
		return { listed: 1, pending: 2 };
	};
	const ask = vi.fn().mockResolvedValueOnce(false).mockResolvedValueOnce(true);
	expect(await service.confirmQuit(ask)).toBe(false);
	expect(ask).toHaveBeenCalledWith(3);
	expect(actions).toEqual(['pause', 'resume']);
	expect(state.running).toBe(true);
	expect(await service.confirmQuit(ask)).toBe(true);
	expect(actions).toEqual(['pause', 'resume', 'pause', 'discard']);
	expect(apply).toHaveBeenCalledExactlyOnceWith(true, false);
});

// #1652: a printer program of another version (no quit route, 404) or one that does not answer
// leaves the count unknown: the app asks with that, and the person can quit or go back
it.each([
	['another version', 'Could not pause the printer: HTTP 404'],
	['no answer', 'fetch failed']
])('asks with an unknown count when the program cannot pause (%s)', async (_name, message) => {
	const { state, service } = fixture();
	state.signedIn = true;
	await service.refresh();
	const actions: string[] = [];
	service['link'].quit = async (action) => {
		actions.push(action);
		if (action === 'pause') throw new Error(message);
		return { listed: 0, pending: 0 };
	};
	const ask = vi.fn().mockResolvedValueOnce(false).mockResolvedValueOnce(true);
	expect(await service.confirmQuit(ask)).toBe(false);
	expect(ask).toHaveBeenLastCalledWith(null);
	expect(await service.confirmQuit(ask)).toBe(true);
	expect(ask).toHaveBeenLastCalledWith(null);
	expect(actions.filter((a) => a === 'discard')).toEqual([]);
});

it('quits without asking when a program of the same version says nothing waits', async () => {
	const { state, service } = fixture();
	state.signedIn = true;
	await service.refresh();
	service['link'].quit = async () => ({ listed: 0, pending: 0 });
	const ask = vi.fn();
	expect(await service.confirmQuit(ask)).toBe(true);
	expect(ask).not.toHaveBeenCalled();
});

it('stays not ready after Go back until the program acknowledges resume', async () => {
	vi.useFakeTimers();
	const { state, service } = fixture();
	state.signedIn = true;
	await service.refresh();
	const actions: string[] = [];
	service['link'].quit = async (action) => {
		actions.push(action);
		if (action === 'resume' && actions.length < 4) throw new Error('503');
		return { listed: 1, pending: 0 };
	};
	expect(await service.confirmQuit(async () => false)).toBe(false);
	expect.soft(service.printerStatus().state).not.toBe('ready');
	await service.refresh();
	await vi.advanceTimersByTimeAsync(499);
	expect(actions).toEqual(['pause', 'resume']);
	expect.soft(service.printerStatus().state).not.toBe('ready');
	await vi.advanceTimersByTimeAsync(1000);
	expect(actions).toEqual(['pause', 'resume', 'resume']);
	expect(service.printerStatus().state).not.toBe('ready');
	await vi.advanceTimersByTimeAsync(1);
	expect(service.printerStatus().state).toBe('ready');
	await vi.advanceTimersByTimeAsync(30_000);
	expect(actions).toEqual(['pause', 'resume', 'resume', 'resume']);
});

it('saves a replacement once, ignores unchanged replies and deletes only on confirmed removal', async () => {
	const { state, service, apply, deps } = fixture();
	state.signedIn = true;
	apply.mockResolvedValueOnce({ state: 'ready', secret_changed: true, secret: 'replacement' });
	await service.refresh();
	await service.refresh();
	state.signedIn = false;
	await service.refresh();
	expect(deps.secret.save).toHaveBeenCalledExactlyOnceWith('replacement');
	state.enabled = false;
	await service.settingsChanged();
	expect(deps.secret.save).toHaveBeenNthCalledWith(2, '');
});

it.each([true, false])('reports and retries a refused store update (saving: %s)', async (saving) => {
	const { state, service, apply, deps } = fixture();
	state.signedIn = true;
	state.enabled = saving;
	const value = saving ? 'fixture' : '';
	apply.mockResolvedValueOnce({ state: saving ? 'ready' : 'off', secret_changed: true, secret: value || undefined });
	vi.mocked(deps.secret.save).mockImplementationOnce(() => { throw new Error('store unavailable'); });
	expect((await service.settingsChanged()).state).toBe('storage-error');
	expect(deps.secret.save).toHaveBeenCalledWith(value);
	await service.refresh();
	expect(deps.secret.save).toHaveBeenNthCalledWith(2, value);
	expect(service.printerStatus().state).toBe(saving ? 'ready' : 'off');
});

it('shows a registration write failure instead of reporting the printer off', async () => {
	const { state, service, apply } = fixture();
	state.enabled = false;
	apply.mockResolvedValueOnce({ state: 'failed', message: 'registration_not_saved' });
	expect((await service.settingsChanged()).state).toBe('storage-error');
});

it('says once how many printouts were lost when the program before ended without a decision', async () => {
	const { state, service, deps } = fixture();
	vi.spyOn(PrinterLink.prototype, 'takeLost').mockReturnValueOnce(3).mockReturnValue(0);
	state.signedIn = true;
	await service.refresh();
	expect(deps.warn).toHaveBeenCalledWith('fax.printouts_lost', 'count=3');
	state.running = false;
	await service.refresh();
	expect(vi.mocked(deps.warn).mock.calls.filter(([event]) => event === 'fax.printouts_lost')).toHaveLength(1);
});

it('says once, ever, that an administrator finishes moving the Windows printer from before, and keeps the step in Settings', async () => {
	const dataDir = fs.mkdtempSync(path.join(os.tmpdir(), 'fax-move-'));
	const run = async () => {
		const { state, deps, apply } = fixture();
		state.signedIn = true;
		apply.mockImplementation(async (want) => (want ? { state: 'ready', name: 'NeoPBX Fax', move: true } : { state: 'off' }));
		const service = new FaxService({ ...deps, dataDir });
		const notify = vi.spyOn(service as unknown as { notify: (...a: unknown[]) => boolean }, 'notify').mockImplementation(() => shown);
		await service.installAsAdmin();
		// Not after the administrator's prompt was asked for: Settings has it then
		expect(notify).not.toHaveBeenCalled();
		await service.refresh();
		await service.refresh();
		return { service, notify };
	};
	// Where the system shows no notification, nothing is kept: it is said once one can be shown
	let shown = false;
	const none = await run();
	expect(none.notify.mock.calls.map((c) => c[1])).toEqual(['desktop.fax_state_move', 'desktop.fax_state_move']);
	vi.restoreAllMocks();
	shown = true;
	const first = await run();
	expect(first.service.printerStatus()).toEqual({ state: 'ready', name: 'NeoPBX Fax', background: false, move: true });
	expect(first.notify.mock.calls.map((c) => c[1])).toEqual(['desktop.fax_state_move']);
	// The next start: only Settings says it
	vi.restoreAllMocks();
	const next = await run();
	expect(next.service.printerStatus()).toEqual({ state: 'ready', name: 'NeoPBX Fax', background: false, move: true });
	expect(next.notify).not.toHaveBeenCalled();
});

it('says once that a printer others may print to needs setting up again, and again only after it was ready (P146b)', async () => {
	const dataDir = fs.mkdtempSync(path.join(os.tmpdir(), 'fax-again-'));
	let answer: PrinterStatus = { state: 'set-up-again', name: 'NeoPBX Fax' };
	const run = async () => {
		const { state, deps, apply } = fixture();
		state.signedIn = true;
		apply.mockImplementation(async (want) => (want ? answer : { state: 'off' }));
		const service = new FaxService({ ...deps, dataDir });
		const notify = vi.spyOn(service as unknown as { notify: (...a: unknown[]) => boolean }, 'notify').mockImplementation(() => true);
		await service.refresh();
		await service.refresh();
		return { service, notify };
	};
	const first = await run();
	expect(first.service.printerStatus()).toEqual({ state: 'set-up-again', name: 'NeoPBX Fax' });
	expect(first.notify.mock.calls.map((c) => c[1])).toEqual(['desktop.fax_state_set_up_again']);
	// The next start: only Settings says it
	vi.restoreAllMocks();
	expect((await run()).notify).not.toHaveBeenCalled();
	// Ready in between: when it comes back, it is said again
	vi.restoreAllMocks();
	answer = { state: 'ready', name: 'NeoPBX Fax' };
	await run();
	vi.restoreAllMocks();
	answer = { state: 'set-up-again', name: 'NeoPBX Fax' };
	expect((await run()).notify.mock.calls.map((c) => c[1])).toEqual(['desktop.fax_state_set_up_again']);
});

it("says a failed step in the person's words, never the step's own (P146b)", async () => {
	for (const [message, key] of [
		['name_taken', 'desktop.fax_state_name_taken'],
		['step', 'desktop.fax_state_failed'],
		['The RPC server is unavailable', 'desktop.fax_state_failed'],
		['profile_mismatch', 'desktop.fax_state_profile_mismatch']
	] as const) {
		const { state: s, service, apply } = fixture();
		s.signedIn = true;
		apply.mockImplementation(async (want) => (want ? { state: 'failed', message } : { state: 'off' }));
		await service.refresh();
		const said = faxStateText(service.printerStatus());
		expect(said).toEqual([key]);
	}
	expect(faxStateText({ state: 'set-up-again', name: 'NeoPBX Fax' })).toEqual(['desktop.fax_state_set_up_again']);
});

it("says that a print of another account was taken out of the account's queue, once each", () => {
	const { service } = fixture();
	const notify = vi.spyOn(service as unknown as { notify: (...a: unknown[]) => void }, 'notify').mockImplementation(() => undefined);
	(service as unknown as { onEvent: (e: { type: string; reason?: string }) => void }).onEvent({ type: 'refused', reason: 'foreign' });
	expect(notify.mock.calls.map((c) => c[1])).toEqual(['desktop.fax_refused_foreign']);
});

it('signs in again while the sign-out still waits, and sets the printer up once the sign-out is done', async () => {
	const { state, service, apply } = fixture();
	state.signedIn = true;
	await service.refresh();
	expect(service.printerStatus().state).toBe('ready');
	// The sign-out waits for the program, as it does while the program ends
	let done!: () => void;
	apply.mockImplementationOnce(async (_want, _admin, keep) => {
		await new Promise<void>((r) => (done = r));
		return keep ? { state: 'kept' } : { state: 'off' };
	});
	state.signedIn = false;
	const out = service.refresh();
	await vi.waitFor(() => expect(apply).toHaveBeenCalledTimes(2));
	state.signedIn = true;
	const back = service.refresh();
	done();
	await Promise.all([out, back]);
	expect(apply).toHaveBeenCalledTimes(3);
	expect(apply).toHaveBeenLastCalledWith(true, false);
	expect(service.printerStatus().state).toBe('ready');
});

it('looks once more for every call made while a look runs, keeping a removal as administrator', async () => {
	const { state, service, apply } = fixture();
	state.signedIn = true;
	let done!: () => void;
	apply.mockImplementationOnce(async () => {
		await new Promise<void>((r) => (done = r));
		return { state: 'ready' };
	});
	const first = service.refresh();
	await vi.waitFor(() => expect(apply).toHaveBeenCalledTimes(1));
	// Turned off in Settings meanwhile, and the timer's look on top
	state.enabled = false;
	const second = service.refresh(true);
	const third = service.refresh();
	done();
	await Promise.all([first, second, third]);
	expect(apply).toHaveBeenCalledTimes(2);
	expect(apply).toHaveBeenLastCalledWith(false, true, false);
	expect(service.printerStatus().state).toBe('off');
});

it('hands the wake from the printer at sign-in to the handoff, so the print that opened the app opens its sender', async () => {
	const { service } = fixture();
	const woken = vi.spyOn(service.handoff, 'woken');
	await service.woken();
	expect(woken).toHaveBeenCalledOnce();
});

// #1568: the waiting notification's words fit one printout or several, and with no phone system left it leads to adding one
it('says one waiting printout or several in the right words, and with no system left leads to adding one', async () => {
	const { state, service, deps } = fixture();
	state.signedIn = true;
	const notify = vi
		.spyOn(service as unknown as { notify: (title: string, body: string, onClick?: () => void) => boolean }, 'notify')
		.mockImplementation(() => true);
	const note = (count: number, systemId: string) =>
		(service as unknown as { noteWaiting: (count: number, systemId: string) => void }).noteWaiting(count, systemId);
	note(1, 'office');
	note(3, 'office');
	expect(notify.mock.calls.map((c) => c[1])).toEqual(['desktop.fax_printouts_open_one', 'desktop.fax_printouts_open_other']);
	notify.mockClear();
	deps.systems = () => [];
	note(2, '');
	expect(notify.mock.calls.map((c) => c[1])).toEqual(['desktop.fax_printouts_add_system_other']);
	notify.mock.calls[0]![2]!();
	expect(deps.addSystem).toHaveBeenCalledOnce();
	expect(deps.showSystem).not.toHaveBeenCalled();
});
