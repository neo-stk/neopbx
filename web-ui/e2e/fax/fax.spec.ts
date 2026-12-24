/**
 * Fax against a seeded server (.github/test-stack/up.sh): the faxes of the
 * seeded boxes in the list the web caller shares, a fax opened, read and
 * made unread again with its PDF, a failed fax sent again, a fax sent to
 * another box of the server with a cover page and arriving there, several
 * faxes picked and deleted at once, a file that is no fax refused, a box
 * made with a name only and deleted, the defaults under More, a person's
 * own box, the settings on top and under Advanced, what a user sees, and mail
 * to fax in the web caller's settings.
 * Taking faxes on numbers is in listen.spec.ts. The tests change the seeded
 * faxes, so they run in order.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test fax
 */
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { bodyOf, confirm, dialog, nextRequest, open, stepUpIfAsked } from '../people/actions.ts';
import { e2ePassword } from '../roles.ts';
import { csrfOf, signInApi } from '../stack.ts';
import { openMore } from '../settings/actions.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
test.describe.configure({ mode: 'serial' });

/** The toast says this (its words also go to the screen reader announcer) */
async function toastSays(page: import('@playwright/test').Page, text: string) {
	await expect(page.getByText(text, { exact: true }).filter({ visible: true }).first()).toBeVisible();
}

/** A 64 x 64 black and white PNG of stripes */
const PNG = Buffer.from(
	'iVBORw0KGgoAAAANSUhEUgAAAEAAAABAAQAAAACCEkxzAAAAGElEQVR4nGP4AAUMFDL4oYBSxqh7hpR7AJji/wFu7biAAAAAAElFTkSuQmCC',
	'base64'
);

