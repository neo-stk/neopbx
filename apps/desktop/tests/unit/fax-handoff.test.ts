import { describe, expect, it } from 'vitest';
import { readFaxPrintoutsEvent } from '../../src/bridge.ts';
import {
	BACKLOG_MS,
	BACKLOG_NEXT_MS,
	PrintoutHandoff,
	readPrintoutDone,
	WOKEN_MS,
	type PrintoutsEvent
} from '../../src/fax/fax-handoff.ts';
import type { PrintoutView } from '../../src/fax/fax-printer-link.ts';

function printout(id: string, pages = 2, at = '2026-12-14T09:00:00.000Z'): PrintoutView {
	return { id, name: `Invoice ${id}`, pages, bytes: 1000, received_at: at };
}

function setup(first = 'sys-a') {
	let active = first;
	let list: PrintoutView[] = [];
	const clock = { now: 1_000_000 };
	const dropped: string[] = [];
	const told: { count: number; systemId: string }[] = [];
	const totals: number[] = [];
	const unreadable = new Set<string>();
	let reported = 0;
	const shown: string[] = [];
	const events: { systemId: string; e: PrintoutsEvent }[] = [];
	const sent: { systemId: string; faxId: string; pages: number }[] = [];
	const h = new PrintoutHandoff({
		printouts: async () => list,
		tiff: async (id) => (unreadable.has(id) ? Buffer.alloc(0) : Buffer.from(`II*\0${id}`)),
		drop: async (id) => {
			dropped.push(id);
			list = list.filter((p) => p.id !== id);
		},
		activeSystem: () => active,
		bringUp: (id) => shown.push(id),
		toPage: (systemId, e) => events.push({ systemId, e }),
		sent: (systemId, faxId, n) => sent.push({ systemId, faxId, pages: n }),
		waiting: (count, systemId) => told.push({ count, systemId }),
		unreadable: () => reported++,
		total: (n) => totals.push(n),
		now: () => clock.now
	});
	// One or more printouts in one change of the printer's list
	const print = async (...p: PrintoutView[]) => {
		list = [...list, ...p];
		await h.changed(list);
	};
	return {
		h,
		print,
		clock,
		told,
		totals,
		unreadable,
		reported: () => reported,
		list: () => list,
		dropped,
		shown,
		events,
		sent,
		opened: () => events.filter((x) => x.e.open).map((x) => x.e.open!.id),
		show: (systemId: string) => {
			active = systemId;
		}
	};
}

