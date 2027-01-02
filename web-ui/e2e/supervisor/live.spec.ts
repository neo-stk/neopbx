/**
 * Listen-in and the switchboard against a seeded server whose Asterisk is
 * simulated (E2E_LIVE_URL, E2E_LIVE_SECRETS_DIR; see call-pages/live.spec.ts):
 * the real call engine runs and every seeded device answers after a few
 * seconds. Jonas Weber (201) calls Lukas Meyer (203); Clara Fernhill (the
 * owner, 200) listens in from the live calls, changes the mode and stops
 * in the queue monitor, and sees the call on the switchboard.
 */
import type { BrowserContext } from '@playwright/test';
import { ALONE_WAIT, holdAlone } from '../alone.ts';
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { confirm } from '../people/actions.ts';
import { ROLES } from '../roles.ts';
import { signInApi, write, type ApiSession } from '../stack.ts';
import {
	LIVE,
	LIVE_PASSWORD,
	endAll,
	extensionId,
	liveCalls,
	makeCall,
	open,
	stopFaxes
} from '../call-pages/actions.ts';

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

async function signIn(context: BrowserContext, role: keyof typeof ROLES): Promise<void> {
	const s = await signInApi(LIVE, ROLES[role], LIVE_PASSWORD);
	await context.addCookies((await s.ctx.storageState()).cookies);
	await s.ctx.dispose();
}

/** A call from 201 to 203 that both answer */
async function talkingCall(): Promise<string> {
	const id = await makeCall(owner, '203', await extensionId(owner, '201'));
	await expect
		.poll(async () => (await liveCalls(owner)).find((c) => c.id === id)?.state, { timeout: 30_000 })
		.toBe('talking');
	return id;
}

test('the owner listens in, switches to Join and stops on the live board', async ({ page, context }) => {
	await signIn(context, 'owner');
	await talkingCall();
	await open(page, '/supervisor/live', 'Live');
	const card = page.locator('.call-card[data-call-id]', { hasText: 'Jonas Weber' });
	await expect(card).toBeVisible();
	await card.getByRole('button', { name: 'Listen' }).click();
	await expect(page.getByText('Your phone rings. Answer it to listen to Lukas Meyer.').first()).toBeVisible();

	const modes = card.getByRole('group', { name: 'Mode for Lukas Meyer' });
	await expect(modes).toBeVisible({ timeout: 30_000 });
	await expect(card.getByText('Listening to Lukas Meyer')).toBeVisible();
	await expectNoAxeViolations(page);

	await modes.getByRole('button', { name: 'Join' }).click();
	await expect(page.getByText('Barge in for Lukas Meyer now.').first()).toBeVisible();
	await expect(modes.getByRole('button', { name: 'Join' })).toHaveAttribute('aria-pressed', 'true');

	await card.getByRole('button', { name: 'Stop' }).click();
	await confirm(page, 'Stop listening in?', 'Stop');
	await expect(page.getByText('Stopped listening to Lukas Meyer.').first()).toBeVisible();
	await expect(modes).toHaveCount(0);
	// The call listened to goes on
	expect((await liveCalls(owner)).some((c) => c.state === 'talking')).toBe(true);
	await endAll(owner);
});

test('the live board shows who talks to whom and opens the transfer drawer', async ({ page, context }) => {
	await signIn(context, 'owner');
	await talkingCall();
	await open(page, '/supervisor/live', 'Live');
	const jonas = page.locator('.agent-row', { hasText: 'Jonas Weber' });
	await expect(jonas.getByText(/^Talking to Lukas Meyer for/)).toBeVisible({ timeout: 30_000 });

	const card = page.locator('.call-card[data-call-id]', { hasText: 'Jonas Weber' });
	await card.getByRole('button', { name: 'Transfer' }).click();
	const sheet = page.getByRole('dialog', { name: 'Transfer call' });
	await expect(sheet).toBeVisible();
	await expect(sheet.getByText('Lea Brandt')).toBeVisible();
	await expectNoAxeViolations(page);
	await page.keyboard.press('Escape');
	await expect(sheet).toHaveCount(0);

	await endAll(owner);
	await expect(jonas.getByText(/^Talking to/)).toHaveCount(0, { timeout: 30_000 });
});

