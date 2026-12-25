/**
 * Fax calls in the console's call views against a seeded server: on the
 * live board a fax call has the fax mark, its box and direction and the
 * page it is at, and only End (the server refuses everything else on a
 * fax, call_is_fax). The board's calls are a recorded answer
 * (e2e/flat/live-board-calls.json) with one call turned into a fax, so the
 * spec runs on the plain stack next to the specs that count calls.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test fax/calls
 */
import fs from 'node:fs';
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { UI } from '../roles.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');

const recorded = JSON.parse(
	fs.readFileSync(new URL('../flat/live-board-calls.json', import.meta.url), 'utf8')
) as { calls: Record<string, unknown>[] } & Record<string, unknown>;

test('a fax call on the live board says fax, its box and its page, and offers only End', async ({ page }) => {
	const [first, ...rest] = recorded.calls;
	const faxCall = {
		...first,
		direction: 'outbound',
		kind: 'fax',
		recording: true,
		may_listen: true,
		may_control: true,
		may_park: true,
		control_extension_ids: ['1'],
		fax: {
			box_id: '1',
			direction: 'out',
			stage: 'transferring',
			page: 3,
			pages_done: 2,
			page_count: 10,
			rate_bps: 14400,
			t38: true,
			page_elapsed_ms: 20_000,
			page_estimate_ms: 40_000,
			left_ms: 170_000
		}
	};
	await page.route(
		(url) => url.pathname === `${UI}/api/supervisor/live`,
		async (route) => {
			const res = await route.fetch();
			const body = (await res.json()) as { data: Record<string, unknown> };
			await route.fulfill({
				response: res,
				json: { ...body, data: { ...body.data, ...recorded, calls: [faxCall, ...rest] } }
			});
		}
	);
	await page.goto(`${UI}/supervisor/live`);
	const card = page.locator(`.call-card[data-call-id="${String(first?.id)}"]`);
	await expect(card).toContainText('Fax');
	await expect(card).toContainText('From Office fax, Page 3 of 10');
	await expect(card).toContainText('about 3 minutes left');
	await expect(card.locator('.np-fax-meter')).toBeVisible();
	await expect(card.getByRole('button', { name: 'End' })).toBeVisible();
	for (const name of ['Listen', 'Whisper', 'Join', 'Transfer', 'Park', 'Pick up']) {
		await expect(card.getByRole('button', { name, exact: true })).toHaveCount(0);
	}
	await expect(card.getByText('Recording')).toHaveCount(0);
	// A voice call next to it keeps its keys
	const voice = page.locator('.call-card[data-call-id]', { hasText: 'Ben Schulz' });
	await expect(voice.getByRole('button', { name: 'End' })).toBeVisible();
	await expectNoAxeViolations(page);
});
