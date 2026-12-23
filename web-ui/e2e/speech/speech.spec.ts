/**
 * Speech against a seeded server (.github/test-stack/up.sh): the seeded
 * transcripts and summaries (devseed's speech step) in the transcript
 * search, the recording's and the message's sheets, who finds which
 * transcript, and Settings › Speech with the notice of what leaves the
 * server. The test stack installs no speech engine and reaches no
 * service: the tests read what the seed wrote and change only settings.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test speech
 */
import type { Page } from '@playwright/test';
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { bodyOf, dialog, nextRequest, open, stepUp } from '../people/actions.ts';
import { e2ePassword } from '../roles.ts';
import { sheet } from '../recordings/actions.ts';
import { openMore } from '../settings/actions.ts';
import { openQueues, queueMenu } from '../queues/actions.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
test.describe.configure({ mode: 'serial' });

test.use({ allowProblems: /http 4(00|03|09): (PATCH|POST) .*\/api\/speech|status of 4(00|03|09)/ });

/** A browser session asks for the password again unless it did so a few minutes ago */
async function stepUpIfAsked(page: Page): Promise<void> {
	const asked = await dialog(page, 'Confirm it is you')
		.waitFor({ state: 'visible', timeout: 5_000 })
		.then(() => true)
		.catch(() => false);
	if (asked) await stepUp(page, e2ePassword());
}

test.describe('Transcripts', () => {
	test('redirects /supervisor/calls/transcripts, finds a voicemail by what the caller said and shows its transcript and summary; axe finds nothing', async ({
		page
	}) => {
		await open(page, '/supervisor/calls/transcripts', 'Calls');
		await expect(page).toHaveURL(/\/supervisor\/calls\?transcript=1$/);
		await expect(page.getByText('Enter at least 2 characters to search.')).toBeVisible();
		await page.getByRole('searchbox', { name: 'Search transcripts' }).fill('VPN');
		await expect(page).toHaveURL(/q=VPN/);
		await expect(page.getByText('1 transcript', { exact: true })).toBeVisible();
		const row = page.locator('.list-rows button.list-row', { hasText: 'Tobias Reuter' });
		await expect(row).toContainText('Voicemail');
		await expect(row).toContainText(/VPN/);
		await expectNoAxeViolations(page);
		await row.click();
		const s = sheet(page, 'Tobias Reuter');
		await expect(s.getByText(/nobody in our office can sign in to the VPN/)).toBeVisible();
		await expect(s.getByText(/He wants an urgent call back about ticket 4711/)).toBeVisible();
		await expect(s.getByText(/Made on this server with small\./)).toBeVisible();
		await expect(s.getByRole('link', { name: 'Open the message' })).toHaveAttribute(
			'href',
			/\/phone\/voicemail\/manage\?box=/
		);
		await expectNoAxeViolations(page);
	});

	test('keeps to recordings when asked, names the speaker of each channel, and links to Call detail', async ({
		page
	}) => {
		await open(page, '/supervisor/calls/transcripts?q=printer&source=recording', 'Calls');
		await expect(page).toHaveURL(/transcript=1/);
		await expect(page).toHaveURL(/source=recording/);
		await expect(page.getByText('1 transcript', { exact: true })).toBeVisible();
		await page.locator('.list-rows button.list-row', { hasText: /guest network|printer/ }).click();
		const s = page.getByRole('dialog');
		const lines = s.getByRole('listitem');
		await expect(lines.first()).toContainText('Mira Novak');
		await expect(lines.first()).toContainText('Fernhill IT support, Mira Novak speaking.');
		await expect(lines.nth(1)).toContainText('Hello, our new laptop does not find the printer');
		await expect(s.getByText(/It was on the guest network/)).toBeVisible();
		await expect(s.getByRole('link', { name: 'Open call' })).toHaveAttribute(
			'href',
			/\/supervisor\/calls\/seed0101$/
		);
	});

	test('the Call detail shows its clickable transcript under the player and highlights the jumped line', async ({
		page
	}) => {
		await open(page, '/supervisor/calls/recordings', 'Calls');
		await page.locator('.list-rows a.list-row', { hasText: 'Caller from Berlin' }).click();
		await expect(page).toHaveURL(/\/supervisor\/calls\/seed0101$/);
		await expect(page.getByRole('heading', { name: 'Transcript' })).toBeVisible();
		await expect(page.getByText('Click a line to jump')).toBeVisible();
		await expect(
			page.getByText('Then please switch it to the office network.', { exact: false })
		).toBeVisible();
		await expect(page.getByText(/It was on the guest network/)).toBeVisible();
		await expect(page.getByText('Positive, 4 of 5')).toBeVisible();
		await expect(page.getByRole('button', { name: 'Transcribe again' })).toBeVisible();
		const secondLine = page.locator('.transcript-list button.tr-line').nth(1);
		await secondLine.click();
		await expect(secondLine).toHaveClass(/is-active/);
	});

	test('the transcript button explains when the engine is off and when to try again', async ({
		page,
		problems
	}) => {
		problems.allow.push(/http 429: POST .*\/api\/speech\/recordings\/[^/]+\/transcribe$|status of 429/);
		await open(page, '/supervisor/calls/seed0101', 'Caller from Berlin');
		const panel = page.getByRole('region', { name: 'Transcript', exact: true });
		const button = panel.getByRole('button', { name: 'Transcribe again' });
		// A request the server refuses queues nothing and does not count against the limit
		for (let attempt = 1; attempt <= 7; attempt++) {
			const response = page.waitForResponse((reply) => reply.url().endsWith('/transcribe'));
			await button.click();
			expect((await response).status()).toBe(409);
			if (attempt === 1) await expect(panel.getByText(/No speech engine is ready for this/)).toBeVisible();
		}
		// Once the limit is used up, the panel says when to try again
		await page.route(/\/api\/speech\/recordings\/[^/]+\/transcribe$/, (route) =>
			route.fulfill({
				status: 429,
				headers: { 'Retry-After': '120' },
				json: {
					success: false,
					error: 'You have requested several transcripts or summaries. Wait a few minutes and try again.',
					code: 'speech_rate_limited'
				}
			})
		);
		await button.click();
		await expect(
			panel.getByText(
				'You have requested several transcripts or summaries. Wait a few minutes and try again.'
			)
		).toBeVisible();
	});
});

