import { createHash, generateKeyPairSync, randomBytes, sign } from 'node:crypto';
import { readFile } from 'node:fs/promises';
import { join } from 'node:path';
import { request } from '@playwright/test';
import { expect, test } from './fixtures.ts';

// The seeded browser test stack runs without an Asterisk SIP socket.
test.use({ allowProblems: /WebSocket connection to .*\/ws\/sip.*Unexpected response code: 503/ });

function makeAppKey() {
	const { privateKey, publicKey } = generateKeyPairSync('ec', { namedCurve: 'prime256v1' });
	return (method: string, url: string, token?: string) => {
		const encode = (value: object) => Buffer.from(JSON.stringify(value)).toString('base64url');
		const header = encode({ alg: 'ES256', typ: 'dpop+jwt', jwk: publicKey.export({ format: 'jwk' }) });
		const claims = encode({
			htm: method,
			htu: url,
			iat: Math.floor(Date.now() / 1000),
			jti: randomBytes(16).toString('base64url'),
			...(token ? { ath: createHash('sha256').update(token).digest('base64url') } : {})
		});
		const input = header + '.' + claims;
		return (
			input +
			'.' +
			sign('sha256', Buffer.from(input), { key: privateKey, dsaEncoding: 'ieee-p1363' }).toString('base64url')
		);
	};
}

function secretFromLink(link: string, expectedBase: string): string {
	const url = new URL(link);
	const params = new URLSearchParams(url.hash.slice(1));
	expect([...params.keys()].sort()).toEqual(['secret', 'server', 'v']);
	expect(params.get('v')).toBe('1');
	expect(params.get('server')).toBe(expectedBase);
	const secret = params.get('secret') ?? '';
	expect(secret).not.toBe('');
	return secret;
}

