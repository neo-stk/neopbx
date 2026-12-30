/**
 * Discord voice channels against a seeded server, whose bot talks to the
 * fake Discord devseed runs (docs/test-stack.md): Settings > Integrations
 * and API > Discord connects a bot, tests a channel, one without the
 * Connect permission and one the bot may not view, and removes the bot;
 * Messaging > Discord adds a channel, changes who gets in and deletes it.
 * The tests change the server's data and put it back, so they run in order.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test discord
 */
import type { Page } from '@playwright/test';
import { optionsOf, pickFrom } from '../combobox.ts';
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { confirm, dialog, open, rowMenu, stepUpIfAsked } from '../people/actions.ts';
import { stackSecret } from '../roles.ts';
import {
	addStep,
	deleteFlow,
	draftOf,
	leads,
	newFlow,
	openEnds,
	panel,
	saveDraft
} from '../callflows/actions.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
test.describe.configure({ mode: 'serial' });

/** The step-up the first change of a bot asks for is no failure */
test.use({ allowProblems: /http 403: (POST|DELETE) .*\/api\/discord\/bots|status of 403/ });

/** What a toast says; the page's announcer holds the same text */
const toast = (page: Page, text: string) => page.getByText(text).first();

const botRow = (page: Page, name: string) => page.getByRole('row', { name: new RegExp(name) });

test.describe('The bot', () => {
	test('the seeded bot is connected and names its server', async ({ page }) => {
		await open(page, '/admin/settings/integrations', 'Settings');
		await expect(botRow(page, 'Fernhill bot')).toContainText('Connected');
		await expect(botRow(page, 'Fernhill bot')).toContainText('Fernhill IT');
	});

	test('a test joins a channel, and says what is missing in one it may not enter', async ({ page }) => {
		await open(page, '/admin/settings/integrations', 'Settings');
		await rowMenu(page, 'Actions for Fernhill bot', 'Test a channel…');
		const d = dialog(page, 'Test a channel with Fernhill bot');
		const channel = d.getByLabel('Voice channel');
		await channel.selectOption({ label: 'Lounge' });
		await d.getByRole('button', { name: 'Test', exact: true }).click();
		await expect(
			d.getByText('The bot joined Lounge, end-to-end encryption worked, and it left again.')
		).toBeVisible({ timeout: 30_000 });
		await channel.selectOption({ label: 'Staff' });
		await d.getByRole('button', { name: 'Test', exact: true }).click();
		await expect(d.getByText('The bot lacks these permissions in Staff: Connect.')).toBeVisible();
		// Discord hides the name of a channel the bot may not view
		const hidden = 'Hidden channel …0004: the bot may not view it';
		await channel.selectOption({ label: hidden });
		await d.getByRole('button', { name: 'Test', exact: true }).click();
		await expect(d.getByText(`The bot lacks these permissions in ${hidden}: View channel.`)).toBeVisible();
		await expectNoAxeViolations(page);
	});

	test('a bot is connected with its token and removed again', async ({ page }) => {
		await open(page, '/admin/settings/integrations', 'Settings');
		await page.getByRole('button', { name: 'Connect a bot' }).click();
		const d = dialog(page, 'Connect a Discord bot');
		await d.getByLabel('Name').fill('Second bot');
		await d.getByLabel('Bot token').fill(stackSecret('fake_discord_token'));
		await d.getByRole('button', { name: 'Connect a bot' }).click();
		await stepUpIfAsked(page, toast(page, 'Second bot is connected.'));
		await expect(toast(page, 'Second bot is connected.')).toBeVisible();
		await expect(botRow(page, 'Second bot')).toBeVisible();
		await rowMenu(page, 'Actions for Second bot', 'Remove');
		await confirm(page, 'Remove the bot?', 'Remove');
		await expect(toast(page, 'Second bot is removed.')).toBeVisible();
		await expect(botRow(page, 'Second bot')).toHaveCount(0);
	});
});

