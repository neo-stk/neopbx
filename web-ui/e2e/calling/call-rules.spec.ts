/**
 * Call rules and Settings › Calling against a seeded server: the ordered
 * outbound rules moved with the buttons and by dragging, a rule added and
 * tried with Try a number, an inbound rule, a blocked number, the
 * emergency tab with its warning and dry run, the calling settings, and
 * what a department role may move. Tests that change the order or the
 * server's settings run one at a time and put them back.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test calling/call-rules
 */
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { write } from '../stack.ts';
import {
	bodyOf,
	confirm,
	dialog,
	listOf,
	nextRequest,
	open,
	ownerApi,
	removeRules,
	ruleOrder,
	toast
} from './actions.ts';
import { openMore } from '../settings/actions.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
test.describe.configure({ mode: 'serial' });

const SEEDED = ['Sales calls', 'Mobile numbers', 'Everyone else'];

/** Puts the outbound rules back into the seeded order */
async function seededOrder(baseURL: string) {
	const api = await ownerApi(baseURL);
	const rules = await listOf<{ id: string; name: string }>(api, '/api/outbound-rules');
	const ids = [...rules].sort((a, b) => SEEDED.indexOf(a.name) - SEEDED.indexOf(b.name)).map((r) => r.id);
	await write(api, 'PUT', '/api/outbound-rules/order', { ids });
}

test.describe('Outbound rules', () => {
	test.afterEach(async ({ baseURL }) => seededOrder(baseURL!));

	test('shows the rules in the order they are tried, and axe finds nothing', async ({ page }) => {
		await open(page, '/admin/lines/outgoing-rules', /^(Lines|Outgoing rules)$/);
		expect(await ruleOrder(page)).toEqual(SEEDED);
		const mobile = page.getByRole('listitem', { name: 'Rule 2: Mobile numbers' });
		// As a readable line: which numbers, and the lines in the order they are
		// tried; the seeded main line is off and says so (#878)
		await expect(mobile).toContainText(
			'Numbers starting with 01 go out over Main line (off), then Fernhill backup line'
		);
		await expect(mobile).toContainText('11 to 12 digits');
		await expectNoAxeViolations(page);
	});

	test('the move buttons change the order on the server, and the focus stays on the rule', async ({
		page
	}) => {
		await open(page, '/admin/lines/outgoing-rules', /^(Lines|Outgoing rules)$/);
		const sent = nextRequest(page, 'PUT', /^\/api\/outbound-rules\/order$/);
		await page.getByRole('button', { name: 'Move Mobile numbers up' }).click();
		expect((bodyOf(await sent).ids as string[]).length).toBe(3);
		await expect(page.getByText('Mobile numbers moved to place 1.')).toBeVisible();
		expect(await ruleOrder(page)).toEqual(['Mobile numbers', 'Sales calls', 'Everyone else']);
		// The keyboard stays on the moved rule: Enter moves it on
		await expect(page.getByRole('button', { name: 'Move Mobile numbers down' })).toBeFocused();
		await page.keyboard.press('Enter');
		await expect(page.getByText('Mobile numbers moved to place 2.')).toBeVisible();
		await page.reload();
		expect(await ruleOrder(page)).toEqual(SEEDED);
	});

	test('dragging a rule onto another puts it there', async ({ page }) => {
		await open(page, '/admin/lines/outgoing-rules', /^(Lines|Outgoing rules)$/);
		const everyone = page.getByRole('listitem', { name: 'Rule 3: Everyone else' });
		const sales = page.getByRole('listitem', { name: 'Rule 1: Sales calls' });
		await everyone.dragTo(sales);
		await expect(page.getByText('Everyone else moved to place 1.')).toBeVisible();
		expect(await ruleOrder(page)).toEqual(['Everyone else', 'Sales calls', 'Mobile numbers']);
	});

	test('a rule added in the sheet takes a number, as Try a number shows, and is deleted after asking', async ({
		page,
		baseURL
	}) => {
		const name = 'Test route e2e';
		const api = await ownerApi(baseURL!);
		await removeRules(api, name);
		try {
			await open(page, '/admin/lines/outgoing-rules', /^(Lines|Outgoing rules)$/);
			await page.getByRole('button', { name: 'Add outbound rule' }).click();
			const sheet = dialog(page, 'Add outbound rule');
			await sheet.getByLabel(/^Name/).fill(name);
			await sheet.getByLabel(/^Starts with/).fill('030231259');
			// Trunks in order: take the main line out, add the backup line
			await sheet.getByRole('button', { name: /^Remove / }).click();
			await sheet
				.getByRole('combobox', { name: 'Trunk to add' })
				.selectOption({ label: 'Fernhill backup line' });
			await sheet.getByRole('button', { name: 'Add trunk' }).click();
			const sent = nextRequest(page, 'POST', /^\/api\/outbound-rules$/);
			await sheet.getByRole('button', { name: 'Add outbound rule' }).click();
			const body = bodyOf(await sent);
			expect(body).toMatchObject({ name, prefix: '030231259', department_id: '' });
			expect((body.trunk_ids as string[]).length).toBe(1);
			await expect(toast(page, `${name} added.`)).toBeVisible();
			// New rules go after the last one; move it to the top so it wins
			for (let i = 0; i < 3; i++) await page.getByRole('button', { name: `Move ${name} up` }).click();
			await expect(page.getByText(`${name} moved to place 1.`)).toBeVisible();

			const tryBox = page.getByRole('form', { name: 'Try a number' });
			await tryBox.getByLabel('From extension').selectOption({ label: '200 Clara Fernhill' });
			await tryBox.getByLabel('Number', { exact: true }).fill('030 23125999');
			await tryBox.getByRole('button', { name: 'Try' }).click();
			await expect(tryBox.getByText('Goes out')).toBeVisible();
			await expect(tryBox.getByText(`by rule ${name}`)).toBeVisible();
			await expect(tryBox.getByText('Fernhill backup line')).toBeVisible();
			await expect(tryBox.getByText('dials +493023125999')).toBeVisible();

			await page.getByRole('button', { name: `Actions for ${name}` }).click();
			await page.getByRole('menuitem', { name: 'Delete…' }).click();
			await confirm(page, 'Delete this outbound rule?', 'Delete');
			await expect(toast(page, `${name} deleted.`)).toBeVisible();
			await expect(page.getByRole('listitem', { name: new RegExp(name) })).toHaveCount(0);
		} finally {
			await removeRules(api, name);
		}
	});
});

