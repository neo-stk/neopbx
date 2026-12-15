/**
 * The sign-in page against the fixture server (e2e/fixture-server.ts),
 * which answers as a server without a session when the browser carries
 * its signed-out cookie: the page draws, for pictures and checks without
 * a seeded server. signin.spec.ts tests the sign-in itself.
 *
 *   NEOPBX_FIXTURES=1 npx playwright test signin-fixture
 */
import { test, expect, expectNoAxeViolations } from './fixtures.ts';
import { UI } from './roles.ts';

test.skip(process.env.NEOPBX_FIXTURES !== '1', 'needs the fixture server');
test.use({ role: 'anonymous' });

test('the fixture server shows the sign-in page to a browser without a session', async ({
	page,
	baseURL
}) => {
	await page.context().addCookies([{ name: 'neopbx_fixture_session', value: 'signed-out', url: baseURL! }]);
	await page.goto(`${UI}/login`);
	await expect(page.getByRole('heading', { level: 1, name: 'Sign in' })).toBeVisible();
	await expect(page.getByLabel('Username')).toBeFocused();
	await expect(page.getByRole('button', { name: 'Sign in', exact: true })).toBeVisible();
	await expect(page.getByText('Could not reach the server')).toHaveCount(0);
	await expectNoAxeViolations(page);
	await page.emulateMedia({ colorScheme: 'dark' });
	await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
	await expectNoAxeViolations(page);
});
