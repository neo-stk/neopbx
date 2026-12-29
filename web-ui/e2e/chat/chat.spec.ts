/**
 * The chat against a seeded server: Clara Fernhill (e2e_owner) and Ben
 * Schulz (e2e_user) have a direct conversation, both are in the group
 * Project Elbe, and SMS to +49 30 23125005 go through the test provider to
 * the support line (600), where Ben is a member: one waits, one is Ben's.
 * Two browsers chat through the real server and its events socket.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test chat
 */
import { request, type Browser, type Page } from '@playwright/test';
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { stepUpIfAsked } from '../people/actions.ts';
import { authFile, UI, type Role } from '../roles.ts';
import { keptSession } from '../stack.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');

// A settings save from the browser is answered 403 until the step-up
test.use({
	allowProblems:
		/status of 403|http 403: (PATCH .*\/api\/chat\/settings|POST .*\/auth\/step-up)|\/ws\/sip|WebSocket connection/
});

async function openChat(page: Page, path = '/chat') {
	await page.goto(UI + path);
	await expect(page.getByLabel('Search conversations')).toBeVisible();
	await expect(
		page
			.getByRole('list', { name: 'Conversations' })
			.or(page.getByText(/^No conversation/))
			.first()
	).toBeVisible();
}

// A row's name is its unread count, if any, then the title and its line
const exactly = (text: string) =>
	new RegExp('^(\\d+ )?' + text.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') + '\\b');

async function openConversation(page: Page, title: string) {
	// A row's name starts with the conversation's title; its line follows
	await page
		.getByRole('list', { name: 'Conversations' })
		.getByRole('button', { name: exactly(title) })
		.first()
		.click();
	await expect(page.getByRole('heading', { level: 2, name: title, exact: true })).toBeVisible();
}

const thread = (page: Page) => page.getByRole('list', { name: /^Messages with / });

async function send(page: Page, to: string, text: string) {
	const field = page.getByRole('textbox', { name: `Message to ${to}` });
	await field.fill(text);
	await field.press('Enter');
}

async function second(browser: Browser, role: Role): Promise<Page> {
	const ctx = await browser.newContext({ storageState: authFile(role) });
	return ctx.newPage();
}

test.describe('Chat', () => {
	test('two people chat through the server and see each other type and write', async ({ page, browser }) => {
		const ben = await second(browser, 'user');
		try {
			await openChat(page);
			await openConversation(page, 'Ben Schulz');
			await openChat(ben);
			await openConversation(ben, 'Clara Fernhill');
			await expect(thread(ben).getByText('Done, it prints again.')).toBeVisible();

			const words = `The printer in room 3 needs paper ${Date.now()}`;
			await page.getByRole('textbox', { name: 'Message to Ben Schulz' }).pressSequentially('The');
			await expect(ben.getByText('Clara Fernhill is typing.')).toBeVisible({ timeout: 15_000 });
			await page.getByRole('textbox', { name: 'Message to Ben Schulz' }).fill(words);
			await page.getByRole('textbox', { name: 'Message to Ben Schulz' }).press('Enter');
			await expect(thread(page).getByText(words)).toBeVisible();
			await expect(thread(ben).getByText(words)).toBeVisible({ timeout: 15_000 });

			const answer = `I will bring some ${Date.now()}`;
			await send(ben, 'Clara Fernhill', answer);
			await expect(thread(page).getByText(answer)).toBeVisible({ timeout: 15_000 });
			// Clara looked at the conversation, so Ben's message counts as read
			await expect(thread(ben).getByText('Seen').last()).toBeVisible({ timeout: 15_000 });
			await expectNoAxeViolations(page);
			await expectNoAxeViolations(ben);
		} finally {
			await ben.context().close();
		}
	});

	test('a message to a conversation that is not open counts as unread for the other person', async ({
		page,
		browser
	}) => {
		const ben = await second(browser, 'user');
		try {
			await openChat(ben);
			await openChat(page);
			await openConversation(page, 'Project Elbe');
			const words = `Standup moves to 10:15 ${Date.now()}`;
			await send(page, 'Project Elbe', words);
			const row = ben
				.getByRole('list', { name: 'Conversations' })
				.getByRole('button', { name: /Project Elbe/ });
			await expect(row).toContainText(words, { timeout: 15_000 });
		} finally {
			await ben.context().close();
		}
	});

	test('a group is started, renamed and left', async ({ page }) => {
		await openChat(page);
		await page.getByRole('button', { name: 'New conversation' }).click();
		const sheet = page.getByRole('dialog', { name: 'New conversation' });
		await sheet.getByRole('button', { name: 'A group' }).click();
		await sheet.getByLabel('Name of the group').fill('Move to the new office');
		await sheet.getByRole('checkbox', { name: 'Ben Schulz' }).check();
		await sheet.getByRole('checkbox', { name: 'Mira Novak' }).check();
		await sheet.getByRole('button', { name: 'Start' }).click();
		await expect(page.getByRole('heading', { level: 2, name: 'Move to the new office' })).toBeVisible();
		await expect(
			thread(page).getByText('Clara Fernhill started the group Move to the new office.')
		).toBeVisible();

		await page.getByRole('button', { name: 'Conversation actions' }).click();
		await page.getByRole('menuitem', { name: 'Rename…' }).click();
		const rename = page.getByRole('dialog', { name: 'Rename the group' });
		await rename.getByLabel('Name of the group').fill('Office move');
		await rename.getByRole('button', { name: 'Rename' }).click();
		await expect(page.getByText('The group was renamed.').first()).toBeVisible();
		await expect(thread(page).getByText('Clara Fernhill renamed the group to Office move.')).toBeVisible();

		await page.getByRole('button', { name: 'Conversation actions' }).click();
		await page.getByRole('menuitem', { name: 'Members' }).click();
		const members = page.getByRole('dialog', { name: 'Members of Office move' });
		await expect(members.getByText('Clara Fernhill (you)')).toBeVisible();
		await expect(members.getByText('Mira Novak')).toBeVisible();
		await expectNoAxeViolations(page);
		await members.getByRole('button', { name: /Close/ }).first().click();

		await page.getByRole('button', { name: 'Conversation actions' }).click();
		await page.getByRole('menuitem', { name: 'Delete conversation…' }).click();
		await page.getByRole('dialog').getByRole('button', { name: 'Delete' }).click();
		await expect(page.getByText('The conversation was deleted.').first()).toBeVisible();
	});

	test.describe('with customers', () => {
		test.use({ role: 'user', allowProblems: /\/ws\/sip|status of 403/ });

		test('an SMS comes in live, Ben takes it and answers through the provider', async ({ page, baseURL }) => {
			await openChat(page, '/chat?show=waiting');
			// The SMS provider calls the webhook: no cookies, the token in the address
			const owner = await keptSession(baseURL ?? '', authFile('owner'));
			const { webhook_path } = await (
				await owner.ctx.get('/api/chat/sms')
			)
				.json()
				.then((b) => b.data as { webhook_path: string });
			// A number of the reserved Berlin range that no seeded contact has
			const from = '+493023125' + String(850 + (Date.now() % 100));
			// The list, the thread and the composer write it as a number
			const shown = from.replace(/^\+49(30)(23125)(\d{3})$/, '+49 $1 $2 $3');
			const hook = await request.newContext({ baseURL, storageState: { cookies: [], origins: [] } });
			const res = await hook.post(webhook_path, {
				data: { event: 'inbound', from, to: '+493023125005', text: 'Is the screen of my phone fixed?' }
			});
			expect(res.status(), await res.text()).toBe(200);
			await hook.dispose();
			await owner.ctx.dispose();
			// It shows in Ben's waiting list without a reload
			await openConversation(page, shown);
			await expect(thread(page).getByText('Is the screen of my phone fixed?')).toBeVisible();
			// One primary at a time (#556): Send, with Take and New conversation as text buttons
			const primaries = page.locator('#main-content .btn-primary');
			await expect(primaries).toHaveCount(1);
			await expect(primaries).toContainText('Send');
			await page.getByRole('button', { name: 'Take' }).click();
			await expect(page.getByText('You took the conversation.').first()).toBeVisible();
			await expect(primaries).toHaveCount(1);
			await expect(thread(page).getByText('Ben Schulz took the conversation.')).toBeVisible();
			await send(page, shown, 'Yes, you can pick it up today.');
			await expect(thread(page).getByText('Yes, you can pick it up today.')).toBeVisible();
			await expect(thread(page).getByText('Sent').last()).toBeVisible({ timeout: 20_000 });
			await expectNoAxeViolations(page);
		});

		test('an SMS number that is in no phonebook is added from the web caller, which then names it (#518)', async ({
			page,
			baseURL
		}) => {
			const owner = await keptSession(baseURL ?? '', authFile('owner'));
			const { webhook_path } = await (
				await owner.ctx.get('/api/chat/sms')
			)
				.json()
				.then((b) => b.data as { webhook_path: string });
			// Another number of the reserved Berlin range than the test above
			const from = '+493023125' + String(950 + (Date.now() % 50));
			const shown = from.replace(/^\+49(30)(23125)(\d{3})$/, '+49 $1 $2 $3');
			const hook = await request.newContext({ baseURL, storageState: { cookies: [], origins: [] } });
			const res = await hook.post(webhook_path, {
				data: { event: 'inbound', from, to: '+493023125005', text: 'Do you also repair tablets?' }
			});
			expect(res.status(), await res.text()).toBe(200);
			await hook.dispose();
			await owner.ctx.dispose();

			await page.addInitScript(() => localStorage.setItem('neopbx_caller_first_run', 'done'));
			await page.goto(UI + '/phone/chat');
			await expect(page.getByRole('list', { name: 'Conversations' })).toBeVisible();
			await openConversation(page, shown);
			await page.getByRole('button', { name: 'Conversation actions' }).click();
			await page.getByRole('button', { name: 'Add to contacts' }).click();
			// Filled in on the page of the person, over the conversation
			const form = page.getByRole('form', { name: 'Add contact' });
			await form.getByRole('textbox', { name: 'First name' }).fill('Greta');
			await form.getByRole('textbox', { name: 'Last name' }).fill('Lindqvist');
			await form.getByRole('button', { name: 'Add contact' }).click();
			await expect(page.getByText('Greta Lindqvist was added.').first()).toBeVisible();
			// The conversation takes the phonebook's name, and the action is gone
			await page
				.getByRole('list', { name: 'Conversations' })
				.getByRole('button', { name: exactly(shown) })
				.click();
			await expect(
				page.getByRole('heading', { level: 2, name: 'Greta Lindqvist', exact: true })
			).toBeVisible();
			await page.getByRole('button', { name: 'Conversation actions' }).click();
			await expect(
				page.getByRole('button', { name: 'Mute' }).or(page.getByRole('button', { name: 'Unmute' }))
			).toBeVisible();
			await expect(page.getByRole('button', { name: 'Add to contacts' })).toHaveCount(0);
		});

		test('a conversation that was dealt with can only be read', async ({ page }) => {
			await openChat(page, '/chat?show=closed');
			await openConversation(page, 'Henrik Paulsen');
			await expect(
				page.getByText('This conversation was dealt with. Open it again to answer.')
			).toBeVisible();
			await expect(page.getByRole('textbox', { name: /Message to/ })).toHaveCount(0);
		});

		test('the web caller has the same chat', async ({ page }) => {
			// The test stack has no Asterisk: the web caller's SIP socket is refused. The first
			// run's audio test is done in this browser
			await page.addInitScript(() => localStorage.setItem('neopbx_caller_first_run', 'done'));
			await page.goto(UI + '/phone/chat');
			await expect(page.getByRole('list', { name: 'Conversations' })).toBeVisible();
			await openConversation(page, 'Clara Fernhill');
			await expect(thread(page).getByText('Done, it prints again.')).toBeVisible();
			// The list stands beside the conversation; on a phone they take turns
			const list = page.getByRole('list', { name: 'Conversations' });
			const back = page.getByRole('button', { name: 'Back to the conversations' });
			await expect(list).toBeVisible();
			await expect(back).toHaveCount(0);
			await page.setViewportSize({ width: 390, height: 844 });
			await expect(list).toBeHidden();
			await expect(thread(page).getByText('Done, it prints again.')).toBeVisible();
			await back.click();
			await expect(list).toBeVisible();
			await expect(thread(page)).toHaveCount(0);
		});
	});

	test('the chat settings keep the edit window and show the webhook address', async ({ page }) => {
		// The first save is refused until the step-up
		await page.goto(UI + '/admin/messaging');
		await expect(page.getByRole('heading', { level: 1, name: 'Team chat' })).toBeVisible();
		await page.getByLabel('Messages can be changed for (minutes)').fill('45');
		await page.getByRole('button', { name: 'Save settings' }).click();
		await stepUpIfAsked(page, page.getByText('The settings were saved.'));
		await page.reload();
		await expect(page.getByLabel('Messages can be changed for (minutes)')).toHaveValue('45');
		await page.getByRole('tab', { name: 'Quick replies' }).click();
		await expect(page.getByRole('row', { name: /Repair ready/ })).toBeVisible();
		await page.getByRole('tab', { name: 'Contacts' }).click();
		await expect(page.getByRole('row', { name: /\+493023125824/ })).toContainText('Sent STOP');
		await page
			.getByRole('navigation', { name: 'Messaging', exact: true })
			.getByRole('link', { name: 'SMS' })
			.click();
		await expect(page.getByText(/\/api\/chat\/sms\/webhook\//)).toBeVisible();
		await expect(page.getByRole('row', { name: /\+49 30 23125 005/ })).toBeVisible();
		await expectNoAxeViolations(page);
	});
});
