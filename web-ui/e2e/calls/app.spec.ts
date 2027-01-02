import { expect, test, type Page } from '@playwright/test';
import { expectNoAxeViolations } from '../fixtures.ts';
import {
	asterisk,
	blockBrowser,
	BROWSER_TONE,
	browserHearsOnly,
	cutSockets,
	deviceState,
	emergencyCallBack,
	expectCallState,
	logConsole,
	newestCallId,
	phone,
	phoneDo,
	serveAdasProfile,
	shot,
	signIn,
	signOut,
	waitIdle,
	type PhoneCall
} from './harness.ts';

/**
 * The web caller app (/phone, design Quiet) in Chromium at 1280 px (the
 * three columns), driven through its buttons as a person uses it, against NeoPBX's Asterisk and call engine with phones of
 * the phone farm (Ben 202 on b1, Cleo 203 on c1). Ada (201) is the
 * browser. Audio is checked by frequency on both ends, as in calls.spec.ts.
 */

test.beforeEach(async ({ page }) => {
	logConsole(page);
	await waitIdle();
	await signIn(page);
});

test.afterEach(async () => {
	await waitIdle();
});

/** Opens the app and waits until its softphone is registered and Asterisk sees the device. */
async function openApp(page: Page, state = 'registered'): Promise<void> {
	await serveAdasProfile(page);
	// The first run's audio test is done in this browser
	await page.addInitScript(() => localStorage.setItem('neopbx_caller_first_run', 'done'));
	await page.goto('/phone');
	await expect(page.getByRole('combobox', { name: 'Name or number' })).toBeVisible();
	await expect
		.poll(
			() =>
				page.evaluate(() => {
					const w = window as unknown as { neopbxWebCaller?: { snapshot: { registration: string } } };
					return w.neopbxWebCaller?.snapshot.registration ?? 'none';
				}),
			{ timeout: 30_000, message: 'the app registers' }
		)
		.toBe(state);
	await expect
		.poll(() => deviceState('7001'), { timeout: 20_000, message: 'the web device is online' })
		.toBe('online');
}

/** Signs out from the sheet behind the person's name in the menu, and says yes to the question. */
async function signOutFromMenu(page: Page): Promise<void> {
	await page.locator('.np-menu .me').click();
	await page.locator('[data-sheet="me"]').getByRole('button', { name: 'Sign out' }).click();
	await page.getByRole('dialog').getByRole('button', { name: 'Sign out' }).click();
}

/** Dials a number in the field and presses Call; the phone answers; both hear each other. */
async function dialFromField(
	page: Page,
	number: string,
	device: string
): Promise<{ id: string; far: PhoneCall; farTone: number }> {
	const far = phone(device);
	const farTone = await far.tone();
	await page.getByRole('combobox', { name: 'Name or number' }).fill(number);
	await page.locator('.np-call-button').click();
	const id = await newestCallId(page);
	const incoming = await far.waitCall();
	expect(incoming.from).toBe('201');
	await incoming.do('answer');
	await expectCallState(page, id, 'active');
	await browserHearsOnly(page, id, farTone);
	await incoming.do('hears-only', { hz: BROWSER_TONE });
	return { id, far: incoming, farTone };
}

test('the app calls a phone from the field; mute, hold and Hang up work from the bar of the call', async ({
	page
}) => {
	await openApp(page);
	const { id, far, farTone } = await dialFromField(page, '202', 'b1');
	await expect(page.getByRole('timer', { name: 'Call duration' })).toBeVisible();
	await expectNoAxeViolations(page);

	const mute = page.getByRole('button', { name: 'Mute' });
	await mute.click();
	await expect(mute).toHaveAttribute('aria-pressed', 'true');
	await far.do('hears-silence');
	await mute.click();
	await far.do('hears-only', { hz: BROWSER_TONE });

	await page.getByRole('button', { name: 'Hold' }).click();
	await expectCallState(page, id, 'held');
	await far.do('hears-other');
	await page.getByRole('button', { name: 'Resume' }).click();
	await expectCallState(page, id, 'active');
	await browserHearsOnly(page, id, farTone);

	await page.getByRole('button', { name: 'Hang up' }).click();
	await far.do('wait-ended');
	await expect(page.locator('.np-call-button')).toBeVisible();
});