test('a call flow connects a call to the channel and goes on when nobody is there', async ({ page }) => {
	await newFlow(page, 'E2E Discord', '869', /^An empty flow/);
	await addStep(page, openEnds(page).first(), 'Connect to Discord');
	const settings = panel(page, 'Connect to Discord');
	await settings
		.getByLabel('Discord channel', { exact: true })
		.selectOption({ label: 'Support voice chat (853)' });
	await expect(settings.getByLabel('Seconds the caller waits alone')).toHaveValue('60');
	// A call rings for a time only when it rings first
	await expect(settings.getByLabel('Seconds it rings')).toHaveCount(0);
	await settings.getByLabel('When a call comes').selectOption({ label: 'Ring first' });
	await expect(settings.getByLabel('Seconds it rings')).toHaveValue('30');
	// Such a call sounds like one unless the step says otherwise, whatever the channel has
	await settings.getByText('More settings').click();
	const waiting = settings.getByLabel('While waiting');
	await expect(waiting).toHaveValue('ringing');
	await expect(waiting.getByRole('option', { name: 'As the channel' })).toHaveCount(0);
	// Nobody there and not reachable share a line until they lead to different places
	await expect(openEnds(page)).toHaveCount(1);
	await addStep(page, openEnds(page).first(), 'Put the call through');
	const to = panel(page, 'Put the call through').getByRole('combobox', { name: /^Destination/ });
	await to.fill('voice');
	await expect(to.locator('xpath=..').getByText('Nothing found')).not.toHaveCount(0);
	await expect(optionsOf(to)).toHaveCount(0);
	await pickFrom(to, 'Queue 700, Support line');
	await saveDraft(page);
	const { draft, findings } = await draftOf(page);
	expect(findings).toEqual([]);
	expect(leads(draft, 'discord', 'no_answer')).toBe('transfer');
	expect(leads(draft, 'discord', 'unavailable')).toBe('transfer');
	await expectNoAxeViolations(page);

	await page.getByRole('button', { name: 'Try it' }).click();
	const tryIt = panel(page, 'Try it');
	await tryIt.getByRole('button', { name: 'Declined' }).click();
	await expect(tryIt.getByText('Sent the call on')).toBeVisible();
	await tryIt.getByRole('button', { name: 'Close', exact: true }).click();
	await deleteFlow(page, 'E2E Discord');
});

