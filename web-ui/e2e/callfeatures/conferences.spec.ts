/**
 * Conference rooms against a seeded server (.github/test-stack/up.sh):
 * the seeded rooms and a room's page, a room added with a PIN and deleted
 * again, a simple PIN refused before it is sent, and the live list with
 * who speaks and the moderator's actions. The test stack runs without
 * Asterisk, so the live list here comes from a canned answer, and the
 * server refuses a moderator's action with its reason; the Go call tests
 * (calls/parkconf_test.go) run rooms through Asterisk.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test callfeatures
 */
import type { Page } from '@playwright/test';
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { bodyOf, confirm, dialog, nextRequest, open } from '../people/actions.ts';
import { ownerApi, read, roomId, said } from './actions.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
test.describe.configure({ mode: 'serial' });

/** A room an earlier, broken run left behind would refuse the number */
test.beforeAll(async ({ baseURL }) => {
	const page = await read<{ items: { id: string; number: string }[] }>(
		baseURL!,
		'/api/conference-rooms?limit=100'
	);
	const s = await ownerApi(baseURL!);
	for (const room of page.items.filter((x) => x.number === '890'))
		await s.ctx.delete(`/api/conference-rooms/${room.id}`, { headers: { 'X-CSRF-Token': s.csrf } });
});

/** Two people in the room: Mira speaks as a moderator, a caller from outside listens muted */
function people(
	roomId: string,
	over: { muted?: boolean; locked?: boolean; calling?: unknown[]; recording?: Record<string, unknown> } = {}
) {
	const now = Date.now();
	return {
		room_id: roomId,
		locked: over.locked ?? false,
		started_at: new Date(now - 120_000).toISOString(),
		can_moderate: true,
		calling: over.calling ?? [],
		recording: {
			recording: false,
			announcing: false,
			may_start: false,
			may_stop: false,
			halted: false,
			left_out: [],
			cut: null,
			...over.recording
		},
		participants: [
			{
				call_id: 'e2e-caller',
				name: '',
				number: '+493023125992',
				extension_id: '',
				extension: '',
				role: 'participant',
				muted: over.muted ?? false,
				talking: false,
				joined_at: new Date(now - 60_000).toISOString()
			},
			{
				call_id: 'e2e-mira',
				name: 'Mira Novak',
				number: '300',
				extension_id: '1',
				extension: '300',
				role: 'moderator',
				muted: false,
				talking: true,
				joined_at: new Date(now - 120_000).toISOString()
			}
		]
	};
}

async function cannedPeople(page: Page, id: string, answer = people(id)) {
	await page.route(new RegExp(`/api/conference-rooms/${id}/participants$`), (route) =>
		route.request().method() === 'GET'
			? route.fulfill({ json: { success: true, data: answer } })
			: route.fallback()
	);
}

test('lists the seeded rooms, opens one with its settings, and axe finds nothing', async ({ page }) => {
	await open(page, '/admin/devices/conferences', /^(Devices|Conference rooms)$/);
	await expect(page.locator('main tbody tr:not(.spacer)')).toHaveCount(3);
	const weekly = page.getByRole('row', { name: /Weekly team call/ });
	await expect(weekly).toContainText('850');
	await expect(weekly).toContainText('Asks for a PIN');
	await expect(weekly).toContainText('Nobody');
	await expectNoAxeViolations(page);

	await weekly.click();
	await expect(page.getByRole('heading', { level: 1, name: 'Weekly team call' })).toBeVisible();
	await expect(said(page, 'Nobody is in the room. People join by dialling 850.')).toBeVisible();
	const settings = page.getByRole('region', { name: 'Settings' });
	await expect(settings).toContainText('Participant and moderator PIN');
	await expect(settings).toContainText('Always open');
	await expectNoAxeViolations(page);
});

