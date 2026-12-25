/**
 * Page actions of the people pages for the browser tests: what a person
 * does on Users, Departments, Roles, API tokens, Audit log, Your account
 * and Settings › Sign-in, by role and name as a screen reader finds them.
 * The specs call these and assert on what the page says and sends, so
 * they run against the fixture server now and against a real server with
 * little change (only the sample data differs).
 */
import { expect, type Locator, type Page, type Request } from '@playwright/test';
import { e2ePassword, UI } from '../roles.ts';

export async function open(page: Page, path: string, heading: string | RegExp): Promise<void> {
	await page.goto(`${UI}${path}`);
	await expect(page.getByRole('heading', { level: 1, name: heading })).toBeVisible();
}

/** The next request of this method to a path that matches, with its JSON body */
export function nextRequest(page: Page, method: string, path: RegExp): Promise<Request> {
	return page.waitForRequest((r) => r.method() === method && path.test(new URL(r.url()).pathname));
}

export const bodyOf = (r: Request): Record<string, unknown> =>
	(r.postDataJSON() as Record<string, unknown> | null) ?? {};

/** The open dialog or sheet with this title */
export const dialog = (page: Page, name: string | RegExp) => page.getByRole('dialog', { name });

/** Answers the centred confirmation with its confirm button */
export async function confirm(page: Page, title: string | RegExp, button: string | RegExp): Promise<void> {
	const d = dialog(page, title);
	await expect(d).toBeVisible();
	await d.getByRole('button', { name: button }).click();
}

/** The row menu of a table row, by the accessible name of its menu button */
export async function rowMenu(page: Page, menuLabel: string | RegExp, item: string | RegExp): Promise<void> {
	await page.getByRole('button', { name: menuLabel }).click();
	await page.getByRole('menuitem', { name: item }).click();
}

/** The step-up dialog: the person's password (and code) again */
export async function stepUp(page: Page, password: string, code?: string): Promise<void> {
	const d = dialog(page, 'Confirm it is you');
	await expect(d).toBeVisible();
	await d.getByLabel('Your password').fill(password);
	if (code) await d.getByLabel(/Code from your app/).fill(code);
	await d.getByRole('button', { name: 'Confirm' }).click();
}

/** The pages whose step-up dialogs answerStepUps answers: a 403 that asks for one is no failure there */
export const stepUpsAnswered = new WeakSet<Page>();

/**
 * Answers the step-up dialog with the owner's password whenever it comes from here on
 * in the test. A step-up counts for five minutes, also one of an earlier spec, so every
 * save that needs one may ask or not, the second one of a test as well as the first (#2985).
 */
export async function answerStepUps(page: Page): Promise<void> {
	if (stepUpsAnswered.has(page)) return;
	stepUpsAnswered.add(page);
	await page.addLocatorHandler(dialog(page, 'Confirm it is you'), () => stepUp(page, e2ePassword()));
}

/** The next requests to a path are answered as when the last password is too long ago */
export async function askForPassword(page: Page, path: string, times: number): Promise<void> {
	await page.route(
		path,
		(route) =>
			route.fulfill({ status: 403, json: { error: 'Confirm your password.', code: 'step_up_required' } }),
		{ times }
	);
}

/** Waits for what a save leads to, and answers the step-up dialog when it comes before, and later on */
export async function stepUpIfAsked(
	page: Page,
	done: Locator | Promise<unknown>,
	timeout = 15_000
): Promise<void> {
	await answerStepUps(page);
	if (!('then' in done)) return expect(done.first()).toBeVisible({ timeout });
	const ask = dialog(page, 'Confirm it is you');
	const over = done.then(() => true);
	// The check has the dialog answered
	while (!(await Promise.race([over, ask.waitFor().then(() => false)])))
		await expect(ask).toBeHidden({ timeout });
}

/* ── Users ── */

export interface NewAccount {
	username?: string;
	firstName: string;
	lastName: string;
	email: string;
	role?: string;
	/** Left out: a one-time password link */
	password?: string;
}

/** Add a person: the one sheet of the People page */
export async function addPerson(
	page: Page,
	a: NewAccount & { extension?: string; devices?: RegExp }
): Promise<void> {
	await page.getByRole('button', { name: 'Add a person' }).first().click();
	const sheet = dialog(page, 'Add a person');
	await sheet.getByLabel('First name').fill(a.firstName);
	await sheet.getByLabel('Last name').fill(a.lastName);
	await sheet.getByLabel('Email', { exact: true }).fill(a.email);
	if (a.username) await sheet.getByLabel(/^Username/).fill(a.username);
	if (a.extension !== undefined) await sheet.getByLabel(/^Extension/).fill(a.extension);
	if (a.role) await sheet.getByLabel('Role', { exact: true }).selectOption({ label: a.role });
	if (a.devices) await sheet.getByRole('radio', { name: a.devices }).check();
	if (a.password) {
		await sheet.getByRole('radio', { name: /Set a password now/ }).check();
		await sheet.getByLabel('Password', { exact: true }).fill(a.password);
	}
	await sheet.getByRole('button', { name: 'Create person' }).click();
}

export async function searchPeople(page: Page, text: string): Promise<void> {
	await page.getByRole('searchbox', { name: 'Search name or extension' }).fill(text);
}

/** Open a person from the People list by the start of their row */
export async function openPerson(page: Page, name: string): Promise<void> {
	await page
		.getByRole('link', { name: new RegExp(`^${name}`) })
		.first()
		.click();
	await expect(page.getByRole('heading', { level: 1, name })).toBeVisible();
}

export async function moreAction(page: Page, item: string | RegExp): Promise<void> {
	await page.getByRole('button', { name: 'More', exact: true }).click();
	await page.getByRole('menuitem', { name: item }).click();
}

/* ── Departments ── */

export interface DepartmentFields {
	name: string;
	rangeStart?: string;
	rangeEnd?: string;
}

export async function addDepartment(page: Page, d: DepartmentFields): Promise<void> {
	await page.getByRole('button', { name: 'Add department' }).click();
	const sheet = dialog(page, 'Add department');
	await sheet.getByLabel(/^Name/).fill(d.name);
	if (d.rangeStart !== undefined) await sheet.getByLabel('From', { exact: true }).fill(d.rangeStart);
	if (d.rangeEnd !== undefined) await sheet.getByLabel('To', { exact: true }).fill(d.rangeEnd);
	await sheet.getByRole('button', { name: 'Add department' }).click();
}

/* ── Roles ── */

export async function togglePermission(page: Page, label: string): Promise<void> {
	await page.getByRole('checkbox', { name: label, exact: true }).click();
}

export async function saveChanges(page: Page): Promise<void> {
	await page.getByRole('button', { name: 'Save changes' }).click();
}

/* ── API tokens ── */

export async function createToken(page: Page, name: string, permissions: string[] = []): Promise<void> {
	await page.getByRole('button', { name: 'New token' }).click();
	const sheet = dialog(page, 'New API token');
	await sheet.getByLabel(/^Name/).fill(name);
	if (permissions.length) {
		await sheet.getByRole('radio', { name: /Chosen permissions/ }).check();
		for (const p of permissions) await sheet.getByRole('checkbox', { name: p, exact: true }).check();
	}
	await sheet.getByRole('button', { name: 'Create token' }).click();
}
