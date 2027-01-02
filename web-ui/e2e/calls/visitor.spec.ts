import { expect, test, type Page } from '@playwright/test';
import {
	BROWSER_TONE,
	browserHearsOnly,
	browserHearsOther,
	logConsole,
	outsideCalls,
	phone,
	shot,
	waitIdle,
	type PhoneCall
} from './harness.ts';

/**
 * A visitor of a website calls through its live chat widget (#615,
 * docs/live-chat.md "Calls from the browser"): the widget's own scripts on
 * a page of another origin, the guest socket, NeoPBX's Asterisk and call
 * engine, and the agents' phones. The website's pages and what each one's
 * widget calls are in neopbx-server/calls/browsercalls/visitor_test.go.
 */
const SITE = process.env.CALLS_SITE ?? '';

/** The key the audio checks know the visitor's one call by. A page that is loaded again has a new one. */
const CALL = 'visitor';

test.beforeEach(async ({ page }) => {
	logConsole(page);
	await waitIdle();
	// The widget's shadow root is closed, and its connection its own: the
	// spec opens the one and hands the other to the audio checks
	await page.addInitScript(() => {
		const attach = Element.prototype.attachShadow;
		Element.prototype.attachShadow = function (init: ShadowRootInit) {
			return attach.call(this, { ...init, mode: 'open' });
		};
		const w = window as unknown as { visitorCall?: RTCPeerConnection; neopbxWebCaller: unknown };
		window.RTCPeerConnection = class extends RTCPeerConnection {
			constructor(config?: RTCConfiguration) {
				super(config);
				w.visitorCall = this;
			}
		};
		w.neopbxWebCaller = { phone: { connection: () => w.visitorCall ?? null } };
	});
});

test.afterEach(async () => {
	await waitIdle();
});

/** Opens a page of the website and starts a chat, as a visitor must before a call. */
async function startChat(page: Page, path: string): Promise<void> {
	await page.goto(`${SITE}/${path}`);
	await page.getByRole('button', { name: 'Chat with us' }).click();
	await page.getByLabel('Name').fill('Pia Winter');
	await page.getByLabel('Message', { exact: true }).fill('May I call you about my backup?');
	await page.getByRole('button', { name: 'Start the chat' }).click();
	await expect(callButton(page)).toBeVisible();
}

function callButton(page: Page) {
	return page.getByRole('button', { name: 'Call us' });
}

/** What the widget says about the call. */
function callState(page: Page) {
	return page.locator('.cb [role="status"]');
}

/** Both hear each other, and nothing else. */
async function bothHear(page: Page, call: PhoneCall, device: string): Promise<void> {
	await call.do('hears-only', { hz: BROWSER_TONE });
	await browserHearsOnly(page, CALL, await phone(device).tone());
}

test('a visitor calls a person from the website, both hear each other and the visitor hangs up', async ({
	page
}) => {
	await startChat(page, 'desk');
	await callButton(page).click();
	const ben = await phone('b1').waitCall();
	expect(ben.name).toContain('Pia Winter');
	await expect(callState(page)).toHaveText('Ringing…');
	await ben.do('answer');
	await expect(callState(page)).toHaveText('Connected');
	await bothHear(page, ben, 'b1');
	await page.getByRole('button', { name: 'Hang up' }).click();
	await ben.do('wait-ended');
	await expect(callState(page)).toHaveText('The call ended.');
});

test('the agent hangs up, and the visitor can call again', async ({ page }) => {
	await startChat(page, 'desk');
	for (let i = 0; i < 2; i++) {
		await callButton(page).click();
		const ben = await phone('b1').waitCall();
		await ben.do('answer');
		await expect(callState(page)).toHaveText('Connected');
		await ben.do('hears-only', { hz: BROWSER_TONE });
		await ben.do('hangup');
		await expect(callState(page)).toHaveText('The call ended.');
		await expect(callButton(page)).toBeEnabled();
	}
});

