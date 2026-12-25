import { afterEach, expect, it, vi } from 'vitest';
import { forgetPairing, load, save } from '../../src/storage.ts';

vi.mock('../../src/plans.ts', () => ({ homePlan: () => ({}), PLANS: [] }));
vi.mock('../../src/texts.ts', () => ({ t: (key: string) => key }));

const server = 'https://pbx.fernhill.example';

function storage(initial: Record<string, unknown> = {}) {
	const values = { ...initial };
	const area = {
		get: vi.fn(async (keys: string[]) => Object.fromEntries(keys.map((key) => [key, values[key]]))),
		set: vi.fn(async (items: Record<string, unknown>) => void Object.assign(values, items)),
		remove: vi.fn(async (key: string) => {
			delete values[key];
		})
	};
	return { values, area };
}

afterEach(() => vi.unstubAllGlobals());

it('asks the background for the server origin without opening extension storage', async () => {
	const get = vi.fn(async () => ({ server }));
	const sendMessage = vi.fn(async () => server);
	vi.stubGlobal('chrome', { runtime: { sendMessage }, storage: { local: { get } } });
	vi.stubGlobal('document', {});
	vi.stubGlobal('window', {});
	vi.stubGlobal('location', { origin: server });
	await import('../../src/content.ts');
	expect(get).not.toHaveBeenCalled();
	expect(sendMessage).toHaveBeenCalledWith({ type: 'neopbx-server-origin' });
});

it('restricts Chromium storage before saving a pairing and fails closed on refusal', async () => {
	const { area } = storage();
	const restrict = vi.fn(async () => {});
	const local = { ...area, setAccessLevel: restrict } as unknown as chrome.storage.StorageArea;
	await save({ server, token: 'placeholder' }, local);
	expect(restrict).toHaveBeenCalledWith({ accessLevel: 'TRUSTED_CONTEXTS' });
	expect(restrict.mock.invocationCallOrder[0]).toBeLessThan(area.set.mock.invocationCallOrder[0]!);
	expect((await load(local)).token !== '').toBe(true);
	const denied = {
		...local,
		setAccessLevel: async () => {
			throw Error('refused');
		}
	};
	await expect(save({ token: 'placeholder' }, denied)).rejects.toThrow('refused');
	expect(area.set).toHaveBeenCalledTimes(1);
});

it('refuses Firefox pairing storage on an https page before reading or writing', async () => {
	vi.stubGlobal('location', new URL(server));
	vi.stubGlobal('chrome', { runtime: { getURL: () => 'moz-extension://test/' } });
	const access = vi.fn();
	vi.stubGlobal('localStorage', { getItem: access, setItem: access, removeItem: access });
	const { area } = storage({ server, token: 'placeholder' });
	const local = area as unknown as chrome.storage.StorageArea;
	await expect(load(local)).rejects.toThrow('extension');
	await expect(save({ server, token: 'placeholder' }, local)).rejects.toThrow('extension');
	await expect(forgetPairing(local)).rejects.toThrow('extension');
	expect(access).not.toHaveBeenCalled();
	expect(area.get).not.toHaveBeenCalled();
});

it('moves old Firefox pairings into private storage and forgets them on unpair', async () => {
	vi.stubGlobal('location', new URL('moz-extension://test/options.html'));
	vi.stubGlobal('chrome', { runtime: { getURL: () => 'moz-extension://test/' } });
	const saved = new Map<string, string>();
	vi.stubGlobal('localStorage', {
		getItem: (key: string) => saved.get(key) ?? null,
		setItem: (key: string, value: string) => saved.set(key, value),
		removeItem: (key: string) => saved.delete(key)
	});
	const { area, values } = storage({ server, token: 'placeholder', blocked: ['site.example'] });
	const local = area as unknown as chrome.storage.StorageArea;
	expect((await load(local)).token !== '').toBe(true);
	expect('token' in values).toBe(false);
	expect((await load({ ...local })).token !== '').toBe(true);
	await save({ server: 'https://other.example' }, local);
	expect((await load(local)).token === '').toBe(true);
	await save({ server, token: 'replacement' }, local);
	expect('token' in values).toBe(false);
	expect((await load(local)).token === 'replacement').toBe(true);
	await forgetPairing(local);
	expect((await load(local)).token === '').toBe(true);
	expect(saved.size).toBe(0);
	expect(values.blocked).toEqual(['site.example']);
});

it('locks storage on background startup and replies to a tab with only the origin', async () => {
	const { area } = storage({ server: server + '/console', token: 'placeholder' });
	const setAccessLevel = vi.fn(async () => {});
	const event = { addListener: vi.fn() };
	const onMessage = { addListener: vi.fn() };
	vi.stubGlobal('chrome', {
		runtime: {
			id: 'test',
			onMessage,
			onInstalled: event,
			onStartup: event,
			getURL: () => 'extension://test/'
		},
		storage: { local: { ...area, setAccessLevel }, onChanged: event },
		permissions: { onAdded: event, onRemoved: event },
		contextMenus: { onClicked: event }
	});
	await import('../../src/background.ts');
	expect(setAccessLevel).toHaveBeenCalledWith({ accessLevel: 'TRUSTED_CONTEXTS' });
	const handler = onMessage.addListener.mock.calls[0]![0];
	const reply = vi.fn();
	const message = { type: 'neopbx-server-origin' };
	expect(handler(message, { id: 'another', tab: {} }, reply)).toBe(false);
	expect(reply).not.toHaveBeenCalled();
	expect(handler(message, { id: 'test', tab: {} }, reply)).toBe(true);
	await vi.waitFor(() => expect(reply).toHaveBeenCalledWith(server));
});

it('takes a kept pairing only with an address it would pair with', async () => {
	const restrict = async () => {};
	for (const [kept, token] of [
		[server, 'placeholder'],
		['http://127.0.0.1:3376', 'placeholder'],
		['http://127.fernhill.example', ''],
		['http://pbx.fernhill.example', '']
	] as const) {
		const { area } = storage({ server: kept, token: 'placeholder' });
		const got = await load({ ...area, setAccessLevel: restrict } as unknown as chrome.storage.StorageArea);
		expect([got.server, got.token]).toEqual([token && kept, token]);
	}
});
