/**
 * A lookup provider with OAuth 2 (docs/lookup.md) from the first click to a
 * refused renewal, against a seeded server and a small CRM this file
 * serves itself: an admin adds it and signs in there in the browser, a
 * receptionist finds its contacts in the web caller, and once the CRM
 * takes the access back, the provider's row and Admin home say so. Signing
 * out ends the access at the CRM too. Then a provider from the generic
 * template is moved, switched off and deleted.
 *
 * Every test that adds, moves or deletes a lookup provider belongs in this
 * file: its tests run in order, and a new order names every provider, so it
 * fails when another test changes the list at the same time.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test lookup-oauth
 */
import { createHash } from 'node:crypto';
import { createServer, type Server } from 'node:http';
import type { AddressInfo } from 'node:net';
import type { Page } from '@playwright/test';
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { bodyOf, confirm, dialog, nextRequest, open, rowMenu, stepUpIfAsked } from '../people/actions.ts';
import { UI, authFile } from '../roles.ts';
import { keptSession } from '../stack.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
test.describe.configure({ mode: 'serial' });
/** The step-up a change asks for, and the softphone without Asterisk, are no failures */
test.use({
	allowProblems:
		/http 403: (POST|PATCH|PUT|DELETE) .*\/api\/lookup|status of 403|\/ws\/sip|WebSocket connection/
});

const NAME = 'Krause CRM';
const SLOW = 30_000;
const PIA = {
	id: 'k7',
	first_name: 'Pia',
	last_name: 'Krause',
	company: 'Krause Bau',
	email: 'pia@krause-bau.example',
	phone: '+493023125702'
};

/** The CRM: says yes with one button, checks PKCE, and its tokens live a second */
class CRM {
	refuses = false;
	/** The tokens the server gave back */
	readonly revoked: string[] = [];
	#server: Server;
	#codes = new Map<string, string>();
	#made = 0;
	#access = new Set<string>();

	constructor() {
		this.#server = createServer((req, res) => {
			const u = new URL(req.url ?? '/', 'http://crm');
			const json = (status: number, body: unknown) => {
				res.writeHead(status, { 'Content-Type': 'application/json' });
				res.end(JSON.stringify(body));
			};
			if (u.pathname === '/authorize') {
				const code = `code-${++this.#made}`;
				this.#codes.set(code, u.searchParams.get('code_challenge') ?? '');
				const back = new URL(u.searchParams.get('redirect_uri') ?? '');
				back.searchParams.set('code', code);
				back.searchParams.set('state', u.searchParams.get('state') ?? '');
				res.writeHead(200, { 'Content-Type': 'text/html' });
				res.end(
					`<!doctype html><html lang="en"><link rel="icon" href="data:,"><title>${NAME}</title><h1>${NAME}</h1><a href="${back.href.replaceAll('&', '&amp;')}">Allow</a></html>`
				);
				return;
			}
			if (u.pathname === '/revoke') {
				let raw = '';
				req.on('data', (d: Buffer) => (raw += d.toString()));
				req.on('end', () => {
					const token = new URLSearchParams(raw).get('token') ?? '';
					this.revoked.push(token);
					this.#access.delete(token);
					res.writeHead(200).end();
				});
				return;
			}
			if (u.pathname === '/token') {
				let raw = '';
				req.on('data', (d: Buffer) => (raw += d.toString()));
				req.on('end', () => {
					const form = new URLSearchParams(raw);
					const challenge = createHash('sha256')
						.update(form.get('code_verifier') ?? '')
						.digest('base64url');
					const known = this.#codes.get(form.get('code') ?? '');
					if (this.refuses || (form.get('grant_type') === 'authorization_code' && known !== challenge)) {
						json(400, { error: 'invalid_grant' });
						return;
					}
					const token = `access-${++this.#made}`;
					this.#access.add(token);
					json(200, {
						access_token: token,
						token_type: 'Bearer',
						expires_in: 6,
						refresh_token: `refresh-${this.#made}`
					});
				});
				return;
			}
			if (!this.#access.has((req.headers.authorization ?? '').replace('Bearer ', ''))) {
				json(401, { error: 'sign in first' });
				return;
			}
			const search = (u.searchParams.get('search') ?? '').toLowerCase();
			const hit =
				u.searchParams.get('phone') === PIA.phone ||
				(search !== '' && `${PIA.first_name} ${PIA.last_name}`.toLowerCase().includes(search));
			json(200, { contacts: hit ? [PIA] : [] });
		});
	}

	async start(): Promise<string> {
		await new Promise<void>((done) => this.#server.listen(0, '127.0.0.1', done));
		return `http://127.0.0.1:${(this.#server.address() as AddressInfo).port}`;
	}

	stop(): void {
		this.#server.closeAllConnections();
		this.#server.close();
	}
}

