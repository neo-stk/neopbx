/**
 * A running fax moves within its page (docs/fax.md, Movement within a
 * page): between two messages of the server the bar in the list and in the
 * opened fax goes on by itself, never back and never past the page. The
 * running fax is a recorded answer put into the list, so the spec needs no
 * Asterisk and no real minutes.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test fax/progress
 */
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { UI } from '../roles.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');

test('the bar of a fax moves within one page and says about how long it takes', async ({ page }) => {
	// The list is asked again when other faxes change: the page is further on then
	const began = Date.now() - 2_000;
	await page.route(
		(url) => url.pathname === `${UI}/api/faxes`,
		async (route) => {
			const res = await route.fetch();
			const body = (await res.json()) as { data: { items: Record<string, unknown>[] } };
			const sent = body.data.items.find((f) => f.direction === 'out' && f.status === 'sent');
			const running = {
				...sent,
				id: '9999',
				status: 'sending',
				stage: 'sending',
				remote_name: 'Hamburg office',
				pages: 2,
				pages_done: 0,
				page: 1,
				rate_bps: 14400,
				page_elapsed_ms: Date.now() - began,
				page_estimate_ms: 20_000,
				left_ms: 110_000,
				has_document: false
			};
			await route.fulfill({
				response: res,
				json: { ...body, data: { ...body.data, items: [running, ...body.data.items] } }
			});
		}
	);
	await page.goto(`${UI}/supervisor/calls/faxes`);
	const row = page.locator('.np-fax-row', { hasText: 'Hamburg office' });
	await expect(row).toContainText('Sending page 1 of 2, about 2 minutes left');
	await row.getByRole('button').click();
	const opened = page.locator('.np-fax-state');
	await expect(opened.getByRole('status')).toHaveText('Sending page 1 of 2, 14.4 kbit/s');

	for (const place of [row, opened]) {
		const at = () =>
			place
				.locator('.np-fax-meter > span')
				.evaluate((bar) => (100 * bar.getBoundingClientRect().width) / bar.parentElement!.clientWidth);
		const first = await at();
		expect(first).toBeGreaterThan(0);
		const seen = [first];
		await expect
			.poll(async () => {
				seen.push(await at());
				return seen.at(-1)! - first;
			})
			.toBeGreaterThan(5);
		// Forwards only, and page 1 of 2 never takes more than its half
		expect(seen).toEqual([...seen].sort((a, b) => a - b));
		expect(seen.at(-1)).toBeLessThan(50);
	}
	await expectNoAxeViolations(page);
});
