/**
 * The live calls and the overview against a seeded server whose Asterisk
 * is simulated (up.sh with NEOPBX_ASTERISK=on and
 * NEOPBX_ASTERISK_SIMULATED=on, its address in E2E_LIVE_URL and its
 * secrets in E2E_LIVE_SECRETS_DIR): the real call engine runs, every
 * seeded device is a phone that answers after a few seconds. The tests
 * place calls through the API and watch the pages follow them over the
 * console's events socket, without a reload.
 *
 * The tests share the server's calls, so they run one after the other
 * and each starts from an empty list.
 */
import type { BrowserContext, Page } from '@playwright/test';
import { ALONE_WAIT, holdAlone } from '../alone.ts';
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { ROLES } from '../roles.ts';
import { signInApi, type ApiSession } from '../stack.ts';
import {
	LIVE,
	LIVE_PASSWORD,
	endAll,
	extensionId,
	liveCalls,
	main,
	makeCall,
	open,
	pauseLiveUpdates,
	stopFaxes
} from './actions.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
test.skip(
	!LIVE || !LIVE_PASSWORD,
	'E2E_LIVE_URL and E2E_LIVE_SECRETS_DIR name no server with a simulated Asterisk'
);
test.describe.configure({ mode: 'serial' });
test.use({ role: 'anonymous', baseURL: LIVE });

let owner: ApiSession;
let giveBack = () => {};

test.beforeAll(async () => {
	test.setTimeout(ALONE_WAIT + 30_000);
	giveBack = await holdAlone('calls of the simulated Asterisk');
	owner = await signInApi(LIVE, ROLES.owner, LIVE_PASSWORD);
	await stopFaxes(owner);
	await endAll(owner);
});

test.afterAll(async () => {
	await endAll(owner);
	await owner.ctx.dispose();
	giveBack();
});

/** Signs the page's context in as a role of the simulated server */
async function signIn(context: BrowserContext, role: keyof typeof ROLES): Promise<void> {
	const s = await signInApi(LIVE, ROLES[role], LIVE_PASSWORD);
	await context.addCookies((await s.ctx.storageState()).cookies);
	await s.ctx.dispose();
}

/** Counts the page loads, to show the list changes without one */
function loads(page: Page): () => number {
	let n = 0;
	page.on('load', () => n++);
	return () => n;
}

/** Live call cards on Supervisor > Live */
const callCards = (page: Page) => page.locator('.call-card[data-call-id]');

test('a call shows up, rings, is answered and ends without a reload', async ({ page, context }) => {
	test.setTimeout(60_000);
	await signIn(context, 'owner');
	await open(page, '/supervisor/live', 'Live');
	await expect(main(page).getByText('No call is up right now.')).toBeVisible();
	const loaded = loads(page);
	await expectNoAxeViolations(page);

	const id = await makeCall(owner, '301');
	const card = callCards(page).filter({ hasText: 'Ben Schulz' });
	await expect(card).toHaveCount(1, { timeout: 15_000 });
	await expect(card).toContainText('Clara Fernhill');
	await expect(card).toContainText('Talking', { timeout: 20_000 });
	await expect(main(page).locator('.figure', { hasText: 'Active calls' })).toContainText('1');
	await expectNoAxeViolations(page);

	await owner.ctx.post(`/api/calls/${id}/hangup`, { headers: { 'X-CSRF-Token': owner.csrf } });
	await expect(main(page).getByText('No call is up right now.')).toBeVisible({ timeout: 15_000 });
	expect(loaded()).toBe(0);
});

test('ending a call asks first and says it was ended', async ({ page, context }) => {
	test.setTimeout(60_000);
	await signIn(context, 'owner');
	await makeCall(owner, '202');
	await expect
		.poll(async () => (await liveCalls(owner)).some((c) => c.state === 'talking'), { timeout: 20_000 })
		.toBe(true);
	await open(page, '/supervisor/live', 'Live');
	const card = callCards(page).filter({ hasText: 'Lea Brandt' });
	await expect(card).toHaveCount(1);

	await card.getByRole('button', { name: 'End' }).click();
	const ask = page.getByRole('dialog', { name: 'End this call?' });
	await expect(ask.getByText('Clara Fernhill and Lea Brandt are disconnected at once.')).toBeVisible();
	await ask.getByRole('button', { name: 'Cancel' }).click();
	await expect(card).toHaveCount(1);

	await card.getByRole('button', { name: 'End' }).click();
	await ask.getByRole('button', { name: 'End call' }).click();
	await expect(
		page.locator('.toast-message', { hasText: 'The call of Clara Fernhill and Lea Brandt was ended.' })
	).toBeVisible();
	await expect(card).toHaveCount(0, { timeout: 15_000 });
	expect(await liveCalls(owner)).toHaveLength(0);
});

