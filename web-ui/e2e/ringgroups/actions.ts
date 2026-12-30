/**
 * Page actions of the ring group and paging group pages for the browser
 * tests, by role and name as a screen reader finds them.
 */
import { expect, type Locator, type Page } from '@playwright/test';
import { dialog } from '../people/actions.ts';
import { pickFrom } from '../combobox.ts';

/** The sheet with this title */
export const sheet = (page: Page, title: string | RegExp) => dialog(page, title);

/** The member list of a sheet, by its name */
export const memberList = (scope: Locator, name = 'Members') => scope.getByRole('list', { name });

/** The button that moves a member, by the member's name */
const grab = (list: Locator, row: string | RegExp) => list.getByRole('button', { name: row }).first();

/** The names of the rows of a member list, in order, with their places */
export async function memberNames(list: Locator): Promise<string[]> {
	return list.locator('li .grab').evaluateAll((rows) => rows.map((r) => r.getAttribute('aria-label') ?? ''));
}

/** A member list with its picker, by the class the sheet gives it */
export const memberEditor = (scope: Locator, cls: string) => scope.locator(`.member-list.${cls}`);

/** Adds an extension to a member list through its picker */
export async function addMember(editor: Locator, picker: string, extension: string): Promise<void> {
	await pickFrom(editor.getByRole('combobox', { name: picker }), extension);
	await editor.getByRole('button', { name: 'Add', exact: true }).click();
}

/** Moves a member one place with Alt and an arrow key */
export async function moveWithKeys(
	list: Locator,
	row: string | RegExp,
	key: 'ArrowUp' | 'ArrowDown'
): Promise<void> {
	const button = grab(list, row);
	await button.focus();
	await button.press(`Alt+${key}`);
}

/** Drags a member by its handle onto another row */
export async function dragMember(
	page: Page,
	list: Locator,
	from: string | RegExp,
	onto: string | RegExp
): Promise<void> {
	const handle = list.getByRole('listitem').filter({ hasText: from }).locator('.handle');
	const target = list.getByRole('listitem').filter({ hasText: onto });
	const a = await handle.boundingBox();
	const b = await target.boundingBox();
	if (!a || !b) throw new Error('rows not on screen');
	await page.mouse.move(a.x + a.width / 2, a.y + a.height / 2);
	await page.mouse.down();
	await page.mouse.move(a.x + a.width / 2, b.y + b.height * 0.75, { steps: 8 });
	await page.mouse.up();
}

/** Chooses where unanswered calls go */
export async function noAnswerTo(scope: Locator, kind: string, target: string): Promise<void> {
	await scope.getByRole('combobox', { name: 'When nobody answers' }).selectOption({ label: kind });
	await pickFrom(scope.getByRole('combobox', { name: kind, exact: true }), target);
}

export async function expectToast(page: Page, text: string | RegExp): Promise<void> {
	await expect(page.locator('.toast-message', { hasText: text })).toBeVisible();
}
