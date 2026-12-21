/**
 * Sign-in through the provider with a console built for a base path
 * (NEOPBX_UI_BASE=/pbx), which the server serves under that base
 * (#2563). Every redirect of the sign-in stays under it: the way back,
 * the start page when there is none, and a refusal. Runs against a stack
 * whose server serves such a build:
 *
 *   NEOPBX_UI_BASE=/pbx npm run build
 *   .github/test-stack/up.sh start base <bin dir> NEOPBX_WEB_UI_DIR=<web-ui/build>
 *   NEOPBX_UI_BASE=/pbx NEOPBX_URL=<url> E2E_SECRETS_DIR=<secrets> npx playwright test identity/base-path
 */
import { test, expect } from '../fixtures.ts';
import { UI, stackSecret } from '../roles.ts';
import { consoleDrawn } from '../shell/frame.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
test.skip(UI === '', 'needs a console built for a base path (NEOPBX_UI_BASE)');
test.skip(!stackSecret('fake_idp_client_secret'), 'needs the fake provider of the test stack');

test.use({ role: 'anonymous', allowProblems: /\/ws\/sip|WebSocket connection/ });

test('a provider sign-in comes back to its page under the base', async ({ page }) => {
	await page.goto(`${UI}/login?return=${encodeURIComponent(`${UI}/account`)}`);
	await page.getByRole('link', { name: 'Sign in with Fernhill Login' }).click();
	await page.getByRole('button', { name: 'Nora Vogel' }).click();
	await expect(consoleDrawn(page)).toBeVisible({ timeout: 15_000 });
	expect(new URL(page.url()).pathname).toBe(`${UI}/account`);
});

test('a provider sign-in without a way back opens the console under the base', async ({ page }) => {
	await page.goto(`${UI}/login`);
	await page.getByRole('link', { name: 'Sign in with Fernhill Login' }).click();
	await page.getByRole('button', { name: 'Nora Vogel' }).click();
	await expect(consoleDrawn(page)).toBeVisible({ timeout: 15_000 });
	expect(new URL(page.url()).pathname.startsWith(`${UI}/`)).toBe(true);
});

test('a refused provider sign-in says why on the sign-in page under the base', async ({ page }) => {
	// A callback this browser did not start is refused
	await page.goto('/api/auth/oidc/callback?state=other&code=other');
	await expect(page.getByRole('alert')).toContainText(
		'The sign-in has ended. Start it again from this page.'
	);
	expect(new URL(page.url()).pathname).toBe(`${UI}/login`);
});
