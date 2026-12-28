/**
 * Page actions of the call flow pages for the browser tests: what a person
 * does in the list and the editor, by role and name as a screen reader
 * finds them. The map and the list have the same steps, lines and picker,
 * so the same actions work in both.
 */
import { expect, type Locator, type Page } from '@playwright/test';
import { confirm, dialog, open } from '../people/actions.ts';

/** What a test holds (alone.ts) while it changes the seeded flows or relies on their steps */
export const SEEDED_FLOWS = 'the seeded call flows';

export async function openFlow(page: Page, name: string): Promise<void> {
	await open(page, '/admin/incoming-calls/call-flows', /^(Incoming calls|Call flows)$/);
	await page.getByRole('row', { name: new RegExp(name) }).click();
	await expect(page.getByRole('heading', { level: 1, name })).toBeVisible();
	await expect(flow(page)).toBeVisible();
}

/** Adds a flow in the sheet and waits for the editor; start names what it starts from */
export async function newFlow(page: Page, name: string, number: string, start: RegExp): Promise<void> {
	await open(page, '/admin/incoming-calls/call-flows', /^(Incoming calls|Call flows)$/);
	await page.getByRole('button', { name: 'Add call flow' }).click();
	const add = dialog(page, 'Add a call flow');
	await add.getByRole('textbox', { name: 'Name' }).fill(name);
	await add.getByRole('textbox', { name: 'Number' }).fill(number);
	await add.getByRole('radio', { name: start }).check();
	await add.getByRole('button', { name: 'Add call flow' }).click();
	await expect(page.getByRole('heading', { level: 1, name })).toBeVisible();
	await expect(flow(page)).toBeVisible();
}

/** The flow: its steps and lines in reading order, as a map or as a list */
export const flow = (page: Page): Locator => page.getByRole('list', { name: 'The flow, step by step' });

const exactly = (words: string) => new RegExp(`^${words.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}`);

/** A step by the words it begins with */
export const step = (page: Page, words: string | RegExp): Locator =>
	flow(page)
		.getByRole('button', { name: typeof words === 'string' ? exactly(words) : words })
		.and(page.locator('[data-key^="step:"]'));

/** The + on a line: after a step, or on one of its ways ("Closed") */
export const plus = (page: Page, name: string | RegExp): Locator => flow(page).getByRole('button', { name });

/** The visible ends of ways that lead nowhere */
export const openEnds = (page: Page): Locator =>
	flow(page).locator('button:is([data-key^="end:"], [data-key^="open:"])', { hasText: 'Add step' });

/** The settings of the selected step */
export const panel = (page: Page, title: string | RegExp): Locator =>
	page.getByRole('region', { name: title });

export const picker = (page: Page): Locator => page.getByRole('dialog', { name: 'What should happen?' });

/** Picks a step in the picker that is open */
export async function pick(page: Page, what: string): Promise<void> {
	await picker(page).getByRole('option', { name: what, exact: true }).click();
	await expect(picker(page)).toHaveCount(0);
}

/** Adds a step on a line */
export async function addStep(page: Page, at: Locator, what: string): Promise<void> {
	await at.click();
	await pick(page, what);
}

export async function show(page: Page, as: 'list' | 'map'): Promise<void> {
	await page.getByRole('button', { name: `Show as a ${as}` }).click();
	await expect(
		page.getByRole('button', { name: `Show as a ${as === 'map' ? 'list' : 'map'}` })
	).toBeVisible();
}

/** Picks an item of the More menu */
export async function more(
	page: Page,
	item: string | RegExp,
	role: 'menuitem' | 'menuitemradio' = 'menuitem'
) {
	await page.getByRole('button', { name: 'More', exact: true }).click();
	await page.getByRole(role, { name: item }).click();
}

/**
 * Deletes the open flow and waits for the list without it: a page that
 * closes before the request is out leaves the flow and its number behind
 */
export async function deleteFlow(page: Page, name: string): Promise<void> {
	await more(page, 'Delete call flow…');
	await confirm(page, `Delete ${name}?`, 'Delete');
	await expect(page.getByRole('heading', { level: 1, name: /^(Incoming calls|Call flows)$/ })).toBeVisible();
	await expect(page.getByRole('row', { name: new RegExp(name) })).toHaveCount(0);
}

/** Saves the draft and waits for the server's answer */
export async function saveDraft(page: Page): Promise<void> {
	const answer = page.waitForResponse(
		(r) => r.request().method() === 'PUT' && /\/api\/call-flows\/\d+\/draft$/.test(r.url())
	);
	await page.getByRole('button', { name: 'Save draft' }).click();
	expect((await answer).ok()).toBe(true);
	await expect(page.getByRole('button', { name: 'Save draft' })).toBeDisabled();
}

export interface Draft {
	nodes: { id: string; type: string; label: string; x: number; y: number; config: Record<string, unknown> }[];
	edges: { from: string; port: string; to: string }[];
}

/** The saved draft and its problems, from the API */
export async function draftOf(
	page: Page
): Promise<{ draft: Draft; findings: { severity: string; code: string }[] }> {
	const id = /call-flows\/(\d+)/.exec(page.url())?.[1] ?? '';
	const res = await page.request.get(`/api/call-flows/${id}`);
	return ((await res.json()) as { data: { draft: Draft; findings: { severity: string; code: string }[] } })
		.data;
}

/** Where a way leads, by the type of the step there */
export function leads(d: Draft, from: string, port: string): string {
	const f = d.nodes.find((n) => n.type === from);
	const to = d.edges.find((e) => e.from === f?.id && e.port === port)?.to;
	return d.nodes.find((n) => n.id === to)?.type ?? '';
}
