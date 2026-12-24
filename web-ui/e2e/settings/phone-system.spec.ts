/**
 * The phone engine on Settings > Network and certificates against a seeded server. The test stack runs
 * without Asterisk, so the page shows that state from the real server.
 * The states with Asterisk (connected and owing a restart, a file changed
 * by hand) come from answers recorded next to a real Asterisk
 * (tests/fixtures/settings), routed in for GET /api/pbx/status only; the
 * actions still go to the real server, which answers that Asterisk is off.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test phone-system
 */
import fs from 'node:fs';
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { UI } from '../roles.ts';
import { sitIdle } from '../idle.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');

const recorded = (name: string) => fs.readFileSync(`tests/fixtures/settings/${name}.json`, 'utf8');

test('Asterisk switched off: the state says so, and there is nothing to apply', async ({ page }) => {
	await page.goto(`${UI}/admin/settings/network#phone-engine`);
	await expect(page.getByRole('heading', { level: 1, name: 'Settings' })).toBeVisible();
	const engine = page.locator('#phone-engine');
	await expect(engine.getByRole('heading', { level: 3, name: 'Phone engine' })).toBeVisible();
	await expect(engine.getByText('Asterisk is switched off on this server')).toBeVisible();
	await expect(engine.getByText(/NEOPBX_ASTERISK is off/)).toBeVisible();
	await expect(engine.getByRole('button', { name: 'Apply now' })).toHaveCount(0);
	await expectNoAxeViolations(page);
});

test.describe('with Asterisk', () => {
	// The real server answers the actions: Asterisk is off on the test stack
	test.use({ allowProblems: /409|Conflict/ });

	test('owing a restart with a file changed by hand: the why, the files and the actions', async ({
		page
	}) => {
		await page.route('**/api/pbx/status', (r) =>
			r.fulfill({ contentType: 'application/json', body: recorded('pbx-status-restart') })
		);
		await page.goto(`${UI}/admin/settings/network#phone-engine`);
		const engine = page.locator('#phone-engine');
		await expect(engine.getByText('Connected', { exact: true })).toBeVisible();
		await expect(engine.getByText('24.0.0', { exact: true })).toBeVisible();
		// The build Asterisk names; the expected one shows only when it is another
		await expect(engine.getByText('NeoPBX level 1, recipe', { exact: false })).toBeVisible();
		await expect(engine.getByText('Expected build', { exact: true })).toHaveCount(0);
		// SIP over TLS comes from the certificate's state (GET /api/certificates)
		await expect(engine.getByText('SIP over TLS', { exact: true })).toBeVisible();
		await expect(engine.getByText(/^On \(.?5061.?\)$/)).toBeVisible();
		await expect(engine.getByRole('heading', { name: 'Restart of Asterisk' })).toBeVisible();
		await expect(engine.getByText('pjsip_transports.conf')).toBeVisible();
		await expect(engine.getByRole('heading', { name: 'Changed by hand' })).toBeVisible();
		await expect(engine.getByText('rtp.conf', { exact: true })).toBeVisible();
		await expect(engine.getByText('changed since the server wrote them')).toBeVisible();
		await expectNoAxeViolations(page);

		await engine.getByRole('button', { name: 'Restart when no call is up' }).click();
		await expect(engine.getByText('This server runs without Asterisk.')).toBeVisible();

		await engine.getByRole('button', { name: 'Apply now' }).click();
		await expect(engine.getByText('This server runs without Asterisk.').nth(1)).toBeVisible();

		await engine.getByRole('button', { name: 'Restart now…' }).click();
		const ask = page.getByRole('dialog', { name: 'Restart Asterisk now?' });
		await expect(ask.getByText(/Every call that is up ends/)).toBeVisible();
		await ask.getByRole('button', { name: 'Cancel' }).click();
		await expect(ask).toBeHidden();
	});

	test('not reachable: the reason, and an idle page does not ask again and again', async ({ page }) => {
		await page.clock.install();
		const down = JSON.parse(recorded('pbx-status-up')) as {
			data: { link: { connected: boolean; error: string | null } };
		};
		down.data.link.connected = false;
		down.data.link.error = 'dial tcp 127.0.0.1:8088: connect: connection refused';
		let asked = 0;
		await page.route('**/api/pbx/status', (r) => {
			asked++;
			return r.fulfill({ contentType: 'application/json', body: JSON.stringify(down) });
		});
		await page.goto(`${UI}/admin/settings/network#phone-engine`);
		const engine = page.locator('#phone-engine');
		await expect(engine.getByText('Not reachable', { exact: true })).toBeVisible();
		await expect(engine.getByText('Asterisk does not answer')).toBeVisible();
		await expect(engine.getByText(/connection refused/)).toBeVisible();
		// It loads again when the live events say the link changed, never on a timer
		await page.waitForTimeout(1_500);
		const settled = asked;
		await sitIdle(page, 12_000);
		expect(asked, 'status requests while idle').toBe(settled);
	});
});
