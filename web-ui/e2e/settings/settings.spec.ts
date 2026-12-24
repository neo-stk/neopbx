/**
 * Settings › General, › Network and › Appearance against a seeded server
 * (.github/test-stack/up.sh, Asterisk off): what the seed set shows, a
 * change saves and shows after a reload, a colour that breaks the
 * contrast rule is named and refused, a theme of one's own, a logo, and
 * the account's theme. Each test puts the server back as it found it.
 * A change from a browser session needs a step-up: the owner's kept
 * session proves its password before each test (ownerSteppedUp).
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test settings
 */
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { UI, authFile, e2ePassword } from '../roles.ts';
import { answerStepUps, stepUp } from '../people/actions.ts';
import { keptSession, write } from '../stack.ts';
import { keepSettings, openMore, openTab, ownerSteppedUp, saveChanges } from './actions.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
// The tests change server-wide settings: one at a time
test.describe.configure({ mode: 'serial' });

test.beforeEach(async ({ baseURL }) => {
	await ownerSteppedUp(baseURL!);
});

test.describe('General', () => {
	test('shows the seeded values; a new time zone saves and stays after a reload', async ({
		page,
		baseURL
	}) => {
		await keepSettings(
			baseURL!,
			'/api/settings/general',
			(g: { time_zone: string }) => ({ time_zone: g.time_zone }),
			async () => {
				await openTab(page, 'general');
				await expect(page.getByLabel('Server name')).toHaveValue('Fernhill IT head office');
				await expect(page.getByLabel('Time zone of the server')).toHaveValue('Europe/Berlin');
				// When changes apply is said once, in the section's Save bar, never under a group
				await expect(page.getByText('Applies within seconds.')).toHaveCount(0);
				await expectNoAxeViolations(page);
				await page.getByLabel('Time zone of the server').selectOption('Europe/Vienna');
				const bars = page.getByRole('region', { name: 'Unsaved changes' });
				await expect(bars).toHaveCount(1);
				await expect(page.getByText('Applies within seconds.')).toHaveCount(1);
				await expect(bars.getByText('Applies within seconds.')).toBeVisible();
				await saveChanges(page);
				// The toast; the screen reader's announcer holds the same sentence
				await expect(
					page.locator('.toast-message', { hasText: /Saved: Time zone of the server Europe\/Vienna/ })
				).toBeVisible();
				await page.reload();
				await expect(page.getByLabel('Time zone of the server')).toHaveValue('Europe/Vienna');
			}
		);
	});

	test.describe('as a system admin without a step-up', () => {
		test.use({
			role: 'system_admin',
			allowProblems: /http 403: PATCH .*\/api\/settings\/general$|status of 403/
		});
		test('a save asks for the password first, then goes through', async ({ page, baseURL }) => {
			await keepSettings(
				baseURL!,
				'/api/settings/general',
				(g: { server_name: string }) => ({ server_name: g.server_name }),
				async () => {
					await openTab(page, 'general');
					await page.getByLabel('Server name').fill('Fernhill IT branch office');
					await page
						.getByRole('region', { name: 'Unsaved changes' })
						.getByRole('button', { name: 'Save changes' })
						.click();
					await stepUp(page, e2ePassword());
					await expect(page.getByRole('region', { name: 'Unsaved changes' })).toBeHidden();
					await page.reload();
					await expect(page.getByLabel('Server name')).toHaveValue('Fernhill IT branch office');
				}
			);
		});
	});

	test.describe('as a user', () => {
		test.use({ role: 'user' });
		test('the settings and the phone system page say no access', async ({ page }) => {
			await page.goto(`${UI}/settings?tab=appearance`);
			await expect(page.getByRole('heading', { level: 1, name: /permission|access/i })).toBeVisible();
			await page.goto(`${UI}/phone-system`);
			await expect(page.getByRole('heading', { level: 1, name: /permission|access/i })).toBeVisible();
		});
	});
});

