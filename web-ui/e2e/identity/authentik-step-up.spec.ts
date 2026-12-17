/**
 * Two step-ups through a real authentik in one authentik session, with the
 * server's window (five minutes and the minute of leeway) in between, on
 * Settings > Server. authentik honours prompt=login once per session, so
 * the second step-up works only because it also asks with max_age=300
 * (docs/identity.md, "Step-up"). Each time the change must be saved after
 * the confirmation window, and authentik must have asked for the password.
 *
 * Runs in the nightly CI with .github/authentik/up.sh (it pulls large
 * images), skipped elsewhere:
 *
 *   AUTHENTIK_ENV="$(.github/authentik/up.sh env-file stepup)" NEOPBX_URL=... E2E_SECRETS_DIR=... \
 *     npx playwright test identity/authentik-step-up
 */
import fs from 'node:fs';
import type { Page } from '@playwright/test';
import { test, expect } from '../fixtures.ts';
import { ROLES, UI, e2ePassword } from '../roles.ts';
import { signInApi, write, type ApiSession } from '../stack.ts';

const envFile = process.env.AUTHENTIK_ENV ?? '';
test.skip(
	!envFile || process.env.NEOPBX_FIXTURES === '1',
	'needs a real authentik (.github/authentik/up.sh)'
);

/** The server's window and the clock leeway, and a little more */
const PAST_THE_WINDOW_MS = 6.5 * 60_000;

function authentik(): Record<string, string> {
	return Object.fromEntries(
		fs
			.readFileSync(envFile, 'utf8')
			.trim()
			.split('\n')
			.map((line) => {
				const at = line.indexOf('=');
				return [line.slice(0, at), line.slice(at + 1)];
			})
	);
}

async function data<T>(res: Awaited<ReturnType<ApiSession['ctx']['get']>>): Promise<T> {
	const body = (await res.json()) as { data: T };
	return body.data;
}

/**
 * Goes through authentik's pages in `page` until it leaves authentik (or
 * the step-up window closes); answers whether authentik asked for the
 * password.
 */
async function atAuthentik(page: Page, ak: Record<string, string>): Promise<boolean> {
	const akOrigin = `http://127.0.0.1:${ak.AK_PORT}`;
	const atAk = () => !page.isClosed() && page.url().startsWith(akOrigin);
	const leaves = (timeout: number) =>
		Promise.race([
			page.waitForURL((u) => !u.href.startsWith(akOrigin), { timeout }),
			page.waitForEvent('close', { timeout })
		]).catch(() => {});
	await Promise.race([
		page.waitForURL((u) => u.href.startsWith(akOrigin), { timeout: 20_000 }),
		page.waitForEvent('close', { timeout: 20_000 })
	]).catch(() => {});
	let asked = false;
	for (let step = 0; step < 8 && atAk(); step++) {
		const user = page.locator('input[name="uidField"]:visible');
		const password = page.locator('input[type="password"]:visible');
		await Promise.race([
			user.waitFor({ timeout: 20_000 }),
			password.waitFor({ timeout: 20_000 }),
			leaves(20_000)
		]).catch(() => {});
		if (!atAk()) break;
		if (await user.isVisible().catch(() => false)) await user.fill(ak.AK_USERNAME!);
		if (await password.isVisible().catch(() => false)) {
			await password.fill(ak.AK_USER_PASSWORD!);
			asked = true;
		}
		await page.locator('button[type="submit"]:visible').first().click();
		await leaves(5_000);
	}
	return asked;
}

test.describe('step-up through authentik', () => {
	test.use({
		role: 'anonymous',
		// The first save is refused with step_up_required before the dialog opens
		allowProblems: /status of 403|http 403: PATCH .*\/api\/settings\/general|\/ws\/sip|WebSocket connection/
	});
	test.setTimeout(15 * 60_000);

	test('two step-ups in one authentik session, past the window, both save the change', async ({
		page,
		baseURL
	}) => {
		const ak = authentik();
		const owner = await signInApi(baseURL!, ROLES.owner, e2ePassword());
		await write(owner, 'POST', '/api/auth/step-up', { password: e2ePassword() });
		const departments = await data<{ items: { id: string }[] }>(await owner.ctx.get('/api/departments'));
		const provider = await write<{ id: string }>(owner, 'POST', '/api/settings/oidc/providers', {
			name: 'Fernhill ID',
			enabled: true,
			issuer_url: ak.AK_ISSUER,
			client_id: ak.AK_CLIENT_ID,
			client_secret: ak.AK_CLIENT_SECRET,
			allowed_networks: ['127.0.0.1'],
			auto_provision: true,
			default_department_id: departments.items[0]!.id,
			default_role: 'user'
		});
		expect(provider.id).toBeTruthy();
		await page.goto(`${UI}/login`);
		await page.getByRole('link', { name: 'Sign in with Fernhill ID' }).click();
		expect(await atAuthentik(page, ak)).toBe(true);
		await page.waitForURL((u) => u.pathname !== '/login' && !u.pathname.startsWith('/api/'));
		// Settings > Server needs a system role
		const people = await data<{ items: { id: string; username: string }[] }>(
			await owner.ctx.get(`/api/users?q=${ak.AK_USERNAME}`)
		);
		const mira = people.items.find((p) => p.username === ak.AK_USERNAME)!;
		// A first system role ends the account's sign-ins (decisions P151e,
		// P151f): the console leaves first, so nothing of it asks while
		// signed out, and mira signs in through authentik again after it
		await page.goto('about:blank');
		await write(owner, 'PUT', `/api/users/${mira.id}/system-role`, { role: 'system_admin' });
		await page.goto(`${UI}/login`);
		await page.getByRole('link', { name: 'Sign in with Fernhill ID' }).click();
		await atAuthentik(page, ak);
		await page.waitForURL((u) => u.pathname !== '/login' && !u.pathname.startsWith('/api/'));

		const stepUpAndSave = async (name: string) => {
			await page.goto(`${UI}/admin/settings/server`);
			const field = page.getByRole('textbox', { name: 'Server name' });
			await field.fill(name);
			await page.getByRole('button', { name: 'Save changes' }).click();
			const dialog = page.getByRole('dialog', { name: 'Confirm it is you' });
			await expect(dialog).toContainText('Confirm at Fernhill ID that it is you.');
			const popup = page.waitForEvent('popup');
			await dialog.getByRole('button', { name: 'Continue' }).click();
			const asked = await atAuthentik(await popup, ak);
			await expect(
				page.locator('.toast-message').filter({ hasText: `Saved: Server name ${name}.` })
			).toBeVisible({
				timeout: 20_000
			});
			await expect(field).toHaveValue(name);
			return asked;
		};

		expect(await stepUpAndSave('Fernhill IT first')).toBe(true);
		await page.waitForTimeout(PAST_THE_WINDOW_MS);
		// authentik remembered the first forced sign-in: only max_age makes it ask
		expect(await stepUpAndSave('Fernhill IT second')).toBe(true);
	});
});
