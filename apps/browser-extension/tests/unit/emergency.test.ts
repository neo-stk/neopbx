import { describe, expect, it } from 'vitest';
import { callFromPage, type AskDeps } from '../../src/ask.ts';
import { homeOf } from '../../src/detect.ts';
import { PLAN_FILES } from '../../../desktop/src/numbers.ts';
import { isEmergencyCall, isEmergencyCallNow, refreshEmergencyList } from '../../src/emergency.ts';

/** chrome.storage.local in memory */
function memoryArea(values: Record<string, unknown> = {}): chrome.storage.StorageArea {
	const area = {
		setAccessLevel: async () => {},
		get: async (keys: string[]) =>
			Object.fromEntries(keys.filter((k) => k in values).map((k) => [k, values[k]])),
		set: async (v: Record<string, unknown>) => void Object.assign(values, v),
		remove: async (key: string) => void delete values[key]
	};
	return area as unknown as chrome.storage.StorageArea;
}

const german = {
	country: 'DE',
	numbers: ['110', '112'],
	forms: { '110': '110', '112': '112', '0112': '112', '+49112': '112' }
};

const answering = (status: number, data: unknown) =>
	(async () =>
		new Response(JSON.stringify(status === 200 ? { success: true, data } : { success: false }), {
			status,
			headers: { 'content-type': 'application/json' }
		})) as unknown as typeof fetch;

const paired = { server: 'https://pbx.fernhill.example', token: 'npt_x', token_id: 't1' };

describe("the paired server's emergency numbers (#1258)", () => {
	it('without them every country a server can be in counts (P90)', async () => {
		const area = memoryArea({ ...paired });
		for (const n of ['17', '144', '112']) expect(await isEmergencyCall(n, area), n).toBe(true);
	});

	it("with the server's list 15, 17 and 18 are extensions on a German server", async () => {
		const area = memoryArea({ ...paired });
		await refreshEmergencyList(answering(200, german), area);
		for (const n of ['15', '17', '18', '144']) expect(await isEmergencyCall(n, area), n).toBe(false);
		for (const n of ['112', '0112', '+49 112']) expect(await isEmergencyCall(n, area), n).toBe(true);
	});

	it('keeps the list while the server does not answer, and drops it for another server', async () => {
		const values: Record<string, unknown> = { ...paired };
		const area = memoryArea(values);
		await refreshEmergencyList(answering(200, german), area);
		await refreshEmergencyList(answering(503, null), area);
		expect(await isEmergencyCall('17', area)).toBe(false);
		values.server = 'https://pbx.other.example';
		expect(await isEmergencyCall('17', area)).toBe(true);
	});

	it('a list the server answers that counts as none drops the kept one, as the phone app does (#1444)', async () => {
		const area = memoryArea({ ...paired });
		await refreshEmergencyList(answering(200, german), area);
		expect(await isEmergencyCall('17', area)).toBe(false);
		// An answer that is no list at all keeps it
		await refreshEmergencyList(answering(200, { status: 'ok' }), area);
		expect(await isEmergencyCall('17', area)).toBe(false);
		// Over the limits: every country's numbers count again
		const many = Array.from({ length: 65 }, (_, i) => String(100 + i));
		await refreshEmergencyList(
			answering(200, { country: 'DE', numbers: many, forms: { '112': '112' } }),
			area
		);
		expect(await isEmergencyCall('17', area)).toBe(true);
		await refreshEmergencyList(answering(200, german), area);
		expect(await isEmergencyCall('17', area)).toBe(false);
		await refreshEmergencyList(answering(200, { country: 'DE', numbers: [], forms: {} }), area);
		expect(await isEmergencyCall('17', area)).toBe(true);
	});

	it("a page asks before every emergency call by the server's list, and not for an extension", async () => {
		const opened: string[] = [];
		const calls: string[] = [];
		const session: Record<string, unknown> = {};
		const deps: AskDeps = {
			session: {
				get: async (keys) => Object.fromEntries(keys.filter((k) => k in session).map((k) => [k, session[k]])),
				set: async (v) => void Object.assign(session, v),
				remove: async (keys) => keys.forEach((k) => delete session[k])
			},
			open: async (id) => void opened.push(id),
			call: async (n) => (calls.push(n), { ok: true, text: '' }),
			newId: () => `id${opened.length}`,
			now: () => 0,
			emergency: async (n) => n === '112'
		};
		session.asked_ok = ['https://shop.example 17', 'https://shop.example 112'];
		await callFromPage('17', 'https://shop.example', 1, deps);
		await callFromPage('112', 'https://shop.example', 1, deps);
		expect(calls).toEqual(['17']);
		expect(opened).toHaveLength(1);
	});

	it('reads the list again before a link: a server turned French makes 17 ask (#1362)', async () => {
		const area = memoryArea({ ...paired });
		await refreshEmergencyList(answering(200, german), area);
		const french = { country: 'FR', numbers: ['112', '17'], forms: { '112': '112', '17': '17' } };
		expect(await isEmergencyCallNow('17', answering(200, french), area)).toBe(true);
	});

	it('a server that does not answer in time leaves the kept list to decide, quickly', async () => {
		const area = memoryArea({ ...paired });
		await refreshEmergencyList(answering(200, german), area);
		const silent = ((_url: string, init: RequestInit) =>
			new Promise<Response>((_, reject) =>
				init.signal?.addEventListener('abort', () => reject(new Error('aborted')))
			)) as unknown as typeof fetch;
		const started = Date.now();
		expect(await isEmergencyCallNow('17', silent, area)).toBe(false);
		expect(Date.now() - started).toBeLessThan(3_000);
	});
});

describe('the country national numbers are read in', () => {
	it("is the server's, whatever language the browser speaks (#1858)", () => {
		expect(homeOf(['en-US'], 'DE', PLAN_FILES).country).toBe('DE');
		expect(homeOf(['de-DE'], 'US', PLAN_FILES).country).toBe('US');
	});

	it("is the browser's before the server's list was read, else Germany", () => {
		expect(homeOf(['de-AT'], null, PLAN_FILES).country).toBe('AT');
		expect(homeOf(['sv-SE'], null, PLAN_FILES).country).toBe('DE');
	});
});