test.describe('Transcripts for a user', () => {
	test.use({ role: 'user' });

	test("Ben finds what was said in the shared box he listens to, not in the owner's box", async ({
		page
	}) => {
		await open(page, '/phone/transcripts?q=VPN', 'Transcripts');
		await expect(page.getByRole('row', { name: /Tobias Reuter/ })).toBeVisible();
		await open(page, '/phone/transcripts?q=invoice', 'Transcripts');
		await expect(page.getByText('No transcript has these words.').first()).toBeVisible();
		await expect(page.getByRole('row', { name: /Lena Brandt/ })).toHaveCount(0);
	});
});

test.describe('Settings › Speech', () => {
	test('says nothing leaves the server and how to install the local engine; axe finds nothing', async ({
		page
	}) => {
		await open(page, '/settings?tab=speech', 'Settings');
		await expect(
			page.getByText('Nothing leaves this server: no audio or text is sent to a service.')
		).toBeVisible();
		await openMore(page, 'More speech settings');
		await expect(page.getByText(/The engine is not installed yet/)).toBeVisible();
		await expect(page.getByRole('button', { name: /^Install small/ })).toBeVisible();
		// The jump leaves rows under the sticky top bar, which axe counts as covered targets
		await page.evaluate(() => window.scrollTo(0, 0));
		await expectNoAxeViolations(page);
	});

	test('sending audio to a service warns with its host and is saved after the step-up', async ({ page }) => {
		await open(page, '/settings?tab=speech', 'Settings');
		await openMore(page, 'More speech settings');
		await page.getByLabel('Address', { exact: true }).fill('https://llm.example.com/v1');
		await page.getByLabel('Speech to text model', { exact: true }).fill('whisper-1');
		await page
			.getByRole('radiogroup', { name: 'Transcription' })
			.getByRole('radio', { name: 'Online service' })
			.check();
		await expect(page.getByText('Data leaves this server')).toBeVisible();
		await expect(
			page.getByText('With this, the audio of voicemail and recordings is sent to llm.example.com.')
		).toBeVisible();
		const save = nextRequest(page, 'PATCH', /\/api\/speech\/settings$/);
		await page.getByRole('button', { name: 'Save changes' }).click();
		await stepUpIfAsked(page);
		const body = bodyOf(await save);
		expect(body).toMatchObject({
			transcription: 'openai',
			service: { base_url: 'https://llm.example.com/v1', speech_to_text_model: 'whisper-1' }
		});
		await expect(page.getByText(/^Saved: /).first()).toBeVisible();
		await page.reload();
		await expect(
			page.getByText('Sent to llm.example.com: audio for transcripts.', { exact: false })
		).toBeVisible();
	});

	test('back to the local engine, nothing leaves the server again', async ({ page }) => {
		await open(page, '/settings?tab=speech', 'Settings');
		await page
			.getByRole('radiogroup', { name: 'Transcription' })
			.getByRole('radio', { name: 'On this server' })
			.check();
		await page.getByRole('button', { name: 'Save changes' }).click();
		await stepUpIfAsked(page);
		await expect(
			page.getByText('Nothing leaves this server: no audio or text is sent to a service.')
		).toBeVisible();
	});
});

