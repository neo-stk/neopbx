/**
 * Wallboards, the kiosk screen, the queue monitor, the switchboard and
 * the listen-in setting against a seeded server (docs/supervisor.md):
 * Lukas Meyer (203) and Mira Novak (e2e_manager, 300) supervise the
 * support line 700, the boards "Support floor" (with a kiosk link) and
 * "Sales team" exist, and Lea Brandt (e2e_receptionist, 202) is an agent
 * of the support line. The stack runs without Asterisk, so the boards say
 * that they have no numbers.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test supervisor
 */
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { confirm, dialog, rowMenu, stepUpIfAsked } from '../people/actions.ts';
import { UI, stackSecret } from '../roles.ts';
import { nextRequest, openPage } from './actions.ts';
import { openMore } from '../settings/actions.ts';
import { sitIdle } from '../idle.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
test.describe.configure({ mode: 'serial' });

const OFF = 'The phone system does not run calls now, so the board has no numbers.';

test.describe('Wallboards', () => {
	test.use({ allowProblems: /http 403: (POST|PATCH) .*\/api\/(wallboards|settings)|status of 403/ });

	test('lists the seeded wallboards and opens one full size', async ({ page }) => {
		await openPage(page, '/supervisor/wallboard', 'Wallboard');
		await expect(page.getByRole('row', { name: /Support floor/ }).getByText('Set up')).toBeVisible();
		await expect(page.getByRole('row', { name: /Sales team/ }).getByText('None')).toBeVisible();
		await expectNoAxeViolations(page);
		await page.getByRole('link', { name: 'Support floor' }).click();
		await expect(page.getByRole('heading', { level: 1, name: 'Support floor' })).toBeVisible();
		await expect(page.getByText(OFF)).toBeVisible();
		await expect(page.getByRole('button', { name: 'Full screen' })).toBeVisible();
		await expect(page.getByRole('link', { name: 'All wallboards' })).toBeVisible();
		await expectNoAxeViolations(page);
	});

	test('a wallboard is made, its kiosk link shows only the board, and it is deleted', async ({
		page,
		browser
	}) => {
		await openPage(page, '/supervisor/wallboard', 'Wallboard');
		await page.getByRole('button', { name: 'Add wallboard' }).click();
		const add = dialog(page, 'Add wallboard');
		await add.getByLabel('Name').fill('Front office board');
		const department = add.getByLabel('Department');
		if (await department.count()) await department.selectOption({ label: 'Fernhill IT' });
		await add.getByRole('checkbox', { name: /Support line/ }).check();
		const created = nextRequest(page, 'POST', /^\/api\/wallboards$/);
		await add.getByRole('button', { name: 'Add wallboard' }).click();
		const body = (await created).postDataJSON() as { name: string; queue_ids: string[] };
		expect(body.name).toBe('Front office board');
		expect(body.queue_ids).toHaveLength(1);
		await expect(page.getByText('Front office board added.').first()).toBeVisible();

		await rowMenu(page, 'Actions for Front office board', 'Kiosk link…');
		const sheet = dialog(page, 'Kiosk link of Front office board');
		await sheet.getByRole('button', { name: 'Make kiosk link' }).click();
		// A step-up the owner gave in the last five minutes still counts
		const once = sheet.getByText('Copy the address now. It is shown only once.');
		await stepUpIfAsked(page, once);
		await expect(once).toBeVisible();
		const url = (await sheet.locator('[title*="/kiosk#npk_"]').first().getAttribute('title')) ?? '';
		expect(url).toMatch(/\/kiosk#npk_[0-9a-f]{12}_[0-9a-f]{40}$/);

		// The link works without a sign-in and shows nothing but the board
		const kiosk = await browser.newContext({ storageState: { cookies: [], origins: [] } });
		const screen = await kiosk.newPage();
		await screen.goto(url);
		await expect(screen.getByRole('heading', { level: 1, name: 'Front office board' })).toBeVisible();
		await expect(screen.getByText(OFF)).toBeVisible();
		await expect(screen.getByRole('navigation')).toHaveCount(0);

		await sheet.getByRole('button', { name: 'End link…' }).click();
		await confirm(page, 'End kiosk link?', 'End link');
		await expect(page.getByText('Kiosk link of Front office board ended.').first()).toBeVisible();
		await screen.reload();
		await expect(
			screen.getByText('This kiosk link does not work. Ask an admin for a new one.')
		).toBeVisible();
		await kiosk.close();
		await sheet.getByRole('button', { name: 'Close' }).first().click();

		await rowMenu(page, 'Actions for Front office board', 'Delete…');
		await confirm(page, 'Delete wallboard?', 'Delete');
		await expect(page.getByText('Front office board deleted.').first()).toBeVisible();
		await expect(page.getByRole('row', { name: /Front office board/ })).toHaveCount(0);
	});

	test('the dialog refuses a board without a name or a queue before it sends', async ({ page }) => {
		await openPage(page, '/supervisor/wallboard', 'Wallboard');
		let posted = false;
		page.on('request', (r) => {
			if (r.method() === 'POST' && new URL(r.url()).pathname.endsWith('/api/wallboards')) posted = true;
		});
		await page.getByRole('button', { name: 'Add wallboard' }).click();
		const add = dialog(page, 'Add wallboard');
		await add.getByRole('button', { name: 'Add wallboard' }).click();
		await expect(add.getByText('Enter a name.')).toBeVisible();
		await expect(add.getByText('Pick at least one queue.')).toBeVisible();
		expect(posted).toBe(false);
	});
});

test.describe('The kiosk screen', () => {
	test.use({ role: 'anonymous' });

	test('shows the seeded board with its link, and says when a link has no token', async ({ page }) => {
		const token = stackSecret('wallboard_kiosk_token');
		test.skip(!token, 'no kiosk token in E2E_SECRETS_DIR');
		await page.goto(`${UI}/kiosk#${token}`);
		await expect(page.getByRole('heading', { level: 1, name: 'Support floor' })).toBeVisible();
		await expectNoAxeViolations(page);
		await page.goto(`${UI}/kiosk#npk_short`);
		await page.reload();
		await expect(page.getByText('This address has no kiosk token. Open the full kiosk link.')).toBeVisible();
	});
});

test.describe('Supervisor live board: queues, supervisors and agents', () => {
	test('names the supervisors, filters by queue and logs an agent out and in', async ({ page }) => {
		await openPage(page, '/supervisor/live/queues', 'Live');
		await expect(page).toHaveURL(/\/supervisor\/live$/);

		await page.getByRole('button', { name: 'Support line', exact: true }).click();
		const agents = page.getByRole('region', { name: 'Agents' });
		await expect(agents.getByRole('link', { name: 'Lea Brandt' })).toBeVisible();
		await expectNoAxeViolations(page);

		const supportQueue = page.locator('.queue-row', { hasText: 'Support line' });
		await supportQueue.getByRole('button', { name: 'Supervisors' }).click();
		const sup = dialog(page, 'Supervisors of Support line');
		await expect(sup.getByRole('checkbox', { name: /Lukas Meyer/ })).toBeChecked();
		await expect(sup.getByRole('checkbox', { name: /Mira Novak/ })).toBeChecked();
		const saved = nextRequest(page, 'PUT', /^\/api\/queues\/\d+\/supervisors$/);
		await sup.getByRole('button', { name: 'Save supervisors' }).click();
		expect(((await saved).postDataJSON() as { extension_ids: string[] }).extension_ids).toHaveLength(2);
		await expect(page.getByText('Supervisors of Support line saved.').first()).toBeVisible();

		await rowMenu(page, 'Actions for Lea Brandt', 'Log out');
		await expect(page.getByText('Lea Brandt is logged out.').first()).toBeVisible();
		await rowMenu(page, 'Actions for Lea Brandt', 'Log in');
		await expect(page.getByText('Lea Brandt is logged in.').first()).toBeVisible();
	});

	test('redirects every merged live URL cleanly to /supervisor/live', async ({ page }) => {
		for (const legacy of [
			'/calls/live',
			'/queue-monitor',
			'/statuses',
			'/switchboard',
			'/parking',
			'/supervisor/live/queues',
			'/supervisor/live/statuses',
			'/supervisor/live/switchboard',
			'/supervisor/live/parking'
		]) {
			await page.goto(`${UI}${legacy}`);
			await expect(page, legacy).toHaveURL(/\/supervisor\/live$/);
			await expect(page.getByRole('heading', { level: 1, name: 'Live' })).toBeVisible();
		}
	});

	test('stays quiet when idle without polling in a loop', async ({ page }) => {
		await page.clock.install();
		const liveRequests: string[] = [];
		await openPage(page, '/supervisor/live', 'Live');
		await expect(page.getByRole('heading', { name: 'Active calls' })).toBeVisible();
		// Let initial mount requests finish, then let the page sit
		await page.waitForTimeout(800);
		page.on('request', (req) => {
			if (req.url().includes('/api/')) liveRequests.push(`${req.method()} ${new URL(req.url()).pathname}`);
		});
		await sitIdle(page, 15_000);
		expect(liveRequests, 'API requests while Live board is idle').toEqual([]);
	});

	test('renders cleanly in light, dark and phone widths with no axe violations', async ({ page }) => {
		await openPage(page, '/supervisor/live', 'Live');
		await expect(page.getByRole('heading', { name: 'Active calls' })).toBeVisible();
		await expectNoAxeViolations(page);

		// Dark mode on desktop
		await page.evaluate(() => document.documentElement.setAttribute('data-theme', 'dark'));
		await expectNoAxeViolations(page);

		// Phone viewport (390x844), both light and dark, zero horizontal overflow
		await page.setViewportSize({ width: 390, height: 844 });
		await page.evaluate(() => document.documentElement.setAttribute('data-theme', 'light'));
		const overflowLight = await page.evaluate(
			() => document.documentElement.scrollWidth > document.documentElement.clientWidth
		);
		expect(overflowLight).toBe(false);
		await expectNoAxeViolations(page);

		await page.evaluate(() => document.documentElement.setAttribute('data-theme', 'dark'));
		const overflowDark = await page.evaluate(
			() => document.documentElement.scrollWidth > document.documentElement.clientWidth
		);
		expect(overflowDark).toBe(false);
		await expectNoAxeViolations(page);
	});

	test.describe('as a supervisor', () => {
		test.use({ role: 'manager' });

		test('the manager watches her queues and pauses and resumes an agent', async ({ page }) => {
			await openPage(page, '/supervisor/live', 'Live');
			await expect(
				page.locator('.queue-row', { hasText: 'Support line' }).filter({ hasText: '700' })
			).toHaveCount(1);
			await page.getByRole('button', { name: 'Support line', exact: true }).click();
			const lea = page.locator('.agent-row', { hasText: 'Lea Brandt' });
			await expect(lea).toBeVisible();
			await lea.getByRole('button', { name: 'Pause' }).click();
			await expect(page.getByText('Lea Brandt is on a break.').first()).toBeVisible();
			await lea.getByRole('button', { name: 'Resume' }).click();
			await expect(page.getByText("Lea Brandt's break has ended.").first()).toBeVisible();
		});
	});
});

test.describe('Supervisor live board: receptionist agents and own queues', () => {
	test.use({ role: 'receptionist' });

	test('shows the agents and the people, searches them and logs out of her queue and back in', async ({
		page
	}) => {
		await openPage(page, '/supervisor/live/switchboard', 'Live');
		await expect(page).toHaveURL(/\/supervisor\/live$/);
		// The agents of the support line, never a room or a door phone
		const list = page.getByRole('region', { name: 'Agents' });
		await expect(list.getByText('Clara Fernhill')).toBeVisible();
		await expect(list.getByText('Lukas Meyer')).toBeVisible();
		await expect(list.getByText('Meeting room')).toHaveCount(0);
		await expect(page.locator('.figure', { hasText: 'Waiting' })).toContainText('0');
		await expectNoAxeViolations(page);

		// Every extension, as the old switchboard and statuses listed them
		await page.getByRole('button', { name: 'People', exact: true }).click();
		const people = dialog(page, 'People');
		await expect(people.getByText('Meeting room', { exact: true })).toBeVisible();
		await people.getByLabel('Search extensions').fill('Lukas');
		await expect(people.getByText('Clara Fernhill')).toHaveCount(0);
		await expect(people.getByText('Lukas Meyer')).toBeVisible();
		await expectNoAxeViolations(page);
		await page.keyboard.press('Escape');
		await expect(people).toHaveCount(0);

		const agent = page.locator('.own-agent-bar');
		await expect(agent.getByText('Support line')).toBeVisible();
		await agent
			.getByRole('listitem')
			.filter({ hasText: 'Support line' })
			.getByRole('button', { name: 'Log out' })
			.click();
		await expect(page.getByText('Logged out of Support line.').first()).toBeVisible();
		await agent
			.getByRole('listitem')
			.filter({ hasText: 'Support line' })
			.getByRole('button', { name: 'Log in' })
			.click();
		await expect(page.getByText('Logged in to Support line.').first()).toBeVisible();
	});
});

test.describe('The listen-in setting', () => {
	test.use({ allowProblems: /http 403: PATCH .*\/api\/settings\/monitor|status of 403/ });

	test('the tone is switched with a step-up and back again', async ({ page }) => {
		await openPage(page, '/settings?tab=calling', 'Settings');
		await openMore(page, 'More calling settings');
		const tone = page.getByRole('checkbox', { name: 'Tone when someone listens in' });
		await expect(tone).toBeVisible();
		const before = await tone.isChecked();
		await tone.setChecked(!before);
		const saved = nextRequest(page, 'PATCH', /^\/api\/settings\/monitor$/);
		await page.getByRole('button', { name: 'Save changes' }).click();
		expect((await saved).postDataJSON()).toEqual({ tone: !before });
		// A step-up the owner gave in the last five minutes still counts
		const done = page.getByText(/Saved: Tone when someone listens in/).first();
		await stepUpIfAsked(page, done);
		await expect(done).toBeVisible();
		await page.reload();
		await openMore(page, 'More calling settings');
		await expect(tone).toBeChecked({ checked: !before });
		await tone.setChecked(before);
		await page.getByRole('button', { name: 'Save changes' }).click();
		await stepUpIfAsked(page, done);
	});
});