describe("a printout for the web caller's fax sender", () => {
	it("says a printout waits for the system whose sender holds printouts, not the one on screen (#1568)", async () => {
		const t = setup('sys-a');
		await t.h.listen('sys-a');
		await t.print(printout('a1'));
		expect(t.opened()).toEqual(['a1']);
		// System B on screen while A's sender holds a1: only A's page takes the next one
		t.show('sys-b');
		await t.h.listen('sys-b');
		await t.print(printout('a2'));
		expect(t.told.at(-1)).toEqual({ count: 1, systemId: 'sys-a' });
	});

	it('uses each CUPS marker despite a stale count and preserves the delayed job time', async () => {
		const fixture = setup();
		const since = '2026-12-14T08:15:00Z';
		fixture.h.programStarted({ count: 1, since });
		await fixture.h.listen('sys-a');
		await fixture.print({ ...printout('overtook'), offer_only: false });
		expect(fixture.opened()).toEqual(['overtook']);
		fixture.clock.now += BACKLOG_MS + 1_000;
		const delayed = { ...printout('delayed'), offer_only: true, queued_at: since };
		await fixture.print(delayed);
		expect(fixture.events.at(-1)?.e).toEqual({ open: null, waiting: 1, since });
		await fixture.h.done('sys-a', ['overtook'], true, '42');
		expect(fixture.opened()).toEqual(['overtook']);
	});

	it('offers a delayed printout even when another waiting job arrived first', async () => {
		const fixture = setup();
		fixture.h.programStarted({ count: 1, since: '2026-12-14T08:15:00Z' });
		await fixture.h.listen('sys-a');
		await fixture.print({ ...printout('overtook'), offer_only: true });
		fixture.clock.now += BACKLOG_MS + 1_000;
		const delayed = { ...printout('delayed'), offer_only: true };
		await fixture.print(delayed);
		expect(fixture.opened()).toEqual([]);
		await fixture.print(printout('new'));
		expect(fixture.opened()).toEqual(['new']);
	});

	it('offers known waiting jobs even after a slow retry, then opens a new printout', async () => {
		const fixture = setup();
		const since = '2026-12-14T08:15:00Z';
		fixture.h.programStarted({ count: 2, since });
		await fixture.h.listen('sys-a');
		fixture.clock.now += BACKLOG_MS + 1_000;
		await fixture.print({ ...printout('first'), offer_only: true, queued_at: since });
		fixture.clock.now += BACKLOG_MS + 1_000;
		await fixture.print({ ...printout('second'), offer_only: true });
		expect(fixture.opened()).toEqual([]);
		expect(fixture.events.at(-1)?.e).toEqual({ open: null, waiting: 2, since });
		await fixture.print(printout('new'));
		expect(fixture.opened()).toEqual(['new']);
	});

	it('opens a new printout immediately when the queue was known empty', async () => {
		const fixture = setup();
		fixture.h.programStarted({ count: 0 });
		await fixture.h.listen('sys-a');
		await fixture.print(printout('new'));
		expect(fixture.opened()).toEqual(['new']);
	});

	it('made while the page listens: the sender opens with its pages, the window comes up from the tray', async () => {
		const t = setup();
		expect(await t.h.listen('sys-a')).toEqual({ open: null, waiting: 0, since: '' });
		await t.print(printout('p1', 3));
		expect(t.shown).toEqual(['sys-a']);
		const e = t.events.at(-1)!.e;
		expect(e.open).toMatchObject({ id: 'p1', name: 'Invoice p1', pages: 3 });
		expect(Buffer.from(e.open!.file).toString()).toBe('II*\0p1');
		expect(e.waiting).toBe(0);
	});

	it('made while no page listens: it waits, is offered with how many and since when, and never opens by itself (P93)', async () => {
		const t = setup();
		await t.print(printout('p1', 1, '2026-12-14T08:15:00.000Z'));
		await t.print(printout('p2', 1, '2026-12-14T08:40:00.000Z'));
		expect(t.events).toEqual([]);
		expect(t.shown).toEqual([]);
		// The person signs in: the page hears what waits, and nothing opens
		expect(await t.h.listen('sys-a')).toEqual({ open: null, waiting: 2, since: '2026-12-14T08:15:00.000Z' });
		expect(t.shown).toEqual([]);
		// Only when asked: the oldest first
		expect((await t.h.take('sys-a'))?.id).toBe('p1');
		expect(t.dropped).toEqual([]);
	});

	it('the print that opened the app opens the sender once the page listens; older ones and later ones are offered (P149)', async () => {
		const t = setup();
		await t.print({ ...printout('old', 1, '2026-12-14T08:00:00.000Z'), offer_only: true });
		t.h.woken();
		t.clock.now += 5_000;
		await t.print({ ...printout('p1', 1), offer_only: false });
		await t.print({ ...printout('p2', 1), offer_only: false });
		expect(t.events).toEqual([]);
		const heard = await t.h.listen('sys-a');
		expect(heard.open?.id).toBe('p1');
		expect(heard.waiting).toBe(2);
		expect(t.shown).toEqual(['sys-a']);
	});

	it('the print that opened the app is only offered when the page listens minutes later, or on another system', async () => {
		for (const late of [true, false]) {
			const t = setup(late ? 'sys-a' : 'sys-b');
			t.h.woken();
			await t.print({ ...printout('p1', 1), offer_only: false });
			if (late) t.clock.now += WOKEN_MS + 1;
			expect((await t.h.listen('sys-a')).open).toBeNull();
			expect(t.shown).toEqual([]);
		}
	});

	it('printed while the app was closed: the print system hands them over once the program runs, and they are offered, not opened', async () => {
		const t = setup();
		t.h.programStarted();
		await t.h.listen('sys-a');
		// CUPS retries the first job a while after the start; the next follows it
		t.clock.now += BACKLOG_MS - 5_000;
		await t.print(printout('p1', 1, '2026-12-14T08:15:00.000Z'));
		t.clock.now += BACKLOG_NEXT_MS - 1_000;
		await t.print(printout('p2', 1, '2026-12-14T08:15:20.000Z'));
		expect(t.opened()).toEqual([]);
		expect(t.shown).toEqual([]);
		expect(t.events.at(-1)!.e).toEqual({ open: null, waiting: 2, since: '2026-12-14T08:15:00.000Z' });
		// Printed now, once the print system is through: it opens
		t.clock.now += BACKLOG_NEXT_MS + 1;
		await t.print(printout('p3'));
		expect(t.opened()).toEqual(['p3']);
		expect(t.shown).toEqual(['sys-a']);
	});

	it('a second printout while the sender holds one waits, and joins the same fax when asked', async () => {
		const t = setup();
		await t.h.listen('sys-a');
		await t.print(printout('p1'));
		await t.print(printout('p2', 4));
		expect(t.opened()).toEqual(['p1']);
		expect(t.events.at(-1)!.e).toMatchObject({ open: null, waiting: 1 });
		expect(await t.h.take('sys-a')).toMatchObject({ id: 'p2', pages: 4 });
		expect(await t.h.take('sys-a')).toBeNull();
		expect(await t.h.take('sys-b')).toBeNull();
	});

	it('sent: the printouts go, the fax is followed with all its pages, and one printed meanwhile comes next', async () => {
		const t = setup();
		await t.h.listen('sys-a');
		await t.print(printout('p1', 2));
		await t.print(printout('p2', 4));
		await t.h.take('sys-a');
		await t.print(printout('p3', 1));
		expect(await t.h.done('sys-a', ['p1', 'p2'], true, '41')).toBe(true);
		expect(t.dropped).toEqual(['p1', 'p2']);
		expect(t.sent).toEqual([{ systemId: 'sys-a', faxId: '41', pages: 6 }]);
		expect(t.opened()).toEqual(['p1', 'p3']);
	});

	it('closed without Send: the printouts are not lost, they wait again and are offered with the ones from before (#1549)', async () => {
		const t = setup();
		await t.print(printout('old', 1, '2026-12-14T07:00:00.000Z'));
		await t.h.listen('sys-a');
		await t.print(printout('p1'));
		await t.h.take('sys-a');
		expect(t.opened()).toEqual(['p1']);
		const told = t.told.length;
		expect(await t.h.done('sys-a', ['p1', 'old'], false, '')).toBe(true);
		expect(t.dropped).toEqual([]);
		expect(t.sent).toEqual([]);
		expect(t.opened()).toEqual(['p1']);
		expect(t.events.at(-1)!.e).toEqual({ open: null, waiting: 2, since: '2026-12-14T07:00:00.000Z' });
		// The person closed it themselves: no notice outside the page for that
		expect(t.told.length).toBe(told);
		// Open again: the oldest first
		expect((await t.h.take('sys-a'))?.id).toBe('old');
	});

	it("Discard on the waiting row lets the waiting printouts go, not the sender's, and only for the page on screen", async () => {
		const t = setup();
		await t.h.listen('sys-a');
		await t.h.listen('sys-b');
		await t.print(printout('p1'));
		await t.print(printout('p2'));
		await t.print(printout('p3'));
		expect(await t.h.discard('sys-b')).toBe(0);
		expect(t.dropped).toEqual([]);
		expect(await t.h.discard('sys-a')).toBe(2);
		expect(t.dropped).toEqual(['p2', 'p3']);
		expect(t.list().map((p) => p.id)).toEqual(['p1']);
		expect(t.events.at(-1)!.e).toEqual({ open: null, waiting: 0, since: '' });
	});

	it('another system, or printouts it does not hold, change nothing', async () => {
		const t = setup();
		await t.h.listen('sys-a');
		await t.print(printout('p1'));
		await t.print(printout('p2'));
		expect(await t.h.done('sys-b', ['p1'], true, '41')).toBe(false);
		expect(await t.h.done('sys-a', ['p2'], true, '41')).toBe(false);
		expect(t.dropped).toEqual([]);
	});

	it('a page that loads again gets the printout its sender held', async () => {
		const t = setup();
		await t.h.listen('sys-a');
		await t.print(printout('p1'));
		t.h.unlisten('sys-a');
		expect((await t.h.listen('sys-a')).open?.id).toBe('p1');
	});

	it('a system in the background takes nothing, though its page listens', async () => {
		const t = setup('sys-a');
		await t.h.listen('sys-a');
		await t.h.listen('sys-b');
		await t.print(printout('old'));
		t.h.unlisten('sys-a');
		await t.h.done('sys-a', ['old'], false, '');
		await t.print(printout('p1'));
		expect(await t.h.take('sys-b')).toBeNull();
		expect(t.events.filter((x) => x.systemId === 'sys-b')).toEqual([]);
		// The system on screen still can
		await t.h.listen('sys-a');
		// Closing let 'old' wait again; the oldest comes first
		expect((await t.h.take('sys-a'))?.id).toBe('old');
	});

	it('a page that loads again gets the first printout it held; one joined to it is not let go unseen', async () => {
		const t = setup();
		await t.h.listen('sys-a');
		await t.print(printout('p1', 2));
		await t.print(printout('p2', 3));
		await t.h.take('sys-a');
		// The page loads again: its sender gets p1's pages, not p2's
		t.h.unlisten('sys-a');
		expect((await t.h.listen('sys-a')).open?.id).toBe('p1');
		expect(await t.h.done('sys-a', ['p1'], true, '41')).toBe(true);
		expect(t.dropped).toEqual(['p1']);
		expect(t.sent).toEqual([{ systemId: 'sys-a', faxId: '41', pages: 2 }]);
		expect(t.events.at(-1)!.e).toMatchObject({ open: null, waiting: 1 });
		expect((await t.h.take('sys-a'))?.id).toBe('p2');
	});

	it('a page that does not listen gets nothing, also when asked', async () => {
		const t = setup();
		await t.print(printout('p1'));
		expect(await t.h.take('sys-a')).toBeNull();
		expect(t.events).toEqual([]);
	});
});