test('signing out during a call ends it on the phone too, not only in the browser (#1834)', async ({
	page
}) => {
	await openApp(page);
	const { far } = await dialFromField(page, '202', 'b1');
	await signOutFromMenu(page);
	// The BYE went out before the server closed the socket with the session:
	// the phone hangs up within the step's 20 s, not after Asterisk's 45 s
	// of no audio
	await far.do('wait-ended');
	await expect(page).toHaveURL(/\/login/);
});

// The tab with the call cannot hang up itself in these three: the server
// does, within the step's 20 s and not after Asterisk's 45 s of no audio
for (const [what, leave] of [
	[
		'signing out in a second tab',
		async (page: Page) => {
			const second = await page.context().newPage();
			await openApp(second, 'other_tab');
			await signOutFromMenu(second);
		}
	],
	// Ended through the API: no tab is told
	['a session the server ends', (page: Page) => signOut(page)],
	['closing the tab', (page: Page) => page.close()]
] as const)
	test(`${what} during a call ends it on the phone too (#1834)`, async ({ page }) => {
		await openApp(page);
		const { far } = await dialFromField(page, '202', 'b1');
		await leave(page);
		await far.do('wait-ended');
	});

// The server has the INVITE, the engine may not have the call yet
for (const [what, leave] of [
	['a session the server ends', (page: Page) => signOut(page)],
	['closing the tab', (page: Page) => page.close()]
] as const)
	test(`${what} just as a call goes out leaves no phone ringing (#2599)`, async ({ page }) => {
		const inviteOut = new Promise<void>((resolve) =>
			page.on('websocket', (ws) =>
				ws.on('framesent', (f) => {
					// The second INVITE, which answers Asterisk's challenge
					if (/^INVITE [^]*\r\n(Proxy-)?Authorization:/i.test(String(f.payload))) resolve();
				})
			)
		);
		await openApp(page);
		await page.getByRole('combobox', { name: 'Name or number' }).fill('202');
		await page.locator('.np-call-button').click();
		await inviteOut;
		await leave(page);
		// Ben's phone rings for 20 s when nobody ends the call; the server
		// gives a page that left 5 s to come back
		await expect
			.poll(() => asterisk('core show channels concise'), { timeout: 12_000, message: 'no call is left' })
			.not.toContain('PJSIP/');
		// The phone keeps the call it heard ringing for the next waitCall;
		// one cancelled before it rang left none
		await phone('b1')
			.waitCall()
			.catch(() => undefined);
	});

// The reloaded page cannot take the call back, but another device of the
// person can: the server leaves it to Asterisk's 45 s of no audio
test('a reload during a call does not hang it up (#1834)', async ({ page }) => {
	await openApp(page);
	const { far } = await dialFromField(page, '202', 'b1');
	await openApp(page);
	// Past the 5 s the server gives a page that said it leaves
	await page.waitForTimeout(8_000);
	expect(await asterisk('core show channels concise')).toContain('PJSIP/dev-7001-');
	await far.do('hangup');
});

test('an incoming call shows Answer and Decline; Answer takes it, the keypad sends keys', async ({
	page
}) => {
	await openApp(page);
	const ben = phone('b1');
	const benTone = await ben.tone();
	const out = await ben.dial('201');
	await expect(page.locator('.np-incoming')).toBeVisible();
	const answer = page.getByRole('button', { name: 'Answer' });
	await expect(answer).toBeFocused();
	await expect(page.getByRole('button', { name: 'Decline' })).toBeVisible();
	await out.do('wait-ringing');
	await page.keyboard.press('Enter');
	await out.do('wait-answered');
	const id = await newestCallId(page);
	await expectCallState(page, id, 'active');
	await browserHearsOnly(page, id, benTone);
	await out.do('hears-only', { hz: BROWSER_TONE });

	// The keypad of the call opens under its button and sends tones, the field above dials
	await page.getByRole('button', { name: 'Keypad' }).click();
	const pad = page.getByRole('dialog', { name: 'Keypad' }).getByRole('group', { name: 'Keys' });
	for (const key of ['1', '5', 'Hash']) await pad.getByRole('button', { name: key, exact: true }).click();
	await out.do('wait-dtmf', { keys: '15#' });
	await out.do('hangup');
	await expectCallState(page, id, 'ended');
});