const crm = new CRM();
let address = '';

test.beforeAll(async () => {
	address = await crm.start();
});

test.afterAll(async ({ baseURL }) => {
	crm.stop();
	// A run that failed half way leaves no provider for the next one
	const owner = await keptSession(baseURL ?? '', authFile('owner'));
	const res = await owner.ctx.get('/api/lookup/providers');
	const list = ((await res.json()) as { data: { items: { id: string; name: string }[] } }).data.items;
	for (const p of list.filter((x) => x.name === NAME))
		await owner.ctx.delete(`/api/lookup/providers/${p.id}`, { headers: { 'x-csrf-token': owner.csrf } });
});

const row = (page: Page) => page.getByRole('row', { name: new RegExp(NAME) });
const toast = (page: Page, text: string) => page.locator('.toast-message', { hasText: text });

test('an admin adds a provider with OAuth 2 and signs in there', async ({ page }) => {
	await open(page, '/admin/settings/integrations', 'Settings');
	await page.getByRole('button', { name: 'Add provider' }).click();
	const s = dialog(page, 'Add a lookup provider');
	await s
		.getByRole('combobox', { name: 'Template' })
		.selectOption({ label: 'Contact API with JSON (example)' });
	await s.getByRole('textbox', { name: /^Name/ }).fill(NAME);
	await s.getByRole('textbox', { name: /^Address/ }).fill(`${address}/api`);
	await s.getByRole('combobox', { name: 'How the server signs in' }).selectOption({ label: 'OAuth 2' });
	await expect(s.getByText(/\/api\/lookup\/callback\/[\w-]{11}$/)).toBeVisible();
	await s.getByRole('textbox', { name: /^Client ID/ }).fill('neopbx');
	await s.getByLabel(/^Client secret/).fill('made-up');
	await s.getByRole('textbox', { name: /^Authorization endpoint/ }).fill(`${address}/authorize`);
	await s.getByRole('textbox', { name: /^Token endpoint/ }).fill(`${address}/token`);
	await s.getByRole('textbox', { name: /^Scopes/ }).fill('contacts.read');
	await expectNoAxeViolations(page);
	await s.getByText('Advanced', { exact: true }).click();
	await s.getByRole('textbox', { name: /^Allowed private networks/ }).fill('127.0.0.1');
	await s.getByRole('textbox', { name: /^Revocation endpoint/ }).fill(`${address}/revoke`);
	await s.getByRole('button', { name: 'Add provider' }).click();
	const added = toast(page, `${NAME} was added.`);
	await stepUpIfAsked(page, added, SLOW);
	await expect(row(page)).toContainText('Not signed in', { timeout: SLOW });

	await row(page).getByRole('button', { name: 'Sign in' }).click();
	const allow = page.getByRole('link', { name: 'Allow' });
	await stepUpIfAsked(page, allow, SLOW);
	await allow.click();
	await expect(toast(page, 'The server is signed in at the provider.')).toBeVisible({ timeout: SLOW });
	await expect(page).not.toHaveURL(/lookup_sign_in|code=/);
	await expect(row(page)).not.toContainText('Not signed in');

	await rowMenu(page, `Actions for ${NAME}`, 'Test with a number…');
	const d = dialog(page, `Test ${NAME}`);
	await d.getByRole('textbox', { name: /^Number/ }).fill('+49 30 23125702');
	await d.getByRole('button', { name: 'Ask' }).click();
	await expect(d.getByRole('heading', { name: 'Pia Krause' })).toBeVisible();
});

test.describe('in the web caller', () => {
	test.use({ role: 'receptionist' });

	test('a receptionist finds the contacts of the provider and calls them', async ({ page }) => {
		await page.addInitScript(() => localStorage.setItem('neopbx_caller_first_run', 'done'));
		await page.goto(`${UI}/phone/contacts`);
		await page.getByRole('combobox', { name: 'Name or number' }).fill('krause');
		const found = page.getByRole('grid', { name: 'Search results' });
		const pia = found.getByRole('row', { name: /Pia Krause/ });
		await expect(pia).toContainText(NAME);
		await expect(pia).toContainText('+49 30 23125');
		await expect(found.getByRole('gridcell', { name: 'Call Pia Krause' })).toBeVisible();
		await expectNoAxeViolations(page);
		// Their page has the number and the way to the provider
		await pia.getByText('Pia Krause').click();
		const person = page.getByRole('article');
		await expect(person.getByRole('heading', { level: 2, name: 'Pia Krause' })).toBeVisible();
		await expect(person.getByRole('link', { name: `Open in ${NAME}` })).toHaveAttribute(
			'href',
			`${address}/api/contacts/k7`
		);
		await expectNoAxeViolations(page);
	});
});