describe('a printout that is not opened is never silent', () => {
	it('with no page listening: one notice per burst, with the system on screen, and again after all went', async () => {
		const t = setup();
		await t.print(printout('p1'));
		await t.print(printout('p2'));
		expect(t.told).toEqual([{ count: 1, systemId: 'sys-a' }]);
		expect(t.totals.at(-1)).toBe(2);
		// All gone: the next one is a new burst
		await t.h.listen('sys-a');
		expect(await t.h.discard('sys-a')).toBe(2);
		await t.print(printout('p3'));
		expect(t.events.at(-1)!.e.open?.id).toBe('p3');
		t.h.unlisten('sys-a');
		await t.print(printout('p4'));
		expect(t.told).toEqual([
			{ count: 1, systemId: 'sys-a' },
			{ count: 1, systemId: 'sys-a' }
		]);
	});

	it('printed while the app was closed: offered, and said outside the page', async () => {
		const t = setup();
		t.h.programStarted();
		await t.h.listen('sys-a');
		await t.print(printout('p1'));
		expect(t.opened()).toEqual([]);
		expect(t.told).toEqual([{ count: 1, systemId: 'sys-a' }]);
	});

	it('a printout opened at once is no news: nothing is said outside the page', async () => {
		const t = setup();
		await t.h.listen('sys-a');
		await t.print(printout('p1'));
		expect(t.opened()).toEqual(['p1']);
		expect(t.told).toEqual([]);
	});
});