test('a call to a number nobody has ends at once and says why', async ({ page }) => {
	await openApp(page);
	await page.getByRole('combobox', { name: 'Name or number' }).fill('2999');
	await page.locator('.np-call-button').click();
	// In place under the field, and still there after the short notices would have gone
	const why = page.locator('.np-top .line');
	await expect(why).toHaveText('This number does not exist.');
	await page.waitForTimeout(3500);
	await expect(why).toHaveText('This number does not exist.');
	await expect(page.locator('.np-call-button')).toBeVisible();
});

test('Decline refuses a ringing call', async ({ page }) => {
	await openApp(page);
	const out = await phone('b1').dial('201');
	await out.do('wait-ringing');
	await page.getByRole('button', { name: 'Decline' }).click();
	await out.do('wait-failed');
	await expect(page.getByRole('button', { name: 'Answer' })).toHaveCount(0);
});

test('a call that rings during another one is answered and the first waits on hold', async ({ page }) => {
	await openApp(page);
	const { id: first, far: ben } = await dialFromField(page, '202', 'b1');
	const cleo = phone('c1');
	const cleoTone = await cleo.tone();
	const out = await cleo.dial('201');
	const card = page.getByRole('group', { name: 'Second call' });
	await expect(card).toBeVisible();
	await out.do('wait-ringing');
	await card.getByRole('button', { name: 'Hold and answer' }).click();
	await out.do('wait-answered');
	const second = await newestCallId(page);
	await expectCallState(page, second, 'active');
	await expectCallState(page, first, 'held');
	await ben.do('hears-other');
	await browserHearsOnly(page, second, cleoTone);

	// Back to the first call: the second waits now
	await page.getByRole('button', { name: 'Swap', exact: true }).click();
	await expectCallState(page, first, 'active');
	await expectCallState(page, second, 'held');
	await out.do('hears-other');
	await ben.do('hears-only', { hz: BROWSER_TONE });
	await out.do('hangup');
	await ben.do('hangup');
	await expectCallState(page, first, 'ended');
});

test('Transfer now from the call screen hands the phone to another one', async ({ page }) => {
	await openApp(page);
	const { id, far, farTone } = await dialFromField(page, '202', 'b1');
	const cleo = phone('c1');
	const cleoTone = await cleo.tone();
	await page.getByRole('group', { name: 'Call controls' }).getByRole('button', { name: 'Transfer' }).click();
	const dialog = page.getByRole('dialog', { name: /^Transfer / });
	await dialog.getByRole('searchbox', { name: 'Find a colleague or type a number' }).fill('203');
	await dialog.getByRole('radio').filter({ hasText: '203' }).first().click();
	await dialog.getByRole('button', { name: 'Transfer now' }).click();
	const toCleo = await cleo.waitCall();
	await toCleo.do('answer');
	await expectCallState(page, id, 'ended');
	await far.do('hears-only', { hz: cleoTone });
	await toCleo.do('hears-only', { hz: farTone });
	await toCleo.do('hangup');
	await far.do('wait-ended');
});

// Without the call engine's link (NEOPBX_ASTERISK=off here) the app completes with a REFER with
// Replaces, which the engine joins to the consultation call (#403); with the link it uses POST
// /api/calls/{id}/transfer
test('Ask first calls the target while the first call waits, then Transfer connects them', async ({
	page
}) => {
	await openApp(page);
	const { id, far, farTone } = await dialFromField(page, '202', 'b1');
	const cleo = phone('c1');
	const cleoTone = await cleo.tone();
	await page.getByRole('group', { name: 'Call controls' }).getByRole('button', { name: 'Transfer' }).click();
	const dialog = page.getByRole('dialog', { name: /^Transfer / });
	await dialog.getByRole('searchbox', { name: 'Find a colleague or type a number' }).fill('203');
	await dialog.getByRole('radio').filter({ hasText: '203' }).first().click();
	await dialog.getByRole('button', { name: 'Ask first' }).click();
	const toCleo = await cleo.waitCall();
	await toCleo.do('answer');
	const consult = await newestCallId(page);
	await expectCallState(page, consult, 'active');
	await expectCallState(page, id, 'held');
	await far.do('hears-other');
	await browserHearsOnly(page, consult, cleoTone);
	await page.locator('.np-call-row').getByRole('button', { name: 'Transfer' }).click();
	await far.do('hears-only', { hz: cleoTone });
	await toCleo.do('hears-only', { hz: farTone });
	await expectCallState(page, id, 'ended');
	await toCleo.do('hangup');
	await far.do('wait-ended');
});