test('adds a room with a PIN, refuses a simple one first, and deletes the room', async ({ page }) => {
	await open(page, '/admin/devices/conferences', /^(Devices|Conference rooms)$/);
	await page.getByRole('button', { name: 'Add room' }).click();
	const sheet = dialog(page, 'Add a conference room');
	await sheet.getByRole('textbox', { name: /^Number/ }).fill('890');
	await sheet.getByRole('textbox', { name: /^Name/ }).fill('E2E review');
	await sheet.getByLabel(/^Participant PIN/).fill('1234');
	let sent = false;
	const watch = (r: { method(): string; url(): string }) => {
		if (r.method() === 'POST' && r.url().endsWith('/api/conference-rooms')) sent = true;
	};
	page.on('request', watch);
	await sheet.getByRole('button', { name: 'Add room' }).click();
	await expect(sheet.getByText(/This PIN is too simple/)).toBeVisible();
	expect(sent).toBe(false);
	page.off('request', watch);

	await sheet.getByLabel(/^Participant PIN/).fill('582946');
	await sheet.getByRole('checkbox', { name: 'Participants join muted' }).check();
	await sheet.getByRole('checkbox', { name: 'Pass keys on to the others' }).check();
	const added = nextRequest(page, 'POST', /^\/api\/conference-rooms$/);
	await sheet.getByRole('button', { name: 'Add room' }).click();
	expect(bodyOf(await added)).toMatchObject({
		number: '890',
		name: 'E2E review',
		participant_pin: '582946',
		mute_on_join: true,
		dtmf_passthrough: true
	});
	await expect(page.getByRole('heading', { level: 1, name: 'E2E review' })).toBeVisible();
	await expect(page.getByRole('region', { name: 'Settings' })).toContainText('Participant PIN');

	await page.getByRole('button', { name: 'Delete room…' }).click();
	await confirm(page, 'Delete the room?', 'Delete room');
	await expect(said(page, 'E2E review was deleted.')).toBeVisible();
	await expect(page.getByRole('heading', { level: 1, name: /^(Devices|Conference rooms)$/ })).toBeVisible();
	await expect(page.getByRole('row', { name: /E2E review/ })).toHaveCount(0);
});

test('shows who is in the room, moderators first, and who speaks', async ({ page, baseURL }) => {
	const id = await roomId(baseURL!, '850');
	await cannedPeople(page, id, people(id, { muted: true, locked: true }));
	await open(page, `/conference-rooms/${id}`, 'Weekly team call');
	const list = page.getByRole('table', { name: 'In the room now' });
	await expect(said(page, '2 people')).toBeVisible();
	await expect(page.getByText('Locked', { exact: true })).toBeVisible();
	const rows = list.getByRole('row');
	await expect(rows.nth(1)).toContainText('Mira Novak');
	await expect(rows.nth(1)).toContainText('Moderator');
	await expect(rows.nth(1)).toContainText('Speaking');
	await expect(rows.nth(2)).toContainText('+49 30 23125 992');
	await expect(rows.nth(2)).toContainText('Muted');
	await expect(page.getByRole('button', { name: 'Unlock' })).toBeVisible();
	await expectNoAxeViolations(page);
});

test('mutes a person and says so', async ({ page, baseURL }) => {
	const id = await roomId(baseURL!, '850');
	await cannedPeople(page, id);
	await page.route(new RegExp(`/api/conference-rooms/${id}/participants/e2e-caller$`), (route) =>
		route.fulfill({ json: { success: true, data: people(id, { muted: true }) } })
	);
	await open(page, `/conference-rooms/${id}`, 'Weekly team call');
	await page.getByRole('button', { name: 'Actions for +493023125992' }).click();
	const muted = nextRequest(
		page,
		'PATCH',
		new RegExp(`^/api/conference-rooms/${id}/participants/e2e-caller$`)
	);
	await page.getByRole('menuitem', { name: 'Mute', exact: true }).click();
	expect(bodyOf(await muted)).toEqual({ muted: true });
	await expect(said(page, '+493023125992 is muted.')).toBeVisible();
});