test.describe('Network', () => {
	test('shows the office network; a new audio range saves, a wrong network is named at the field', async ({
		page,
		baseURL
	}) => {
		await keepSettings(
			baseURL!,
			'/api/settings/network',
			(n: { rtp_port_end: number; sip_ipv6: string }) => ({
				rtp_port_end: n.rtp_port_end,
				sip_ipv6: n.sip_ipv6
			}),
			async () => {
				await openTab(page, 'network');
				await expect(page.getByText('This server runs without Asterisk.')).toBeVisible();
				await openMore(page, 'More network settings');
				await expect(page.getByLabel('External address')).toHaveValue('203.0.113.10');
				await expect(page.getByRole('textbox', { name: 'Network 1' })).toHaveValue('192.168.10.0/24');
				await expect(
					page.getByText('Takes effect after a restart of Asterisk.', { exact: true }).first()
				).toBeVisible();
				await expectNoAxeViolations(page);

				// The seed gives accounts without formats German ones (de-DE): 10082 to 11999
				await page.getByLabel('Last port').fill('11999');
				// 959 port pairs, two legs a call (P96)
				await expect(page.getByText(/The range carries 479 calls at once/)).toBeVisible();
				// A range that holds 10080, which browsers never send to, is named at the field (#1201)
				await page.getByLabel('First port').fill('10000');
				await expect(
					page.getByText('Browsers never send to port 10080: start the range above it.')
				).toBeVisible();
				await page.getByLabel('First port').fill('10082');
				await expect(
					page.getByText('Browsers never send to port 10080: start the range above it.')
				).toBeHidden();
				await page.getByRole('button', { name: 'Add network' }).click();
				await page.getByRole('textbox', { name: 'Network 3' }).fill('office');
				await expect(page.getByText('Use a network like 192.168.1.0/24.')).toBeVisible();
				await page.getByRole('button', { name: 'Remove: Network 3' }).click();
				const ipv6 = page.getByLabel('SIP and audio over IPv6');
				await expect(ipv6).toHaveValue('off');
				await ipv6.selectOption('On when the server has a public IPv6 address');
				const sent = page.waitForRequest(
					(r) => r.method() === 'PATCH' && r.url().endsWith('/api/settings/network')
				);
				await saveChanges(page);
				expect((await sent).postDataJSON()).toEqual({ rtp_port_end: 11999, sip_ipv6: 'auto' });
				await page.reload();
				await expect(page.getByLabel('Last port')).toHaveValue('11999');
				await openMore(page, 'More network settings');
				await expect(ipv6).toHaveValue('auto');
			}
		);
	});

	test('the save bar says when a change needs a restart of Asterisk (#2683)', async ({ page }) => {
		await openTab(page, 'network');
		const bar = page.getByRole('region', { name: 'Unsaved changes' });
		await page.getByLabel('Last port').fill('10997');
		await expect(bar.getByText('Applies within seconds.')).toBeVisible();
		await page.getByLabel('SIP port (UDP and TCP)').fill('5070');
		await expect(bar.getByText('Takes effect after a restart of Asterisk.')).toBeVisible();
		await expect(bar.getByText('Applies within seconds.')).toHaveCount(0);
		await bar.getByRole('button', { name: 'Discard' }).click();
	});

	test.describe('a refusal', () => {
		test.use({ allowProblems: /http 400: PATCH .*\/api\/settings\/network$|status of 400/ });
		test('the server refuses a SIP port the console uses, and says so', async ({ page, baseURL }) => {
			await answerStepUps(page);
			const port = Number(new URL(baseURL!).port);
			await openTab(page, 'network');
			await page.getByLabel('SIP port (UDP and TCP)').fill(String(port));
			await page
				.getByRole('region', { name: 'Unsaved changes' })
				.getByRole('button', { name: 'Save changes' })
				.click();
			await expect(
				page.getByText(`Port ${port} is taken by the console or by Asterisk's HTTP server.`)
			).toBeVisible();
			await page
				.getByRole('region', { name: 'Unsaved changes' })
				.getByRole('button', { name: 'Discard' })
				.click();
		});
	});
});