test('the call screen shows the connection only when it goes bad, and how long a call has been reconnecting', async ({
	page
}) => {
	await openApp(page);
	const { id, far, farTone } = await dialFromField(page, '202', 'b1');
	// A good call shows its timer and nothing about the connection
	const bars = page.locator('.np-callbar .np-bars');
	const timer = page.getByRole('timer', { name: 'Call duration' });
	await expect(timer).toBeVisible();
	await expect(bars).toHaveCount(0);
	await shot(page, 'phone-call-good');

	// The far end's audio drops in bursts: the connection turns weak
	await far.do('loss-start');
	await expect(page.getByRole('img', { name: 'Weak connection' })).toBeVisible({ timeout: 15_000 });
	await expect(page.getByText('Weak connection: your network is losing audio')).toBeVisible();
	await shot(page, 'phone-call-poor');
	await far.do('loss-stop');
	await expect(bars).toHaveCount(0, { timeout: 15_000 });

	expect(await cutSockets(8)).toBe(1);
	const recovering = page.getByText(/^Reconnecting, \d+ s$/);
	await expect(recovering).toBeVisible();
	await expect(timer).toHaveCount(0);
	await expect(page.getByRole('button', { name: 'Mute' })).toBeDisabled();
	await expect(page.getByRole('button', { name: 'Hang up' })).toBeEnabled();
	await expectNoAxeViolations(page);
	await shot(page, 'phone-call-recovering');

	await expect(recovering).toHaveCount(0, { timeout: 20_000 });
	await expectCallState(page, id, 'active');
	await expect(timer).toBeVisible({ timeout: 10_000 });
	await expect(bars).toHaveCount(0);
	await browserHearsOnly(page, id, farTone);
	await far.do('hangup');
	await expectCallState(page, id, 'ended');
});

// P84 (#1883): with the microphone blocked an emergency call goes out
// anyway; the call screen says the emergency service can't hear you, and
// its one button turns the microphone on during the call.
test('an emergency call goes out with the microphone blocked and the call screen turns it on', async ({
	page
}) => {
	await page.addInitScript(() => {
		const w = window as unknown as { micAllowed: boolean };
		w.micAllowed = false;
		const md = navigator.mediaDevices;
		const open = md.getUserMedia.bind(md);
		md.getUserMedia = (c) =>
			w.micAllowed ? open(c) : Promise.reject(new DOMException('blocked', 'NotAllowedError'));
	});
	await openApp(page);
	const operator = phone('operator');
	await page.getByRole('combobox', { name: 'Name or number' }).fill('112');
	await page.locator('.np-call-button').click();
	const id = await newestCallId(page);
	const incoming = await operator.waitCall();
	await incoming.do('answer');
	await expectCallState(page, id, 'active');
	await incoming.do('hears-silence');
	const note = page.locator('.mic-off');
	await expect(note).toHaveText("The microphone is off: the emergency service can't hear you.");
	await shot(page, 'emergency-microphone-off');
	await page.evaluate(() => ((window as unknown as { micAllowed: boolean }).micAllowed = true));
	await page.getByRole('button', { name: 'Turn on microphone' }).click();
	await incoming.do('hears-only', { hz: BROWSER_TONE });
	// The region stays in the page, empty, and the action goes
	await expect(note).toHaveText('');
	await expect(page.getByRole('button', { name: 'Turn on microphone' })).toHaveCount(0);
	await incoming.do('hangup');
	await expectCallState(page, id, 'ended');
});

