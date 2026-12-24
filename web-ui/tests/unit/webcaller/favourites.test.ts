// @vitest-environment node
/**
 * The web caller's favourites are the account's (GET and PUT
 * /api/me/favourites), so a person without a web device has them, and
 * removing a browser's device does not take them along (#750, #925).
 */
import { afterEach, beforeEach, expect, test, vi } from 'vitest';

const api = vi.hoisted(() => ({
	getMyFavourites: vi.fn(),
	setMyFavourites: vi.fn(),
	getDeviceKeys: vi.fn(),
	setDeviceKeys: vi.fn()
}));

vi.mock('#lib/api/presence.ts', async (original) => ({ ...(await original<object>()), ...api }));

const { caller } = await import('../../../src/lib/webcaller/caller.svelte.ts');

const lea = { position: 1, extension_id: '202', number: '202', name: 'Lea Brandt', label: 'Reception' };
const person = (id: string, name: string) => ({ extension_id: id, number: id, name }) as never;

beforeEach(() => {
	vi.resetAllMocks();
	api.getMyFavourites.mockResolvedValue({ max: 36, items: [lea] });
	api.setMyFavourites.mockImplementation((items: { extension_id: string; label: string }[]) =>
		Promise.resolve({
			max: 36,
			items: items.map((f, i) => ({ ...f, position: i + 1, number: f.extension_id, name: f.label }))
		})
	);
	caller.colleagues = [person('202', 'Lea Brandt'), person('201', 'Jonas Weber')];
});

afterEach(() => {
	caller.profile = null;
	caller.favs = [];
	caller.colleagues = [];
});

test('a person without a web device reads and changes their favourites', async () => {
	caller.profile = { web_device_id: null } as never;
	await caller.loadFavourites();
	expect(caller.favourites.map((c) => c.name)).toEqual(['Lea Brandt']);
	expect(await caller.toggleFavourite(person('201', 'Jonas Weber'))).toBe(true);
	expect(api.setMyFavourites).toHaveBeenCalledWith([
		{ extension_id: '202', label: 'Reception' },
		{ extension_id: '201', label: 'Jonas Weber' }
	]);
	expect(caller.favourites.map((c) => c.name)).toEqual(['Lea Brandt', 'Jonas Weber']);
	expect(api.getDeviceKeys).not.toHaveBeenCalled();
	expect(api.setDeviceKeys).not.toHaveBeenCalled();
});

test("with a web device the favourites still come from the account, not the device's keys", async () => {
	caller.profile = { web_device_id: '7' } as never;
	await caller.loadFavourites();
	expect(api.getMyFavourites).toHaveBeenCalledTimes(1);
	expect(api.getDeviceKeys).not.toHaveBeenCalled();
	expect(await caller.toggleFavourite(person('202', 'Lea Brandt'))).toBe(false);
	expect(api.setMyFavourites).toHaveBeenCalledWith([]);
});
