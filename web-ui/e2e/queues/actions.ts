/**
 * Page actions of the queue pages for the browser tests: what a person
 * does on Queues and My queues, by role and name as a screen reader finds
 * them. The specs call these and assert on what the pages say and send.
 */
import { expect, type Page } from '@playwright/test';
import { UI } from '../roles.ts';
import { pickFrom } from '../combobox.ts';

export async function openQueues(page: Page): Promise<void> {
	await page.goto(`${UI}/admin/incoming-calls/queues`);
	await expect(page.getByRole('heading', { level: 1, name: 'Queues' })).toBeVisible();
}

export async function openMyQueues(page: Page): Promise<void> {
	await page.goto(`${UI}/phone/queues`);
	await expect(page.getByRole('heading', { level: 1, name: 'My queues' })).toBeVisible();
}

/** The sheet with this title */
export const sheet = (page: Page, name: string | RegExp) => page.getByRole('dialog', { name });

export interface NewQueue {
	name: string;
	number: string;
	strategy?: string;
	agent?: string;
	wrapUp?: number;
}

/** Fills the add sheet and saves */
export async function addQueue(page: Page, q: NewQueue): Promise<void> {
	await page.getByRole('button', { name: 'Add queue' }).click();
	const s = sheet(page, 'Add a queue');
	await expect(s.getByLabel('Name', { exact: true })).toBeVisible();
	await s.getByLabel('Name', { exact: true }).fill(q.name);
	await s.getByLabel('Number', { exact: true }).fill(q.number);
	if (q.strategy) await s.getByLabel('Strategy', { exact: true }).selectOption({ label: q.strategy });
	if (q.wrapUp !== undefined) await s.getByLabel('Wrap-up time (seconds)').fill(String(q.wrapUp));
	if (q.agent) {
		await pickFrom(s.getByLabel('Add an agent'), q.agent);
		await s.getByRole('button', { name: 'Add', exact: true }).click();
	}
	await s.getByRole('button', { name: 'Add queue' }).click();
}

/** The row menu of a queue */
export async function queueMenu(page: Page, name: string, item: string | RegExp): Promise<void> {
	await page.getByRole('button', { name: `Actions for ${name}` }).click();
	await page.getByRole('menuitem', { name: item }).click();
}