test('sets up the phone app by QR code, supports hide and replace, and clears on redeem', async ({
	page,
	browserName
}) => {
	test.skip(process.env.NEOPBX_FIXTURES === '1', 'Needs the real app sign-in routes');
	test.skip(browserName !== 'chromium', 'The test creates the only active enrolment for the kept account');
	await page.addInitScript(() => localStorage.setItem('neopbx_caller_first_run', 'done'));
	await page.goto('/phone/settings/devices');
	const base = new URL(page.url()).origin;
	const enrolPath = '/api/app/sign-in/enrolment';
	const app = await request.newContext({ baseURL: base, storageState: { cookies: [], origins: [] } });
	const cleanup: Array<{ id: string; access: string; proof: ReturnType<typeof makeAppKey> }> = [];
	try {
		const section = page.getByRole('region', { name: 'Set up the phone app' });
		await section.getByRole('button', { name: 'Show QR code' }).click();
		await expect(section.getByRole('img', { name: 'Phone app setup QR code' })).toBeVisible();
		const firstLink = await section.getByRole('textbox', { name: 'Phone app setup link' }).inputValue();
		const firstSecret = secretFromLink(firstLink, base);

		// Download setup file matches the shown link.
		const [download] = await Promise.all([
			page.waitForEvent('download'),
			section.getByRole('button', { name: 'Download setup file' }).click()
		]);
		expect(download.suggestedFilename()).toBe('neopbx.enrolment');
		const downloaded = await download.path();
		expect((await readFile(downloaded, 'utf8')).trim()).toBe(firstLink);

		// Replace issues a new code and invalidates the old one immediately.
		await section.getByRole('button', { name: 'Replace' }).click();
		await expect(section.getByRole('textbox', { name: 'Phone app setup link' })).not.toHaveValue(firstLink);
		const replacedLink = await section.getByRole('textbox', { name: 'Phone app setup link' }).inputValue();
		const replacedSecret = secretFromLink(replacedLink, base);
		expect(replacedSecret).not.toBe(firstSecret);
		const proof1 = makeAppKey();
		expect(
			(
				await app.post(enrolPath, {
					headers: { DPoP: proof1('POST', base + enrolPath), 'X-NeoPBX-App-Version': '1' },
					data: { secret: firstSecret, install: { kind: 'mobile', name: 'NeoPBX on old phone' } }
				})
			).status()
		).toBe(401);

		const screenshots = process.env.APP_SIGN_IN_SCREENSHOT_DIR;
		if (screenshots && browserName === 'chromium') {
			for (const colorScheme of ['light', 'dark'] as const) {
				await page.emulateMedia({ colorScheme });
				await expect(page.locator('html')).toHaveAttribute('data-theme', colorScheme);
				await section.screenshot({ path: join(screenshots, 'phone-app-' + colorScheme + '.png') });
			}
		}

		// Hide clears the code from the page and cancels it on the server immediately.
		await section.getByRole('button', { name: 'Hide' }).click();
		await expect(section.getByRole('img', { name: 'Phone app setup QR code' })).toHaveCount(0);
		await expect(section.getByRole('textbox', { name: 'Phone app setup link' })).toHaveCount(0);
		expect(
			(
				await app.post(enrolPath, {
					headers: { DPoP: proof1('POST', base + enrolPath), 'X-NeoPBX-App-Version': '1' },
					data: { secret: replacedSecret, install: { kind: 'mobile', name: 'NeoPBX on hidden phone' } }
				})
			).status()
		).toBe(401);

		// Show a fresh code and redeem it: the code clears at once and confirms the device name.
		await section.getByRole('button', { name: 'Show QR code' }).click();
		await expect(section.getByRole('img', { name: 'Phone app setup QR code' })).toBeVisible();
		const activeLink = await section.getByRole('textbox', { name: 'Phone app setup link' }).inputValue();
		const activeSecret = secretFromLink(activeLink, base);
		const redeem1 = await app.post(enrolPath, {
			headers: { DPoP: proof1('POST', base + enrolPath), 'X-NeoPBX-App-Version': '1' },
			data: { secret: activeSecret, install: { kind: 'mobile', name: 'NeoPBX on test phone' } }
		});
		expect(redeem1.status(), redeem1.ok() ? undefined : (await redeem1.json()).code).toBe(200);
		const session1 = (await redeem1.json()).data;
		cleanup.push({ id: session1.session_id, access: session1.access_token, proof: proof1 });
		expect(
			(
				await app.post(enrolPath, {
					headers: { DPoP: proof1('POST', base + enrolPath), 'X-NeoPBX-App-Version': '1' },
					data: { secret: activeSecret, install: { kind: 'mobile', name: 'NeoPBX on test phone' } }
				})
			).status()
		).toBe(401);

		await expect(section.getByRole('img', { name: 'Phone app setup QR code' })).toHaveCount(0);
		await expect(section.getByRole('textbox', { name: 'Phone app setup link' })).toHaveCount(0);
		await expect(section.getByText('Phone set up as NeoPBX on test phone.', { exact: true })).toBeVisible();

		// On /account, the first session is listed, and redeeming a code there clears it
		// and refreshes the App sessions list without reloading the page.
		await page.goto('/account');
		const accountSection = page.getByRole('region', { name: 'Set up the phone app' });
		await expect(accountSection).toBeVisible();
		const sessionsList = page.getByRole('list', { name: 'App sessions' });
		await expect(sessionsList.getByText('NeoPBX on test phone', { exact: true })).toBeVisible();

		await accountSection.getByRole('button', { name: 'Show QR code' }).click();
		await expect(accountSection.getByRole('img', { name: 'Phone app setup QR code' })).toBeVisible();
		await expect(accountSection.getByRole('button', { name: 'Replace' })).toBeVisible();
		await expect(accountSection.getByRole('button', { name: 'Hide' })).toBeVisible();
		const accountLink = await accountSection
			.getByRole('textbox', { name: 'Phone app setup link' })
			.inputValue();
		const accountSecret = secretFromLink(accountLink, base);

		const proof2 = makeAppKey();
		const redeem2 = await app.post(enrolPath, {
			headers: { DPoP: proof2('POST', base + enrolPath), 'X-NeoPBX-App-Version': '1' },
			data: { secret: accountSecret, install: { kind: 'mobile', name: 'NeoPBX on second phone' } }
		});
		expect(redeem2.status(), redeem2.ok() ? undefined : (await redeem2.json()).code).toBe(200);
		const session2 = (await redeem2.json()).data;
		cleanup.push({ id: session2.session_id, access: session2.access_token, proof: proof2 });

		await expect(accountSection.getByRole('img', { name: 'Phone app setup QR code' })).toHaveCount(0);
		await expect(accountSection.getByRole('textbox', { name: 'Phone app setup link' })).toHaveCount(0);
		await expect(
			accountSection.getByText('Phone set up as NeoPBX on second phone.', { exact: true })
		).toBeVisible();
		await expect(sessionsList.getByText('NeoPBX on second phone', { exact: true })).toBeVisible();
	} finally {
		for (const s of cleanup) {
			const remove = '/api/me/app-sessions/' + s.id;
			await app.delete(remove, {
				headers: { Authorization: 'DPoP ' + s.access, DPoP: s.proof('DELETE', base + remove, s.access) }
			});
		}
		await app.dispose();
	}
});

test('serves the app return landing page without sending the fragment anywhere', async ({ page }) => {
	test.skip(process.env.NEOPBX_FIXTURES === '1', 'Needs the real /app/return route');
	const requests: string[] = [];
	page.on('request', (req) => requests.push(req.url()));
	const fragment = '#code=test-one-time-code&state=test-state-value';
	const res = await page.goto('/app/return' + fragment);
	expect(res?.status()).toBe(200);
	expect(res?.headers()['referrer-policy']).toBe('no-referrer');
	expect(res?.headers()['cache-control']).toBe('no-store');
	const open = page.getByRole('link', { name: 'Open NeoPBX' });
	await expect(open).toBeVisible();
	await expect(open).toHaveAttribute('href', 'org.neopbx.app:/sign-in' + fragment);
	await expect(page.getByText('If NeoPBX is not installed on this device, close this page.')).toBeVisible();
	expect(requests).toHaveLength(1);
	expect(requests[0]).not.toContain('test-one-time-code');
	expect(requests[0]).not.toContain('test-state-value');
});
