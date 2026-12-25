import type { Page } from '@playwright/test';

/**
 * Lets a page sit for ms of its own time, without waiting that long: every
 * timer due in it runs, as often as it is due. Put the page's clock in the
 * test's hands before the page loads (page.clock.install()). A request a
 * timer sends has left the page when this ends.
 *
 * A loop that waits for an answer before it sets its next timer runs once
 * here: enough for "asks nothing", not for "asks at most n times".
 */
export async function sitIdle(page: Page, ms: number): Promise<void> {
	await page.clock.runFor(ms);
	await page.waitForTimeout(300);
}
