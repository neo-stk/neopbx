/**
 * The first-run setup against a new server (up.sh with STACK_SEED=0, its
 * address in E2E_FRESH_URL): the setup makes the owner once and is
 * refused afterwards; then the owner makes a second factor mandatory and
 * the next sign-in sets one up before it ends. The steps build on each
 * other, so they run in order, and only once per server.
 *
 * On the seeded server (NEOPBX_URL) the setup page says the server is set
 * up already.
 */
import { request } from '@playwright/test';
import { test, expect, expectNoAxeViolations } from './fixtures.ts';
import { UI } from './roles.ts';
import { csrfOf, freshTotp, signInApi, write } from './stack.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
// The console's requests of a session that must set up a second factor are refused
test.use({ role: 'anonymous', allowProblems: /http 403: GET .*\/api\/|status of 403/ });

test('the seeded server refuses the setup, on the page and through the API', async ({ page, baseURL }) => {
	await page.goto(`${UI}/setup`);
	await expect(page.getByRole('heading', { level: 1, name: 'This server is set up' })).toBeVisible();
	await expect(page.getByLabel('Company name')).toHaveCount(0);
	await expectNoAxeViolations(page);
	const api = await request.newContext({ baseURL, extraHTTPHeaders: { Accept: 'application/json' } });
	const r = await api.post('/api/setup', {
		data: { username: 'intruder', password: 'x'.repeat(12) },
		headers: { 'X-CSRF-Token': await csrfOf(api) }
	});
	expect(r.status()).toBe(409);
	expect(((await r.json()) as { code: string }).code).toBe('setup_done');
	await api.dispose();
});

const fresh = process.env.E2E_FRESH_URL ?? '';