// A call without the microphone goes nowhere: what to do lies over the page,
// and what was typed there is still there after it.
test('a call that fails for want of the microphone leaves a contact that is being filled in alone', async ({
	page
}) => {
	await page.addInitScript(() => {
		const w = window as unknown as { micAllowed: boolean };
		w.micAllowed = false;
		const md = navigator.mediaDevices;
		const open = md.getUserMedia.bind(md);
		md.getUserMedia = (c) =>
			w.micAllowed ? open(c) : Promise.reject(new DOMException('blocked', 'NotAllowedError'));
	});
	await openApp(page);
	await page.getByRole('navigation', { name: 'Sections' }).getByRole('link', { name: 'People' }).click();
	await page.getByRole('link', { name: 'Contacts' }).click();
	await page.getByRole('button', { name: 'New contact' }).click();
	const first = page.getByRole('textbox', { name: 'First name' });
	await first.fill('Ella');
	await page.getByRole('combobox', { name: 'Name or number' }).fill('202');
	await page.locator('.np-call-button').click();
	const again = page.getByRole('button', { name: 'Ask again' });
	await expect(again).toBeVisible();
	// Back and Escape lead to the page behind without asking the browser
	await page.getByRole('button', { name: 'Back', exact: true }).click();
	await expect(again).toHaveCount(0);
	await expect(first).toHaveValue('Ella');
	await page.getByRole('combobox', { name: 'Name or number' }).fill('202');
	await page.locator('.np-call-button').click();
	await expect(again).toBeVisible();
	await page.keyboard.press('Escape');
	await expect(again).toHaveCount(0);
	await page.getByRole('combobox', { name: 'Name or number' }).fill('202');
	await page.locator('.np-call-button').click();
	await expect(again).toBeVisible();
	await page.evaluate(() => ((window as unknown as { micAllowed: boolean }).micAllowed = true));
	await again.click();
	await expect(again).toHaveCount(0);
	await expect(first).toHaveValue('Ella');
});

// #2598: the person signs out during an emergency call. The session ends at
// once, the call goes on alone on the page, and its hang-up still arrives.
test('an emergency call outlives the sign-out: only the call with Mute and Hang up is left, then the sign-in', async ({
	page
}) => {
	await openApp(page);
	const operator = phone('operator');
	const operatorTone = await operator.tone();
	await page.getByRole('combobox', { name: 'Name or number' }).fill('112');
	await page.locator('.np-call-button').click();
	const id = await newestCallId(page);
	const incoming = await operator.waitCall();
	await incoming.do('answer');
	await expectCallState(page, id, 'active');

	await signOutFromMenu(page);
	const only = page.getByTestId('emergency-only');
	await expect(only).toBeVisible();
	await expect(page.getByRole('button')).toHaveCount(2);
	await expect(page.getByRole('link')).toHaveCount(0);
	const signedIn = () => page.evaluate(async () => (await fetch('/api/auth/verify')).status);
	// Signed out on the server at once, in this tab and in every other
	expect(await signedIn()).toBe(401);
	const second = await page.context().newPage();
	await second.goto('/phone');
	await expect(second).toHaveURL(/\/login/);
	await second.close();
	// The connection drops, as from Wi-Fi to mobile data: the call comes back
	expect(await cutSockets(2)).toBe(1);
	await expectCallState(page, id, 'recovering');
	await expectCallState(page, id, 'active');
	await browserHearsOnly(page, id, operatorTone);
	await incoming.do('hears-only', { hz: BROWSER_TONE });
	await expectNoAxeViolations(page);
	await shot(page, 'emergency-session-over');

	const mute = page.getByRole('button', { name: 'Mute' });
	await mute.click();
	await incoming.do('hears-silence');
	await mute.click();
	await incoming.do('hears-only', { hz: BROWSER_TONE });
	await page.getByRole('button', { name: 'Hang up' }).click();
	await incoming.do('wait-ended');
	await expect(page).toHaveURL(/\/login/, { timeout: 20_000 });
	expect(await signedIn()).toBe(401);
});

