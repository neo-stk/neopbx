/**
 * Steps of the settings and phone system specs: open a tab, save the
 * changes bar, read and put back the server's settings through the API so
 * each spec leaves the seeded server as it found it, and the owner's
 * step-up that a change from a browser session needs.
 */
import { expect, type Page } from '@playwright/test';
import { UI, authFile, e2ePassword } from '../roles.ts';
import { answerStepUps } from '../people/actions.ts';
import { keptSession, write, type ApiSession } from '../stack.ts';

const TAB_PATH: Record<'general' | 'appearance' | 'network' | 'signin', string> = {
	general: '/admin/settings/server',
	appearance: '/admin/settings/server#brand-group',
	network: '/admin/settings/network',
	signin: '/admin/settings/security'
};

export async function openTab(
	page: Page,
	tab: 'general' | 'appearance' | 'network' | 'signin'
): Promise<void> {
	await page.goto(`${UI}${TAB_PATH[tab]}`);
	await expect(page.getByRole('heading', { level: 1, name: 'Settings' })).toBeVisible();
	await expect(page.getByRole('navigation', { name: 'Settings', exact: true })).toBeVisible();
}

/** Saves the unsaved changes and waits for the bar to go */
export async function saveChanges(page: Page): Promise<void> {
	await answerStepUps(page);
	const bar = page.getByRole('region', { name: 'Unsaved changes' });
	await bar.getByRole('button', { name: 'Save changes' }).click();
	await expect(bar).toBeHidden();
}

export async function owner(baseURL: string): Promise<ApiSession> {
	return keptSession(baseURL, authFile('owner'));
}

/**
 * Proves the owner's password for its kept session when its step-up no
 * longer counts: a change of the settings from a browser session needs
 * one. An empty change of the general settings asks whether it counts
 * and changes nothing; step-ups are counted per address, so the owner
 * steps up only when it has to.
 */
export async function ownerSteppedUp(baseURL: string): Promise<void> {
	const s = await owner(baseURL);
	try {
		const probe = await s.ctx.fetch('/api/settings/general', {
			method: 'PATCH',
			headers: { 'X-CSRF-Token': s.csrf },
			data: {}
		});
		if (probe.status() === 403 && (await probe.json()).code === 'step_up_required')
			await write(s, 'POST', '/api/auth/step-up', { password: e2ePassword() });
	} finally {
		await s.ctx.dispose();
	}
}

/** Runs fn, then puts the settings of `path` back to what they were */
export async function keepSettings<T extends object>(
	baseURL: string,
	path: string,
	pick: (v: T) => Partial<T>,
	fn: () => Promise<void>
): Promise<void> {
	const s = await owner(baseURL);
	const before = pick((await (await s.ctx.get(path)).json()).data as T);
	try {
		await fn();
	} finally {
		await ownerSteppedUp(baseURL);
		await write(s, 'PATCH', path, before);
		await s.ctx.dispose();
	}
}

/** Opens a section's "More" (rare settings, closed at first) when it is closed */
export async function openMore(page: Page, title: string | RegExp): Promise<void> {
	const details = page.locator('details.disclosure').filter({
		has: page.getByRole('heading', { name: title, exact: typeof title === 'string' })
	});
	await expect(details).toHaveCount(1);
	if (!(await details.evaluate((d) => (d as HTMLDetailsElement).open))) {
		await details.locator(':scope > summary').click();
	}
	await expect(details).toHaveAttribute('open', '');
}