test.describe('a new server', () => {
	test.skip(!fresh, 'E2E_FRESH_URL names no new server');
	test.describe.configure({ mode: 'serial' });
	test.use({ baseURL: fresh });

	const owner = { username: 'clara', password: 'first-run-pass-1' };

	// Before the owner exists: the form by keyboard alone, in dark and in forced colours (#138)
	test('the setup form works by keyboard alone, in dark and in forced colours', async ({ page }) => {
		await page.emulateMedia({ colorScheme: 'dark' });
		await page.goto(`${UI}/setup`);
		await expect(page.getByRole('heading', { level: 1, name: 'Set up your phone system' })).toBeVisible();
		await expectNoAxeViolations(page);
		const order = [
			page.getByLabel('Company name'),
			...((await page.getByLabel('Console address').isVisible()) ? [page.getByLabel('Console address')] : []),
			page.getByLabel('First name'),
			page.getByLabel('Last name'),
			page.getByLabel('Username'),
			page.getByLabel('Email'),
			page.getByLabel('Password', { exact: false }).first(),
			page.getByRole('button', { name: 'Show password' }).first(),
			page.getByLabel('Password again')
		];
		await order[0]!.focus();
		for (const next of order.slice(1)) {
			await page.keyboard.press('Tab');
			await expect(next).toBeFocused();
		}
		// On to the one button, past a second Show where there is one
		const submit = page.getByRole('button', { name: 'Create the owner and sign in' });
		for (let i = 0; i < 3 && !(await submit.evaluate((el) => el === document.activeElement)); i++)
			await page.keyboard.press('Tab');
		await expect(submit).toBeFocused();
		await page.emulateMedia({ forcedColors: 'active', colorScheme: 'dark' });
		const look = await page.getByLabel('Company name').evaluate((el) => getComputedStyle(el).borderTopStyle);
		expect(look).not.toBe('none');
		const face = await submit.evaluate((el) => {
			const cs = getComputedStyle(el);
			return { border: cs.borderTopStyle, color: cs.color, background: cs.backgroundColor };
		});
		expect(face.border).not.toBe('none');
		expect(face.color).not.toBe(face.background);
	});

	test('the sign-in page sends a new server to the setup, which makes the owner', async ({ page }) => {
		await page.goto(`${UI}/login`);
		await page.waitForURL((u) => u.pathname === `${UI}/setup`);
		await expect(page.getByRole('heading', { level: 1, name: 'Set up your phone system' })).toBeVisible();
		await expectNoAxeViolations(page);
		await page.getByRole('button', { name: 'Create the owner and sign in' }).click();
		await expect(page.getByText('Enter the company name.')).toBeVisible();
		await expect(page.getByLabel('Company name')).toBeFocused();

		await page.getByLabel('Company name').fill('Fernhill IT');
		await page.getByLabel('First name').fill('Clara');
		await page.getByLabel('Last name').fill('Fernhill');
		await page.getByLabel('Username').fill(owner.username);
		await page.getByLabel('Email').fill('clara@fernhill.example');
		await page.getByLabel('Password', { exact: false }).first().fill(owner.password);
		await page.getByLabel('Password again').fill(owner.password);
		await page.getByRole('button', { name: 'Create the owner and sign in' }).click();
		await expect(page.getByRole('navigation', { name: 'Admin', exact: true })).toBeVisible({
			timeout: 15_000
		});

		// A brand-new system opens Admin Home on the 4-step setup guide
		await expect(page.getByRole('heading', { level: 1, name: 'Home' })).toBeVisible();
		await expect(page.getByText('0 of 4 steps done')).toBeVisible();
		await expect(page.locator('.btn-primary')).toHaveCount(1);
		await expect(page.locator('.btn-primary')).toHaveText('Connect a line');
		await expect(page.getByRole('link', { name: 'Add numbers' })).toBeVisible();
		await expect(page.getByRole('link', { name: 'Add a person' })).toBeVisible();
		await expect(page.getByRole('link', { name: 'Set up calls' })).toBeVisible();
		await expectNoAxeViolations(page);

		// The owner owns the server, and the default department has the company's name
		const s = await signInApi(fresh, owner.username, owner.password);
		const me = (await (await s.ctx.get('/api/me')).json()) as { data: { system_role: string } };
		expect(me.data.system_role).toBe('owner');
		const depts = (await (await s.ctx.get('/api/departments')).json()) as {
			data: { items: { name: string; is_default: boolean }[] };
		};
		expect(depts.data.items.find((d) => d.is_default)?.name).toBe('Fernhill IT');
		await s.ctx.dispose();
	});

	test('afterwards the setup is refused, on the page and through the API', async ({ page }) => {
		await page.goto(`${UI}/setup`);
		await expect(page.getByRole('heading', { level: 1, name: 'This server is set up' })).toBeVisible();
		await page.getByRole('link', { name: 'Go to the sign-in page' }).click();
		await expect(page.getByRole('heading', { level: 1, name: 'Sign in' })).toBeVisible();
		const api = await request.newContext({
			baseURL: fresh,
			extraHTTPHeaders: { Accept: 'application/json' }
		});
		const r = await api.post('/api/setup', {
			data: { username: 'second', password: 'second-pass-1' },
			headers: { 'X-CSRF-Token': await csrfOf(api) }
		});
		expect(r.status()).toBe(409);
		await api.dispose();
	});

	test('with a mandatory second factor the sign-in sets one up first', async ({ page }) => {
		const s = await signInApi(fresh, owner.username, owner.password);
		await write(s, 'POST', '/api/auth/step-up', { password: owner.password });
		await write(s, 'PATCH', '/api/settings/accounts', { require_second_factor: true });
		await s.ctx.dispose();

		await page.goto(`${UI}/login?return=${encodeURIComponent('/?after=enrol')}`);
		await page.getByLabel('Username').fill(owner.username);
		await page.getByLabel('Password', { exact: false }).first().fill(owner.password);
		await page.getByRole('button', { name: 'Sign in', exact: true }).click();
		await expect(page.getByRole('heading', { level: 1, name: 'Set up a second factor' })).toBeVisible();
		await expect(page.getByRole('img', { name: 'QR code for your authenticator app' })).toBeVisible();
		await expectNoAxeViolations(page);
		// The console refuses such a session and sends it back here, also after a reload
		await page.goto(`${UI}/?after=enrol`);
		await expect(page.getByRole('heading', { level: 1, name: 'Set up a second factor' })).toBeVisible({
			timeout: 15_000
		});
		// The key is shown whole in its title, under its label (#138)
		const key = page.getByRole('group', { name: 'Or enter this key by hand' }).getByTitle(/^[A-Z2-7]{16,}$/);
		const secret = (await key.getAttribute('title')) ?? '';
		expect(secret).toMatch(/^[A-Z2-7]{16,}$/);
		await page.getByLabel('Code', { exact: true }).pressSequentially(await freshTotp(secret));
		await expect(page.getByRole('heading', { level: 1, name: 'Save your recovery codes' })).toBeVisible();
		await expect(page.getByRole('list', { name: 'Recovery codes' }).getByRole('listitem')).toHaveCount(8);
		await expectNoAxeViolations(page);
		await page.getByRole('button', { name: 'I saved them, continue' }).click();
		await expect(page.getByRole('navigation', { name: 'Admin', exact: true })).toBeVisible({
			timeout: 15_000
		});
		expect(new URL(page.url()).search).toBe('?after=enrol');
	});
});
