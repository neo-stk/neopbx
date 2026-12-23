/**
 * Queues and My queues against a seeded server: Fernhill IT has the
 * queues 700 (Support line), 710 (Sales) and 720 (Billing questions), and
 * Ben Schulz (e2e_user) is an agent of 810 and 820. The test stack runs
 * without Asterisk, so the pages say that there are no live numbers, and
 * a supervisor logs agents in and out from the stored list.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test queues
 */
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { UI } from '../roles.ts';
import { addQueue, openMyQueues, openQueues, queueMenu, sheet } from './actions.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');

const TAKEN = 'This internal number belongs to something else already.';

const nextRequest = (page: import('@playwright/test').Page, method: string, path: RegExp) =>
	page.waitForRequest((r) => r.method() === method && path.test(new URL(r.url()).pathname));

test.describe('Queues', () => {
	test('lists the queues with their strategy and their live numbers as sentences', async ({ page }) => {
		await openQueues(page);
		const row = page.getByRole('row', { name: /Support line/ });
		await expect(row.getByText('Number 700')).toBeVisible();
		await expect(row.getByText('Round robin')).toBeVisible();
		// Without the phone engine the list says so once, not in every row
		await expect(page.getByText('No live numbers while the link to Asterisk is off.')).toHaveCount(1);
		await expect(row.getByText('No live numbers while the link to Asterisk is off.')).toHaveCount(0);
		await expect(
			page.getByRole('row', { name: /Sales/ }).getByText('By skill, ring all of a level')
		).toBeVisible();
		await expectNoAxeViolations(page);
	});

	test('a new queue is made with its agent, changed and deleted', async ({ page }) => {
		await openQueues(page);
		const created = nextRequest(page, 'POST', /^\/api\/queues$/);
		await addQueue(page, {
			name: 'Field service',
			number: '830',
			strategy: 'Free the longest first',
			agent: 'Extension 203, Lukas Meyer',
			wrapUp: 20
		});
		const body = (await created).postDataJSON() as Record<string, unknown>;
		expect(body).toMatchObject({
			name: 'Field service',
			number: '830',
			strategy: 'longest_waiting',
			wrap_up_seconds: 20
		});
		expect(body.agents).toEqual([expect.objectContaining({ skill: 1, logged_in: true })]);
		await expect(page.getByText('Queue Field service added.').first()).toBeVisible();
		const row = page.getByRole('row', { name: /Field service/ });
		await expect(row.getByText('Free the longest first')).toBeVisible();

		await queueMenu(page, 'Field service', 'Edit');
		const edit = sheet(page, 'Edit Field service');
		await expect(edit.getByLabel('Name', { exact: true })).toHaveValue('Field service');
		await expect(edit.getByRole('list', { name: 'Agents' }).getByText(/Lukas Meyer/)).toBeVisible();
		await edit.getByLabel('SLA time (seconds)').fill('25');
		// The queue's name goes with the caller's on ringing phones (#2663)
		await edit.getByRole('combobox', { name: 'On ringing phones' }).selectOption('The name, then the caller');
		// The music on hold class is picked from the classes that exist (#447)
		const music = edit.getByRole('combobox', { name: 'Music on hold class' });
		await expect(music.locator('option')).toHaveText([
			'The default class',
			'default',
			'fernhill-lobby',
			'fernhill-sales'
		]);
		await music.selectOption('fernhill-lobby');
		// The intro and comfort prompts are picked by what they say (#2301)
		await edit.getByRole('combobox', { name: 'Intro prompt' }).selectOption({
			label:
				'Thank you for calling. All of our staff are busy at the moment. Please hold, you will be connected as soon as possible.'
		});
		await edit
			.getByRole('list', { name: 'More prompts' })
			.getByRole('checkbox', { name: 'All of our staff are still busy. Please stay on the line.' })
			.click();
		await expect(
			edit
				.getByRole('list', { name: 'Comfort prompts in order' })
				.getByRole('checkbox', { name: 'All of our staff are still busy. Please stay on the line.' })
		).toBeChecked();
		const changed = nextRequest(page, 'PATCH', /^\/api\/queues\/\d+$/);
		await edit.getByRole('button', { name: 'Save' }).click();
		expect((await changed).postDataJSON()).toEqual({
			sla_seconds: 25,
			show_name: 'before',
			music_class: 'fernhill-lobby',
			intro_prompt: 'queue.welcome',
			comfort_prompts: ['queue.still_busy']
		});
		await expect(page.getByText('Queue Field service saved.').first()).toBeVisible();

		await queueMenu(page, 'Field service', 'Delete…');
		const ask = page.getByRole('dialog', { name: 'Delete queue' });
		await expect(ask.getByText(/Delete Field service \(830\)\?/)).toBeVisible();
		await ask.getByRole('button', { name: 'Delete' }).click();
		await expect(page.getByText('Queue Field service deleted.').first()).toBeVisible();
		await expect(page.getByRole('row', { name: /Field service/ })).toHaveCount(0);
	});

	test('the sheet refuses a number that cannot be internal before it sends', async ({ page }) => {
		await openQueues(page);
		let posted = false;
		page.on('request', (r) => {
			if (r.method() === 'POST' && new URL(r.url()).pathname.endsWith('/api/queues')) posted = true;
		});
		await addQueue(page, { name: 'Night line', number: '0800' });
		await expect(
			sheet(page, 'Add a queue').getByText('Use 2 to 8 digits that do not start with 0.')
		).toBeVisible();
		expect(posted).toBe(false);
		await expectNoAxeViolations(page);
	});

	test.describe('refusals of the server', () => {
		test.use({ allowProblems: /409|Conflict/ });

		test('a number that is taken is refused, and the sheet says so', async ({ page }) => {
			await openQueues(page);
			await addQueue(page, { name: 'Second support', number: '700' });
			await expect(sheet(page, 'Add a queue').getByText(TAKEN)).toBeVisible();
		});
	});
});