test('a refused renewal shows on the provider and on Admin home, and an admin signs out', async ({
	page
}) => {
	crm.refuses = true;
	await open(page, '/admin/settings/integrations', 'Settings');
	await rowMenu(page, `Actions for ${NAME}`, 'Test with a number…');
	const d = dialog(page, `Test ${NAME}`);
	await d.getByRole('textbox', { name: /^Number/ }).fill('+49 30 23125702');
	await d.getByRole('button', { name: 'Ask' }).click();
	await expect(d.getByText('The provider refused the sign-in.').first()).toBeVisible();
	await page.goto(`${UI}/admin`);
	await expect(page.getByText(`Lookup providers wait for a sign-in: ${NAME}`)).toBeVisible();
	await page.getByRole('link', { name: 'Open lookup providers' }).click();
	await expect(row(page)).toContainText('Sign-in refused');
	await expect(row(page)).toContainText('The provider did not renew the sign-in (invalid_grant).');
	await expect(row(page).getByRole('button', { name: 'Sign in' })).toBeVisible();
	await expectNoAxeViolations(page);

	await rowMenu(page, `Actions for ${NAME}`, 'Sign out');
	await confirm(page, 'Sign out', 'Sign out');
	const out = toast(page, `${NAME} is signed out.`);
	await stepUpIfAsked(page, out, SLOW);
	await expect(row(page)).toContainText('Not signed in', { timeout: SLOW });
	expect(crm.revoked.map((x) => x.replace(/-\d+$/, ''))).toEqual(['refresh', 'access']);
	await expect(toast(page, 'did not confirm')).toHaveCount(0);
	await rowMenu(page, `Actions for ${NAME}`, 'Delete…');
	await confirm(page, 'Delete the lookup provider?', 'Delete');
	await expect(row(page)).toHaveCount(0, { timeout: SLOW });
});

test('adds a provider from the generic template after a step-up, moves it, switches it off and deletes it', async ({
	page
}) => {
	await open(page, '/admin/settings/integrations/lookup', 'Settings');
	await page.getByRole('button', { name: 'Add provider' }).click();
	const s = dialog(page, 'Add a lookup provider');
	await s
		.getByRole('combobox', { name: 'Template' })
		.selectOption({ label: 'Contact API with JSON (example)' });
	await s.getByRole('textbox', { name: /^Name/ }).fill('Ticket desk');
	await s.getByRole('textbox', { name: /^Address/ }).fill('https://tickets.fernhill.example/api');
	await s.getByLabel(/^Key, token or password/).fill('made-up-key');
	await s.getByRole('checkbox', { name: 'Support' }).check();
	await expectNoAxeViolations(page);
	const sent = nextRequest(page, 'POST', /^\/api\/lookup\/providers$/);
	await s.getByRole('button', { name: 'Add provider' }).click();
	const body = bodyOf(await sent);
	expect(body).toMatchObject({
		template: 'rest_json',
		name: 'Ticket desk',
		auth_kind: 'api_key',
		secret: 'made-up-key'
	});
	const added = toast(page, 'Ticket desk was added.');
	await stepUpIfAsked(page, added);
	await expect(added).toBeVisible({ timeout: SLOW });
	const row = page.getByRole('row', { name: /Ticket desk/ });
	await expect(row).toContainText('Support');
	await expect(row).not.toContainText('made-up-key');

	const ordered = nextRequest(page, 'PUT', /^\/api\/lookup\/providers\/order$/);
	await rowMenu(page, 'Actions for Ticket desk', 'Move up');
	const ids = bodyOf(await ordered).ids as string[];
	await expect(toast(page, 'Ticket desk has a new place in the order.')).toBeVisible({ timeout: SLOW });
	const rows = page.getByRole('table', { name: 'Providers' }).getByRole('row');
	await expect(rows.nth(2)).toContainText('Ticket desk');
	expect(ids).toHaveLength(3);

	await rowMenu(page, 'Actions for Ticket desk', 'Switch off');
	await expect(toast(page, 'Ticket desk is off.')).toBeVisible({ timeout: SLOW });
	await expect(page.getByRole('row', { name: /Ticket desk/ })).toContainText('Off');

	await rowMenu(page, 'Actions for Ticket desk', 'Delete…');
	await confirm(page, 'Delete the lookup provider?', 'Delete');
	await expect(toast(page, 'Ticket desk was deleted.')).toBeVisible({ timeout: SLOW });
	await expect(page.getByRole('row', { name: /Ticket desk/ })).toHaveCount(0);
});
