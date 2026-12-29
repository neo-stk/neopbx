/**
 * Integrations (webhooks) and the API page against a seeded server
 * (.github/test-stack/up.sh): the seeded webhooks of Fernhill IT and the
 * delivery log, a webhook added after a step-up with its secret shown
 * once, a test delivery, deleting it, the event catalogue, a route point
 * added and deleted, and what a manager and somebody who may only see call
 * rules find there. The tests change the server's data, so they run in order.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test integrations
 */
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { authFile, e2ePassword } from '../roles.ts';
import { keptSession, signInApi, uniqueName, write } from '../stack.ts';
import { bodyOf, confirm, dialog, nextRequest, open, rowMenu, stepUpIfAsked } from '../people/actions.ts';
import { openMore } from '../settings/actions.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
test.describe.configure({ mode: 'serial' });

/** The step-up the first change asks for is no failure */
test.use({ allowProblems: /http 403: (POST|PATCH|DELETE) .*\/api\/webhooks|status of 403/ });

test.describe('Webhooks', () => {
	test('lists the seeded webhooks with their state; axe finds nothing', async ({ page }) => {
		await open(page, '/admin/settings/integrations', 'Settings');
		const tickets = page.getByRole('row', { name: /Ticket system/ });
		await expect(tickets).toContainText('3 events');
		await expect(tickets).toContainText('On');
		const wall = page.getByRole('row', { name: /Support wallboard/ });
		await expect(wall).toContainText('Paused after failures');
		await expectNoAxeViolations(page);
	});

	test('the delivery log shows a failed delivery with its request and answer, and sends it again', async ({
		page
	}) => {
		await open(page, '/admin/settings/integrations', 'Settings');
		await page
			.getByRole('rowheader', { name: /Ticket system/ })
			.getByRole('button')
			.click();
		const log = dialog(page, /Delivery log/);
		await expect(log).toBeVisible();
		await log.getByRole('button', { name: 'Failed', exact: true }).click();
		await expect(log.getByRole('row', { name: /signin\.failed Failed/ }).first()).toBeVisible();
		await log
			.getByRole('row', { name: /signin\.failed Failed/ })
			.first()
			.getByRole('rowheader')
			.getByRole('button')
			.click();
		await expect(log.getByText('X-NeoPBX-Signature: sha256=')).toBeVisible();
		await expect(log.getByText('HTTP 500')).toBeVisible();
		await expect(log.getByText('database is locked')).toBeVisible();
		await expectNoAxeViolations(page);
		const sent = nextRequest(page, 'POST', /\/api\/webhooks\/\d+\/deliveries\/\d+\/redeliver$/);
		await log.getByRole('button', { name: 'Send again' }).click();
		await sent;
		await expect(log.getByText('The delivery waits to be sent again.')).toBeVisible();
	});

	test('adds a webhook after a step-up and shows its secret once', async ({ page }) => {
		await open(page, '/admin/settings/integrations', 'Settings');
		await page.getByRole('button', { name: 'Add webhook' }).click();
		const s = dialog(page, 'New webhook');
		await s.getByRole('textbox', { name: 'Name' }).fill('Status board');
		await s.getByRole('textbox', { name: /^Address/ }).fill('http://10.20.0.40:8080/hook');
		await s.getByRole('checkbox', { name: /^call\.ended/ }).check();
		await s.getByRole('checkbox', { name: /^queue\.changed/ }).check();
		await s.getByRole('textbox', { name: 'Allowed private networks' }).fill('10.20.0.0/16');
		await expectNoAxeViolations(page);
		const sent = nextRequest(page, 'POST', /^\/api\/webhooks$/);
		await s.getByRole('button', { name: 'Add', exact: true }).click();
		const secret = dialog(page, /Signing secret/);
		await stepUpIfAsked(page, secret);
		const body = bodyOf(await sent);
		expect(body).toMatchObject({
			name: 'Status board',
			url: 'http://10.20.0.40:8080/hook',
			allowed_networks: ['10.20.0.0/16']
		});
		await expect(secret.getByText('Copy the secret now. It is not shown again.')).toBeVisible();
		await expect(secret.getByText(/^whsec_/)).toBeVisible();
		await secret.getByRole('button', { name: 'Close' }).last().click();
		await expect(page.getByRole('row', { name: /Status board/ })).toContainText('2 events');
	});

	test('a test delivery to an address that cannot be reached says why', async ({ page }) => {
		test.setTimeout(60_000);
		await open(page, '/admin/settings/integrations', 'Settings');
		await rowMenu(page, 'Actions for Status board', 'Send test');
		// the address is in an allowed private network nobody answers on: the attempt may wait for its time-out
		await expect(page.getByText(/The test to Status board failed/).first()).toBeVisible({ timeout: 25_000 });
	});

	test('deletes the webhook after asking', async ({ page }) => {
		await open(page, '/admin/settings/integrations', 'Settings');
		await rowMenu(page, 'Actions for Status board', 'Delete…');
		await confirm(page, 'Delete webhook', 'Delete');
		await stepUpIfAsked(page, page.getByText('Status board was deleted.').first());
		await expect(page.getByText('Status board was deleted.').first()).toBeVisible();
		await expect(page.getByRole('row', { name: /Status board/ })).toHaveCount(0);
	});
});