test.describe('Live view', () => {
	// The live state answers 409 while the test stack runs without Asterisk
	test.use({ allowProblems: /409|Conflict/ });

	test('says that there are no live numbers, and logs an agent out and in', async ({ page }) => {
		await openQueues(page);
		await queueMenu(page, 'Support line', 'Live view');
		const live = sheet(page, 'Support line now');
		await expect(live.getByText('No live numbers while the link to Asterisk is off.')).toBeVisible();
		const lukas = live.getByRole('row', { name: /Lukas Meyer/ });
		await expect(lukas.getByText('Logged in')).toBeVisible();
		await expect(live.getByRole('row', { name: /Jonas Weber/ }).getByText('Logged out')).toBeVisible();
		await expectNoAxeViolations(page);

		const sent = page.waitForRequest(
			(r) => r.method() === 'PATCH' && /\/api\/queues\/\d+\/agents\/\d+$/.test(r.url())
		);
		await lukas.getByRole('button', { name: 'Log out' }).click();
		expect((await sent).postDataJSON()).toEqual({ logged_in: false });
		await expect(page.getByText('Lukas Meyer is logged out.').first()).toBeVisible();
		await expect(lukas.getByText('Logged out')).toBeVisible();
		await lukas.getByRole('button', { name: 'Log in' }).click();
		await expect(page.getByText('Lukas Meyer is logged in.').first()).toBeVisible();
		await expect(lukas.getByText('Logged in')).toBeVisible();
	});
});

test.describe('My queues', () => {
	test.use({ role: 'user' });

	test('an agent sees their queues, logs into one and takes a break', async ({ page }) => {
		await openMyQueues(page);
		const billing = page.getByRole('row', { name: /Billing questions/ });
		const sales = page.getByRole('row', { name: /Sales/ });
		await expect(page.getByText('You are logged into 1 of 2 queues.')).toBeVisible();
		await expect(sales.getByRole('checkbox', { name: 'Logged into Sales' })).toBeChecked();
		await expectNoAxeViolations(page);

		const sent = nextRequest(page, 'PATCH', /^\/api\/me\/queues\/\d+$/);
		await billing.getByRole('checkbox', { name: 'Logged into Billing questions' }).check();
		expect((await sent).postDataJSON()).toEqual({ logged_in: true });
		await expect(page.getByText('You are logged into Billing questions.').first()).toBeVisible();
		await expect(page.getByText('You are logged into 2 of 2 queues.')).toBeVisible();

		await page.getByRole('button', { name: 'Take a break' }).click();
		await expect(page.getByText('You are on a break. No queue offers you calls.').first()).toBeVisible();
		await expect(page.getByText('On a break since')).toBeVisible();
		await page.getByRole('button', { name: 'End break' }).click();
		await expect(page.getByText('Your break has ended. Calls come again.').first()).toBeVisible();

		// Leave the seed as it was
		await billing.getByRole('checkbox', { name: 'Logged into Billing questions' }).uncheck();
		await expect(page.getByText('You are logged into 1 of 2 queues.')).toBeVisible();
	});

	test('the queues page is not open to an agent without queue.view', async ({ page }) => {
		await page.goto(`${UI}/queues`);
		await expect(page.getByRole('heading', { level: 1, name: 'Queues' })).toHaveCount(0);
	});
});