test('an emergency call outlives a session that ends elsewhere, and its hang-up still arrives (#2598)', async ({
	page
}) => {
	await openApp(page);
	const operator = phone('operator');
	const operatorTone = await operator.tone();
	await page.getByRole('combobox', { name: 'Name or number' }).fill('112');
	await page.locator('.np-call-button').click();
	const id = await newestCallId(page);
	const incoming = await operator.waitCall();
	await incoming.do('answer');
	await expectCallState(page, id, 'active');
	await signOut(page);
	await page.evaluate(() =>
		new BroadcastChannel('neopbx-console-session').postMessage({
			type: 'expired',
			code: 'session_signed_out'
		})
	);
	await expect(page.getByTestId('emergency-only')).toBeVisible();
	// Longer than several checks of the socket
	await page.waitForTimeout(3000);
	await expectCallState(page, id, 'active');
	await browserHearsOnly(page, id, operatorTone);
	await incoming.do('hears-only', { hz: BROWSER_TONE });
	await page.getByRole('button', { name: 'Hang up' }).click();
	await incoming.do('wait-ended');
	await expect(page).toHaveURL(/\/login/, { timeout: 20_000 });
});

// #3205: at an address an admin blocked, a person who is signed in still opens
// the web caller and reaches the emergency service, and nobody else.
test('112 goes out from an address an admin blocked, and no other call', async ({ page }) => {
	await blockBrowser(true);
	try {
		await openApp(page);
		await page.getByRole('combobox', { name: 'Name or number' }).fill('202');
		await page.locator('.np-call-button').click();
		await expectCallState(page, await newestCallId(page), 'ended');
		await page.reload();
		await openApp(page);
		const operator = phone('operator');
		const tone = await operator.tone();
		await page.getByRole('combobox', { name: 'Name or number' }).fill('112');
		await page.locator('.np-call-button').click();
		const id = await newestCallId(page);
		const incoming = await operator.waitCall();
		await incoming.do('answer');
		await expectCallState(page, id, 'active');
		await browserHearsOnly(page, id, tone);
		await incoming.do('hears-only', { hz: BROWSER_TONE });
		await shot(page, 'emergency-blocked-address');
		await incoming.do('hangup');
		await expectCallState(page, id, 'ended');
	} finally {
		await blockBrowser(false);
	}
});

// The emergency service calls back there, and signing out leaves that call on
// the page: the server ends no session at a blocked address, so the person
// stays signed in and talks on.
test('at a blocked address the call back rings, and signing out leaves it with audio both ways', async ({
	page
}) => {
	await blockBrowser(true);
	try {
		await openApp(page);
		const operator = phone('operator');
		await page.getByRole('combobox', { name: 'Name or number' }).fill('112');
		await page.locator('.np-call-button').click();
		const id = await newestCallId(page);
		const incoming = await operator.waitCall();
		await incoming.do('answer');
		await expectCallState(page, id, 'active');
		await incoming.do('hangup');
		await expectCallState(page, id, 'ended');

		const serviceTone = await emergencyCallBack();
		await expect.poll(() => newestCallId(page), { timeout: 20_000 }).not.toBe(id);
		const back = await newestCallId(page);
		await expectCallState(page, back, 'ringing_in');
		await phoneDo(page, 'answer', back);
		await expectCallState(page, back, 'active');
		await browserHearsOnly(page, back, serviceTone);

		const refused = page.waitForResponse((r) => r.url().endsWith('/api/auth/logout'));
		await signOutFromMenu(page);
		expect((await refused).status()).toBe(403);
		// Longer than several checks of the socket
		await page.waitForTimeout(3000);
		await expectCallState(page, back, 'active');
		await browserHearsOnly(page, back, serviceTone);
		await phoneDo(page, 'hangup', back);
		await expectCallState(page, back, 'ended');
	} finally {
		await blockBrowser(false);
	}
});

