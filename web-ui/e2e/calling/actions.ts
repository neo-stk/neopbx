/**
 * Steps of the trunk, number and call rule pages for the browser tests,
 * by role and name as a screen reader finds them, and the API calls a
 * test uses to set up and clean up its own records. The seed is the
 * sample company Fernhill IT (cmd/devseed): Main line and Sales line
 * (off), Fernhill backup line (on, by address), the outbound
 * rules Sales calls, Mobile numbers and Everyone else.
 */
import { expect, type Page } from '@playwright/test';
import { authFile } from '../roles.ts';
import { keptSession, write, type ApiSession } from '../stack.ts';

export { bodyOf, confirm, dialog, nextRequest, open, rowMenu } from '../people/actions.ts';

/** The owner's API session, for setup and cleanup */
export function ownerApi(baseURL: string): Promise<ApiSession> {
	return keptSession(baseURL, authFile('owner'));
}

interface Listed {
	id: string;
	name?: string;
	number?: string;
	trunk_id?: string;
}

/** The records of a list route (the first 500) */
export async function listOf<T extends Listed>(s: ApiSession, url: string): Promise<T[]> {
	const res = await s.ctx.get(url + (url.includes('?') ? '&' : '?') + 'limit=500');
	const body = (await res.json()) as { data: { items: T[] } };
	return body.data.items;
}

/** The id of the trunk with this name */
export async function trunkId(s: ApiSession, name: string): Promise<string> {
	const t = (await listOf(s, '/api/trunks')).find((x) => x.name === name);
	if (!t) throw new Error(`no trunk ${name}`);
	return t.id;
}

/** Deletes a trunk with its numbers, if it is there */
export async function removeTrunk(s: ApiSession, name: string): Promise<void> {
	const t = (await listOf(s, '/api/trunks')).find((x) => x.name === name);
	if (!t) return;
	for (const d of await listOf(s, `/api/dids?trunk_id=${t.id}`))
		await write(s, 'DELETE', `/api/dids/${d.id}`);
	await write(s, 'DELETE', `/api/trunks/${t.id}`);
}

/** Deletes the numbers that start with this E.164 prefix */
export async function removeNumbers(s: ApiSession, prefix: string): Promise<void> {
	for (const d of await listOf(s, '/api/dids'))
		if (d.number?.startsWith(prefix)) await write(s, 'DELETE', `/api/dids/${d.id}`);
}

/** Deletes the outbound rules with this name */
export async function removeRules(s: ApiSession, name: string): Promise<void> {
	for (const r of await listOf(s, '/api/outbound-rules'))
		if (r.name === name) await write(s, 'DELETE', `/api/outbound-rules/${r.id}`);
}

/** The outbound rules' names in their order, as the list shows them */
export async function ruleOrder(page: Page): Promise<string[]> {
	const items = page.getByRole('list', { name: 'Outgoing rules' }).getByRole('listitem');
	await expect(items.first()).toBeVisible();
	return (await items.evaluateAll((els) => els.map((e) => e.getAttribute('aria-label') ?? ''))).map((l) =>
		l.replace(/^Rule \d+: /, '')
	);
}

/** Picks a provider in the Add provider sheet: the country stays, the search narrows */
export async function pickProvider(page: Page, search: string, product: RegExp): Promise<void> {
	const sheet = page.getByRole('dialog', { name: 'Add provider' });
	await sheet.getByRole('searchbox', { name: 'Search providers' }).fill(search);
	await sheet.getByRole('button', { name: product }).click();
}

/** The toast that says this; the screen reader's announcer holds the same sentence */
export const toast = (page: Page, text: string) => page.locator('.toast-message', { hasText: text });

/** A field of the open sheet or dialog by its label */
export const field = (page: Page, sheet: string | RegExp, label: string | RegExp) =>
	page.getByRole('dialog', { name: sheet }).getByLabel(label, { exact: typeof label === 'string' });