test.describe('Recording transcripts of a queue', () => {
	test('are switched on after the step-up, the settings say that some differ, and go back', async ({
		page
	}) => {
		const choose = async (label: string) => {
			await openQueues(page);
			await queueMenu(page, 'Support line', 'Edit');
			const s = sheet(page, /Support line/);
			await s.getByLabel('Recording transcripts').selectOption({ label });
			const saved = page.waitForResponse(
				(r) => r.request().method() === 'PATCH' && /\/api\/queues\/\d+$/.test(r.url()) && r.status() === 200
			);
			await s.getByRole('button', { name: 'Save', exact: true }).click();
			await stepUpIfAsked(page);
			await saved;
			await expect(s).toBeHidden();
		};
		const differ = page.getByText('Some queues or extensions have their own setting.', { exact: false });
		await choose('On');
		await open(page, '/settings?tab=speech', 'Settings');
		await expect(differ).toBeVisible();
		await choose('As on the server');
		await open(page, '/settings?tab=speech', 'Settings');
		await expect(page.getByLabel('Transcribe recordings')).toBeVisible();
		await expect(differ).toHaveCount(0);
	});
});

test.describe('Voicemail transcripts of a mailbox', () => {
	test('are switched off for a mailbox, the settings say that some differ, and go back', async ({ page }) => {
		const choose = async (label: string) => {
			await open(page, '/phone/voicemail/manage?tab=settings', 'Voicemail');
			await page.getByLabel('Voicemail transcripts').selectOption({ label });
			const saved = page.waitForResponse(
				(r) =>
					r.request().method() === 'PATCH' &&
					/\/api\/voicemail\/boxes\/\d+$/.test(r.url()) &&
					r.status() === 200
			);
			await page.getByRole('button', { name: 'Save changes' }).click();
			await saved;
		};
		const differ = page.getByText('Some mailboxes have their own setting.', { exact: false });
		await choose('Off');
		await expectNoAxeViolations(page);
		await open(page, '/settings?tab=speech', 'Settings');
		await expect(differ).toBeVisible();
		await choose('As on the server');
		await open(page, '/settings?tab=speech', 'Settings');
		await expect(page.getByLabel('Transcribe recordings')).toBeVisible();
		await expect(differ).toHaveCount(0);
	});
});
