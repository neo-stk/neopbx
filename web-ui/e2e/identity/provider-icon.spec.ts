import { expect, expectNoAxeViolations, test } from '../fixtures.ts';
import { confirm, dialog, open, rowMenu, stepUp } from '../people/actions.ts';
import { authFile, e2ePassword, UI } from '../roles.ts';
import { keptSession, uniqueName, write } from '../stack.ts';

const svg =
	'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="#9a67d8" d="M12 1 23 12 12 23 1 12Z"/><circle cx="12" cy="12" r="4" fill="white"/></svg>';

test.skip(process.env.NEOPBX_FIXTURES === '1' || !e2ePassword(), 'needs a seeded server');
// The owner's kept session works in the settings and a second, signed-out
// browser looks at the sign-in page, so the test adds no sign-in to the
// address's limit. A change asks for the password again when the session did
// not prove it in the last five minutes: the server then answers 403 first.
test.use({
	role: 'owner',
	allowProblems: /http 403: (PUT|DELETE) .*\/api\/settings\/oidc\/providers\/\d+\/icon|status of 403/
});

test('uploads, previews, displays and removes the sign-in icon', async ({ page, browser, baseURL }) => {
	test.setTimeout(60_000);
	const owner = await keptSession(baseURL!, authFile('owner'));
	const name = uniqueName('Icon Login');
	const settings = '/api/settings/oidc/providers';
	await write(owner, 'POST', '/api/auth/step-up', { password: e2ePassword() });
	const provider = await write<{ id: string }>(owner, 'POST', settings, {
		name,
		issuer_url: 'https://login.example.com',
		client_id: 'neopbx',
		enabled: true
	});
	const signedOut = await browser.newContext({ baseURL, storageState: { cookies: [], origins: [] } });
	async function changeIcon(method: 'PUT' | 'DELETE', action: () => Promise<void>) {
		const reply = () =>
			page.waitForResponse(
				(response) =>
					response.request().method() === method &&
					new URL(response.url()).pathname === `${settings}/${provider.id}/icon`
			);
		let [response] = await Promise.all([reply(), action()]);
		if (response.status() === 403) {
			[response] = await Promise.all([reply(), stepUp(page, e2ePassword())]);
		}
		expect(response.ok(), `${method} icon: ${response.status()}`).toBe(true);
	}
	try {
		const login = await signedOut.newPage();
		const violations: string[] = [];
		await login.addInitScript(() => {
			document.addEventListener('securitypolicyviolation', (e) => {
				console.error(`CSP violation: ${e.violatedDirective} ${e.blockedURI}`);
			});
		});
		login.on('console', (m) => {
			if (m.type() === 'error' && m.text().startsWith('CSP violation')) violations.push(m.text());
		});
		await login.goto(`${UI}/login`);
		const button = login.getByRole('link', { name: `Sign in with ${name}`, exact: true });
		await expect(button).toBeVisible();
		const originalHeight = (await button.boundingBox())!.height;
		await expect(button.locator('img')).toHaveCount(0);

		await open(page, '/settings?tab=sso', 'Settings');
		await rowMenu(page, `Actions for ${name}`, 'Edit');
		const sheet = dialog(page, 'Edit provider');
		await changeIcon('PUT', () =>
			sheet.getByLabel('Sign-in button icon', { exact: true }).setInputFiles({
				name: 'diamond.svg',
				mimeType: 'image/svg+xml',
				buffer: Buffer.from(svg)
			})
		);
		const preview = sheet.getByRole('img', { name: 'Sign-in button icon preview' });
		await expect(preview).toBeVisible();
		await expect.poll(() => preview.evaluate((img: HTMLImageElement) => img.naturalWidth)).toBeGreaterThan(0);

		await login.reload();
		const icon = button.locator('img');
		await expect(icon).toBeVisible();
		await expect(icon).toHaveAttribute('alt', '');
		await expect.poll(() => icon.evaluate((img: HTMLImageElement) => img.naturalWidth)).toBeGreaterThan(0);
		expect((await button.boundingBox())!.height).toBe(originalHeight);
		expect((await icon.boundingBox())!.width).toBe(20);
		await expectNoAxeViolations(login);

		await sheet.getByRole('button', { name: 'Remove icon…' }).click();
		await changeIcon('DELETE', () => confirm(page, 'Remove the icon from this sign-in button?', 'Remove'));
		await expect(sheet.getByText('Icon removed.')).toBeVisible();
		await expect(preview).toHaveCount(0);
		await sheet.getByRole('button', { name: 'Cancel' }).click();

		await login.reload();
		await expect(button).toBeVisible();
		await expect(button.locator('img')).toHaveCount(0);
		expect((await button.boundingBox())!.height).toBe(originalHeight);
		expect(violations).toEqual([]);
	} finally {
		await signedOut.close();
		await write(owner, 'DELETE', `${settings}/${provider.id}`);
		await owner.ctx.dispose();
	}
});