test('while live updates are paused the list holds still until asked', async ({ page, context }) => {
	test.setTimeout(60_000);
	await signIn(context, 'owner');
	await open(page, '/supervisor/live', 'Live');
	await pauseLiveUpdates(page, 'Clara Fernhill', true);
	try {
		await expect(main(page).getByText('Live updates are paused.').first()).toBeVisible();
		await makeCall(owner, '400');
		const show = page.getByRole('button', { name: 'New entries, show them' });
		await expect(show).toBeVisible({ timeout: 15_000 });
		await expect(main(page).getByText('No call is up right now.')).toBeVisible();
		await show.click();
		// The list as it is now: the call may still be on its way to 400
		await expect(callCards(page)).toHaveCount(1);
		await expect(callCards(page).first()).toContainText('400');
	} finally {
		await pauseLiveUpdates(page, 'Clara Fernhill', false);
	}
	await endAll(owner);
	await expect(main(page).getByText('No call is up right now.')).toBeVisible({ timeout: 15_000 });
});

test('a group admin sees only the calls of the department and may end only their own', async ({
	page,
	context
}) => {
	test.setTimeout(60_000);
	// A call of Sales (the group admin's own extension 400) and one of Support (301 calls 300)
	await makeCall(owner, '200', await extensionId(owner, '400'));
	await makeCall(owner, '300', await extensionId(owner, '301'));
	await expect.poll(async () => (await liveCalls(owner)).length, { timeout: 20_000 }).toBe(2);
	await signIn(context, 'group_admin');
	await open(page, '/supervisor/live', 'Live');
	await expect(callCards(page)).toHaveCount(1);
	await expect(callCards(page).first()).toContainText('Tobias Lang');
	await expect(main(page)).not.toContainText('Ben Schulz with');
	// Their own call: the server lets a person end it without call.control
	await expect(callCards(page).first().getByRole('button', { name: 'End' })).toHaveCount(1);
	await expect(callCards(page).first().getByRole('button', { name: 'Listen' })).toHaveCount(0);
	await endAll(owner);
});

test('the overview counts the calls up now and follows them', async ({ page, context }) => {
	test.setTimeout(60_000);
	await signIn(context, 'owner');
	await open(page, '/admin', 'Home');
	await expect(main(page).getByText('Phone engine is not connected')).toHaveCount(0);
	await expect(main(page).getByText('Phone engine is switched off')).toHaveCount(0);
	const liveFigure = main(page)
		.getByRole('navigation', { name: 'System summary' })
		.getByRole('link', { name: /Live calls now/ });
	await expect(liveFigure).toContainText('0');
	await expect(
		main(page)
			.getByRole('navigation', { name: 'System summary' })
			.getByRole('link', { name: /People reachable/ })
	).toContainText(/\d+ of \d+/);
	const loaded = loads(page);
	await makeCall(owner, '301');
	await expect(liveFigure).toContainText('1', { timeout: 15_000 });
	expect(loaded()).toBe(0);
	await expectNoAxeViolations(page);
	await endAll(owner);
	await expect(liveFigure).toContainText('0', { timeout: 15_000 });
});

/**
 * The load check: 200 calls at once. The events socket sends at most one
 * frame per flush (four a second), the list shows them all, and the page
 * still answers a search at once.
 */
test('200 calls at once keep the stream bounded and the page responsive', async ({ page, context }) => {
	test.setTimeout(180_000);
	await signIn(context, 'owner');
	const frames: number[] = [];
	page.on('websocket', (ws) => {
		if (!ws.url().includes('/ws/console-events')) return;
		ws.on('framereceived', () => frames.push(Date.now()));
	});
	await open(page, '/supervisor/live', /^(Live|Calls)$/);
	await expect(main(page).getByText('No call is up right now.')).toBeVisible();

	// Every seeded extension with a desk phone, except the owner's own (200)
	// and 300, which the seed puts on do not disturb (#435)
	const numbers = ['201', '202', '203', '301', '400', '500'];
	const started = Date.now();
	for (let i = 0; i < 200; i += 20) {
		await Promise.all(
			Array.from({ length: 20 }, (_, k) => makeCall(owner, numbers[(i + k) % numbers.length] ?? '201'))
		);
	}
	await expect(main(page).locator('.figure', { hasText: 'Active calls' })).toContainText('200', {
		timeout: 90_000
	});
	await expect
		.poll(async () => (await liveCalls(owner)).filter((c) => c.state === 'talking').length, {
			timeout: 60_000
		})
		.toBe(200);
	const seconds = (Date.now() - started) / 1000;
	// At most one frame per flush of 250 ms, with room for the first and a resync
	expect(frames.length).toBeLessThanOrEqual(Math.ceil(seconds * 4) + 10);

	// The page answers: a search filters the 200 cards at once
	const search = page.getByRole('searchbox', { name: 'Search calls' });
	const t0 = Date.now();
	await search.fill('Ben Schulz');
	await expect(main(page).getByText('No call up now matches the search.')).toHaveCount(0);
	await expect(callCards(page).first()).toContainText('Ben Schulz');
	expect(Date.now() - t0).toBeLessThan(3_000);
	// No task held the page for long while the calls came
	const longest = await page.evaluate(
		() =>
			new Promise<number>((done) => {
				let max = 0;
				const obs = new PerformanceObserver((list) => {
					for (const e of list.getEntries()) max = Math.max(max, e.duration);
				});
				obs.observe({ type: 'longtask', buffered: true });
				setTimeout(() => {
					obs.disconnect();
					done(max);
				}, 500);
			})
	);
	expect(longest).toBeLessThan(1_000);
	await search.fill('');
	await endAll(owner);
	await expect(main(page).getByText('No call is up right now.')).toBeVisible({ timeout: 30_000 });
});