test('shows who was called and is not there, calls them again and calls a number in', async ({
	page,
	baseURL
}) => {
	const id = await roomId(baseURL!, '850');
	const called = (call_id: string, name: string, state: string) => ({
		call_id,
		name,
		number: '+493023125990',
		extension_id: '',
		role: 'participant',
		state
	});
	await cannedPeople(
		page,
		id,
		people(id, {
			calling: [called('e2e-dana', 'Dana Winter', 'busy'), called('e2e-emil', 'Emil Kraus', 'ringing')]
		})
	);
	await page.route(new RegExp(`/api/conference-rooms/${id}/participants$`), (route) =>
		route.request().method() === 'POST'
			? route.fulfill({ json: { success: true, data: { call_id: 'e2e-new' } } })
			: route.fallback()
	);
	await open(page, `/conference-rooms/${id}`, 'Weekly team call');
	const list = page.getByRole('table', { name: 'In the room now' });
	const dana = list.getByRole('row', { name: /Dana Winter/ });
	await expect(dana).toContainText('Busy');
	await expect(list.getByRole('row', { name: /Emil Kraus/ })).toContainText('Ringing');
	await expect(list.getByRole('button', { name: 'Stop calling' })).toBeVisible();
	// They are not counted as in the room
	await expect(said(page, '2 people')).toBeVisible();
	await expectNoAxeViolations(page);

	const invited = () => nextRequest(page, 'POST', new RegExp(`^/api/conference-rooms/${id}/participants$`));
	const again = invited();
	await dana.getByRole('button', { name: 'Call again' }).click();
	expect(bodyOf(await again)).toEqual({ number: '+493023125990', name: 'Dana Winter', role: 'participant' });
	await expect(said(page, 'Dana Winter is being called into the room.')).toBeVisible();

	await page.getByRole('button', { name: 'Call someone in' }).click();
	const box = dialog(page, 'Call someone into the room');
	await box.getByLabel(/^Or a phone number/).fill('030 23125991');
	await box.getByLabel('Name shown in the room').fill('Frida');
	await expect(box.getByLabel('Who', { exact: true })).toBeDisabled();
	const number = invited();
	await box.getByRole('button', { name: 'Call', exact: true }).click();
	expect(bodyOf(await number)).toEqual({ number: '030 23125991', name: 'Frida', role: 'participant' });
});

test('says why nobody was called when the room opened', async ({ page, baseURL }) => {
	const id = await roomId(baseURL!, '850');
	await page.route(new RegExp(`/api/conference-rooms/${id}$`), async (route) => {
		const answer = await route.fetch();
		const body = await answer.json();
		body.data.call_out_problem = 'permission';
		await route.fulfill({ response: answer, json: body });
	});
	await open(page, `/conference-rooms/${id}`, 'Weekly team call');
	await expect(page.getByText(/^Nobody was called when the room opened/)).toBeVisible();
	await expectNoAxeViolations(page);
});

test('starts and stops a recording where the rule allows it', async ({ page, baseURL }) => {
	const id = await roomId(baseURL!, '850');
	await cannedPeople(page, id, people(id, { recording: { may_start: true } }));
	await page.route(new RegExp(`/api/conference-rooms/${id}/recording$`), (route) => {
		const start = (route.request().postDataJSON() as { action: string }).action === 'start';
		return route.fulfill({
			json: {
				success: true,
				data: people(id, { recording: start ? { recording: true, may_stop: true } : { may_start: true } })
			}
		});
	});
	await open(page, `/conference-rooms/${id}`, 'Weekly team call');
	const sent = () => nextRequest(page, 'POST', new RegExp(`^/api/conference-rooms/${id}/recording$`));
	const started = sent();
	await page.getByRole('button', { name: 'Record', exact: true }).click();
	expect(bodyOf(await started)).toEqual({ action: 'start' });
	await expect(page.getByText('Recording', { exact: true })).toBeVisible();
	await expectNoAxeViolations(page);
	const stopped = sent();
	await page.getByRole('button', { name: 'Stop recording' }).click();
	expect(bodyOf(await stopped)).toEqual({ action: 'stop' });
	await expect(said(page, 'The recording has stopped.')).toBeVisible();
});