test.describe('API page', () => {
	test('links the description and shows every event with an example; axe finds nothing', async ({ page }) => {
		await open(page, '/admin/settings/integrations/api', 'Settings');
		await expect(page.getByRole('link', { name: 'OpenAPI description' })).toHaveAttribute(
			'href',
			/\/api\/openapi\.json$/
		);
		await expect(page.getByText(/\/ws\/api-events$/)).toBeVisible();
		await openMore(page, 'Events');
		await page.getByRole('heading', { level: 4, name: 'call.record' }).click();
		await expect(page.getByText(/"talk_ms": 83000/)).toBeVisible();
		await expectNoAxeViolations(page);
	});

	test('adds a route point with a fallback and deletes it', async ({ page }) => {
		await open(page, '/admin/settings/integrations/api', 'Settings');
		await expect(page.getByRole('row', { name: /^265 Hotline router/ })).toBeVisible();
		await page.getByRole('button', { name: 'Add route point' }).click();
		const s = dialog(page, 'New route point');
		await s.getByRole('textbox', { name: 'Name' }).fill('Night router');
		await s.getByRole('textbox', { name: /^Number/ }).fill('254');
		await s.getByRole('spinbutton', { name: /Waiting time/ }).fill('12');
		const sent = nextRequest(page, 'POST', /^\/api\/route-points$/);
		await s.getByRole('button', { name: 'Add', exact: true }).click();
		expect(bodyOf(await sent)).toMatchObject({
			name: 'Night router',
			number: '254',
			timeout_seconds: 12,
			fallback: null
		});
		await expect(page.getByText('Night router was saved.').first()).toBeVisible();
		await rowMenu(page, 'Actions for Night router', 'Delete…');
		await confirm(page, 'Delete route point', 'Delete');
		await expect(page.getByRole('row', { name: /Night router/ })).toHaveCount(0);
	});
});

test.describe('A manager', () => {
	test.use({ role: 'manager' });

	test('adds route points of her department on the API page, and sees no webhooks', async ({ page }) => {
		await open(page, '/admin/settings/integrations/api', 'Settings');
		await expect(page.getByRole('button', { name: 'Add route point' })).toBeVisible();
		await page.goto('/admin/settings/integrations');
		await expect(page.getByRole('heading', { level: 3, name: 'Webhooks' })).toHaveCount(0);
		await expect(page.locator('#webhooks')).toHaveCount(0);
	});
});

test.describe('Somebody who may see call rules and not change them', () => {
	test.use({ role: 'anonymous' });

	test('sees the route points of the department and no way to add or change one', async ({
		page,
		context,
		baseURL
	}) => {
		const owner = await keptSession(baseURL!, authFile('owner'));
		const departments = (
			(await (await owner.ctx.get('/api/departments?limit=100')).json()) as {
				data: { items: { id: string; name: string }[] };
			}
		).data.items;
		const role = uniqueName('rules_view').replace(/-/g, '_');
		const username = uniqueName('rules_user');
		let userId = '';
		try {
			await write(owner, 'POST', '/api/roles', {
				key: role,
				name: 'Rules viewer',
				base_role: 'receptionist',
				permissions: ['token.create', 'route.view']
			});
			const created = await write<{ user: { id: string } }>(owner, 'POST', '/api/users', {
				username,
				first_name: 'Rita',
				last_name: 'Rules',
				email: `${username}@fernhill.example`,
				password: e2ePassword(),
				department_id: departments.find((d) => d.name === 'Fernhill IT')!.id,
				role
			});
			userId = created.user.id;
			const s = await signInApi(baseURL!, username, e2ePassword());
			await context.addCookies((await s.ctx.storageState()).cookies);
			await s.ctx.dispose();

			await page.goto('/admin/settings/integrations/api');
			await expect(page.getByRole('row', { name: /^265 Hotline router/ })).toBeVisible();
			await expect(page.getByRole('button', { name: 'Add route point' })).toHaveCount(0);
			await expect(page.getByRole('button', { name: 'Actions for Hotline router' })).toHaveCount(0);
		} finally {
			if (userId) await write(owner, 'DELETE', `/api/users/${userId}`);
			await write(owner, 'DELETE', `/api/roles/${role}`).catch(() => {});
			await owner.ctx.dispose();
		}
	});
});
