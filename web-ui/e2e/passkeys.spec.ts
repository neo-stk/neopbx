/**
 * Passkeys against the seeded server, in Chromium with its virtual
 * authenticator (WebAuthn over the DevTools protocol): add one on Your
 * account after the password again, sign in with it alone and as the
 * second step after the password, step up with it, and remove it. Passkeys
 * need a host name, so the browser opens the server at localhost.
 */
import type { CDPSession, Page } from '@playwright/test';
import { test, expect, expectNoAxeViolations } from './fixtures.ts';
import { UI, authFile } from './roles.ts';
import { confirm, dialog, rowMenu } from './people/actions.ts';
import { keptSession, uniqueName, write } from './stack.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
test.use({
	role: 'anonymous',
	// Adding and removing a passkey is answered step_up_required until the person proves it is them
	allowProblems: /http 403: (POST|DELETE) .*\/api\/me\/passkeys|status of 403/
});

const local = () => {
	const u = new URL(process.env.NEOPBX_URL ?? 'http://localhost:3376');
	if (u.hostname === '127.0.0.1') u.hostname = 'localhost';
	return u.origin + UI;
};

/** A virtual authenticator like a phone or a laptop with a fingerprint reader */
async function authenticator(page: Page): Promise<CDPSession> {
	const cdp = await page.context().newCDPSession(page);
	await cdp.send('WebAuthn.enable');
	await cdp.send('WebAuthn.addVirtualAuthenticator', {
		options: {
			protocol: 'ctap2',
			transport: 'internal',
			hasResidentKey: true,
			hasUserVerification: true,
			isUserVerified: true,
			automaticPresenceSimulation: true
		}
	});
	return cdp;
}

const PASSWORD = 'passkey-test-1';

/** Makes an account of its own for the test, so parallel tests share nothing; answers its username */
async function newAccount(baseURL: string): Promise<string> {
	const owner = await keptSession(baseURL, authFile('owner'));
	const username = uniqueName('pk');
	await write(owner, 'POST', '/api/users', {
		username,
		first_name: 'Paula',
		last_name: 'Kern',
		role: 'user',
		password: PASSWORD
	});
	await owner.ctx.dispose();
	return username;
}

async function signInWithPassword(page: Page, username: string): Promise<void> {
	await page.goto(`${local()}/login`);
	await page.getByLabel(/^Username/).fill(username);
	await page.getByLabel(/^Password/).fill(PASSWORD);
	await page.getByRole('button', { name: 'Sign in', exact: true }).click();
}

/** Adds the passkey Work laptop on Your account: a name, the password again, the browser's passkey dialog */
async function addPasskey(page: Page, username: string): Promise<void> {
	await signInWithPassword(page, username);
	await expect(page).not.toHaveURL(/\/login/);
	await page.goto(`${local()}/account#passkeys`);
	const part = page.locator('#passkeys');
	await expect(part.getByText('You have no passkeys yet.')).toBeVisible();
	await part.getByRole('button', { name: 'Add a passkey…' }).click();
	const ask = dialog(page, 'Add a passkey');
	await ask.getByLabel(/^Name/).fill('Work laptop');
	await ask.getByRole('button', { name: 'Continue' }).click();
	const step = dialog(page, 'Confirm it is you');
	await step.getByLabel('Your password').fill(PASSWORD);
	await step.getByRole('button', { name: 'Confirm' }).click();
	await expect(part.getByText('Passkey Work laptop added.')).toBeVisible();
}

async function signOut(page: Page): Promise<void> {
	// Leave the console first, so its open page does not ask with the cookie gone
	await page.goto('about:blank');
	await page.context().clearCookies();
}

// One flow each: all of them in one test took most of its 30 seconds, and
// ran out of them on a busy runner (#2764)
test.beforeEach(({ browserName }) => {
	test.skip(browserName !== 'chromium', 'the virtual authenticator is Chromium’s');
});

test('a passkey is added on Your account and then signs in alone', async ({ page, baseURL }) => {
	const username = await newAccount(baseURL!);
	await authenticator(page);
	await addPasskey(page, username);
	const part = page.locator('#passkeys');
	await expect(part.getByText(/if you lose your passkeys/)).toBeVisible();
	await expect(part.getByRole('listitem').filter({ hasText: 'Work laptop' })).toContainText(
		'Passkey on one device'
	);
	await part.getByRole('button', { name: 'I saved them' }).click();
	await expectNoAxeViolations(page);

	// Without a username or password
	await signOut(page);
	await page.goto(`${local()}/login`);
	await page.getByRole('button', { name: 'Sign in with a passkey' }).click();
	await expect(page).not.toHaveURL(/\/login/);
	await page.goto(`${local()}/account`);
	await expect(page.getByRole('heading', { level: 1, name: 'Your account' })).toBeVisible();
});

test('after the password the passkey is the second step', async ({ page, baseURL }) => {
	const username = await newAccount(baseURL!);
	await authenticator(page);
	await addPasskey(page, username);
	await signOut(page);
	await signInWithPassword(page, username);
	await expect(page.getByText('Confirm with a passkey of this account.')).toBeVisible();
	await expectNoAxeViolations(page);
	await page.getByRole('button', { name: 'Use a passkey' }).click();
	await expect(page).not.toHaveURL(/\/login/);
});

test('removing a passkey asks first, then a step-up that the passkey answers alone', async ({
	page,
	baseURL
}) => {
	const username = await newAccount(baseURL!);
	await authenticator(page);
	await addPasskey(page, username);
	// A new session: the one that added it has just stepped up
	await signOut(page);
	await page.goto(`${local()}/login`);
	await page.getByRole('button', { name: 'Sign in with a passkey' }).click();
	await expect(page).not.toHaveURL(/\/login/);
	await page.goto(`${local()}/account#passkeys`);
	const part = page.locator('#passkeys');
	await rowMenu(page, 'Actions for Work laptop', 'Remove…');
	await confirm(page, 'Remove Work laptop?', 'Remove');
	const again = dialog(page, 'Confirm it is you');
	await expect(again.getByText('Only needed for a security key without a PIN.')).toBeVisible();
	await again.getByRole('button', { name: 'Use a passkey' }).click();
	await expect(part.getByText('Passkey Work laptop removed.')).toBeVisible();
	await expect(part.getByText('You have no passkeys yet.')).toBeVisible();
});
