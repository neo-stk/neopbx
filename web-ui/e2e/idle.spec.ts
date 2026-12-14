/**
 * The idle sign-out, against a seeded server whose sessions end after a
 * minute without activity (up.sh with NEOPBX_SESSION_IDLE_SECONDS=60,
 * its address in E2E_IDLE_URL and its secrets in E2E_IDLE_SECRETS_DIR):
 * the console warns, the server ends the session, and the sign-in page
 * says why and leads back.
 */
import { test, expect, expectNoAxeViolations } from './fixtures.ts';
import { ROLES, UI, stackSecret } from './roles.ts';
import { signInApi } from './stack.ts';
import { consoleDrawn } from './shell/frame.ts';

const idle = process.env.E2E_IDLE_URL ?? '';
const password = stackSecret('e2e_password', process.env.E2E_IDLE_SECRETS_DIR ?? '');

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
test.skip(!idle || !password, 'E2E_IDLE_URL and E2E_IDLE_SECRETS_DIR name no server with a short idle time');
test.use({
	role: 'anonymous',
	baseURL: idle,
	// The session ends on purpose: requests after it (including web caller credentials) are refused
	allowProblems:
		/http 401: (GET|POST) .*\/api\/|http 403: POST .*\/api\/webcaller\/credentials|status of 40[13]|\/ws\/sip|WebSocket connection/
});

test('the server signs an idle session out and the sign-in page says why', async ({ page, context }) => {
	test.setTimeout(110_000);
	const s = await signInApi(idle, ROLES.user, password);
	await context.addCookies((await s.ctx.storageState()).cookies);
	await s.ctx.dispose();

	await page.goto(`${UI}/?from=idle`);
	await expect(consoleDrawn(page)).toBeVisible({ timeout: 15_000 });
	// Nobody touches the page: the warning, then the sign-in page with the reason
	await page.waitForURL((u) => u.pathname === `${UI}/login`, { timeout: 90_000 });
	await expect(
		page.getByRole('status').filter({ hasText: 'You were signed out after a time without activity.' })
	).toBeVisible();
	await expectNoAxeViolations(page);
	await page.getByLabel('Username').fill(ROLES.user);
	await page.getByLabel('Password', { exact: false }).first().fill(password);
	await page.getByRole('button', { name: 'Sign in', exact: true }).click();
	await expect(consoleDrawn(page)).toBeVisible({ timeout: 15_000 });
	expect(new URL(page.url()).search).toBe('?from=idle');
});
