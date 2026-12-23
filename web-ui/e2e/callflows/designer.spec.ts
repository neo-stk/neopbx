/**
 * Call flows against a seeded server (.github/test-stack/up.sh): the list;
 * the story of the seeded order line read from top to bottom, folded and
 * worked by keyboard; a step added, checked at the step and removed; the
 * seeded flows saved back through the designer unchanged; the map with
 * its keyboard; a try with a scripted caller and what they hear;
 * publishing, rolling back, secrets, ready-made flows, a way that leads
 * nowhere sent on at a step; and the page closed to a user. The tests
 * change the seeded flows, so they run in order.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test callflows
 */
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { bodyOf, confirm, dialog, nextRequest, open } from '../people/actions.ts';
import { addStep, more, node, openFlow, saveDraft, showMap, step, story } from './actions.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
test.describe.configure({ mode: 'serial' });

test.describe('call flows as the owner', () => {
	test('lists the seeded flows with what calls run, and axe finds nothing', async ({ page }) => {
		await open(page, '/admin/incoming-calls/call-flows', /^(Incoming calls|Call flows)$/);
		await expect(page.getByRole('row', { name: /680.*Order line/ })).toContainText('Version 1');
		await expect(page.getByRole('row', { name: /680.*Order line/ })).toContainText('Changes not published');
		await expect(page.getByRole('row', { name: /681.*After hours messages/ })).toContainText('Version 2');
		await expect(page.getByRole('row', { name: /682.*Support triage/ })).toContainText('Not published');
		await page.getByRole('searchbox', { name: 'Search call flows' }).fill('triage');
		await expect(page.getByRole('row', { name: /680/ })).toHaveCount(0);
		await expect(page.getByRole('row', { name: /682.*Support triage/ })).toBeVisible();
		await expectNoAxeViolations(page);
	});

	test('the story reads the order line from top to bottom, and a branch folds', async ({ page }) => {
		await openFlow(page, 'Order line');
		const rows = story(page).locator(':scope > li');
		await expect(rows.first()).toContainText('When someone calls');
		await expect(rows.nth(1)).toContainText('Ask for 4 to 10 digits and keep them in order');
		await expect(rows.nth(1)).toContainText('Says “Please enter the number');
		await expect(rows.nth(2)).toContainText('If the entry fits');
		// The transfer two ways lead to is written once, the other ways go on at it
		await expect(story(page).getByText('Go on at: Put the call through to 200')).toHaveCount(2);
		await step(page, 'If the entry fits').click();
		await expect(step(page, 'If the entry fits')).toHaveAttribute('aria-expanded', 'false');
		// A screen reader hears whose way a branch is (#1016)
		await expect(
			story(page).getByRole('button', { name: /^If the entry fits \(after: Ask for .+\)$/ })
		).toBeVisible();
		await expect(step(page, /One moment, please/)).toHaveCount(0);
		await step(page, 'If the entry fits').click();
		await expect(step(page, /One moment, please/)).toBeVisible();
		await expectNoAxeViolations(page);
	});

	test("the story counts the real calls at each step and way, and Call my phone rings one's own phone", async ({
		page
	}) => {
		await openFlow(page, 'Order line');
		const rows = story(page).locator(':scope > li');
		await expect(rows.first()).not.toContainText(/calls?$/);
		// The seeded server has no calls through the flow yet
		const week = page.waitForResponse((r) => /\/api\/call-flows\/\d+\/figures\?days=7$/.test(r.url()));
		await page.getByRole('combobox', { name: 'Calls' }).selectOption({ label: 'Calls of the last 7 days' });
		expect((await week).ok()).toBe(true);
		await expect(rows.first()).toContainText('0 calls');
		// A month of calls: 12 came in, 9 of them took the way of a fitting entry
		const id = /call-flows\/(\d+)/.exec(page.url())?.[1] ?? '';
		const detail = (await (await page.request.get(`/api/call-flows/${id}`)).json()) as {
			data: {
				draft: { nodes: { id: string; type: string }[]; edges: { from: string; port: string; to: string }[] };
			};
		};
		const { nodes, edges } = detail.data.draft;
		const start = nodes.find((n) => n.type === 'start')?.id ?? '';
		const ask = nodes.find((n) => n.type === 'input')?.id ?? '';
		const fits = edges.find((e) => e.from === ask && e.port === 'valid');
		await page.route('**/api/call-flows/*/figures?days=30', (route) =>
			route.fulfill({
				json: {
					success: true,
					data: {
						days: 30,
						calls: 12,
						steps: { [start]: 12 },
						ways: fits ? [{ from: fits.from, to: fits.to, calls: 9 }] : [],
						results: { transfer: 12 }
					}
				}
			})
		);
		await page.getByRole('combobox', { name: 'Calls' }).selectOption({ label: 'Calls of the last 30 days' });
		await expect(rows.first()).toContainText('12 calls');
		await expect(story(page).getByRole('button', { name: /^If the entry fits .*9 calls$/ })).toBeVisible();
		await expectNoAxeViolations(page);
		await page.getByRole('combobox', { name: 'Calls' }).selectOption({ label: 'Calls hidden' });
		await expect(rows.first()).not.toContainText('12 calls');

		await page.route('**/api/call-flows/*/call-me', (route) =>
			route.fulfill({ json: { success: true, data: { call_id: 'c-e2e' } } })
		);
		await more(page, 'Call my phone with the draft');
		await expect(page.getByText(/This draft can place calls and send HTTP requests/)).toBeVisible();
		const ring = nextRequest(page, 'POST', /\/api\/call-flows\/\d+\/call-me$/);
		await confirm(page, 'Call my phone with the draft', 'Call my phone with the draft');
		await ring;
		await expect(page.getByText('Your phone rings. Answer it to hear the draft.')).toBeVisible();
	});

	test('a failed destination list is not an empty list', async ({ page, problems }) => {
		problems.allow.push(/http 503: GET .*\/api\/destinations\?|status of 503/);
		await page.route('**/api/destinations*', (route) =>
			route.fulfill({ status: 503, json: { success: false } })
		);
		await openFlow(page, 'Order line');
		await expect(page.getByText('The destinations could not be loaded.').first()).toBeVisible();
	});

	test('the keyboard goes from step to step, opens one, and undo takes a change back', async ({ page }) => {
		await openFlow(page, 'Order line');
		await step(page, 'When someone calls').focus();
		await page.keyboard.press('ArrowDown');
		await expect(step(page, /^Ask for 4 to 10 digits/)).toBeFocused();
		await page.keyboard.press('Enter');
		await expect(step(page, /^Ask for 4 to 10 digits/)).toHaveAttribute('aria-expanded', 'true');
		const save = page.getByRole('button', { name: 'Save draft' });
		await expect(save).toBeDisabled();
		await page.getByRole('spinbutton', { name: 'Fewest digits' }).fill('5');
		await expect(step(page, /^Ask for 5 to 10 digits/)).toBeVisible();
		await expect(save).toBeEnabled();
		await step(page, /^Ask for 5 to 10 digits/).focus();
		await page.keyboard.press('Control+z');
		await expect(step(page, /^Ask for 4 to 10 digits/)).toBeVisible();
		await expect(save).toBeDisabled();
		await page.keyboard.press('ArrowDown');
		await page.keyboard.press('ArrowLeft');
		await expect(step(page, 'If the entry fits')).toHaveAttribute('aria-expanded', 'false');
		await expectNoAxeViolations(page);
	});

	test('a step added after another is checked at the step, and removed again', async ({ page }) => {
		await openFlow(page, 'Order line');
		await addStep(page, 'Add step after Looking it up', 'Write into the log');
		// The new step sits between the two and opens on its settings
		const message = page.getByRole('textbox', { name: 'Message' });
		await expect(message).toBeVisible();
		await expect(page.getByText('This setting needs a value.').first()).toBeVisible();
		await message.fill('order {{order}}');
		await expect(step(page, /^Write order \{\{order\}\} into the log/)).toBeVisible();
		await expect(page.getByText('This setting needs a value.')).toHaveCount(0);
		await page.getByRole('button', { name: 'Remove', exact: true }).click();
		await expect(step(page, /into the log/)).toHaveCount(0);
		// What came after it follows the step before again
		await expect(story(page).locator(':scope > li').nth(4)).toContainText('Ask shop.example (GET)');
	});

	test('a request can play a prompt while it waits', async ({ page }) => {
		await openFlow(page, 'Order line');
		await step(page, /^Ask shop\.example/).click();
		await page.getByText('More settings', { exact: true }).click();
		const prompts = page.getByRole('group', { name: 'Play while waiting' });
		await prompts.getByRole('button', { name: 'Add something to say' }).click();
		await prompts.getByRole('combobox', { name: 'Value of item 1' }).selectOption('general.one_moment');
		await expect(story(page)).toContainText('While waiting, say “One moment, please.”');
		await prompts.getByRole('button', { name: /Remove/ }).click();
		await expect(story(page)).not.toContainText('While waiting, say');
	});

	test('on a phone a prompt gets a line of its own, below its kind', async ({ page }) => {
		await page.setViewportSize({ width: 390, height: 844 });
		await openFlow(page, 'Order line');
		await step(page, /^Ask shop\.example/).click();
		await page.getByText('More settings', { exact: true }).click();
		const prompts = page.getByRole('group', { name: 'Play while waiting' });
		await prompts.getByRole('button', { name: 'Add something to say' }).click();
		const value = prompts.getByRole('combobox', { name: 'Value of item 1' });
		await value.selectOption('general.one_moment');
		const kind = (await prompts.getByRole('combobox', { name: 'Kind of item 1' }).boundingBox())!;
		const box = (await value.boundingBox())!;
		expect(box.y).toBeGreaterThanOrEqual(kind.y + kind.height);
		expect(box.width).toBeGreaterThan(kind.width);
		await prompts.getByRole('button', { name: /Remove/ }).click();
		await expect(story(page)).not.toContainText('While waiting, say');
	});

	test('every seeded flow saves back through the designer unchanged', async ({ page }) => {
		for (const name of ['Order line', 'After hours messages', 'Support triage']) {
			await openFlow(page, name);
			const id = page.url().split('/').pop() ?? '';
			const before = await (await page.request.get(`/api/call-flows/${id}`)).json();
			await step(page, 'When someone calls').click();
			const second = story(page).locator(':scope > li').nth(1).getByRole('button').first();
			await second.click();
			await page.getByText('More settings', { exact: true }).click();
			const label = page.getByRole('textbox', { name: 'Label' });
			const old = await label.inputValue();
			await label.fill(old + ' x');
			await saveDraft(page);
			await label.fill(old);
			await saveDraft(page);
			// The first save's sentence is still there: wait until nothing is left unsaved
			await expect(page.getByRole('button', { name: 'Save draft' })).toBeDisabled();
			const after = await (await page.request.get(`/api/call-flows/${id}`)).json();
			expect(after.data.draft).toEqual(before.data.draft);
		}
	});

	test('the map moves between nodes by keyboard and undoes a move', async ({ page }) => {
		await openFlow(page, 'Order line');
		await showMap(page);
		await node(page, 'Start').focus();
		await page.keyboard.press('ArrowDown');
		await expect(node(page, 'Input')).toBeFocused();
		await page.keyboard.press('Enter');
		await expect(page.getByRole('heading', { level: 2, name: 'Input' })).toBeVisible();
		// Opening a step puts the focus in its label a frame later: wait for it
		// before taking the focus back to the map, or the move goes to the label (#1298)
		await expect(page.getByRole('textbox', { name: 'Label' })).toBeFocused();
		await node(page, 'Input').focus();
		await expect(node(page, 'Input')).toBeFocused();
		const save = page.getByRole('button', { name: 'Save draft' });
		await expect(save).toBeDisabled();
		await page.keyboard.press('Shift+ArrowRight');
		await expect(save).toBeEnabled();
		await page.keyboard.press('Control+z');
		await expect(save).toBeDisabled();
		await expectNoAxeViolations(page);
	});

	test('in Arabic the map still opens at the start of the flow', async ({ page, browser }) => {
		await openFlow(page, 'Order line');
		const url = page.url();
		const ctx = await browser.newContext({
			storageState: await page.context().storageState(),
			viewport: { width: 390, height: 844 }
		});
		try {
			await ctx.addCookies([{ name: 'neopbx_lang', value: 'ar', url: new URL(url).origin }]);
			const p = await ctx.newPage();
			await p.goto(url);
			await p.getByRole('tab').nth(1).click();
			const canvas = p.locator('.canvas');
			await expect(canvas).toBeVisible();
			await canvas.scrollIntoViewIfNeeded();
			const frame = (await canvas.boundingBox())!;
			const start = (await p.locator('[data-node="start"] rect').first().boundingBox())!;
			expect(start.x).toBeGreaterThanOrEqual(frame.x);
			expect(start.x + start.width).toBeLessThanOrEqual(frame.x + frame.width);
		} finally {
			await ctx.close();
		}
	});

	test('a try follows the scripted caller, says what they hear and marks the path', async ({ page }) => {
		await openFlow(page, 'Order line');
		await page.getByRole('button', { name: 'Try it' }).click();
		const sheet = dialog(page, 'Try it');
		await sheet.getByRole('textbox', { name: 'Keys the caller presses' }).fill('4711#');
		await sheet.getByRole('textbox', { name: 'Body' }).fill('{"state":"shipped"}');
		const req = nextRequest(page, 'POST', /\/api\/call-flows\/\d+\/test$/);
		await sheet.getByRole('button', { name: 'Run' }).click();
		const body = bodyOf(await req);
		expect((body.script as { inputs: string[] }).inputs).toEqual(['4711#']);
		await expect(sheet.getByText('Ended the call')).toBeVisible();
		await expect(sheet.getByText(/^Hears “Please enter the number/)).toBeVisible();
		await expect(sheet.getByText('Presses 4711#')).toBeVisible();
		await sheet.getByRole('button', { name: 'Next step' }).click();
		await expect(sheet.getByText('Step 1 of')).toBeVisible();
		await expectNoAxeViolations(page);
		await sheet.getByRole('button', { name: 'Close' }).first().click();
		await expect(page.getByText(/mark the path of the last try/)).toBeVisible();
		await expect(story(page).locator('li.on-path')).toHaveCount(6);
	});

	test('publishing makes the draft the next version, and a rollback publishes an old one again', async ({
		page
	}) => {
		// A flow of its own: the seeded ones keep their unpublished drafts for
		// the specs that run next to this one on the same server (#1298)
		await open(page, '/admin/incoming-calls/call-flows', /^(Incoming calls|Call flows)$/);
		await page.getByRole('button', { name: 'Add call flow' }).click();
		const add = dialog(page, 'Add a call flow');
		await add.getByRole('textbox', { name: 'Name' }).fill('E2E versions');
		await add.getByRole('textbox', { name: 'Number' }).fill('877');
		await add.getByRole('radio', { name: /^Menu/ }).check();
		await add.getByRole('button', { name: 'Add call flow' }).click();
		await expect(page.getByRole('heading', { level: 1, name: 'E2E versions' })).toBeVisible();
		const publish = async (note: string, version: number) => {
			await page.getByRole('button', { name: 'Publish…' }).click();
			const d = dialog(page, 'Publish the draft?');
			await d.getByRole('textbox', { name: 'Note' }).fill(note);
			await d.getByRole('button', { name: 'Publish' }).click();
			await expect(
				page.getByText(`Version ${version} published. Calls run it from now on.`).first()
			).toBeVisible();
			await expect(page.getByText(`Calls run version ${version}.`)).toBeVisible();
		};
		await publish('First version', 1);
		// A change makes a draft again
		await step(page, /^Ask for a key/).click();
		await page.getByText('More settings', { exact: true }).click();
		await page.getByRole('textbox', { name: 'Label' }).fill('Choose a team');
		await saveDraft(page);
		await publish('Label of the menu', 2);
		// Nothing left to publish: Publish is no filled action and does nothing (#1018)
		await expect(page.getByRole('button', { name: 'Publish…' })).toBeDisabled();
		await expect(page.getByRole('button', { name: 'Publish…' })).not.toHaveClass(/primary/);
		await more(page, 'Versions');
		const sheet = dialog(page, 'Versions');
		await expect(sheet.getByRole('row', { name: /Label of the menu/ })).toContainText('Calls run it');
		await sheet
			.getByRole('row', { name: /First version/ })
			.getByRole('button', { name: 'Publish again…' })
			.click();
		await confirm(page, 'Publish version 1 again?', 'Publish again');
		await expect(sheet.getByText('Version 3 published, the same as version 1.')).toBeVisible();
		await expectNoAxeViolations(page);
		await page.keyboard.press('Escape');
		await more(page, 'Delete call flow…');
		await confirm(page, 'Delete E2E versions?', 'Delete');
		await expect(page.getByRole('row', { name: /E2E versions/ })).toHaveCount(0);
	});

	test.describe('a secret', () => {
		/** A secret no request names needs its host: the server says so with a 400 (#587) */
		test.use({ allowProblems: /http 400: PUT .*\/secrets\/token$|status of 400/ });

		test('a secret is kept without showing its value, and removed', async ({ page }) => {
			await openFlow(page, 'Order line');
			await more(page, 'Secrets');
			const sheet = dialog(page, 'Secrets');
			// The seeded key goes only to the shop's host (#587)
			await expect(sheet.getByRole('row', { name: /api_key/ })).toContainText('shop.example');
			await sheet.getByRole('textbox', { name: 'Name' }).fill('token');
			await sheet.getByLabel('Value').fill('e2e-only-value');
			// No request names it yet, so the server needs its host
			await sheet.getByRole('button', { name: 'Keep secret' }).click();
			await expect(sheet.getByText(/Name the host this secret may go to/)).toBeVisible();
			await sheet.getByRole('textbox', { name: 'Host' }).fill('crm.fernhill.example');
			await sheet.getByRole('button', { name: 'Keep secret' }).click();
			await expect(sheet.getByText('Secret token kept.')).toBeVisible();
			await expect(sheet.getByRole('row', { name: /token/ })).toContainText('crm.fernhill.example');
			await expect(page.getByText('e2e-only-value')).toHaveCount(0);
			await sheet.getByRole('row', { name: /token/ }).getByRole('button', { name: 'Remove…' }).click();
			await confirm(page, 'Remove the secret token?', 'Remove');
			await expect(sheet.getByRole('row', { name: /token/ })).toHaveCount(0);
		});
	});

	test('a menu option is a key, what the caller hears and where it goes, without an expression', async ({
		page
	}) => {
		await open(page, '/admin/incoming-calls/call-flows', /^(Incoming calls|Call flows)$/);
		await page.getByRole('button', { name: 'Add call flow' }).click();
		const sheet = dialog(page, 'Add a call flow');
		await sheet.getByRole('textbox', { name: 'Name' }).fill('E2E options');
		await sheet.getByRole('textbox', { name: 'Number' }).fill('871');
		await sheet.getByRole('radio', { name: /^Menu/ }).check();
		await sheet.getByRole('button', { name: 'Add call flow' }).click();
		await expect(page.getByRole('heading', { level: 1, name: 'E2E options' })).toBeVisible();
		await step(page, /^Ask for a key/).click();
		const options = page.getByRole('group', { name: 'Options' });
		// The ready-made menu's keys say their own prompts
		await expect(options.getByRole('combobox', { name: 'What the caller hears' }).nth(1)).toHaveValue(
			'ivr.option_support'
		);
		await options.getByRole('button', { name: 'Add an option' }).click();
		const key = options.getByRole('combobox', { name: 'Key' }).nth(2);
		const says = options.getByRole('combobox', { name: 'What the caller hears' }).nth(2);
		await expect(key).toHaveValue('3');
		// A key two options have cannot be picked
		expect(await key.locator('option').allTextContents()).toEqual([
			'3',
			'4',
			'5',
			'6',
			'7',
			'8',
			'9',
			'0',
			'*',
			'#'
		]);
		await says.selectOption({ label: 'For accounts and billing, press 3.' });
		await options.getByRole('combobox', { name: 'Where it goes' }).nth(2).selectOption({ index: 1 });
		await key.selectOption('5');
		await expect(says.locator('option:checked')).toHaveText('For accounts and billing, press 5.');
		// No expression in sight: the greeting says no value, so it has no placeholders box
		await expect(page.getByText(/key = '/)).toHaveCount(0);
		await expect(page.getByRole('textbox', { name: /^Placeholders/ })).toHaveCount(0);
		await saveDraft(page);

		const id = /call-flows\/(\d+)/.exec(page.url())?.[1] ?? '';
		const detail = (await (await page.request.get(`/api/call-flows/${id}`)).json()) as {
			data: {
				draft: {
					nodes: { id: string; config: { options?: string[]; prompts?: unknown[] } }[];
					edges: { from: string; port: string; to: string }[];
				};
				findings: { severity: string }[];
			};
		};
		const menu = detail.data.draft.nodes.find((n) => n.id === 'menu');
		expect(menu?.config.options).toEqual(['1', '2', '5']);
		expect(menu?.config.prompts).toContainEqual({ prompt: 'ivr.option_accounts', vars: { key: "'5'" } });
		expect(detail.data.draft.edges.some((e) => e.from === 'menu' && e.port === '5')).toBe(true);
		expect(detail.data.findings.filter((f) => f.severity === 'error')).toEqual([]);

		await options.getByRole('button', { name: 'Remove the option on 5' }).click();
		await expect(options.getByRole('combobox', { name: 'Key' })).toHaveCount(2);
		await expectNoAxeViolations(page);
		await more(page, 'Delete call flow…');
		await confirm(page, 'Delete E2E options?', 'Delete');
	});

	test('a new flow from the ready-made menu opens in the designer and is deleted', async ({ page }) => {
		await open(page, '/admin/incoming-calls/call-flows', /^(Incoming calls|Call flows)$/);
		await page.getByRole('button', { name: 'Add call flow' }).click();
		const sheet = dialog(page, 'Add a call flow');
		await sheet.getByRole('textbox', { name: 'Name' }).fill('E2E menu');
		await sheet.getByRole('textbox', { name: 'Number' }).fill('879');
		await sheet.getByRole('radio', { name: /^Menu/ }).check();
		await sheet.getByRole('button', { name: 'Add call flow' }).click();
		await expect(page.getByRole('heading', { level: 1, name: 'E2E menu' })).toBeVisible();
		await expect(step(page, /^Ask for a key/)).toBeVisible();
		await expect(
			page.getByText('Calls hear that the service is not available until you publish.')
		).toBeVisible();
		await more(page, 'Delete call flow…');
		await confirm(page, 'Delete E2E menu?', 'Delete');
		await expect(
			page.getByRole('heading', { level: 1, name: /^(Incoming calls|Call flows)$/ })
		).toBeVisible();
		await expect(page.getByRole('row', { name: /E2E menu/ })).toHaveCount(0);
	});

	test("closed hours start with the department's office hours and ask only for what is left", async ({
		page
	}) => {
		await open(page, '/admin/incoming-calls/call-flows', /^(Incoming calls|Call flows)$/);
		await page.getByRole('button', { name: 'Add call flow' }).click();
		const sheet = dialog(page, 'Add a call flow');
		await expect(sheet.getByRole('radio', { name: /^Closed hours/ })).toBeChecked();
		await sheet.getByRole('textbox', { name: 'Name' }).fill('E2E closed');
		await sheet.getByRole('textbox', { name: 'Number' }).fill('878');
		await sheet.getByRole('button', { name: 'Add call flow' }).click();
		await expect(page.getByRole('heading', { level: 1, name: 'E2E closed' })).toBeVisible();
		await expect(step(page, /^Check the office hours: /)).toBeVisible();
		await expect(step(page, /^When closed, on a break,? or on a holiday/)).toBeVisible();
		await expect(step(page, /^Put the call through \(no destination chosen yet\)/)).toBeVisible();
		await expect(step(page, /^Send a mail \(no address yet\)/)).toBeVisible();
		await more(page, 'Delete call flow…');
		await confirm(page, 'Delete E2E closed?', 'Delete');
	});

	test('a mail attaches the message a caller leaves, only to an address typed out', async ({ page }) => {
		await open(page, '/admin/incoming-calls/call-flows', /^(Incoming calls|Call flows)$/);
		await page.getByRole('button', { name: 'Add call flow' }).click();
		const sheet = dialog(page, 'Add a call flow');
		await sheet.getByRole('textbox', { name: 'Name' }).fill('E2E message mail');
		await sheet.getByRole('textbox', { name: 'Number' }).fill('879');
		await sheet.getByRole('button', { name: 'Add call flow' }).click();
		await expect(page.getByRole('heading', { level: 1, name: 'E2E message mail' })).toBeVisible();
		await step(page, /^Send a mail \(no address yet\)/).click();
		const attach = page.getByRole('combobox', { name: 'Attach the recording' });
		await expect(attach).toHaveValue('message');
		await expect(attach.locator('option')).toHaveText(['No', 'message']);
		const to = page.getByRole('textbox', { name: 'To', exact: true });
		await to.fill('{{caller.number}}@fernhill.example');
		await saveDraft(page);
		const refused = page.getByText(
			'A mail with a recording goes to one address typed out here, without variables.'
		);
		await expect(refused.first()).toBeVisible();
		await expectNoAxeViolations(page);
		await to.fill('office@fernhill.example');
		await saveDraft(page);
		await expect(refused).toHaveCount(0);
		await more(page, 'Delete call flow…');
		await confirm(page, 'Delete E2E message mail?', 'Delete');
	});

	test('a way that leads nowhere is sent on at a step, and the flow can be published', async ({ page }) => {
		await openFlow(page, 'Support triage');
		await expect(page.getByText('The output Invalid leads nowhere.').first()).toBeVisible();
		await page.getByRole('button', { name: 'Publish…' }).click();
		const d = dialog(page, 'Publish the draft?');
		await expect(d.getByText(/Fix the error first/)).toBeVisible();
		await d.getByRole('button', { name: 'Cancel' }).click();
		await step(page, 'Nothing set here yet').click();
		const add = page.getByRole('dialog', { name: 'What should happen?' });
		await add.getByRole('combobox', { name: 'Go on at another step' }).selectOption({ label: 'Hang up' });
		await add.getByRole('button', { name: 'Go on there' }).click();
		await expect(step(page, 'Nothing set here yet')).toHaveCount(0);
		// Both ways now lead to the goodbye, so they head one branch
		await expect(step(page, /^If no key comes,? or if a wrong key comes/)).toBeVisible();
		await saveDraft(page);
		await expect(page.getByText('The output Invalid leads nowhere.')).toHaveCount(0);
	});

	test('a queue check is added, one of its ways sent elsewhere, and tried with all agents busy', async ({
		page
	}) => {
		await open(page, '/admin/incoming-calls/call-flows', /^(Incoming calls|Call flows)$/);
		await page.getByRole('button', { name: 'Add call flow' }).click();
		const sheet = dialog(page, 'Add a call flow');
		await sheet.getByRole('textbox', { name: 'Name' }).fill('E2E queue');
		await sheet.getByRole('textbox', { name: 'Number' }).fill('877');
		await sheet.getByRole('radio', { name: /^A short welcome/ }).check();
		await sheet.getByRole('button', { name: 'Add call flow' }).click();
		await expect(page.getByRole('heading', { level: 1, name: 'E2E queue' })).toBeVisible();
		await addStep(page, 'Add step after When someone calls', 'Check a queue');
		await page.getByRole('combobox', { name: 'Queue' }).selectOption({ index: 1 });
		await expect(step(page, /^Check the queue /)).toBeVisible();
		// Every way goes on to what came after it, so the flow works at once
		const nobody = page.getByRole('combobox', { name: 'If no agent is logged in' });
		await expect(nobody).toHaveValue('welcome');
		await nobody.selectOption({ label: 'Hang up' });
		await expect(step(page, /^If no agent is logged in \(after: /)).toBeVisible();
		await page.getByRole('button', { name: 'Try it' }).click();
		const tryIt = dialog(page, 'Try it');
		await tryIt.getByRole('combobox', { name: /^Queue / }).selectOption('nobody');
		const req = nextRequest(page, 'POST', /\/api\/call-flows\/\d+\/test$/);
		await tryIt.getByRole('button', { name: 'Run', exact: true }).click();
		const body = bodyOf(await req);
		expect(Object.values((body.script as { queues: Record<string, unknown> }).queues)).toEqual([
			{ free: 0, logged_in: 0 }
		]);
		await expect(tryIt.getByText(/^Hears “Goodbye\.”/)).toBeVisible();
		await tryIt.getByRole('button', { name: 'Close' }).first().click();
		await more(page, 'Delete call flow…');
		await confirm(page, 'Delete E2E queue?', 'Delete');
	});

	test('an agent login is added to log the caller out of one queue, and a try takes the way for agents', async ({
		page
	}) => {
		await open(page, '/admin/incoming-calls/call-flows', /^(Incoming calls|Call flows)$/);
		await page.getByRole('button', { name: 'Add call flow' }).click();
		const sheet = dialog(page, 'Add a call flow');
		await sheet.getByRole('textbox', { name: 'Name' }).fill('E2E agents');
		await sheet.getByRole('textbox', { name: 'Number' }).fill('891');
		await sheet.getByRole('radio', { name: /^A short welcome/ }).check();
		await sheet.getByRole('button', { name: 'Add call flow' }).click();
		await expect(page.getByRole('heading', { level: 1, name: 'E2E agents' })).toBeVisible();
		await addStep(page, 'Add step after When someone calls', 'Log the caller in to a queue or out');
		await expect(step(page, 'Log the caller in to all their queues')).toBeVisible();
		await page.getByRole('combobox', { name: 'What to do' }).selectOption('logout');
		const queue = page.getByRole('combobox', { name: 'Queue' });
		await expect(queue.getByRole('option', { name: 'All their queues' })).toHaveCount(1);
		await queue.selectOption({ index: 1 });
		await expect(step(page, /^Log the caller out of the queue /)).toBeVisible();
		await expect(page.getByRole('combobox', { name: 'If they are no agent there' })).toHaveValue('welcome');
		await page.getByRole('button', { name: 'Try it' }).click();
		const tryIt = dialog(page, 'Try it');
		await tryIt.getByRole('button', { name: 'Run', exact: true }).click();
		// The try takes the way for agents and logs nobody out
		const path = tryIt.getByRole('region', { name: 'Result' }).getByRole('list').nth(1);
		await expect(path.getByRole('listitem').nth(1)).toHaveText(/^Log the caller out of the queue /);
		await expect(path.getByRole('listitem').nth(2)).toHaveText(/^Say “Welcome/);
		await tryIt.getByRole('button', { name: 'Close' }).first().click();
		await more(page, 'Delete call flow…');
		await confirm(page, 'Delete E2E agents?', 'Delete');
	});

	test('an SMS and a webhook event are added in the story and listed by a try, which sends nothing', async ({
		page
	}) => {
		await open(page, '/admin/incoming-calls/call-flows', /^(Incoming calls|Call flows)$/);
		await page.getByRole('button', { name: 'Add call flow' }).click();
		const sheet = dialog(page, 'Add a call flow');
		await sheet.getByRole('textbox', { name: 'Name' }).fill('E2E messages');
		await sheet.getByRole('textbox', { name: 'Number' }).fill('875');
		await sheet.getByRole('radio', { name: /^A short welcome/ }).check();
		await sheet.getByRole('button', { name: 'Add call flow' }).click();
		await expect(page.getByRole('heading', { level: 1, name: 'E2E messages' })).toBeVisible();
		await addStep(page, 'Add step after When someone calls', 'Send an SMS');
		await expect(page.getByRole('textbox', { name: 'To', exact: true })).toHaveValue('{{caller.number}}');
		await page.getByRole('textbox', { name: 'Text', exact: true }).fill('Thanks for calling');
		await expect(step(page, 'SMS to the caller: Thanks for calling')).toBeVisible();
		await addStep(page, 'Add step after SMS to the caller: Thanks for calling', 'Tell the webhooks');
		await page.getByRole('textbox', { name: 'Event name' }).fill('order_checked');
		await expect(step(page, 'Tell the webhooks order_checked')).toBeVisible();
		await page.getByRole('button', { name: 'Try it' }).click();
		const tryIt = dialog(page, 'Try it');
		await tryIt.getByRole('button', { name: 'Run', exact: true }).click();
		await expect(tryIt.getByRole('heading', { name: 'Messages it would send' })).toBeVisible();
		await expect(tryIt.getByText(/^SMS to \+\d+: Thanks for calling$/)).toBeVisible();
		await expect(tryIt.getByText('Webhook event order_checked', { exact: true })).toBeVisible();
		await tryIt.getByRole('button', { name: 'Close' }).first().click();
		await more(page, 'Delete call flow…');
		await confirm(page, 'Delete E2E messages?', 'Delete');
	});

	test('a step runs another flow with a variable and goes on when it goes back', async ({ page }) => {
		await open(page, '/admin/incoming-calls/call-flows', /^(Incoming calls|Call flows)$/);
		await page.getByRole('button', { name: 'Add call flow' }).click();
		const sheet = dialog(page, 'Add a call flow');
		await sheet.getByRole('textbox', { name: 'Name' }).fill('E2E runs another');
		await sheet.getByRole('textbox', { name: 'Number' }).fill('874');
		await sheet.getByRole('radio', { name: /^A short welcome/ }).check();
		await sheet.getByRole('button', { name: 'Add call flow' }).click();
		await expect(page.getByRole('heading', { level: 1, name: 'E2E runs another' })).toBeVisible();
		await addStep(page, 'Add step after When someone calls', 'Run another flow');
		const flowPick = page.getByRole('combobox', { name: 'Flow', exact: true });
		// The flow itself is not offered
		await expect(flowPick.locator('option', { hasText: 'E2E runs another' })).toHaveCount(0);
		await flowPick.selectOption({ label: 'After hours messages (681)' });
		await expect(step(page, 'Run the flow After hours messages (681)')).toBeVisible();
		// Both ways go on to what came after it; one sent elsewhere splits them
		await expect(page.getByRole('combobox', { name: 'When it goes back' })).toHaveValue('welcome');
		await page.getByRole('combobox', { name: 'If it fails' }).selectOption({ label: 'Hang up' });
		await expect(step(page, 'When it goes back')).toBeVisible();
		await more(page, 'Delete call flow…');
		await confirm(page, 'Delete E2E runs another?', 'Delete');
	});

	test('a call is tagged and shown with another name', async ({ page }) => {
		await open(page, '/admin/incoming-calls/call-flows', /^(Incoming calls|Call flows)$/);
		await page.getByRole('button', { name: 'Add call flow' }).click();
		const sheet = dialog(page, 'Add a call flow');
		await sheet.getByRole('textbox', { name: 'Name' }).fill('E2E tags');
		await sheet.getByRole('textbox', { name: 'Number' }).fill('873');
		await sheet.getByRole('radio', { name: /^A short welcome/ }).check();
		await sheet.getByRole('button', { name: 'Add call flow' }).click();
		await expect(page.getByRole('heading', { level: 1, name: 'E2E tags' })).toBeVisible();
		await addStep(page, 'Add step after When someone calls', 'Tag the call');
		await page.getByRole('textbox', { name: 'Tag', exact: true }).fill('order line');
		await expect(step(page, 'Tag the call: order line')).toBeVisible();
		await addStep(page, 'Add step after Tag the call: order line', 'Show the call as');
		await expect(page.getByRole('textbox', { name: 'Name shown' })).toHaveValue('{{caller.name}}');
		await page.getByRole('textbox', { name: 'Name shown' }).fill('VIP {{caller.name}}');
		await expect(step(page, 'Show the call as: VIP {{caller.name}}')).toBeVisible();
		await more(page, 'Delete call flow…');
		await confirm(page, 'Delete E2E tags?', 'Delete');
	});

	test('the survey after the call reads as a transfer with a way on after the call', async ({ page }) => {
		await open(page, '/admin/incoming-calls/call-flows', /^(Incoming calls|Call flows)$/);
		await page.getByRole('button', { name: 'Add call flow' }).click();
		const sheet = dialog(page, 'Add a call flow');
		await sheet.getByRole('textbox', { name: 'Name' }).fill('E2E survey');
		await sheet.getByRole('textbox', { name: 'Number' }).fill('876');
		await sheet.getByRole('radio', { name: /^Survey after the call/ }).check();
		await sheet.getByRole('button', { name: 'Add call flow' }).click();
		await expect(page.getByRole('heading', { level: 1, name: 'E2E survey' })).toBeVisible();
		await expect(step(page, /^Put the call through \(no destination chosen yet\)/)).toBeVisible();
		await expect(step(page, 'After the call, if the other side hangs up first')).toBeVisible();
		await expect(step(page, /^Ask for a key/)).toBeVisible();
		// The way after the call is listed in the transfer's settings
		await step(page, /^Put the call through/).click();
		await expect(
			page.getByRole('combobox', { name: 'After the call, if the other side hangs up first' })
		).toHaveValue('survey');
		await more(page, 'Delete call flow…');
		await confirm(page, 'Delete E2E survey?', 'Delete');
	});

	test('asking before recording reads as a choice with a key and the recording steps', async ({ page }) => {
		await open(page, '/admin/incoming-calls/call-flows', /^(Incoming calls|Call flows)$/);
		await page.getByRole('button', { name: 'Add call flow' }).click();
		const sheet = dialog(page, 'Add a call flow');
		await sheet.getByRole('textbox', { name: 'Name' }).fill('E2E consent');
		await sheet.getByRole('textbox', { name: 'Number' }).fill('875');
		await sheet.getByRole('radio', { name: /^Ask before recording/ }).check();
		await sheet.getByRole('button', { name: 'Add call flow' }).click();
		await expect(page.getByRole('heading', { level: 1, name: 'E2E consent' })).toBeVisible();
		// Only the key 1 records (P100)
		await expect(step(page, 'If they press 1')).toBeVisible();
		await expect(step(page, 'Do not record the conversation')).toBeVisible();
		await expect(step(page, 'Record the call once someone answers')).toBeVisible();
		await step(page, 'Do not record the conversation').click();
		await expect(page.getByText('Voice messages and speech input are recorded separately.')).toBeVisible();
		await page.getByRole('combobox', { name: 'Recording' }).selectOption('yes');
		await expect(step(page, 'Do not record the conversation')).toHaveCount(0);
		await more(page, 'Delete call flow…');
		await confirm(page, 'Delete E2E consent?', 'Delete');
	});
});

test.describe('call flows as a user', () => {
	test.use({ role: 'user' });

	test('the page is closed', async ({ page }) => {
		await page.goto('/call-flows');
		await expect(page.getByRole('heading', { level: 1, name: 'Call flows' })).toHaveCount(0);
	});
});
