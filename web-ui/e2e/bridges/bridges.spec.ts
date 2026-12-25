/**
 * Bridges against a seeded server (.github/test-stack/up.sh): the seeded
 * bridges of Fernhill IT, a bridge the other side registers at with its
 * pairing code, pairing from a code another server gave, a code that is
 * none, a change, a new password, the deletions, and what a manager and a
 * user see. The code and a new password need a step-up from a browser
 * session; the owner's kept session proves its password first. The tests
 * change the server's data, so they run in order.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test bridges
 */
import type { Page } from '@playwright/test';
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { UI } from '../roles.ts';
import { answerStepUps, bodyOf, confirm, dialog, nextRequest, open } from '../people/actions.ts';
import { expectToast } from '../ringgroups/actions.ts';
import { ownerSteppedUp } from '../settings/actions.ts';

/** The table of links to other phone systems, under Sites on the same page */
const links = (page: Page) => page.getByRole('table', { name: 'Links to other phone systems' });

/** Opens a link's row menu and picks an item: a site may have the same name */
async function linkMenu(page: Page, menuLabel: string, item: string): Promise<void> {
	await links(page).getByRole('button', { name: menuLabel }).click();
	await page.getByRole('menuitem', { name: item }).click();
}

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
test.describe.configure({ mode: 'serial' });

/** The code a made-up server in Bremen hands over: it registers here */
function bremenCode(): string {
	const code = {
		mode: 'register',
		name: 'Bremen office',
		host: 'bremen.example.net',
		port: 5060,
		transport: 'udp',
		username: 'brg-e2e',
		password: 'sample-bridge-password',
		server_id: 'b4e3e000b4e3e000'
	};
	return 'npbx1-' + Buffer.from(JSON.stringify(code)).toString('base64url');
}