test('a visitor waits in a queue with music until the agent answers', async ({ page }) => {
	const before = await outsideCalls();
	await startChat(page, 'support');
	await callButton(page).click();
	const ben = await phone('b1').waitCall();
	await expect(callState(page)).toHaveText('Connected');
	await browserHearsOther(page, CALL);
	// The queue offers a callback on key 2 after a second. A visitor has no
	// number to call back, so the key does nothing and they stay in line
	await page.waitForTimeout(1500);
	await page.evaluate(() => {
		const pc = (window as unknown as { visitorCall: RTCPeerConnection }).visitorCall;
		pc.getSenders()[0]!.dtmf!.insertDTMF('2*9112#', 100, 70);
	});
	await page.waitForTimeout(2500);
	await expect(callState(page)).toHaveText('Connected');
	await ben.do('answer');
	await bothHear(page, ben, 'b1');
	await ben.do('hangup');
	await expect(callState(page)).toHaveText('The call ended.');
	expect(await outsideCalls(), 'calls to the carrier').toBe(before);
});

test('with nobody on duty in the queue the call goes to its other destination', async ({ page }) => {
	await startChat(page, 'night');
	await callButton(page).click();
	const cleo = await phone('c1').waitCall();
	await cleo.do('answer');
	await expect(callState(page)).toHaveText('Connected');
	await bothHear(page, cleo, 'c1');
	await page.getByRole('button', { name: 'Hang up' }).click();
	await cleo.do('wait-ended');
});

test.describe('the visitor comes back into the call', () => {
	test('after a reload, and after a click to another page of the site', async ({ page }) => {
		await startChat(page, 'desk');
		await callButton(page).click();
		const ben = await phone('b1').waitCall();
		await ben.do('answer');
		await bothHear(page, ben, 'b1');
		await page.reload();
		await expect(callState(page)).toHaveText('Connected');
		await bothHear(page, ben, 'b1');
		await page.goto(`${SITE}/desk?page=prices`);
		await expect(callState(page)).toHaveText('Connected');
		await bothHear(page, ben, 'b1');
		await page.getByRole('button', { name: 'Hang up' }).click();
		await ben.do('wait-ended');
	});

	test('while the phone rings', async ({ page }) => {
		await startChat(page, 'desk');
		await callButton(page).click();
		const ben = await phone('b1').waitCall();
		await ben.do('ring');
		await page.reload();
		await expect(callState(page)).toHaveText('Ringing…');
		await ben.do('answer');
		await expect(callState(page)).toHaveText('Connected');
		await bothHear(page, ben, 'b1');
		await ben.do('hangup');
		await expect(callState(page)).toHaveText('The call ended.');
	});

	test('when the phone is answered while the page loads', async ({ page }) => {
		await startChat(page, 'desk');
		await callButton(page).click();
		const ben = await phone('b1').waitCall();
		await ben.do('ring');
		await page.goto('about:blank');
		await ben.do('answer');
		await page.goBack();
		await expect(callState(page)).toHaveText('Connected');
		await bothHear(page, ben, 'b1');
		await ben.do('hangup');
	});

	test('while they wait in a queue', async ({ page }) => {
		await startChat(page, 'support');
		await callButton(page).click();
		const ben = await phone('b1').waitCall();
		await ben.do('ring');
		await browserHearsOther(page, CALL);
		await page.reload();
		await expect(callState(page)).toHaveText('Connected');
		await browserHearsOther(page, CALL);
		await ben.do('answer');
		await bothHear(page, ben, 'b1');
		await ben.do('hangup');
	});

	test('when the network was gone for a moment', async ({ page, context }) => {
		await startChat(page, 'desk');
		await callButton(page).click();
		const ben = await phone('b1').waitCall();
		await ben.do('answer');
		await bothHear(page, ben, 'b1');
		await context.setOffline(true);
		await expect(callState(page)).toHaveText('Reconnecting…');
		await shot(page, 'visitor-reconnecting');
		await page.waitForTimeout(3000);
		await context.setOffline(false);
		await expect(callState(page)).toHaveText('Connected');
		await bothHear(page, ben, 'b1');
		await page.getByRole('button', { name: 'Hang up' }).click();
		await ben.do('wait-ended');
	});
});