test('says why and where a recording ended, and records again', async ({ page, baseURL }) => {
	const id = await roomId(baseURL!, '850');
	const cut = {
		reason: 'halted',
		from: '2026-12-23T09:30:01.000Z',
		to: '2026-12-23T09:31:05.000Z',
		left_out: true
	};
	await cannedPeople(page, id, people(id, { recording: { halted: true, may_start: true, cut } }));
	await page.route(new RegExp(`/api/conference-rooms/${id}/recording$`), (route) =>
		route.fulfill({ json: { success: true, data: people(id, { recording: { announcing: true, cut } }) } })
	);
	await open(page, `/conference-rooms/${id}`, 'Weekly team call');
	await expect(page.getByText('Recording ended: the announcement was missed too often')).toBeVisible();
	await expect(page.getByText(/^Cut from .*30:01.* to .*31:05/)).toBeVisible();
	await expectNoAxeViolations(page);
	const again = nextRequest(page, 'POST', new RegExp(`^/api/conference-rooms/${id}/recording$`));
	await page.getByRole('button', { name: 'Allow recording again' }).click();
	expect(bodyOf(await again)).toEqual({ action: 'start' });
});

test('names who is left out of the recording', async ({ page, baseURL }) => {
	const id = await roomId(baseURL!, '850');
	await cannedPeople(page, id, people(id, { recording: { recording: true, left_out: ['e2e-caller'] } }));
	await open(page, `/conference-rooms/${id}`, 'Weekly team call');
	await expect(page.getByText(/^Not recorded after missing the announcement twice: .*992/)).toBeVisible();
	await expectNoAxeViolations(page);
});

test('sets who a room calls when it opens', async ({ page, baseURL }) => {
	await open(page, '/admin/devices/conferences', /^(Devices|Conference rooms)$/);
	await page.getByRole('button', { name: 'Add room' }).click();
	const sheet = dialog(page, 'Add a conference room');
	await sheet.getByRole('textbox', { name: /^Number/ }).fill('890');
	await sheet.getByRole('textbox', { name: /^Name/ }).fill('E2E review');
	await expect(sheet.getByText('Call people when it opens')).toHaveCount(0);
	await sheet.getByLabel('Opens').fill('2031-01-15T09:00');
	await sheet.getByRole('button', { name: 'Add person' }).click();
	const first = sheet.getByRole('group', { name: 'Call people when it opens 1' });
	await first.getByLabel('Number').fill('+49 30 23125990');
	await first.getByLabel('Name shown in the room').fill('Dana Winter');
	await expectNoAxeViolations(page);
	const added = nextRequest(page, 'POST', /^\/api\/conference-rooms$/);
	await sheet.getByRole('button', { name: 'Add room' }).click();
	expect(bodyOf(await added)).toMatchObject({
		call_list: [{ extension_id: '', number: '+49 30 23125990', name: 'Dana Winter', role: 'participant' }]
	});
	await expect(page.getByRole('heading', { level: 1, name: 'E2E review' })).toBeVisible();
	await expect(page.getByRole('region', { name: 'Settings' })).toContainText('Dana Winter');
	const s = await ownerApi(baseURL!);
	const id = await roomId(baseURL!, '890');
	await s.ctx.delete(`/api/conference-rooms/${id}`, { headers: { 'X-CSRF-Token': s.csrf } });
});

test.describe('without Asterisk', () => {
	test.use({ allowProblems: /http 409: POST .*\/api\/conference-rooms\/\d+\/(mute|lock|end)|status of 409/ });

	test('mute everyone and end are refused with the reason', async ({ page, baseURL }) => {
		const id = await roomId(baseURL!, '850');
		await cannedPeople(page, id);
		await open(page, `/conference-rooms/${id}`, 'Weekly team call');
		const all = nextRequest(page, 'POST', new RegExp(`^/api/conference-rooms/${id}/mute$`));
		await page.getByRole('button', { name: 'Mute everyone', exact: true }).click();
		expect(bodyOf(await all)).toEqual({ muted: true });
		await expect(said(page, 'This server runs without Asterisk.')).toBeVisible();

		await page.getByRole('button', { name: 'End conference…' }).click();
		const ended = nextRequest(page, 'POST', new RegExp(`^/api/conference-rooms/${id}/end$`));
		await confirm(page, 'End the conference?', 'End conference');
		await ended;
		await expect(said(page, 'This server runs without Asterisk.')).toBeVisible();
	});
});

test.describe('as a person without conference permissions', () => {
	test.use({ role: 'user' });

	test('finds no conference rooms page', async ({ page }) => {
		await open(page, '/conference-rooms', "You don't have access to this page");
	});
});