describe('a printout whose pages cannot be read', () => {
	it('is reported and let go, and the next one opens instead of waiting behind it', async () => {
		const t = setup();
		await t.h.listen('sys-a');
		t.unreadable.add('bad');
		await t.print(printout('bad'));
		expect(t.reported()).toBe(1);
		expect(t.dropped).toEqual(['bad']);
		expect(t.opened()).toEqual([]);
		await t.print(printout('p2'));
		expect(t.opened()).toEqual(['p2']);
	});

	it('two that come at once, the first unreadable: the second opens', async () => {
		const t = setup();
		await t.h.listen('sys-a');
		t.unreadable.add('bad');
		await t.print(printout('bad'), printout('p2'));
		expect(t.reported()).toBe(1);
		expect(t.opened()).toEqual(['p2']);
		expect(t.told).toEqual([]);
	});

	it('asked for with Open: reported, let go, and nothing is handed', async () => {
		const t = setup();
		await t.print(printout('bad'));
		await t.h.listen('sys-a');
		t.unreadable.add('bad');
		expect(await t.h.take('sys-a')).toBeNull();
		expect(t.reported()).toBe(1);
		expect(t.list()).toEqual([]);
		// The page's waiting row no longer counts it
		expect(t.events.at(-1)).toEqual({ systemId: 'sys-a', e: { open: null, waiting: 0, since: '' } });
		await t.print(printout('p2'));
		expect(t.opened()).toEqual(['p2']);
	});
});

