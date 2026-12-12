import { describe, expect, it } from 'vitest';
import { CHANNEL } from '../../src/bridge.ts';
import { registerFaxBridge, type FaxBridgeTarget } from '../../src/fax/fax-bridge.ts';

type Handler = (e: unknown, ...a: unknown[]) => unknown;

/** The three calls as the main process registers them, with a sender that is or is not a system's page */
function setup() {
	const handlers = new Map<string, Handler>();
	const calls: string[] = [];
	const target: FaxBridgeTarget = {
		handoff: {
			listen: async (id) => {
				calls.push(`listen ${id}`);
				return { open: null, waiting: 1, since: '' };
			},
			unlisten: (id) => void calls.push(`unlisten ${id}`),
			take: async (id) => {
				calls.push(`take ${id}`);
				return { id: 'p1', name: 'Invoice', pages: 1, file: new Uint8Array([1]) };
			},
			discard: async (id) => {
				calls.push(`discard ${id}`);
				return 2;
			}
		},
		pageDone: async (id, ids) => {
			calls.push(`done ${id} ${String(ids)}`);
			return true;
		}
	};
	registerFaxBridge(
		{
			handle: (ch, fn) => handlers.set(ch, fn as Handler),
			on: (ch, fn) => handlers.set(ch, fn as Handler)
		},
		// The main process's check: only the page of sys-a's own window, its main frame, on its origin
		(e) => ((e as { page?: string }).page === 'sys-a top frame' ? 'sys-a' : null),
		() => target,
		() => screen.on
	);
	const screen = { on: true };
	const navigated: (() => void)[] = [];
	// One window's web contents: the same object for every call of its page
	const sender = { on: (_ev: string, fn: () => void) => navigated.push(fn) };
	const from = (page: string) => ({ page, sender });
	const call = (ch: string, page: string, ...a: unknown[]) => handlers.get(ch)!(from(page), ...a);
	return { call, calls, navigated, screen };
}

describe("the bridge's printout calls in the main process", () => {
	it('answer only the page of the system, and act for that system only', async () => {
		const t = setup();
		expect(await t.call(CHANNEL.faxPrintoutListen, 'sys-a top frame')).toMatchObject({ waiting: 1 });
		expect(await t.call(CHANNEL.faxPrintoutTake, 'sys-a top frame')).toMatchObject({ id: 'p1' });
		t.call(CHANNEL.faxPrintoutDone, 'sys-a top frame', ['p1'], { sent: false });
		expect(t.calls).toEqual(['listen sys-a', 'take sys-a', 'done sys-a p1']);
		// It navigates: it listens again once it is back
		t.navigated.forEach((fn) => fn());
		expect(t.calls.at(-1)).toBe('unlisten sys-a');
	});

	it('one navigation listener per window, however often its page listens (#1550)', async () => {
		const t = setup();
		for (let i = 0; i < 12; i++) await t.call(CHANNEL.faxPrintoutListen, 'sys-a top frame');
		expect(t.navigated).toHaveLength(1);
		// It keeps working for every navigation, not only the first
		t.navigated[0]!();
		t.navigated[0]!();
		expect(t.calls.filter((c) => c === 'unlisten sys-a')).toHaveLength(2);
	});

	it('the page says it stopped listening when its web caller unmounts without a navigation', () => {
		const t = setup();
		t.call(CHANNEL.faxPrintoutUnlisten, 'sys-a subframe');
		expect(t.calls).toEqual([]);
		t.call(CHANNEL.faxPrintoutUnlisten, 'sys-a top frame');
		expect(t.calls).toEqual(['unlisten sys-a']);
	});

	it('take and discard only while the window is on screen', async () => {
		const t = setup();
		t.screen.on = false;
		expect(await t.call(CHANNEL.faxPrintoutTake, 'sys-a top frame')).toBeNull();
		expect(await t.call(CHANNEL.faxPrintoutDiscard, 'sys-a top frame')).toBe(0);
		expect(t.calls).toEqual([]);
		t.screen.on = true;
		expect(await t.call(CHANNEL.faxPrintoutDiscard, 'sys-a top frame')).toBe(2);
		expect(t.calls).toEqual(['discard sys-a']);
	});

	it('a frame, another origin or another window gets nothing and changes nothing', async () => {
		const t = setup();
		for (const page of ['sys-a subframe', 'https://idp.example.com', 'neopbx-app://pages/setup.html']) {
			expect(await t.call(CHANNEL.faxPrintoutListen, page)).toBeNull();
			expect(await t.call(CHANNEL.faxPrintoutTake, page)).toBeNull();
			expect(await t.call(CHANNEL.faxPrintoutDiscard, page)).toBe(0);
			t.call(CHANNEL.faxPrintoutUnlisten, page);
			t.call(CHANNEL.faxPrintoutDone, page, ['p1'], { sent: true, faxId: '41' });
		}
		expect(t.calls).toEqual([]);
		expect(t.navigated).toEqual([]);
	});
});