// Nobody is connected with the emergency service by a transfer: on a call
// with Ben, 112 is asked first from the Transfer sheet; Ben's row then has
// Resume and Hang up, no Transfer, and nothing else calls or hands on while it is up.
test('the emergency service asked first from the Transfer sheet is handed to nobody', async ({ page }) => {
	await openApp(page);
	const { id } = await dialFromField(page, '202', 'b1');
	const operator = phone('operator');
	await page.getByRole('group', { name: 'Call controls' }).getByRole('button', { name: 'Transfer' }).click();
	const sheet = page.getByRole('dialog', { name: /^Transfer / });
	await sheet.getByRole('searchbox').fill('112');
	await sheet.getByRole('radio').first().click();
	await sheet.getByRole('button', { name: 'Ask first' }).click();
	const incoming = await operator.waitCall();
	await incoming.do('answer');
	const waits = page.locator('.np-call-row');
	await expect(waits.getByRole('button', { name: 'Resume' })).toBeVisible();
	await expect.poll(() => newestCallId(page)).not.toBe(id);
	const help = await newestCallId(page);
	await expectCallState(page, help, 'active');
	await expect(page.getByRole('button', { name: /^Transfer/ })).toHaveCount(0);
	await expect(page.getByRole('button', { name: 'Hold', exact: true })).toBeVisible();
	await phoneDo(page, 'hangup', help);
	await expectCallState(page, help, 'ended');
	await phoneDo(page, 'hangup', id);
	await expectCallState(page, id, 'ended');
});

// #1904: no call leaves without the connection. An emergency number on the
// dial pad while the web caller reconnects says to use another phone at
// once, and the dial pad says when calls go out again.
test('112 on the dial pad while the connection is down says to use another phone, then that calls go out again', async ({
	page
}) => {
	await openApp(page);
	expect(await cutSockets(6)).toBe(1);
	await expect
		.poll(() =>
			page.evaluate(
				() =>
					(window as unknown as { neopbxWebCaller: { snapshot: { registration: string } } }).neopbxWebCaller
						.snapshot.registration
			)
		)
		.toMatch(/reconnecting|failed/);
	await page.getByRole('combobox', { name: 'Name or number' }).fill('112');
	const line = page.getByRole('alert');
	await expect(line).toHaveText(
		"This phone can't call the emergency services right now. Use another phone, such as a mobile."
	);
	await expectNoAxeViolations(page);
	await shot(page, 'phone-emergency-down');
	// The web caller connects again within its backoff after the cut
	await expect(line).toHaveCount(0, { timeout: 60_000 });
	await expect(page.getByText('Calls go out again.')).toBeVisible();
});

test("a page's stylesheet fails while a call is up: the page says the connection dropped and the call stays up (#1908)", async ({
	page
}) => {
	const loaded = new Set<string>();
	page.on('requestfinished', (r) => loaded.add(new URL(r.url()).pathname));
	let loads = 0;
	page.on('load', () => loads++);
	await openApp(page);
	const { id, far, farTone } = await dialFromField(page, '202', 'b1');
	const before = loads;

	// The next page's own stylesheet fails once, as when the network changes
	let failed = 0;
	await page.route(
		(url) => /^\/_ui\/immutable\/assets\/.+\.css$/.test(url.pathname) && !loaded.has(url.pathname),
		(route) => (failed++ < 1 ? route.abort('failed') : route.fallback())
	);
	// A link inside the app: SvelteKit moves there without a page load
	await page.evaluate(() => {
		const a = document.createElement('a');
		a.href = '/phone/settings';
		a.textContent = 'next';
		document.body.append(a);
		a.click();
	});
	const dropped = page.getByRole('heading', { name: 'The connection dropped while the page loaded' });
	await expect(dropped).toBeVisible({ timeout: 15_000 });
	expect(failed, 'the settings page has a stylesheet of its own').toBeGreaterThan(0);
	expect(loads, 'the page did not load again by itself').toBe(before);
	await expectCallState(page, id, 'active');
	await browserHearsOnly(page, id, farTone);
	await far.do('hears-only', { hz: BROWSER_TONE });

	// Try again moves inside the app: the page comes up, the call stays
	await page.getByRole('button', { name: 'Try again' }).click();
	await expect(dropped).toHaveCount(0);
	await expect(page).toHaveURL(/\/phone\/settings$/);
	expect(loads, 'Try again did not load the page').toBe(before);
	await expectCallState(page, id, 'active');
	await browserHearsOnly(page, id, farTone);

	await far.do('hangup');
	await expectCallState(page, id, 'ended');
});