test.describe('Appearance', () => {
	// The refusals are the point; Chromium logs each one as a failed request too
	test.use({
		allowProblems:
			/http 4(00|22): (PATCH|PUT) .*\/api\/settings\/appearance(\/files\/logo_dark)?$|status of 4(00|22)/
	});
	test('a pale accent is named and refused; a deep one saves and reaches branding.css', async ({
		page,
		baseURL
	}) => {
		await answerStepUps(page);
		await keepSettings(
			baseURL!,
			'/api/settings/appearance',
			(a: { accent_light: string }) => ({ accent_light: a.accent_light }),
			async () => {
				await openTab(page, 'appearance');
				await expectNoAxeViolations(page);
				// The hex field of the colour field (the colour picker beside it has the same name)
				const accent = page.locator('#accent-light input:not([type="color"])');
				await accent.fill('#9ec5ff');
				await expect(
					page.getByText(/Accent on Page background reaches 1[.,]8:1 and needs 4[.,]5:1/)
				).toBeVisible();
				await page
					.getByRole('region', { name: 'Unsaved changes' })
					.getByRole('button', { name: 'Save changes' })
					.click();
				await expect(page.getByText(/Not saved: Too little contrast \(Light\)/)).toBeVisible();

				await accent.fill('#0b5c2e');
				await saveChanges(page);
				const css = await (await page.request.get('/css/branding.css')).text();
				expect(css).toContain('--accent-blue: #0b5c2e;');
				await page.reload();
				await expect(page.locator('html')).toHaveCSS('--accent-blue', '#0b5c2e');
			}
		);
	});

	test('a theme of my own: colours checked while I pick, made, renamed, deleted', async ({ page }) => {
		await openTab(page, 'appearance');
		await openMore(page, 'More appearance settings');
		await page.getByRole('button', { name: 'New theme' }).click();
		const sheet = page.getByRole('dialog', { name: 'New theme' });
		await sheet.getByLabel('Name', { exact: true }).fill('E2E sand');
		const muted = sheet.getByLabel('Secondary text').and(sheet.locator('input:not([type="color"])')).first();
		await muted.fill('#b0b6b8');
		await expect(sheet.getByText(/Pairs below the contrast the console needs/)).toBeVisible();
		await expect(sheet.getByRole('button', { name: 'Make theme' })).toBeDisabled();
		await expectNoAxeViolations(page);
		await muted.fill('#566064');
		await sheet.getByRole('button', { name: 'Make theme' }).click();
		await expect(sheet).toBeHidden();
		await expect(page.getByText('Theme E2E sand made.', { exact: false })).toBeVisible();

		await page.getByRole('button', { name: 'Actions for E2E sand' }).click();
		await page.getByRole('menuitem', { name: 'Edit E2E sand' }).click();
		const edit = page.getByRole('dialog', { name: 'Edit theme' });
		await edit.getByLabel('Name', { exact: true }).fill('E2E dune');
		await edit.getByRole('button', { name: 'Save theme' }).click();
		await expect(page.getByText('Theme E2E dune saved.')).toBeVisible();

		await page.getByRole('button', { name: 'Actions for E2E dune' }).click();
		await page.getByRole('menuitem', { name: 'Delete E2E dune…' }).click();
		const ask = page.getByRole('dialog', { name: 'Delete the theme E2E dune?' });
		await ask.getByRole('button', { name: 'Delete' }).click();
		await expect(page.getByText('Theme E2E dune deleted.')).toBeVisible();
		await expect(page.getByRole('button', { name: 'Actions for E2E dune' })).toHaveCount(0);
	});

	test('a logo for dark backgrounds: an SVG with a script is refused, a clean one uploads and is removed', async ({
		page,
		baseURL
	}) => {
		await openTab(page, 'appearance');
		await openMore(page, 'More appearance settings');
		const row = page.locator('#logo-dark');
		const picker = page.getByLabel('Upload a file for Logo for dark backgrounds');
		await picker.setInputFiles({
			name: 'bad.svg',
			mimeType: 'image/svg+xml',
			buffer: Buffer.from('<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>')
		});
		await expect(row.getByText(/parts that run or load something: <script>/)).toBeVisible();
		await picker.setInputFiles({
			name: 'logo.svg',
			mimeType: 'image/svg+xml',
			buffer: Buffer.from(
				'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 120 32"><rect width="120" height="32" fill="#72c98c"/></svg>'
			)
		});
		await expect(row.getByText('Uploaded. Every page shows it at its next load.')).toBeVisible();
		await expect(row.getByRole('img')).toHaveAttribute('src', /\/branding\/logo-dark\?v=[0-9a-f]{12}$/);
		const served = await page.request.get('/branding/logo-dark');
		expect(served.headers()['content-type']).toBe('image/svg+xml');

		await row.getByRole('button', { name: 'Remove…' }).click();
		await page
			.getByRole('dialog', { name: 'Remove this picture?' })
			.getByRole('button', { name: 'Remove' })
			.click();
		await expect(row.getByText("Removed. NeoPBX's picture shows again.")).toBeVisible();
		expect((await page.request.get(`${baseURL}/branding/logo-dark`)).status()).toBe(404);
	});
});

test.describe('the account theme', () => {
	test.use({ role: 'manager' });
	// A run that stopped halfway leaves the account dark: start from the default
	test.beforeEach(async ({ baseURL }) => {
		const s = await keptSession(baseURL ?? '', authFile('manager'));
		await write(s, 'PATCH', '/api/me', { theme: '' });
		await s.ctx.dispose();
	});
	test('Dark in the account menu stays after a reload, on the account', async ({ page }) => {
		await page.goto(`${UI}/`);
		await page.getByRole('button', { name: /Mira Novak/ }).click();
		// The reload reads the account: it waits for the save's answer, not only
		// its request, or it can read the theme from before the save (#360)
		const saved = page.waitForResponse(
			(r) => r.request().method() === 'PATCH' && r.url().endsWith('/api/me')
		);
		await page.getByRole('menuitemradio', { name: 'Dark' }).click();
		const answer = await saved;
		expect(answer.request().postDataJSON()).toEqual({ theme: 'dark' });
		expect(answer.ok()).toBe(true);
		await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
		await page.reload();
		await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
		await expectNoAxeViolations(page);
		// Back to the console's default
		await page.getByRole('button', { name: /Mira Novak/ }).click();
		await page.getByRole('menuitemradio', { name: 'Console default' }).click();
		await expect(page.locator('html')).toHaveAttribute('data-theme-mode', 'system');
	});
});
