/**
 * Steps of the extension pages for the browser tests, by role and name as
 * a screen reader finds them, and the API calls a spec uses to set up and
 * clean up the seeded server (Fernhill IT, cmd/devseed). Every spec makes
 * its own extensions with numbers no other spec uses and deletes them
 * again, so the specs run side by side on one server.
 */
import { expect, type Page } from '@playwright/test';
import { UI, authFile } from '../roles.ts';
import { keptSession, write, type ApiSession } from '../stack.ts';

/** Devices > Rooms and doors with every extension (link=all), people's too */
export async function openExtensions(page: Page, search = ''): Promise<void> {
	const params = new URLSearchParams(search.replace(/^\?/, ''));
	if (!params.has('link')) params.set('link', 'all');
	await page.goto(`${UI}/admin/devices/rooms?${params}`);
	await expect(page.getByRole('heading', { level: 1, name: 'Devices' })).toBeVisible();
}

/** The page's More menu */
export async function more(page: Page, item: string | RegExp): Promise<void> {
	await page.locator('.page-actions').getByRole('button', { name: 'More', exact: true }).click();
	await page.getByRole('menuitem', { name: item }).click();
}

export const sheet = (page: Page, name: string | RegExp) => page.getByRole('dialog', { name });

/** The toast that says what an action did (not its copy in the live region) */
export const toast = (page: Page, text: string) => page.locator('.toast-message', { hasText: text });

/** The owner's API session, for setup and cleanup */
export function ownerApi(baseURL: string): Promise<ApiSession> {
	return keptSession(baseURL, authFile('owner'));
}

interface Ext {
	id: string;
	number: string;
}

/** Deletes the extensions with these numbers, if they exist */
export async function deleteNumbers(baseURL: string, numbers: string[]): Promise<void> {
	const s = await ownerApi(baseURL);
	try {
		for (const n of numbers) {
			const res = await s.ctx.get(`/api/extensions?q=${n}&limit=50`);
			const items = ((await res.json()) as { data: { items: Ext[] } }).data.items;
			for (const x of items.filter((x) => x.number === n))
				await write(s, 'DELETE', `/api/extensions/${x.id}`);
		}
	} finally {
		await s.ctx.dispose();
	}
}

/** Makes an extension through the API, in the named department or the default one, and answers its id */
export async function makeExtension(
	baseURL: string,
	number: string,
	name: string,
	department = ''
): Promise<string> {
	const s = await ownerApi(baseURL);
	try {
		let departmentId: string | undefined;
		if (department) {
			const res = await s.ctx.get('/api/departments?limit=100');
			const items = ((await res.json()) as { data: { items: { id: string; name: string }[] } }).data.items;
			departmentId = items.find((d) => d.name === department)?.id;
		}
		const x = await write<Ext>(s, 'POST', '/api/extensions', {
			number,
			name,
			...(departmentId ? { department_id: departmentId } : {})
		});
		return x.id;
	} finally {
		await s.ctx.dispose();
	}
}

/** Adds a device to an extension as the owner; answers its id */
export async function makeDevice(
	baseURL: string,
	extensionId: string,
	name: string,
	kind: string
): Promise<string> {
	const s = await ownerApi(baseURL);
	try {
		const d = await write<{ id: string }>(s, 'POST', '/api/devices', {
			extension_id: extensionId,
			name,
			kind
		});
		return d.id;
	} finally {
		await s.ctx.dispose();
	}
}