test('a call is held, gets a third person and merges with another from the live board', async ({
	page,
	context
}) => {
	test.slow();
	await signIn(context, 'owner');
	const id = await talkingCall();
	const live = async () =>
		(await liveCalls(owner)).find((c) => c.id === id) as unknown as
			{ on_hold: boolean; parties: { name: string }[] } | undefined;
	await open(page, '/supervisor/live', 'Live');
	const card = page.locator(`.call-card[data-call-id="${id}"]`);

	await card.getByRole('button', { name: 'Hold' }).click();
	await expect.poll(async () => (await live())?.on_hold).toBe(true);
	await card.getByRole('button', { name: 'Resume' }).click();
	await expect.poll(async () => (await live())?.on_hold).toBe(false);

	// Lea joins without a call of her own first; then nobody else can
	await card.getByRole('button', { name: 'More' }).click();
	await page.getByRole('menuitem', { name: 'Add person' }).click();
	const sheet = page.getByRole('dialog', { name: 'Add a person to the call' });
	await expect(sheet).toBeVisible();
	await expectNoAxeViolations(page);
	await sheet.getByRole('button', { name: /Lea Brandt/ }).click();
	await expect(card.getByText(/ringing Lea Brandt/)).toBeVisible();
	await expect(card.getByText('Jonas Weber with Lukas Meyer and Lea Brandt')).toBeVisible({
		timeout: 30_000
	});
	await expect(card.getByRole('button', { name: 'Transfer' })).toHaveCount(0);
	await expect(card.getByRole('button', { name: 'More' })).toHaveCount(0);
	await endAll(owner);

	// Two calls of Jonas become one
	const first = await talkingCall();
	const second = await makeCall(owner, '301', await extensionId(owner, '201'));
	await expect
		.poll(async () => (await liveCalls(owner)).find((c) => c.id === second)?.state, { timeout: 30_000 })
		.toBe('talking');
	const merged = page.locator(`.call-card[data-call-id="${first}"]`);
	// The transfer sheet connects the other two, without Jonas
	await merged.getByRole('button', { name: 'Transfer' }).click();
	await expect(page.getByRole('button', { name: /^Connect Lukas Meyer with / })).toBeVisible();
	await page.keyboard.press('Escape');
	await merged.getByRole('button', { name: 'More' }).click();
	await page.getByRole('menuitem', { name: /^Merge with / }).click();
	await expect.poll(async () => (await liveCalls(owner)).map((c) => c.id)).toEqual([first]);
	await endAll(owner);
});

test('the board loads the people once and keeps them through its reloads (#850)', async ({
	page,
	context
}) => {
	await signIn(context, 'owner');
	let boards = 0;
	let peopleLoads = 0;
	// The answers are read once the steps are done: a reload that answers as the test ends
	// must not fail it (#900)
	const answers: Promise<string | null>[] = [];
	page.on('response', (r) => {
		const path = new URL(r.url()).pathname;
		if (path === '/api/supervisor/live/people') peopleLoads++;
		if (path !== '/api/supervisor/live' || !r.ok()) return;
		boards++;
		answers.push(
			r
				.json()
				.then((body: { data: Record<string, unknown> }) => ('people' in body.data ? r.url() : null))
				.catch(() => null)
		);
	});
	await open(page, '/supervisor/live', 'Live');
	await expect.poll(() => peopleLoads).toBe(1);

	// A call that is answered and ends makes the board load again
	const loaded = boards;
	await talkingCall();
	await expect.poll(() => boards, { timeout: 30_000 }).toBeGreaterThan(loaded);

	// The transfer sheet still offers everyone, a meeting room too, with the call's parties left out
	const card = page.locator('.call-card[data-call-id]', { hasText: 'Jonas Weber' });
	await card.getByRole('button', { name: 'Transfer' }).click();
	const sheet = page.getByRole('dialog', { name: 'Transfer call' });
	await expect(sheet.getByText('Meeting room', { exact: true })).toBeVisible();
	await page.keyboard.press('Escape');

	await endAll(owner);
	expect(peopleLoads).toBe(1);
	const withPeople = (await Promise.all(answers)).filter((u) => u !== null);
	expect(withPeople).toEqual([]);
});

test('the wallboard follows the queue live', async ({ page, context }) => {
	await signIn(context, 'owner');
	await open(page, '/supervisor/wallboard', 'Wallboard');
	await page.getByRole('link', { name: 'Support floor' }).click();
	await expect(page.getByRole('heading', { level: 1, name: 'Support floor' })).toBeVisible();
	await expect(page.getByText('Nobody is waiting')).toBeVisible();
	await expect(page.getByRole('heading', { name: 'Agents' })).toBeVisible();
	await expectNoAxeViolations(page);
});

/** The board as the owner gets it */
async function board(): Promise<{
	queues: { id: string; number: string; total_agents: number }[];
	agents: { extension_id: string; number: string; queues: { queue_id: string; logged_in: boolean }[] }[];
	waiting: unknown[];
}> {
	const res = await owner.ctx.get('/api/supervisor/live');
	return ((await res.json()) as { data: Awaited<ReturnType<typeof board>> }).data;
}

/**
 * The details the old Queue monitor showed (#826) and the agents list
 * (#827): two callers wait in the support line while its agents are on a
 * break. Each waiting row says its place and, after the 30 second service
 * level, that it is over it; the queue's card opens to its counts; an
 * agent signed out of the queue gets Log in, not Pause; Everyone lists
 * only agents (no meeting room, door phone, warehouse or hot desk) and
 * the ribbon counts the same rows. The board asks the server once per
 * burst of changes and never while nothing happens.
 */
