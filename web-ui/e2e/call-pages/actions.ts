/**
 * Steps of the call pages for the browser tests: what a person does on
 * the call log, the live calls and the overview, by role and name as a
 * screen reader finds them, and the calls the tests place through the API
 * of a server whose Asterisk is simulated (NEOPBX_ASTERISK_SIMULATED, its
 * address in E2E_LIVE_URL and its secrets in E2E_LIVE_SECRETS_DIR).
 */
import { expect, type Page } from '@playwright/test';
import { UI, stackSecret } from '../roles.ts';
import { write, type ApiSession } from '../stack.ts';

/** The simulated server, and the e2e password there */
export const LIVE = process.env.E2E_LIVE_URL ?? '';
export const LIVE_PASSWORD = stackSecret('e2e_password', process.env.E2E_LIVE_SECRETS_DIR ?? '');

export async function open(page: Page, path: string, heading: string | RegExp): Promise<void> {
	await page.goto(`${UI}${path}`);
	await expect(page.getByRole('heading', { level: 1, name: heading })).toBeVisible();
}

/** A live call as the API answers it */
export interface Live {
	id: string;
	state: string;
	from: { name: string };
	to: { name: string };
}

export async function liveCalls(s: ApiSession): Promise<Live[]> {
	const res = await s.ctx.get('/api/calls/live');
	const body = (await res.json()) as { data: { items: Live[] } };
	return body.data.items;
}

/**
 * Makes a call for an extension (the session's own when extensionId is
 * empty): its phone answers, then the number is dialled from there. The
 * simulated phones answer after a few seconds.
 */
export async function makeCall(s: ApiSession, number: string, extensionId = ''): Promise<string> {
	const out = await write<{ id: string }>(s, 'POST', '/api/calls', {
		number,
		...(extensionId ? { extension_id: extensionId } : {})
	});
	return out.id;
}

/** Ends every call up now, so a test starts from an empty list */
export async function endAll(s: ApiSession): Promise<void> {
	for (const c of await liveCalls(s)) {
		await s.ctx.post(`/api/calls/${c.id}/hangup`, { headers: { 'X-CSRF-Token': s.csrf } });
	}
	await expect.poll(async () => (await liveCalls(s)).length, { timeout: 20_000 }).toBe(0);
}

/**
 * Stops the seeded faxes that wait to go out. The server tries them by itself every few minutes,
 * and then they are calls: they fill the line and the live board moves.
 */
export async function stopFaxes(s: ApiSession): Promise<void> {
	const res = await s.ctx.get('/api/faxes?direction=out&limit=100');
	const body = (await res.json()) as { data: { items: { id: string; status: string }[] } };
	for (const f of body.data.items.filter((f) => f.status === 'queued' || f.status === 'sending')) {
		await s.ctx.post(`/api/faxes/${f.id}/cancel`, { headers: { 'X-CSRF-Token': s.csrf } });
	}
}

/** The id of the extension with this number */
export async function extensionId(s: ApiSession, number: string): Promise<string> {
	const res = await s.ctx.get('/api/calls/filters');
	const body = (await res.json()) as { data: { extensions: { id: string; number: string }[] } };
	const x = body.data.extensions.find((e) => e.number === number);
	if (!x) throw new Error(`no extension ${number}`);
	return x.id;
}

/**
 * Pause live updates on or off, as a person does it: the account menu
 * (the button named after the person), Accessibility
 */
export async function pauseLiveUpdates(page: Page, person: string, on: boolean): Promise<void> {
	await page.getByRole('button', { name: new RegExp(`^${person},`) }).click();
	await page.getByRole('menuitem', { name: 'Accessibility' }).click();
	const panel = page.getByRole('dialog', { name: 'Accessibility' });
	const box = panel.getByRole('checkbox', { name: 'Pause live updates' });
	if (on) await box.check();
	else await box.uncheck();
	await page.keyboard.press('Escape');
	await expect(panel).toBeHidden();
}

/** The page's own content, without the live regions that repeat its sentences */
export const main = (page: Page) => page.locator('#main-content');

/** The data rows of the page's first table: no state, spacer or placeholder rows */
export const rows = (page: Page) =>
	page.getByRole('table').first().locator('tbody tr:not(.state-row, .spacer, .skeleton-row)');
