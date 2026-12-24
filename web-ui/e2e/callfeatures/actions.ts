/**
 * Steps of the parking, conference room and hot desking specs: the
 * owner's API session for seeded records, and a field of a sheet by its
 * label.
 */
import { expect, type Locator, type Page } from '@playwright/test';
import { authFile } from '../roles.ts';
import { ownerSteppedUp } from '../settings/actions.ts';
import { keptSession, write, type ApiSession } from '../stack.ts';

let owner: ApiSession | null = null;

/** The owner's API session, kept between the steps of a spec file */
export async function ownerApi(baseURL: string): Promise<ApiSession> {
	owner ??= await keptSession(baseURL, authFile('owner'));
	return owner;
}

/** The data of a GET as the owner */
export async function read<T>(baseURL: string, url: string): Promise<T> {
	const s = await ownerApi(baseURL);
	const res = await s.ctx.get(url);
	const body = (await res.json()) as { success: boolean; data: T };
	expect(body.success, url).toBe(true);
	return body.data;
}

/** The id of an extension by its number */
export async function extensionId(baseURL: string, number: string): Promise<string> {
	const page = await read<{ items: { id: string; number: string }[] }>(
		baseURL,
		`/api/extensions?q=${number}`
	);
	const x = page.items.find((e) => e.number === number);
	expect(x, `extension ${number}`).toBeTruthy();
	return x!.id;
}

/** The id of a seeded conference room by its number */
export async function roomId(baseURL: string, number: string): Promise<string> {
	const page = await read<{ items: { id: string; number: string }[] }>(
		baseURL,
		'/api/conference-rooms?limit=100'
	);
	const r = page.items.find((x) => x.number === number);
	expect(r, `room ${number}`).toBeTruthy();
	return r!.id;
}

/** Makes a desk phone on an extension as the owner; answers its id */
export async function makeDeskPhone(baseURL: string, extension: string, name: string): Promise<string> {
	await ownerSteppedUp(baseURL);
	const s = await ownerApi(baseURL);
	const out = await write<{ id: string } | { device: { id: string } }>(s, 'POST', '/api/devices', {
		extension_id: await extensionId(baseURL, extension),
		name,
		kind: 'desk_phone'
	});
	return 'device' in out ? out.device.id : out.id;
}

/** Deletes a device as the owner */
export async function deleteDevice(baseURL: string, id: string): Promise<void> {
	const s = await ownerApi(baseURL);
	const res = await s.ctx.delete(`/api/devices/${id}`, { headers: { 'X-CSRF-Token': s.csrf } });
	expect(res.ok(), `delete device ${id}`).toBe(true);
}

/** A select of a sheet by its label: picks the option whose text fits */
export async function pick(select: Locator, text: RegExp): Promise<void> {
	const option = select.locator('option', { hasText: text });
	await expect(option).toHaveCount(1);
	await select.selectOption((await option.getAttribute('value')) ?? '');
}

/** A text on the page itself, not the copy the screen reader announcer holds */
export const said = (page: Page, text: string | RegExp): Locator =>
	page.getByText(text).and(page.locator(':not([data-announcer])'));