test('waiting callers show their place and marks, and the agents list holds only agents', async ({
	page,
	context
}) => {
	test.setTimeout(150_000);
	const before = await board();
	const support = before.queues.find((q) => q.number === '700');
	if (!support) throw new Error('no support line');
	// A break only for the agents signed in to the queue: the server refuses the others
	const onBreak = before.agents.filter((a) => a.queues.some((m) => m.queue_id === support.id && m.logged_in));
	const setBreak = async (on: boolean) => {
		for (const a of onBreak) {
			await write(owner, 'PATCH', `/api/supervisor/queues/${support.id}/agents/${a.extension_id}`, {
				on_break: on
			});
		}
	};
	await setBreak(true);
	try {
		await signIn(context, 'owner');
		const requests: string[] = [];
		page.on('request', (r) => {
			if (new URL(r.url()).pathname === '/api/supervisor/live') requests.push(r.method());
		});
		// The changes the server tells the board about, which it asks again after
		const changes: string[] = [];
		page.on('websocket', (ws) => {
			if (!ws.url().endsWith('/ws/console-events')) return;
			ws.on('framereceived', ({ payload }) => {
				const said = JSON.parse(String(payload)) as { type?: string; events?: { type: string }[] };
				for (const e of said.events ?? [said])
					if (/^(call|queue|parking|extension|pbx)\.|^resync$/.test(e.type ?? '')) changes.push(e.type ?? '');
			});
		});
		await open(page, '/supervisor/live', 'Live');
		await expect(page.getByRole('heading', { name: 'Active calls' })).toBeVisible();
		await page.waitForTimeout(800);
		const loaded = requests.length;

		// A burst: two callers come into the queue
		const started = Date.now();
		await makeCall(owner, '700', await extensionId(owner, '400'));
		await makeCall(owner, '700', await extensionId(owner, '500'));
		await expect.poll(async () => (await board()).waiting.length, { timeout: 30_000 }).toBe(2);
		const first = page.locator('.waiting-card', { hasText: 'place 1' });
		const second = page.locator('.waiting-card', { hasText: 'place 2' });
		await expect(first).toContainText('waiting on Support line, place 1', { timeout: 15_000 });
		await expect(second).toContainText('waiting on Support line, place 2');
		const burst = requests.length - loaded;
		const seconds = (Date.now() - started) / 1000;
		// At most one snapshot per 400 ms of changes, never a loop
		expect(burst).toBeLessThanOrEqual(Math.ceil(seconds / 0.4) + 2);
		await expectNoAxeViolations(page);

		let idle = -1;
		// Idle: the board asks nothing while the callers wait. Six seconds in which
		// nothing changed: the queue is quiet, so one of three such stretches is
		await expect(async () => {
			const changed = changes.length;
			// What the changes before asked for is done
			await page.waitForTimeout(500);
			const asked = requests.length;
			await page.waitForTimeout(6_000);
			const said = changes.slice(changed);
			if (said.length === 0) idle = requests.length - asked;
			expect(said, 'changes while two callers wait quietly').toEqual([]);
		}).toPass({ timeout: 20_000 });
		expect(idle, 'requests while two callers wait quietly').toBe(0);

		// Over the service level of 30 seconds the row says so
		await expect(first.getByText('Past the SLA time')).toBeVisible({ timeout: 40_000 });

		// The queue's card opens to its counts
		const row = page.locator('.queue-row', { hasText: 'Support line' }).filter({ hasText: '700' });
		await row.locator('button[aria-expanded]').click();
		await expect(row.locator('button[aria-expanded]')).toHaveAttribute('aria-expanded', 'true');
		await expect(row.getByText(/answered and \d+ abandoned since the counters started/)).toBeVisible();

		// Jonas Weber (201) is signed out of the support line: Log in, no Pause
		const agents = page.getByRole('region', { name: 'Agents' });
		const jonas = agents.locator('.agent-row', { hasText: 'Jonas Weber' });
		await expect(jonas.getByRole('button', { name: 'Log in' })).toBeVisible();
		await expect(jonas.getByRole('button', { name: 'Pause' })).toHaveCount(0);
		const lea = agents.locator('.agent-row', { hasText: 'Lea Brandt' });
		await expect(lea.getByRole('button', { name: 'Resume' })).toBeVisible();

		// Everyone: agents only, and the ribbon counts the same rows
		await page.getByRole('button', { name: 'Everyone' }).click();
		const rows = agents.locator('.agent-row');
		const total = (await board()).agents.length;
		await expect(rows).toHaveCount(total);
		for (const thing of ['Meeting room', 'Door phone', 'Warehouse', 'Hot desk']) {
			await expect(agents.getByText(thing, { exact: true })).toHaveCount(0);
		}
		await expect(page.locator('.figure', { hasText: 'Agents free' })).toContainText(
			new RegExp(`of ${total}`)
		);

		// The people list still has every extension, rooms too
		await page.getByRole('button', { name: 'People', exact: true }).click();
		const people = page.getByRole('dialog', { name: 'People' });
		await expect(people.getByText('Meeting room', { exact: true })).toBeVisible();
		await expectNoAxeViolations(page);
		await page.keyboard.press('Escape');
	} finally {
		await endAll(owner);
		await setBreak(false);
	}
});