test.describe('The channels', () => {
	test('the Discord page stands in the side list of Messaging and lists the seeded channel', async ({
		page
	}) => {
		await open(page, '/admin/messaging/discord', 'Discord');
		const tabs = page.getByRole('navigation', { name: 'Messaging' });
		await expect(tabs.getByRole('link', { name: 'Discord' })).toHaveAttribute('aria-current', 'page');
		await expect(tabs.getByRole('link', { name: 'Team chat' })).toBeVisible();
		const row = page.getByRole('row', { name: /Support voice chat/ });
		await expect(row).toContainText('853');
		await expect(row).toContainText('Support in Fernhill IT');
		await expect(row).toContainText('Inside: its department');
		await expect(row).toContainText("Outside: people's own numbers");
		await expectNoAxeViolations(page);
	});

	test('a channel is added, opened to everyone and deleted', async ({ page }) => {
		await open(page, '/admin/messaging/discord', 'Discord');
		await page.getByRole('button', { name: 'Add a channel' }).click();
		const add = dialog(page, 'Add a Discord channel');
		await expect(add.getByLabel('Discord server')).toHaveValue(/\/1200000000000000001$/);
		// The first channel nobody dials yet; a taken one and a hidden one cannot be picked
		const voice = add.getByLabel('Voice channel');
		await expect(voice).toHaveValue('1300000000000000002');
		await expect(voice.getByRole('option', { name: 'Support' })).toBeDisabled();
		await expect(voice.getByRole('option', { name: /^Hidden channel/ })).toBeDisabled();
		await add.getByRole('textbox', { name: 'Name' }).fill('Lounge by phone');
		await add.getByLabel('Number', { exact: true }).fill('858');
		await expectNoAxeViolations(page);
		await add.getByRole('button', { name: 'Save' }).click();
		await expect(toast(page, 'Lounge by phone is set up.')).toBeVisible();
		const row = page.getByRole('row', { name: /Lounge by phone/ });
		await expect(row).toContainText('858');

		await rowMenu(page, 'Actions for Lounge by phone', 'Change');
		const edit = dialog(page, 'Change Lounge by phone');
		await edit.getByRole('radio', { name: 'Everyone' }).check();
		await edit.getByRole('checkbox', { name: /^Anyone who calls/ }).check();
		await edit.getByLabel('PIN', { exact: true }).fill('4827');
		// Any other place, the seeded channel too, but not the channel itself
		const goesTo = edit.getByLabel('The call goes to');
		await goesTo.click();
		const goes = optionsOf(goesTo);
		await expect(goes.filter({ hasText: 'Support voice chat' })).toHaveCount(1);
		await expect(goes.filter({ hasText: 'Lounge by phone' })).toHaveCount(0);
		await pickFrom(goesTo, 'Queue 700, Support line');
		await edit.getByLabel('Seconds a caller waits alone').fill('60');
		await edit.getByText('What the caller hears').click();
		await edit.getByLabel('Welcome', { exact: true }).selectOption({ label: 'Nothing' });
		await edit.getByLabel('While waiting').selectOption({ label: 'Ringing' });
		await expect(edit.getByLabel('Which music')).toHaveCount(0);
		await edit.getByRole('checkbox', { name: 'Say how to mute' }).uncheck();
		await edit.getByText('What happens in Discord').click();
		await expect(edit.getByLabel('Sound when a caller joins')).toHaveValue('standard');
		await expect(edit.getByRole('button', { name: 'Listen to The standard sound' }).first()).toBeVisible();
		await edit.getByLabel('Sound when a caller leaves').selectOption({ label: 'No sound' });
		await edit.getByLabel('Notify a role').selectOption({ label: 'Support team' });
		await expect(
			edit.getByLabel('Notify a role').getByRole('option', { name: /^Visitors \(Discord does not/ })
		).toHaveCount(1);
		await edit.getByLabel(/^Who may answer/).selectOption({ label: 'Everyone in the server' });
		await expectNoAxeViolations(page);
		await edit.getByRole('button', { name: 'Save' }).click();
		await expect(toast(page, 'Lounge by phone is saved.')).toBeVisible();
		await expect(row).toContainText('Inside: everyone');
		await expect(row).toContainText('Outside: anyone with a shown number, with PIN');

		// What was set is there again
		await rowMenu(page, 'Actions for Lounge by phone', 'Change');
		await expect(edit.getByLabel('The call goes to')).toHaveValue(/Support line/);
		await expect(edit.getByLabel('Seconds a caller waits alone')).toHaveValue('60');
		await edit.getByText('What the caller hears').click();
		await expect(edit.getByLabel('While waiting')).toHaveValue('ringing');
		await expect(edit.getByRole('checkbox', { name: 'Say how to mute' })).not.toBeChecked();
		await edit.getByText('What happens in Discord').click();
		await expect(edit.getByLabel('Sound when a caller leaves')).toHaveValue('none');
		await expect(edit.getByLabel('Notify a role').locator('option:checked')).toHaveText('Support team');
		await edit.getByRole('button', { name: 'Cancel' }).click();

		await rowMenu(page, 'Actions for Lounge by phone', 'Delete');
		await confirm(page, 'Delete the channel?', 'Delete');
		await expect(toast(page, 'Lounge by phone is deleted.')).toBeVisible();
		await expect(row).toHaveCount(0);
	});
});
