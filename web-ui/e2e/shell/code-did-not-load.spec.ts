/**
 * A page's own stylesheet or script that does not arrive, as when the
 * network changes while the page loads (Chromium's ERR_NETWORK_CHANGED,
 * #1908): the page loads once more by itself and comes up; when the file
 * keeps failing, the page says that the connection dropped and offers to
 * try again, never that the server failed.
 */
import type { Page } from '@playwright/test';
import { test, expect } from '../fixtures.ts';

// The aborted request and Vite's and SvelteKit's reports of it
test.use({
	allowProblems:
		/net::ERR_FAILED|Unable to preload CSS|dynamically imported module|Importing a module script failed|Failed to load resource/
});

const SERVER_FAILED = 'Something went wrong on the server';
const CSS = /^\/_ui\/immutable\/assets\/.+\.css$/;

/**
 * Opens the console, then moves inside the app to another page while the
 * first `times` requests for that page's new files matching pattern fail;
 * returns how many of them were asked.
 */
async function openNextPage(page: Page, pattern: RegExp, times: number): Promise<{ asked: number }> {
	const loaded = new Set<string>();
	page.on('requestfinished', (r) => loaded.add(new URL(r.url()).pathname));
	await page.goto('/admin');
	await expect(page.getByRole('navigation').first()).toBeVisible();
	const seen = { asked: 0 };
	await page.route(
		(url) => pattern.test(url.pathname) && !loaded.has(url.pathname),
		(route) => (seen.asked++ < times ? route.abort('failed') : route.fallback())
	);
	// A link inside the app: SvelteKit moves there without a page load
	await page.evaluate(() => {
		const a = document.createElement('a');
		a.href = '/admin/settings/security';
		a.textContent = 'next';
		document.body.append(a);
		a.click();
	});
	return seen;
}

test("a page's stylesheet that fails once: the page loads again by itself and comes up", async ({ page }) => {
	const css = await openNextPage(page, CSS, 1);
	await expect(page.locator('#attack-protection')).toBeVisible({ timeout: 15_000 });
	await expect(page.getByText(SERVER_FAILED)).toHaveCount(0);
	expect(css.asked).toBeGreaterThan(1);
});

test("a page's stylesheet that keeps failing: the page says the connection dropped and offers to try again", async ({
	page
}) => {
	await openNextPage(page, CSS, 1_000);
	await expect(
		page.getByRole('heading', { name: 'The connection dropped while the page loaded' })
	).toBeVisible({
		timeout: 15_000
	});
	await expect(page.getByText(SERVER_FAILED)).toHaveCount(0);
	await expect(page.getByRole('button', { name: 'Try again' })).toBeVisible();
});