test.describe('Inbound rules, blocked numbers, emergency calls', () => {
	test('an inbound rule sends callers of a pattern to an extension', async ({ page, baseURL }) => {
		const api = await ownerApi(baseURL!);
		await open(page, '/admin/lines/outgoing-rules?tab=inbound', /^(Lines|Outgoing rules)$/);
		const inbound = page.getByRole('table', { name: 'Inbound rules' });
		await expect(inbound.getByRole('row', { name: /Callers without a number/ })).toBeVisible();
		await expectNoAxeViolations(page);
		await page.getByRole('button', { name: 'Add inbound rule' }).click();
		const sheet = dialog(page, 'Add inbound rule');
		await sheet.getByLabel(/^Number/).selectOption({ label: '+49 30 23125 005 Support hotline' });
		await sheet.getByLabel(/^Caller/).fill('+4940*');
		await sheet.getByLabel(/^Goes to/).selectOption({ label: 'Extension 301, Ben Schulz' });
		const sent = nextRequest(page, 'POST', /^\/api\/inbound-rules$/);
		await sheet.getByRole('button', { name: 'Add inbound rule' }).click();
		const created = await (await sent).response();
		const id = ((await created?.json()) as { data: { id: string } }).data.id;
		try {
			await expect(toast(page, 'Rule for +4940* added.')).toBeVisible();
			await expect(inbound.getByRole('row', { name: /\+4940\*/ })).toContainText('Extension 301, Ben Schulz');
		} finally {
			await write(api, 'DELETE', `/api/inbound-rules/${id}`);
		}
	});

	test('an old link to a tab of Call rules lands at its section', async ({ page }) => {
		await page.setViewportSize({ width: 1280, height: 600 });
		for (const tab of ['blocked', 'inbound']) {
			await open(page, `/call-rules?tab=${tab}`, /^(Lines|Outgoing rules)$/);
			await expect(page).toHaveURL(new RegExp(`/admin/lines/outgoing-rules\\?tab=${tab}$`));
			// The section starts at the top of the window, not below the rules
			await expect
				.poll(async () => (await page.locator(`#rules-${tab}`).boundingBox())?.y ?? 9999)
				.toBeLessThan(200);
		}
	});

	test('blocks a number pattern and unblocks it after asking', async ({ page, baseURL }) => {
		const api = await ownerApi(baseURL!);
		await open(page, '/admin/lines/outgoing-rules?tab=blocked', /^(Lines|Outgoing rules)$/);
		const blocked = page.getByRole('table', { name: 'Blocked numbers' });
		await expect(blocked.getByRole('row', { name: /Callers without a number/ })).toContainText('Sales');
		await expect(page.getByRole('row', { name: /\+49900/ })).toBeVisible();
		await expectNoAxeViolations(page);
		await page.getByRole('button', { name: 'Block a number' }).click();
		const d = dialog(page, 'Block a number');
		await d.getByLabel(/^Number or pattern/).fill('*');
		await d.getByRole('button', { name: 'Block a number' }).click();
		await expect(
			d.getByText('Enter a number, anonymous, or digits with a * at the start or the end.')
		).toBeVisible();
		await d.getByLabel(/^Number or pattern/).fill('+4930231258*');
		await d.getByLabel(/^Calls/).selectOption({ label: 'Outgoing' });
		await d.getByRole('button', { name: 'Block a number' }).click();
		try {
			await expect(toast(page, '+4930231258* is blocked.')).toBeVisible();
			await page.getByRole('button', { name: 'Actions for +4930231258*' }).click();
			await page.getByRole('menuitem', { name: 'Unblock…' }).click();
			await confirm(page, 'Unblock this number?', 'Unblock');
			await expect(toast(page, '+4930231258* is no longer blocked.')).toBeVisible();
		} finally {
			for (const b of await listOf<{ id: string; pattern?: string }>(api, '/api/blocked-numbers'))
				if (b.pattern === '+4930231258*') await write(api, 'DELETE', `/api/blocked-numbers/${b.id}`);
		}
	});

	test('the emergency tab names the numbers, warns that the emergency trunk is off, and tries 112', async ({
		page
	}) => {
		await open(page, '/admin/lines/emergency', /^(Lines|Emergency)$/);
		await expect(page.getByText('110 and 112')).toBeVisible();
		await expect(page.getByText('Germany')).toBeVisible();
		// What an emergency call does, from the engine's own decision: the
		// chosen line is off, and Sales has its own line (also off) and number
		const what = page.getByRole('region', { name: 'What an emergency call does' });
		await expect(what).toContainText(
			'An emergency call to 110 or 112 goes out over Fernhill backup line and shows +49 30 23125 000 as the caller, unless its department or extension has its own setting below.'
		);
		await expect(what).toContainText(
			'Calls from Sales go out over Fernhill backup line and show +49 30 23125 100.'
		);
		await expect(what).toContainText(
			'The line chosen for Sales is off, so its calls take the other lines in this order.'
		);
		await expect(
			page.getByText(
				'The line chosen for emergency calls is off, so they take the lines that are on in the order above.'
			)
		).toBeVisible();
		await expect(page.getByRole('row', { name: /Sales/ })).toContainText('Sales line');
		await expectNoAxeViolations(page);
		const tryBox = page.getByRole('form', { name: 'Try an emergency call' });
		await tryBox.getByLabel('From extension').selectOption({ label: '200 Clara Fernhill' });
		await tryBox.getByRole('button', { name: 'Try' }).click();
		await expect(tryBox.getByText('Emergency call', { exact: true })).toBeVisible();
		await expect(tryBox.getByText('Fernhill backup line')).toBeVisible();
		// Where the caller ID comes from (#1859): Clara's phones and
		// extension have none of their own
		await expect(tryBox.getByText("The emergency caller ID is the server's.")).toBeVisible();
	});
});

