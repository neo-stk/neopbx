import { expect, test, type Page, type Route } from '@playwright/test';
import {
	BROWSER_TONE,
	browserHearsOnly,
	CONTROL,
	expectCallState,
	logConsole,
	newestCallId,
	openApp,
	phone,
	shot,
	signIn,
	waitIdle
} from './harness.ts';

/**
 * A page that is loaded anew during a call gets the call back (#3579): the
 * other side is on hold until then, and an emergency call goes on as it is.
 */

test.beforeEach(async ({ page }) => {
	logConsole(page);
	// The browser asks before a page with a call is left
	page.on('dialog', (d) => void d.accept());
	await waitIdle();
	await signIn(page);
});

test.afterEach(async () => {
	await waitIdle();
});

/** Ada's own calls from the engine; the harness's console keeps her in memory only (openApp). */
async function serveOwnCalls(page: Page): Promise<void> {
	await page.route('**/api/me/calls?**', async (route: Route) => {
		const { calls } = (await (await fetch(`${CONTROL}/own-calls/ada`)).json()) as {
			calls: { id: string; state: string; device_id: string; sip_call_id: string; emergency: boolean }[];
		};
		const at = new Date().toISOString();
		const items = calls.map((c) => ({
			id: c.id,
			state: c.state,
			device_id: c.device_id,
			sip_call_id: c.sip_call_id,
			emergency: c.emergency,
			direction: 'internal',
			device_name: 'Chrome on Linux',
			ringing_device_ids: [],
			remote: {
				extension_id: 'ben',
				extension: '202',
				name: 'Ben Kohl',
				device_id: 'b1',
				number: '202',
				trunk_id: ''
			},
			called: null,
			on_hold: false,
			help_line: false,
			movable: !c.emergency,
			move: null,
			started_at: at,
			answered_at: at
		}));
		await route.fulfill({
			json: { success: true, data: { items, total: items.length, limit: 500, offset: 0 } }
		});
	});
	await page.route(/\/api\/me\/calls\/[^/]+\/take$/, async (route: Route) => {
		const { device_id, back } = route.request().postDataJSON() as { device_id: string; back?: boolean };
		const res = await fetch(`${CONTROL}/own-calls/ada/move`, {
			method: 'POST',
			headers: { 'Content-Type': 'application/json' },
			body: JSON.stringify({ target: device_id, take: true, back })
		});
		if (!res.ok)
			return route.fulfill({ status: 409, json: { success: false, error: await res.text(), code: 'no' } });
		const at = new Date().toISOString();
		const st = (await res.json()) as Record<string, unknown>;
		return route.fulfill({
			json: {
				success: true,
				data: { ...st, extension_id: 'ada', to_mobile: false, reason: '', started_at: at, ended_at: null }
			}
		});
	});
}

async function open(page: Page): Promise<void> {
	await serveOwnCalls(page);
	await openApp(page, '7001');
}

/** The call the page is in once it is loaded: there is none at first. */
async function callAfterLoading(page: Page): Promise<string> {
	let id = '';
	await expect
		.poll(
			async () => {
				id = await page.evaluate(() => {
					const w = window as unknown as {
						neopbxWebCaller?: { snapshot: { calls: { id: string; state: string }[] } };
					};
					return w.neopbxWebCaller?.snapshot.calls.find((c) => c.state === 'active')?.id ?? '';
				});
				return id;
			},
			{ timeout: 30_000, message: 'the call is back in the page' }
		)
		.not.toBe('');
	return id;
}

async function dial(page: Page, number: string): Promise<string> {
	await page.getByRole('combobox', { name: 'Name or number' }).fill(number);
	await page.locator('.np-call-button').click();
	return newestCallId(page);
}

/** The microphone is refused while sessionStorage says so: a call does not come back by itself then. */
async function microphoneCanBeOff(page: Page): Promise<void> {
	await page.addInitScript(() => {
		const md = navigator.mediaDevices;
		const open = md.getUserMedia.bind(md);
		md.getUserMedia = (c) =>
			sessionStorage.getItem('mic') === 'off'
				? Promise.reject(new DOMException('blocked', 'NotAllowedError'))
				: open(c);
	});
}

test('a call comes back to the page that was loaded anew, twice', async ({ page }) => {
	await open(page);
	const ben = phone('b1');
	const tone = await ben.tone();
	const first = await dial(page, '202');
	const call = await ben.waitCall();
	await call.do('answer');
	await browserHearsOnly(page, first, tone);
	for (let i = 0; i < 2; i++) {
		await page.reload();
		const id = await callAfterLoading(page);
		expect(id).not.toBe(first);
		await expectCallState(page, id, 'active');
		await browserHearsOnly(page, id, tone);
		await call.do('hears-only', { hz: BROWSER_TONE });
		await expect(page.getByRole('group', { name: 'You were in this call as the page reloaded' })).toHaveCount(
			0
		);
	}
	await page.getByRole('button', { name: 'Hang up' }).click();
	await call.do('wait-ended');
});

test('until the page is back the other side is on hold, and one button brings the call back', async ({
	page
}) => {
	await microphoneCanBeOff(page);
	await open(page);
	const ben = phone('b1');
	const tone = await ben.tone();
	const first = await dial(page, '202');
	const call = await ben.waitCall();
	await call.do('answer');
	await browserHearsOnly(page, first, tone);
	await page.evaluate(() => sessionStorage.setItem('mic', 'off'));
	await page.reload();
	const row = page.getByRole('group', { name: 'You were in this call as the page reloaded' });
	const back = row.getByRole('button', { name: 'Back to the call' });
	await expect(back).toBeEnabled({ timeout: 30_000 });
	await expect(row).toContainText('The browser blocks the microphone.');
	await call.do('hears-other');
	await shot(page, 'call-lost');
	await page.evaluate(() => sessionStorage.setItem('mic', 'on'));
	await back.click();
	const id = await callAfterLoading(page);
	await expectCallState(page, id, 'active');
	await browserHearsOnly(page, id, tone);
	await call.do('hears-only', { hz: BROWSER_TONE });
	await call.do('hangup');
});

test('an emergency call comes back, and the emergency service hears no music meanwhile', async ({ page }) => {
	await open(page);
	const operator = phone('operator');
	const tone = await operator.tone();
	const first = await dial(page, '112');
	const call = await operator.waitCall();
	await call.do('answer');
	await browserHearsOnly(page, first, tone);
	// The page is away for a while: the line stays, silent
	await page.goto('about:blank');
	await call.do('hears-silence');
	await page.goto('/phone');
	const id = await callAfterLoading(page);
	await expectCallState(page, id, 'active');
	await browserHearsOnly(page, id, tone);
	await call.do('hears-only', { hz: BROWSER_TONE });
	await call.do('hangup');
	await expectCallState(page, id, 'ended');
});

test('an emergency call comes back without a microphone too', async ({ page }) => {
	await microphoneCanBeOff(page);
	await open(page);
	const operator = phone('operator');
	const tone = await operator.tone();
	const first = await dial(page, '112');
	const call = await operator.waitCall();
	await call.do('answer');
	await browserHearsOnly(page, first, tone);
	await page.evaluate(() => sessionStorage.setItem('mic', 'off'));
	await page.reload();
	const id = await callAfterLoading(page);
	await expectCallState(page, id, 'active');
	await browserHearsOnly(page, id, tone);
	await expect(page.getByRole('button', { name: 'Turn on microphone' })).toBeVisible();
	await shot(page, 'call-lost-emergency');
	await call.do('hangup');
});