test.describe('fax as the owner', () => {
	test('lists the faxes of the boxes in reach with the shared list, and axe finds nothing', async ({
		page
	}) => {
		await open(page, '/supervisor/calls/faxes', /^(Calls|Faxes|Fax)$/);
		await page.getByRole('combobox', { name: 'Box', exact: true }).selectOption({ label: 'Office fax' });
		await expect(page).toHaveURL(/box=\d+/);
		// Received and sent in one list, each with its direction or the unread dot
		await expect(page.getByRole('button', { name: /^(unread|received) \+49 30 23125 993/ })).toBeVisible();
		await expect(page.getByRole('button', { name: /\+49 30 23125 994/ })).toContainText('No page arrived');
		await expect(page.getByRole('button', { name: /\+49 30 23125 992/ })).toHaveCount(0);
		await expectNoAxeViolations(page);
	});

	test('a fax opens beside the list with its PDF, is made unread and read again', async ({ page }) => {
		await open(page, '/supervisor/calls/faxes', /^(Calls|Faxes|Fax)$/);
		const list = page.locator('.fax-list');
		await list.getByRole('button', { name: /^(unread|received) \+49 30 23125 991/ }).click();
		const detail = page.locator('.fax-detail');
		await expect(detail.getByRole('heading', { level: 2 })).toHaveText('+49 30 23125 991');
		const href = await detail.getByRole('link', { name: 'Download as PDF' }).getAttribute('href');
		const pdf = await page.request.get(href ?? '');
		expect(pdf.status()).toBe(200);
		expect((await pdf.body()).subarray(0, 5).toString()).toBe('%PDF-');

		await detail.getByRole('button', { name: /^More for the fax/ }).click();
		await page.getByRole('menuitem', { name: 'Mark unread' }).click();
		await toastSays(page, 'Marked as unread.');
		const unread = list.getByRole('button', { name: /^unread \+49 30 23125 991/ });
		await expect(unread).toBeVisible();
		const read = nextRequest(page, 'POST', /^\/api\/faxes\/\d+\/read$/);
		await unread.click();
		await read;
		await expect(list.getByRole('button', { name: /^received \+49 30 23125 991/ })).toBeVisible();
		await expectNoAxeViolations(page);
	});

	test('a failed fax says why, and it goes again', async ({ page }) => {
		await open(page, '/supervisor/calls/faxes', /^(Calls|Faxes|Fax)$/);
		const row = page.locator('.fax-list').getByRole('button', { name: /Hotel am See/ });
		await expect(row).toContainText('Not sent. The line was busy');
		await row.click();
		const detail = page.locator('.fax-detail');
		await detail.getByRole('button', { name: 'Send again' }).click();
		await toastSays(page, 'The fax is sent again.');
		await expect(row).not.toContainText('Not sent');
	});

	test('a fax to another box of the server arrives there with its cover page', async ({ page }) => {
		await open(page, '/supervisor/calls/faxes', /^(Calls|Faxes|Fax)$/);
		await page.getByRole('button', { name: 'Send a fax' }).click();
		const sheet = dialog(page, 'New fax');
		await sheet.getByLabel('From').selectOption({ label: 'Office fax, +49 30 23125 009' });
		await sheet.getByLabel('To').fill('887');
		await sheet
			.locator('input[type=file]')
			.setInputFiles({ name: 'page.png', mimeType: 'image/png', buffer: PNG });
		await sheet.getByRole('switch', { name: 'Cover page' }).click();
		await sheet.getByLabel('Note on the cover page').fill('Two pages with the cover');
		await expect(sheet.getByRole('button', { name: 'Send 2 pages' })).toBeEnabled();
		await expectNoAxeViolations(page);
		const sent = nextRequest(page, 'POST', /^\/api\/faxes$/);
		await sheet.getByRole('button', { name: 'Send 2 pages' }).click();
		await sent;
		await expect(sheet).toHaveCount(0);

		await page.getByRole('combobox', { name: 'Box', exact: true }).selectOption({ label: 'Invoices' });
		const arrived = page.locator('.fax-list').getByRole('button', { name: /^unread Office fax/ });
		await expect(arrived).toContainText('2 pages');
	});

	test('several faxes are picked and deleted at once', async ({ page }) => {
		// Two faxes from the office box to the Invoices box's internal number, which arrive at once
		const office = (
			(await (await page.request.get('/api/fax/boxes?limit=100')).json()) as {
				data: { items: { id: string; name: string }[] };
			}
		).data.items.find((b) => b.name === 'Office fax');
		expect(office).toBeTruthy();
		const stamp = Date.now();
		for (const n of [1, 2]) {
			const res = await page.request.post('/api/faxes', {
				headers: { 'X-CSRF-Token': await csrfOf(page.request) },
				multipart: {
					box_id: office!.id,
					number: '887',
					subject: `Pick ${stamp} ${n}`,
					file: { name: 'page.png', mimeType: 'image/png', buffer: PNG }
				}
			});
			expect(res.status(), await res.text()).toBe(201);
		}
		await open(page, '/supervisor/calls/faxes', /^(Calls|Faxes|Fax)$/);
		await page.getByRole('combobox', { name: 'Box', exact: true }).selectOption({ label: 'Invoices' });
		const list = page.locator('.fax-list');
		const rows = [1, 2].map((n) =>
			list.getByRole('button', { name: new RegExp(`^(unread|received) Office fax.*Pick ${stamp} ${n}`) })
		);
		await expect(rows[1]!).toBeVisible();

		await list.getByRole('button', { name: 'Select', exact: true }).click();
		// Picking a row ticks it and opens nothing
		const picks = [1, 2].map((n) =>
			list.getByRole('button', { name: new RegExp(`^Office fax.*Pick ${stamp} ${n}`) })
		);
		for (const r of picks) await r.click();
		await expect(picks[0]!).toHaveAttribute('aria-pressed', 'true');
		await expect(list.getByText('2 selected')).toBeVisible();
		await expectNoAxeViolations(page);
		const deleted = nextRequest(page, 'POST', /^\/api\/faxes\/delete$/);
		await list.getByRole('button', { name: 'Delete…' }).click();
		await confirm(page, 'Delete 2 faxes?', 'Delete');
		expect(bodyOf(await deleted)).toEqual({ ids: [expect.any(String), expect.any(String)] });
		await toastSays(page, '2 faxes deleted.');
		for (const r of rows) await expect(r).toHaveCount(0);
		// Done with picking: Select again, and the faxes stay gone after a reload
		await expect(list.getByRole('button', { name: 'Select', exact: true })).toBeVisible();
		await page.reload();
		await expect(page.locator('.fax-list').getByText(`Pick ${stamp} 1`)).toHaveCount(0);
	});

	test.describe('a file that is no fax', () => {
		test.use({ allowProblems: /http 415: POST .*\/api\/faxes|status of 415/ });

		test('a file that is no fax is refused with the reason before Send', async ({ page }) => {
			await open(page, '/supervisor/calls/faxes', /^(Calls|Faxes|Fax)$/);
			await page.getByRole('button', { name: 'Send a fax' }).click();
			const sheet = dialog(page, 'New fax');
			await sheet.getByLabel('To').fill('030 23125950');
			await sheet
				.locator('input[type=file]')
				.setInputFiles({ name: 'notes.png', mimeType: 'image/png', buffer: Buffer.from('just text') });
			await expect(
				sheet.getByText('This file is not a PDF or a picture. Save it as PDF and add it again.')
			).toBeVisible();
		});
	});

	test('a box needs only a name and who reads it, and is deleted from its sheet', async ({ page }) => {
		await open(page, '/supervisor/calls/faxes?tab=boxes', /^(Calls|Faxes|Fax)$/);
		// What delivers into a box: the main number and its internal number
		const office = page.getByRole('row', { name: /^Office fax/ });
		await expect(office).toContainText('+49 30 23125 000');
		await expect(office).toContainText('Internal 888');
		await page.getByRole('button', { name: 'Add a box' }).click();
		const sheet = dialog(page, 'New fax box');
		// The rest has defaults under More, closed
		await expect(sheet.getByRole('textbox', { name: 'Fax number' })).toBeHidden();
		await expectNoAxeViolations(page);
		await sheet.getByRole('textbox', { name: 'Name' }).fill('Browser box');
		const sent = nextRequest(page, 'POST', /^\/api\/fax\/boxes$/);
		await sheet.getByRole('button', { name: 'Add box' }).click();
		expect(bodyOf(await sent)).toMatchObject({
			name: 'Browser box',
			kind: 'department',
			department_id: expect.any(String),
			number: '',
			fax_number: '',
			mail_to: []
		});
		await toastSays(page, 'Browser box was added.');
		const row = page.getByRole('row', { name: /^Browser box/ });
		await expect(row).toContainText('Department');

		await row.getByRole('button', { name: 'Browser box', exact: true }).click();
		const edit = dialog(page, 'Edit Browser box');
		await edit.getByRole('button', { name: 'Delete box…' }).click();
		await confirm(page, 'Delete fax box', 'Delete');
		await toastSays(page, 'Browser box was deleted.');
		await expect(row).toHaveCount(0);
	});

	test('More shows what each empty field uses', async ({ page }) => {
		await open(page, '/supervisor/calls/faxes?tab=boxes', /^(Calls|Faxes|Fax)$/);
		await page
			.getByRole('row', { name: /^Office fax/ })
			.getByRole('button', { name: 'Office fax', exact: true })
			.click();
		const sheet = dialog(page, 'Edit Office fax');
		// A box with values there opens More by itself
		await expect(sheet.getByRole('textbox', { name: 'Fax number' })).toHaveValue('+493023125009');
		await sheet.getByRole('textbox', { name: 'Fax number' }).fill('');
		// The fax number falls back to the number whose faxes arrive here
		await expect(sheet.getByRole('textbox', { name: 'Fax number' })).toHaveAttribute(
			'placeholder',
			'+49 30 23125 000'
		);
		await expect(sheet.getByRole('textbox', { name: 'Station ID' })).toHaveAttribute(
			'placeholder',
			'+493023125000'
		);
		await expectNoAxeViolations(page);
		await sheet.getByRole('button', { name: 'Close' }).first().click();
	});

	test("department and team boxes come first, people's own boxes behind one row and by search", async ({
		page
	}) => {
		await open(page, '/supervisor/calls/faxes?tab=boxes', /^(Calls|Faxes|Fax)$/);
		const ben = page.getByRole('row', { name: /^Ben Schulz/ });
		const people = page.getByRole('button', { name: /^People's own boxes, \d+$/ });
		await expect(page.getByRole('row', { name: /^Office fax/ })).toBeVisible();
		await expect(ben).toHaveCount(0);
		await expect(people).toHaveAttribute('aria-expanded', 'false');
		await people.click();
		await expect(people).toHaveAttribute('aria-expanded', 'true');
		await expect(ben).toBeVisible();
		await people.click();
		await expect(ben).toHaveCount(0);
		// A person's name finds their box; the row hides while searching
		await page.getByRole('searchbox', { name: 'Search boxes' }).fill('ben sch');
		await expect(ben).toBeVisible();
		await expect(page.getByRole('row', { name: /^Office fax/ })).toHaveCount(0);
		await expect(people).toHaveCount(0);
		await expectNoAxeViolations(page);
	});

	test("a person's own box is marked and says why it cannot be deleted", async ({ page }) => {
		await open(page, '/supervisor/calls/faxes?tab=boxes', /^(Calls|Faxes|Fax)$/);
		await page.getByRole('searchbox', { name: 'Search boxes' }).fill('Ben Schulz');
		const row = page.getByRole('row', { name: /^Ben Schulz/ });
		await expect(row).toContainText('Their own');
		await row.getByRole('button', { name: 'Ben Schulz', exact: true }).click();
		const sheet = dialog(page, 'Edit Ben Schulz');
		await expect(sheet.getByText('Only its person. It is their own box.')).toBeVisible();
		await expect(sheet.getByRole('radiogroup')).toHaveCount(0);
		await expect(
			sheet.getByText('This box goes with its person, so it cannot be deleted or given to someone else.')
		).toBeVisible();
		await expect(sheet.getByRole('button', { name: 'Delete box…' })).toHaveCount(0);
		await expectNoAxeViolations(page);
	});

	test.describe('the fax settings', () => {
		// The first save may ask for the password again (step-up)
		test.use({ allowProblems: /http 403: PATCH .*\/api\/fax\/settings$|status of 403/ });

		test('the settings show what admins change and keep the rest under Advanced', async ({ page }) => {
			await open(page, '/settings?tab=fax', 'Settings');
			// On top: new numbers (on for a new server), keeping, the cover page
			await expect(page.getByLabel('New numbers take faxes')).toHaveValue('all');
			// The three costs of a number that listens (decision P104, #1547)
			const cost = page.locator('#fax-detect-new-numbers');
			await expect(cost).toContainText('The caller pays from the first second even when nobody picks up');
			await expect(cost).toContainText(
				'a forward on no answer or a mailbox at your provider for this number never starts'
			);
			await expect(cost).toContainText('a freephone number costs you every call');
			await expect(page.getByLabel('Keep faxes for days')).toBeVisible();
			// Advanced is closed, and says nothing while all is at its default
			await expect(page.getByLabel('Tries per fax')).toBeHidden();
			const advanced = page.locator('#fax-more > summary');
			await expect(advanced).not.toContainText('Changed');
			await expectNoAxeViolations(page);

			await openMore(page, 'Advanced');
			const attempts = page.getByLabel('Tries per fax');
			await expect(attempts).toHaveValue('3');
			await expect(page.getByLabel('Largest file in MB')).toHaveValue('20');
			await attempts.fill('4');
			const sent = nextRequest(page, 'PATCH', /^\/api\/fax\/settings$/);
			const saved = page.waitForResponse(
				(r) => r.request().method() === 'PATCH' && r.url().endsWith('/api/fax/settings') && r.ok()
			);
			await page.getByRole('button', { name: /^Save/ }).click();
			await stepUpIfAsked(page, saved);
			expect(bodyOf(await sent)).toEqual({ attempts: 4 });
			await page.reload();
			// The changed setting shows without opening Advanced
			await expect(page.locator('#fax-more > summary')).toContainText('Changed: Tries per fax');
			await expect(page.getByLabel('Tries per fax')).toBeHidden();
			await openMore(page, 'Advanced');
			await expect(page.getByLabel('Tries per fax')).toHaveValue('4');
		});

		test('which new numbers take faxes is one choice', async ({ page }) => {
			await open(page, '/settings?tab=fax', 'Settings');
			await page
				.getByLabel('New numbers take faxes')
				.selectOption({ label: "Only a person's direct number" });
			const sent = nextRequest(page, 'PATCH', /^\/api\/fax\/settings$/);
			const saved = page.waitForResponse(
				(r) => r.request().method() === 'PATCH' && r.url().endsWith('/api/fax/settings') && r.ok()
			);
			await page.getByRole('button', { name: /^Save/ }).click();
			await stepUpIfAsked(page, saved);
			expect(bodyOf(await sent)).toEqual({ detect_new_numbers: 'direct' });
			await page.reload();
			await expect(page.getByLabel('New numbers take faxes')).toHaveValue('direct');
		});

		test('forwarding goes to any address, only to listed domains, or nowhere, with its limits under Advanced', async ({
			page
		}) => {
			await open(page, '/settings?tab=fax', 'Settings');
			const forwarding = page.getByLabel('Forwarding by mail');
			await expect(forwarding).toHaveValue('any');
			// The list shows only for listed domains, and says what is wrong before Save
			await expect(page.getByLabel('Domains', { exact: true })).toBeHidden();
			await forwarding.selectOption({ label: 'Only to these domains' });
			const domains = page.getByLabel('Domains', { exact: true });
			await expect(page.getByText('Enter at least one domain.')).toBeVisible();
			await domains.fill('fernhill.example\nlocalhost');
			await expect(
				page.getByText('localhost is not a domain name. Enter it like example.com.')
			).toBeVisible();
			// The caller's forward test mails to this domain, so it keeps working
			await domains.fill('Fernhill.example\n@fernhill.example');
			await expect(page.getByText(/is not a domain name/)).toBeHidden();
			// The limits of forwarding are under Advanced
			await expect(page.getByLabel('Forwards per person and hour')).toBeHidden();
			await openMore(page, 'Advanced');
			await page.getByLabel('Addresses per forward').fill('3');

			const save = async (want: object) => {
				const sent = nextRequest(page, 'PATCH', /^\/api\/fax\/settings$/);
				const saved = page.waitForResponse(
					(r) => r.request().method() === 'PATCH' && r.url().endsWith('/api/fax/settings') && r.ok()
				);
				await page.getByRole('button', { name: /^Save/ }).click();
				await stepUpIfAsked(page, saved);
				expect(bodyOf(await sent)).toEqual(want);
			};
			await save({ forward: 'domains', forward_domains: ['fernhill.example'], forward_addresses: 3 });
			await page.reload();
			await expect(page.getByLabel('Forwarding by mail')).toHaveValue('domains');
			await expect(page.getByLabel('Domains', { exact: true })).toHaveValue('fernhill.example');
			await expect(page.locator('#fax-more > summary')).toContainText('Addresses per forward');

			// Back to any address with the default limit, as the other tests expect
			await page.getByLabel('Forwarding by mail').selectOption({ label: 'To any address' });
			await openMore(page, 'Advanced');
			await page.getByLabel('Addresses per forward').fill('5');
			await save({ forward: 'any', forward_addresses: 5 });
		});

		test('faxes are archived to a backup target', async ({ page }) => {
			await open(page, '/settings?tab=fax', 'Settings');
			const archive = page.locator('#fax-archive');
			const target = archive.getByLabel('Archive to');
			await expect(target).toHaveValue('');
			await expect(archive.getByLabel('Archive after (days)')).toBeHidden();
			await target.selectOption({ index: 1 });
			await archive.getByLabel('Archive after (days)').fill('7');
			await archive.getByRole('checkbox', { name: 'Keep the copies when faxes get too old' }).check();
			const save = async (off = false) => {
				const sent = nextRequest(page, 'PATCH', /^\/api\/fax\/settings$/);
				const saved = page.waitForResponse(
					(r) => r.request().method() === 'PATCH' && r.url().endsWith('/api/fax/settings') && r.ok()
				);
				await page.getByRole('button', { name: /^Save/ }).click();
				if (off) {
					// None is 7 days old, so the seeded faxes have no copy
					const question = dialog(page, 'Turn off the fax archive?');
					await expect(question).toContainText('no copy yet');
					await question.getByRole('button', { name: 'Turn off' }).click();
				}
				await stepUpIfAsked(page, saved);
				return bodyOf(await sent);
			};
			expect(await save()).toEqual({
				archive_target_id: expect.stringMatching(/^\d+$/),
				archive_after_days: 7,
				archive_keep: true
			});
			await page.reload();
			await expect(target).not.toHaveValue('');
			await expect(archive.getByLabel('Archive after (days)')).toHaveValue('7');
			await expectNoAxeViolations(page);
			// Back to no archive, as the other tests expect
			await target.selectOption('');
			expect(await save(true)).toEqual({ archive_target_id: '' });
			await expect(archive.getByLabel('Archive after (days)')).toBeHidden();
		});

		test('mail to fax saves its own settings and never shows the password', async ({ page }) => {
			await open(page, '/settings?tab=fax', 'Settings');
			await openMore(page, 'Mail to fax');
			await expect(page.locator('#fax-mail-group').getByRole('heading', { name: 'Mailbox' })).toBeVisible();
			await page.getByLabel('Address of the fax mailbox').fill('fax@fernhill.example.com');
			await page.getByLabel('IMAP server').fill('imap.fernhill.example.com');
			// The mail server on the same page has a user name and a password too
			const mailToFax = page.locator('#fax-mail-group');
			await mailToFax.getByLabel('User name', { exact: true }).fill('fax@fernhill.example.com');
			await mailToFax.getByLabel('Password', { exact: true }).fill('e2e-imap-password');
			await page.getByLabel('Trusted mail server').fill('mx.fernhill.example.com');
			const sent = nextRequest(page, 'PATCH', /^\/api\/fax\/mail-to-fax$/);
			const saved = page.waitForResponse(
				(r) => r.request().method() === 'PATCH' && r.url().endsWith('/api/fax/mail-to-fax') && r.ok()
			);
			await page.getByRole('button', { name: /^Save/ }).click();
			await stepUpIfAsked(page, saved);
			const answer = await saved;
			expect(bodyOf(await sent)).toEqual({
				address: 'fax@fernhill.example.com',
				host: 'imap.fernhill.example.com',
				username: 'fax@fernhill.example.com',
				password: 'e2e-imap-password',
				authserv_id: 'mx.fernhill.example.com'
			});
			expect(await answer.text()).not.toContain('e2e-imap-password');
			await page.reload();
			await openMore(page, 'Mail to fax');
			await expect(page.getByLabel('IMAP server')).toHaveValue('imap.fernhill.example.com');
			await expect(mailToFax.getByLabel('Password', { exact: true })).toHaveValue('');
			await expect(page.getByText('A password is stored. Type a new one to replace it.')).toBeVisible();
			await expectNoAxeViolations(page);
		});
	});
});

/**
 * The web caller's part of mail to fax stands here and not with the other tests
 * of the caller's faxes: it switches the server's one mailbox on, and the test
 * above saves that mailbox. Beside each other one of them found the other's values.
 */
test.describe('the fax part of Settings', () => {
	test.use({
		role: 'user',
		viewport: { width: 1440, height: 900 },
		permissions: ['clipboard-read', 'clipboard-write']
	});

	/** Mail to fax on or off, as the owner after confirming the password; the mailbox is the console test's */
	async function mailToFax(baseURL: string, on: boolean) {
		const owner = await signInApi(baseURL, 'e2e_owner', e2ePassword());
		const headers = { 'X-CSRF-Token': await csrfOf(owner.ctx) };
		await owner.ctx.post('/api/auth/step-up', { headers, data: { password: e2ePassword() } });
		const res = await owner.ctx.patch('/api/fax/mail-to-fax', {
			headers: { 'X-CSRF-Token': await csrfOf(owner.ctx) },
			data: on
				? {
						enabled: true,
						address: 'fax@fernhill.example.com',
						host: 'imap.fernhill.example.com',
						username: 'fax@fernhill.example.com',
						password: 'e2e-imap-password'
					}
				: { enabled: false }
		});
		expect(res.status(), await res.text()).toBe(200);
		await owner.ctx.dispose();
	}

	test('shows the own fax number, and no address while mail to fax is off', async ({ page }) => {
		await open(page, '/phone/settings', /Settings/);
		const part = page.locator('#fax');
		await expect(part.getByText('Your fax number')).toBeVisible();
		await expect(part.getByText('+49 30 23125 004')).toBeVisible();
		await expect(part.getByText('Send faxes by mail')).toHaveCount(0);
		await open(page, '/phone/fax', 'Fax');
		await page.getByRole('button', { name: 'Send fax' }).click();
		await expect(
			dialog(page, 'New fax').getByRole('link', { name: 'You can also send by mail' })
		).toHaveCount(0);
	});

	test('with mail to fax on: the address, Copy, and a new address that ends the old one', async ({
		page,
		baseURL
	}) => {
		await mailToFax(baseURL!, true);
		try {
			await open(page, '/phone/fax', 'Fax');
			await page.getByRole('button', { name: 'Send fax' }).click();
			await dialog(page, 'New fax').getByRole('link', { name: 'You can also send by mail' }).click();
			await expect(page).toHaveURL(/\/phone\/settings#fax$/);
			const part = page.locator('#fax');
			const address = part.locator('.address');
			await expect(address).toHaveText(/^fax\+<number>\+\w+@fernhill\.example\.com$/);
			const before = await address.textContent();
			await part.getByRole('button', { name: 'Copy' }).click();
			await expect(page.getByText('Copied to clipboard')).toBeVisible();
			expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(before);
			await expectNoAxeViolations(page);
			await part.getByRole('button', { name: 'Make a new address' }).click();
			await expect(page.getByText('The old address stops working at once.', { exact: false })).toBeVisible();
			await confirm(page, 'Make a new address?', 'Make a new address');
			await expect(page.getByText('Your new address works now. The old one no longer does.')).toBeVisible();
			await expect(address).not.toHaveText(before!);
		} finally {
			await mailToFax(baseURL!, false);
		}
	});
});