test.describe('Settings › Calling', () => {
	test('the retention saves and shows after a reload', async ({ page, baseURL }) => {
		const api = await ownerApi(baseURL!);
		try {
			await open(page, '/settings?tab=calling', 'Settings');
			await expect(page.getByLabel('Country')).toHaveValue('DE');
			await expect(page.getByLabel('Area code')).toHaveValue('30');
			await expectNoAxeViolations(page);
			await openMore(page, 'More calling settings');
			await page.getByLabel('Keep calls for days').fill('400');
			// A reload before the answer can cancel the save: wait for it
			const saved = page.waitForResponse(
				(r) => r.request().method() === 'PATCH' && new URL(r.url()).pathname === '/api/calling/settings'
			);
			await page.getByRole('button', { name: 'Save changes' }).click();
			const answer = await saved;
			expect(bodyOf(answer.request())).toEqual({ journal_retention_days: 400 });
			expect(answer.status()).toBe(200);
			await page.reload();
			await expect(page.getByLabel('Keep calls for days')).toHaveValue('400');
		} finally {
			await write(api, 'PATCH', '/api/calling/settings', { journal_retention_days: 365 });
		}
	});
});

test('the hold and transfer settings save and show after a reload', async ({ page, baseURL }) => {
	const api = await ownerApi(baseURL!);
	const path = '/api/calling/call-handling';
	const before = ((await (await api.ctx.get(path)).json()) as { data: Record<string, unknown> }).data;
	try {
		await open(page, '/settings?tab=calling', 'Settings');
		const ring = page.getByLabel('Ring time for transfers in seconds');
		await expect(ring).toHaveValue(String(before.transfer_ring_seconds));
		await ring.fill('301');
		await expect(page.getByText('Enter 0 to 300.')).toBeVisible();
		await ring.fill('35');
		const back = page.getByRole('checkbox', { name: 'Ring back after a failed transfer' });
		await back.click();
		const saved = page.waitForResponse(
			(r) => r.request().method() === 'PATCH' && new URL(r.url()).pathname === path
		);
		await page.getByRole('button', { name: 'Save changes' }).click();
		expect(bodyOf((await saved).request())).toEqual({
			transfer_ring_seconds: 35,
			transfer_ring_back: !before.transfer_ring_back
		});
		await page.reload();
		await expect(ring).toHaveValue('35');
		await expect(back).toBeChecked({ checked: !before.transfer_ring_back });
	} finally {
		await write(api, 'PATCH', path, {
			transfer_ring_seconds: before.transfer_ring_seconds,
			transfer_ring_back: before.transfer_ring_back
		});
	}
});

test.describe('Call rules for a department role', () => {
	test.use({ role: 'manager' });

	test('a manager sees the server rules but moves none of them', async ({ page }) => {
		await open(page, '/admin/lines/outgoing-rules', /^(Lines|Outgoing rules)$/);
		expect(await ruleOrder(page)).toContain('Everyone else');
		await expect(page.getByRole('button', { name: 'Move Everyone else up' })).toHaveCount(0);
		await expectNoAxeViolations(page);
	});
});

test.describe('Call rules for the group admin of Sales', () => {
	test.use({ role: 'group_admin' });

	test('offers no move that would shift a server rule (#379)', async ({ page }) => {
		await open(page, '/admin/lines/outgoing-rules', /^(Lines|Outgoing rules)$/);
		expect((await ruleOrder(page)).slice(0, 2)).toEqual(['Sales calls', 'Mobile numbers']);
		// Sales calls is the department's own rule; moving it down would move the server's Mobile numbers up
		await expect(page.getByRole('button', { name: 'Move Sales calls down' })).toBeDisabled();
		await expect(page.getByRole('button', { name: 'Move Sales calls up' })).toBeDisabled();
		await expect(page.getByRole('button', { name: 'Move Mobile numbers up' })).toHaveCount(0);
	});
});