describe("the bridge's values", () => {
	it('faxPrintoutDone takes printout ids and a result, nothing else', () => {
		expect(readPrintoutDone(['p1', 'p2'], { sent: true, faxId: '41' })).toEqual({
			ids: ['p1', 'p2'],
			sent: true,
			faxId: '41'
		});
		expect(readPrintoutDone(['p1'], { sent: false })).toEqual({ ids: ['p1'], sent: false, faxId: '' });
		expect(readPrintoutDone([], { sent: true })).toBeNull();
		expect(readPrintoutDone(['../x'], { sent: true })).toBeNull();
		expect(readPrintoutDone(['p1'], { sent: 'yes' })).toBeNull();
		expect(readPrintoutDone('p1', { sent: true })).toBeNull();
		expect(readPrintoutDone(['p1'], { sent: true, faxId: '4a' })?.faxId).toBe('');
	});

	it('what reaches the page is checked first', () => {
		const file = new Uint8Array([73, 73, 42, 0]);
		const open = { id: 'p1', name: 'Invoice', pages: 2, file };
		expect(readFaxPrintoutsEvent({ open, waiting: 0, since: '' })).toMatchObject({ open: { id: 'p1' } });
		expect(
			readFaxPrintoutsEvent({ open: null, waiting: 2, since: '2026-12-14T08:15:00.000Z' })
		).toMatchObject({ waiting: 2 });
		expect(readFaxPrintoutsEvent({ open: { ...open, pages: 0 }, waiting: 0, since: '' })).toBeNull();
		expect(
			readFaxPrintoutsEvent({ open: { ...open, file: 'C:/Users/x.tif' }, waiting: 0, since: '' })
		).toBeNull();
		expect(readFaxPrintoutsEvent({ open: { ...open, id: 'p 1' }, waiting: 0, since: '' })).toBeNull();
		expect(
			readFaxPrintoutsEvent({ open: { ...open, file: new Uint8Array() }, waiting: 0, since: '' })
		).toBeNull();
		expect(readFaxPrintoutsEvent({ open: null, waiting: -1, since: '' })).toBeNull();
		expect(readFaxPrintoutsEvent({ open: null, waiting: 0, since: 'yesterday' })).toBeNull();
	});
});
