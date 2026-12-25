// @vitest-environment node
import { describe, expect, it, vi } from 'vitest';
import type { FaxPrintoutsBridge, FaxPrintoutsEvent } from '#lib/desktop/bridge.ts';
import { FaxPrintouts, printoutFile } from '#lib/fax/printouts.svelte.ts';

const tiff = new Uint8Array([73, 73, 42, 0, 8, 0, 0, 0]);

function fakeBridge() {
	let listener: ((e: FaxPrintoutsEvent) => void) | null = null;
	const bridge = {
		onFaxPrintouts: vi.fn((l: (e: FaxPrintoutsEvent) => void) => {
			listener = l;
			return () => (listener = null);
		}),
		takeFaxPrintout: vi.fn(async () => ({ id: 'p2', name: 'Delivery note', pages: 1, file: tiff })),
		faxPrintoutDone: vi.fn(),
		discardFaxPrintouts: vi.fn(async () => 2)
	} satisfies FaxPrintoutsBridge;
	return { bridge, send: (e: FaxPrintoutsEvent) => listener?.(e), listening: () => !!listener };
}

describe('printouts of the desktop app for the fax sender', () => {
	it("come only from the app's bridge: in a browser nothing listens", () => {
		const p = new FaxPrintouts(() => undefined);
		expect(p.start(null)()).toBeUndefined();
		expect(p.available).toBe(false);
		expect(new FaxPrintouts(() => undefined).start({} as FaxPrintoutsBridge)).toBeTypeOf('function');
	});

	it('a printout made now opens the sender with its pages as a TIFF file', async () => {
		const opened: File[][] = [];
		const p = new FaxPrintouts((files) => opened.push(files));
		const b = fakeBridge();
		const stop = p.start(b.bridge);
		b.send({ open: { id: 'p1', name: 'Invoice 1043', pages: 2, file: tiff }, waiting: 0, since: '' });
		expect(opened).toHaveLength(1);
		const f = opened[0]![0]!;
		expect(f.name).toBe('Invoice 1043.tif');
		expect(f.type).toBe('image/tiff');
		expect(new Uint8Array(await f.arrayBuffer())).toEqual(tiff);
		expect(p.held).toEqual(['p1']);
		stop();
		expect(b.listening()).toBe(false);
	});

	it('printouts that waited are said once and open only when asked (P93)', async () => {
		const opened: File[][] = [];
		const said: [number, string][] = [];
		const p = new FaxPrintouts(
			(files) => opened.push(files),
			(count, since) => said.push([count, since])
		);
		const b = fakeBridge();
		p.start(b.bridge);
		b.send({ open: null, waiting: 2, since: '2026-12-14T08:15:00.000Z' });
		b.send({ open: null, waiting: 2, since: '2026-12-14T08:15:00.000Z' });
		expect(opened).toEqual([]);
		expect(said).toEqual([[2, '2026-12-14T08:15:00.000Z']]);
		expect(p.waiting).toBe(2);
		await p.openWaiting();
		expect(b.bridge.takeFaxPrintout).toHaveBeenCalledOnce();
		expect(opened[0]![0]!.name).toBe('Delivery note.tif');
		expect(p.held).toEqual(['p2']);
		expect(p.waiting).toBe(1);
	});

	it('the sender lets the printouts go: sent with the fax, or closed', async () => {
		const opened: File[] = [];
		const p = new FaxPrintouts((files) => opened.push(...files));
		const b = fakeBridge();
		p.start(b.bridge);
		b.send({
			open: { id: 'p1', name: 'Invoice', pages: 2, file: tiff },
			waiting: 1,
			since: '2026-12-14T08:15:00.000Z'
		});
		const joined = (await p.take())!;
		expect(joined.name).toBe('Delivery note.tif');
		p.done(true, '41', [opened[0]!, joined]);
		expect(b.bridge.faxPrintoutDone).toHaveBeenLastCalledWith(['p1', 'p2'], { sent: true, faxId: '41' });
		expect(p.held).toEqual([]);
		b.send({ open: { id: 'p3', name: 'Invoice', pages: 1, file: tiff }, waiting: 0, since: '' });
		p.done(false);
		expect(b.bridge.faxPrintoutDone).toHaveBeenLastCalledWith(['p3'], { sent: false });
		p.done(false);
		expect(b.bridge.faxPrintoutDone).toHaveBeenCalledTimes(2);
	});

	it('listening again while the sender has the pages adds them no second time', async () => {
		const opened: File[][] = [];
		const p = new FaxPrintouts((files) => opened.push(files));
		const b = fakeBridge();
		const stop = p.start(b.bridge);
		b.send({ open: { id: 'p1', name: 'Invoice', pages: 2, file: tiff }, waiting: 1, since: '' });
		const joined = await p.take();
		stop();
		// The layout mounts again; the app hands it the printout its sender held
		p.start(b.bridge);
		b.send({ open: { id: 'p1', name: 'Invoice', pages: 2, file: tiff }, waiting: 0, since: '' });
		expect(opened).toHaveLength(1);
		expect(p.held).toEqual(['p1', 'p2']);
		p.done(true, '41', [...opened[0]!, joined!]);
		expect(b.bridge.faxPrintoutDone).toHaveBeenLastCalledWith(['p1', 'p2'], { sent: true, faxId: '41' });
	});

	it('a printout taken out of the fax before Send did not go out: only the ones in the fax go (#1568)', async () => {
		const opened: File[] = [];
		const p = new FaxPrintouts((files) => opened.push(...files));
		const b = fakeBridge();
		p.start(b.bridge);
		b.send({ open: { id: 'p1', name: 'Invoice', pages: 2, file: tiff }, waiting: 1, since: '' });
		await p.take();
		// The person removed the delivery note (p2) from the fax and sent the invoice alone
		p.done(true, '41', [opened[0]!]);
		expect(b.bridge.faxPrintoutDone).toHaveBeenLastCalledWith(['p1'], { sent: true, faxId: '41' });
		// Nothing of the printouts left in the fax: none went out, all wait again
		b.send({ open: { id: 'p3', name: 'Invoice', pages: 1, file: tiff }, waiting: 0, since: '' });
		p.done(true, '42', [new File(['other'], 'other.pdf')]);
		expect(b.bridge.faxPrintoutDone).toHaveBeenLastCalledWith(['p3'], { sent: false });
	});

	it('Discard lets the waiting printouts go through the app, and the row has nothing left to offer (#1549)', async () => {
		const p = new FaxPrintouts(() => undefined);
		const b = fakeBridge();
		p.start(b.bridge);
		b.send({ open: null, waiting: 2, since: '2026-12-14T08:15:00.000Z' });
		expect(await p.discard()).toBe(2);
		expect(b.bridge.discardFaxPrintouts).toHaveBeenCalledOnce();
		expect(p.waiting).toBe(0);
		expect(p.since).toBe('');
		// Without the app's bridge nothing goes
		expect(await new FaxPrintouts(() => undefined).discard()).toBe(0);
	});

	it("a printout's name never becomes a path", () => {
		const f = printoutFile({ id: 'p1', name: '../../etc/passwd', pages: 1, file: tiff });
		expect(f.name).not.toMatch(/[\\/]/);
		expect(printoutFile({ id: 'p1', name: '   ', pages: 1, file: tiff }).name).toBe('Printout.tif');
		expect(printoutFile({ id: 'p1', name: 'letter-2.pdf', pages: 1, file: tiff }).name).toBe('letter-2.tif');
		expect(printoutFile({ id: 'p1', name: 'Offer 1.2 for Hotel am See', pages: 1, file: tiff }).name).toBe(
			'Offer 1.2 for Hotel am See.tif'
		);
	});
});