test.describe('Bridges', () => {
	test.beforeEach(async ({ page, baseURL }) => {
		await answerStepUps(page);
		await ownerSteppedUp(baseURL!);
	});

	test('lists the seeded bridges with their prefix, numbers and state; axe finds nothing', async ({
		page
	}) => {
		await open(page, '/admin/lines/sites', /^(Lines|Sites and links)$/);
		await expect(links(page).locator('tbody tr:not(.spacer)')).toHaveCount(2);
		const hamburg = links(page).getByRole('row', { name: /Hamburg office/ });
		await expect(hamburg).toContainText('The other server registers here');
		await expect(hamburg).toContainText('95');
		await expect(hamburg).toContainText('Reaches 200-299');
		const munich = links(page).getByRole('row', { name: /Munich branch/ });
		await expect(munich).toContainText('198.51.100.40');
		await expect(munich).toContainText('Off');
		// Limited to Sales, so it reaches only its numbers (#471)
		await expect(munich).toContainText(
			'Reaches extensions, ring groups, queues, IVR menus and call flows of Sales'
		);
		await expectNoAxeViolations(page);
	});

	test('adds a bridge the other side registers at and shows its pairing code', async ({ page }) => {
		await open(page, '/admin/lines/sites', /^(Lines|Sites and links)$/);
		await page.getByRole('button', { name: 'Add bridge' }).click();
		const s = dialog(page, 'Add bridge');
		await s.getByRole('textbox', { name: /^Name/ }).fill('Leipzig office');
		await s.getByRole('radio', { name: /The other server registers here/ }).check();
		await s.getByRole('textbox', { name: /^Prefix/ }).fill('0');
		await s.getByRole('textbox', { name: /^Numbers the other side reaches/ }).fill('200-209');
		await s.getByRole('button', { name: 'Add bridge' }).click();
		await expect(s.getByText('Use one to four digits that do not start with 0.')).toBeVisible();
		await s.getByRole('textbox', { name: /^Prefix/ }).fill('66');
		await expectNoAxeViolations(page);
		const sent = nextRequest(page, 'POST', /^\/api\/bridges$/);
		await s.getByRole('button', { name: 'Add bridge' }).click();
		expect(bodyOf(await sent)).toMatchObject({
			name: 'Leipzig office',
			mode: 'accept',
			prefix: '66',
			exposed: '200-209'
		});
		const code = dialog(page, 'Pairing code of Leipzig office');
		await expect(code.getByText(/^npbx1-[A-Za-z0-9_-]+$/)).toBeVisible();
		await expect(code.getByText(/holds the password of this bridge/)).toBeVisible();
		await code.getByRole('button', { name: 'Done' }).click();
		await expect(links(page).getByRole('row', { name: /Leipzig office/ })).toContainText('Reaches 200-209');
	});

	test('a pasted text that is no code is named at the field', async ({ page }) => {
		await open(page, '/admin/lines/sites', /^(Lines|Sites and links)$/);
		await page.getByRole('button', { name: 'Pair with a code…' }).click();
		const s = dialog(page, 'Pair with a code');
		await s.getByRole('textbox', { name: /^Pairing code/ }).fill('hello');
		await s.getByRole('button', { name: 'Pair' }).click();
		await expect(
			s.getByText('This is no pairing code. Copy the whole code from the other server.')
		).toBeVisible();
		await s.getByRole('button', { name: 'Cancel' }).click();
	});

	test('pairs with the code of another server', async ({ page }) => {
		await open(page, '/admin/lines/sites', /^(Lines|Sites and links)$/);
		await page.getByRole('button', { name: 'Pair with a code…' }).click();
		const s = dialog(page, 'Pair with a code');
		await s.getByRole('textbox', { name: /^Pairing code/ }).fill(bremenCode());
		await s.getByRole('textbox', { name: /^Prefix/ }).fill('55');
		await expectNoAxeViolations(page);
		const sent = nextRequest(page, 'POST', /^\/api\/bridges\/pair$/);
		await s.getByRole('button', { name: 'Pair' }).click();
		expect(bodyOf(await sent)).toMatchObject({ prefix: '55' });
		await expectToast(page, 'Bremen office is paired. The link comes up within a minute.');
		const row = links(page).getByRole('row', { name: /Bremen office/ });
		await expect(row).toContainText('Registers at the other server');
		await expect(row).toContainText('bremen.example.net');
	});

	test('a change of the call limit and the switch is saved', async ({ page }) => {
		await open(page, '/admin/lines/sites', /^(Lines|Sites and links)$/);
		await linkMenu(page, 'Actions for Leipzig office', 'Edit');
		const s = dialog(page, 'Edit bridge');
		await s.getByRole('spinbutton', { name: /^Call limit/ }).fill('3');
		await s.getByRole('checkbox', { name: /^On/ }).uncheck();
		// Off until someone turns it on (#443)
		const outside = s.getByRole('checkbox', { name: /^Let the other side call outside numbers/ });
		await expect(outside).not.toBeChecked();
		await outside.check();
		// It takes a limit of its own (#2641)
		await s.getByRole('spinbutton', { name: /^Minutes of these calls per day/ }).fill('60');
		const share = s.getByRole('checkbox', { name: /^Show the other side/ });
		await expect(share).not.toBeChecked();
		await share.check();
		await expectNoAxeViolations(page);
		await s.locator('summary', { hasText: 'Codecs' }).click();
		await s.getByRole('checkbox', { name: 'Opus (wideband)' }).uncheck();
		const sent = nextRequest(page, 'PATCH', /^\/api\/bridges\/\d+$/);
		await s.getByRole('button', { name: 'Save' }).click();
		expect(bodyOf(await sent)).toMatchObject({
			call_limit: 3,
			enabled: false,
			outside_calls: true,
			outside_daily_minutes: 60,
			outside_call_limit: 3,
			share_presence: true,
			codecs: ['g722', 'alaw', 'ulaw']
		});
		await expect(links(page).getByRole('row', { name: /Leipzig office/ })).toContainText('Off');
	});

	test('a new password gives a new code', async ({ page }) => {
		await open(page, '/admin/lines/sites', /^(Lines|Sites and links)$/);
		await linkMenu(page, 'Actions for Leipzig office', 'New password…');
		const sent = nextRequest(page, 'POST', /^\/api\/bridges\/\d+\/password$/);
		await confirm(page, 'New password', 'Make new password');
		await sent;
		await expectToast(page, /Leipzig office has a new password/);
		await expect(dialog(page, 'Pairing code of Leipzig office').getByText(/^npbx1-/)).toBeVisible();
		await dialog(page, 'Pairing code of Leipzig office').getByRole('button', { name: 'Done' }).click();
	});

	test('deletes the bridges it made', async ({ page }) => {
		await open(page, '/admin/lines/sites', /^(Lines|Sites and links)$/);
		for (const name of ['Leipzig office', 'Bremen office']) {
			await linkMenu(page, `Actions for ${name}`, 'Delete…');
			await confirm(page, 'Delete bridge', 'Delete');
			await expectToast(page, `${name} was deleted.`);
			await expect(links(page).getByRole('row', { name: new RegExp(name) })).toHaveCount(0);
		}
		await expect(links(page).locator('tbody tr:not(.spacer)')).toHaveCount(2);
	});
});

test.describe('as a manager', () => {
	test.use({ role: 'manager' });
	test('sees the bridges but cannot add or change one', async ({ page }) => {
		await open(page, '/admin/lines/sites', /^(Lines|Sites and links)$/);
		await expect(links(page).getByRole('row', { name: /Hamburg office/ })).toBeVisible();
		await expect(page.getByRole('button', { name: 'Add bridge' })).toHaveCount(0);
		await expect(page.getByRole('button', { name: 'Actions for Hamburg office' })).toHaveCount(0);
	});
});

test.describe('as a user', () => {
	test.use({ role: 'user' });
	test('the page says no access', async ({ page }) => {
		await page.goto(`${UI}/bridges`);
		await expect(page.getByRole('heading', { level: 1, name: /permission|access/i })).toBeVisible();
	});
});
