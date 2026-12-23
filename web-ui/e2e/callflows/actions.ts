/**
 * Page actions of the call flow pages for the browser tests: what a person
 * does in the list and the designer, by role and name as a screen reader
 * finds them.
 */
import { expect, type Page } from '@playwright/test';
import { confirm, open } from '../people/actions.ts';

export async function openFlow(page: Page, name: string): Promise<void> {
	await open(page, '/admin/incoming-calls/call-flows', /^(Incoming calls|Call flows)$/);
	await page.getByRole('row', { name: new RegExp(name) }).click();
	await expect(page.getByRole('heading', { level: 1, name })).toBeVisible();
	await expect(story(page)).toBeVisible();
}

/** The story: the flow from top to bottom, one row per step */
export const story = (page: Page) => page.getByRole('list', { name: 'The flow, step by step' });

/** A row of the story by its sentence */
/** A row of the story by its words; a branch's name ends with its step's ("If they press 1 (after: Ask for a key)") */
export const step = (page: Page, sentence: string | RegExp) =>
	story(page).getByRole('button', {
		name:
			typeof sentence === 'string'
				? new RegExp(`^${sentence.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}( \\(.*\\))?$`)
				: sentence
	});

/** Shows the map: the flow as boxes and wires */
export async function showMap(page: Page): Promise<void> {
	await page.getByRole('tab', { name: 'Map' }).click();
	await expect(page.getByRole('group', { name: 'Canvas' })).toBeVisible();
}

/** The node of the canvas with this name */
export const node = (page: Page, name: string) =>
	page.getByRole('group', { name: 'Canvas' }).getByRole('button', { name, exact: true });

/** Picks an item of the More menu */
export async function more(page: Page, item: string | RegExp): Promise<void> {
	await page.getByRole('button', { name: 'More' }).click();
	await page.getByRole('menuitem', { name: item }).click();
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

/** Adds a step in the story's dialog, after the row the button belongs to */
export async function addStep(page: Page, after: string | RegExp, what: string): Promise<void> {
	await story(page).getByRole('button', { name: after }).click();
	const d = page.getByRole('dialog', { name: 'What should happen?' });
	await d.getByRole('button', { name: new RegExp(`^${what}`) }).click();
	await expect(d).toHaveCount(0);
}

export async function addComponent(page: Page, name: string): Promise<void> {
	await page.getByRole('button', { name: 'Add component' }).click();
	await page.getByRole('menuitem', { name, exact: true }).click();
}

/** Saves the draft and waits for the sentence that says so */
export async function saveDraft(page: Page): Promise<void> {
	// "Draft saved." may still be there from the save before: wait for this
	// save's answer
	const answer = page.waitForResponse(
		(r) => r.request().method() === 'PUT' && /\/api\/call-flows\/\d+\/draft$/.test(r.url())
	);
	await page.getByRole('button', { name: 'Save draft' }).click();
	expect((await answer).ok()).toBe(true);
	await expect(page.getByText(/^Draft saved\./)).toBeVisible();
}