test.describe('the visitor closes the page', () => {
	// The server waits ten seconds for them. Asterisk alone ends a call whose
	// browser is gone only once it heard no audio for 45 seconds, and one
	// that still rings when the ring time is over. The checks wait 20 seconds
	test('while the phone rings: it stops', async ({ page }) => {
		await startChat(page, 'desk');
		await callButton(page).click();
		const ben = await phone('b1').waitCall();
		await ben.do('ring');
		await page.close();
		await ben.do('wait-ended');
	});

	test('during the call: it ends for the agent too', async ({ page }) => {
		await startChat(page, 'desk');
		await callButton(page).click();
		const ben = await phone('b1').waitCall();
		await ben.do('answer');
		await bothHear(page, ben, 'b1');
		await page.close();
		await ben.do('wait-ended');
	});

	test('while they wait in a queue: nobody is rung for them any more', async ({ page }) => {
		await startChat(page, 'support');
		await callButton(page).click();
		const ben = await phone('b1').waitCall();
		await ben.do('ring');
		await page.close();
		await ben.do('wait-ended');
	});
});

test('a visitor reaches no number of their own, not even an emergency number', async ({ page }) => {
	const before = await outsideCalls();
	await startChat(page, 'probe');
	// Ten tries: a visitor has 30 calls an hour, and the spec may run three times
	const targets = ['112', '9112', '110', '+4930112', '00493023125001', '201', '801', '*1112', 'call;112'];
	for (const target of targets) {
		for (const tag of target === '112' ? ['', ';tag=made-up'] : ['']) {
			const got = await dialOwn(page, target, tag);
			expect(got, `INVITE to ${target}${tag}`).toMatch(/^(closed 1008|481)$/);
		}
	}
	expect(await outsideCalls(), 'calls to the carrier').toBe(before);
});

/**
 * Sends an INVITE of the page's own on a guest socket, as a visitor who
 * changes the script could, and answers the first final status or how the
 * socket closed.
 */
async function dialOwn(page: Page, target: string, toTag: string): Promise<string> {
	const key = await page.locator('script[data-neopbx-widget]').getAttribute('data-neopbx-widget');
	return page.evaluate(
		async ([number, tag, widget]) => {
			const base = new URL(document.querySelector<HTMLScriptElement>('script[data-neopbx-widget]')!.src)
				.origin;
			const token = Object.keys(sessionStorage)
				.map((k) => sessionStorage.getItem(k) ?? '')
				.join(' ')
				.match(/npv_[\w-]{43}/)?.[0];
			const res = await fetch(`${base}/widget/v1/w/${widget}/call`, {
				method: 'POST',
				headers: { 'Content-Type': 'text/plain' },
				body: JSON.stringify({ token })
			});
			const grant = ((await res.json()) as { data: { token: string; user: string; socket_path: string } })
				.data;
			if (!grant) return `no grant: ${res.status}`;
			const pc = new RTCPeerConnection();
			pc.addTransceiver('audio');
			await pc.setLocalDescription(await pc.createOffer());
			const sdp = pc.localDescription!.sdp;
			// Last, so that nothing waits between the socket and its handlers
			const ws = new WebSocket(
				`${base.replace(/^http/, 'ws')}${grant.socket_path}?grant=${grant.token}`,
				'sip'
			);
			return new Promise<string>((done) => {
				setTimeout(() => done('nothing'), 8000);
				ws.onclose = (e) => done(`closed ${e.code}`);
				ws.onmessage = (e) => {
					const status = /^SIP\/2\.0 ([2-6]\d\d)/.exec(String(e.data))?.[1];
					if (status) done(status);
				};
				ws.onopen = () => {
					const id = Math.random().toString(36).slice(2);
					ws.send(
						[
							`INVITE sip:${number}@pbx SIP/2.0`,
							`Via: SIP/2.0/WSS ${id}.invalid;branch=z9hG4bK${id}`,
							'Max-Forwards: 70',
							`From: <sip:${grant.user}@pbx>;tag=${id}`,
							`To: <sip:${number}@pbx>${tag}`,
							`Call-ID: ${id}`,
							'CSeq: 1 INVITE',
							`Contact: <sip:${grant.user}@${id}.invalid;transport=ws>`,
							'Content-Type: application/sdp',
							`Content-Length: ${new TextEncoder().encode(sdp).length}`,
							'',
							sdp
						].join('\r\n')
					);
				};
			}).finally(() => {
				ws.close();
				pc.close();
			});
		},
		[target, toTag, key!] as const
	);
}
