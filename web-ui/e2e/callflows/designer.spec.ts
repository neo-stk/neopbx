/**
 * The call flow editor against a seeded server (.github/test-stack/up.sh):
 * a flow built from an empty one by mouse, by keyboard alone and by touch;
 * the seeded flows drawn without overlaps and saved back unchanged; moving
 * steps and lines, undo, the step's menu; problems, conditions and menus;
 * a try beside the map; publishing, rolling back and secrets; and the page
 * closed to a user. The tests change the seeded flows, so they run in order.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test callflows
 */
import type { Locator, Page } from '@playwright/test';
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { bodyOf, confirm, dialog, nextRequest, open } from '../people/actions.ts';
import {
	SEEDED_FLOWS,
	addStep,
	deleteFlow,
	draftOf,
	flow,
	leads,
	more,
	newFlow,
	openEnds,
	openFlow,
	panel,
	pick,
	picker,
	plus,
	saveDraft,
	show,
	step
} from './actions.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
test.describe.configure({ mode: 'serial' });

/** Where something is once the map has stopped moving */
async function settled(page: Page, l: Locator) {
	let was = (await l.boundingBox())!;
	for (;;) {
		await page.waitForTimeout(150);
		const now = (await l.boundingBox())!;
		if (now.x === was.x && now.y === was.y) return now;
		was = now;
	}
}

/** Drags from the middle of one thing to the middle of another */
async function drag(page: Page, from: Locator, to: Locator): Promise<void> {
	const b = await settled(page, to);
	const a = (await from.boundingBox())!;
	await page.mouse.move(a.x + a.width / 2, a.y + a.height / 2);
	await page.mouse.down();
	await page.mouse.move(b.x + b.width / 2 + 6, b.y + b.height / 2 + 2, { steps: 8 });
	await page.mouse.move(b.x + b.width / 2, b.y + b.height / 2);
	await page.mouse.up();
}

/** What a closed-hours flow has to be: open to a person, closed says so, takes a message and mails it */
async function expectClosedHours(page: Page): Promise<void> {
	const { draft, findings } = await draftOf(page);
	expect(leads(draft, 'office_hours', 'open')).toBe('transfer');
	for (const port of ['closed', 'break', 'holiday']) expect(leads(draft, 'office_hours', port)).toBe('play');
	expect(draft.nodes.find((n) => n.type === 'play')?.config.prompts).toEqual([{ prompt: 'hours.closed' }]);
	expect(leads(draft, 'play', 'next')).toBe('record');
	expect(leads(draft, 'record', 'recorded')).toBe('email');
	expect(leads(draft, 'record', 'empty')).toBe('disconnect');
	expect(leads(draft, 'email', 'sent')).toBe('disconnect');
	const mail = draft.nodes.find((n) => n.type === 'email')?.config;
	expect(mail).toMatchObject({ to: 'office@fernhill.example', recording: 'message' });
	expect(findings.filter((f) => f.severity === 'error')).toEqual([]);
}

test.describe('call flows as the owner', () => {
	test('lists the seeded flows with what calls run, and axe finds nothing', async ({ page }) => {
		await open(page, '/admin/incoming-calls/call-flows', 'Call flows');
		await expect(page.getByRole('row', { name: /680.*Order line/ })).toContainText('Version 1');
		await expect(page.getByRole('row', { name: /680.*Order line/ })).toContainText('Changes not published');
		await expect(page.getByRole('row', { name: /681.*After hours messages/ })).toContainText('Version 2');
		await expect(page.getByRole('row', { name: /682.*Support triage/ })).toContainText('Not published');
		await page.getByRole('searchbox', { name: 'Search call flows' }).fill('triage');
		await expect(page.getByRole('row', { name: /680/ })).toHaveCount(0);
		await expect(page.getByRole('row', { name: /682.*Support triage/ })).toBeVisible();
		await expectNoAxeViolations(page);
	});

	test('closed hours from an empty flow by mouse: no line dragged, no id in sight, ready to publish', async ({
		page
	}) => {
		await newFlow(page, 'E2E mouse', '870', /^An empty flow/);
		const blank = page.getByRole('region', { name: 'What should happen when someone calls?' });
		await expect(blank.getByRole('button', { name: 'Closed hours' })).toBeVisible();
		await expectNoAxeViolations(page);
		let clicks = 0;
		const click = async (l: Locator) => {
			clicks++;
			await l.click();
		};
		const add = async (at: Locator, what: string) => {
			await click(at);
			await click(picker(page).getByRole('option', { name: what, exact: true }));
		};
		await click(blank.getByRole('button', { name: 'Check the office hours' }));
		// The department's own office hours are there already; two ways are open
		await expect(step(page, 'Check the office hours: ')).toBeVisible();
		await expect(openEnds(page)).toHaveCount(2);
		await add(openEnds(page).first(), 'Put the call through');
		clicks++;
		await panel(page, 'Put the call through')
			.getByRole('combobox', { name: /^Destination/ })
			.selectOption({ index: 1 });
		await add(openEnds(page).first(), 'Say something');
		await page.getByRole('combobox', { name: 'What the caller hears, line 1' }).fill('closed right now');
		await click(page.getByRole('option', { name: 'Our office is closed at the moment.' }));
		await add(openEnds(page).first(), 'Record a message');
		await add(openEnds(page).first(), 'Send a mail');
		await page.getByRole('textbox', { name: 'To', exact: true }).fill('office@fernhill.example');
		await add(openEnds(page).first(), 'Hang up');
		// The other way goes on at the same goodbye
		await click(openEnds(page).first());
		await click(picker(page).getByRole('option', { name: 'Go on at another step' }));
		await click(picker(page).getByRole('option', { name: 'Hang up' }));
		await expect(openEnds(page)).toHaveCount(0);
		// docs/flow-designer.md names this number; it was 51 in the editor before this one
		expect(clicks).toBe(16);
		for (const id of ['office_hours', 'disconnect', 'record_2', 'transfer'])
			await expect(page.locator('main').getByText(id, { exact: false })).toHaveCount(0);
		await saveDraft(page);
		await expectClosedHours(page);
		await expect(page.getByRole('button', { name: /problems?$/ })).toHaveCount(0);
		await deleteFlow(page, 'E2E mouse');
	});

	test('the same flow by keyboard alone', async ({ page }) => {
		await newFlow(page, 'E2E keyboard', '872', /^An empty flow/);
		const key = (k: string) => page.keyboard.press(k);
		const pickIt = async (what: string) => {
			await expect(picker(page).getByRole('combobox')).toBeFocused();
			await page.keyboard.type(what);
			await key('Enter');
			await expect(picker(page)).toHaveCount(0);
		};
		await step(page, 'When someone calls').focus();
		await key('ArrowDown');
		await expect(openEnds(page).first()).toBeFocused();
		await key('Enter');
		await pickIt('office hours');
		await expect(step(page, 'Check the office hours: ')).toBeFocused();
		await key('ArrowDown');
		await expect(openEnds(page).first()).toBeFocused();
		await key('Enter');
		await pickIt('put the call');
		// The setting that is still empty has the keyboard
		const destination = page.getByRole('combobox', { name: /^Destination/ });
		await expect(destination).toBeFocused();
		// It fetches its list when it opens; before that the arrow has nothing to go to
		await expect(destination.locator('option')).not.toHaveCount(1);
		await key('ArrowDown');
		await key('Escape');
		await expect(step(page, 'Put the call through to')).toBeFocused();
		await key('ArrowRight');
		await expect(openEnds(page).first()).toBeFocused();
		await key('Enter');
		await pickIt('say something');
		await page.keyboard.type('closed');
		await key('ArrowDown');
		await key('Enter');
		await expect(step(page, 'Say “Our office is closed at the moment.”')).toBeVisible();
		await key('Escape');
		await key('ArrowDown');
		await key('Enter');
		await pickIt('record a message');
		await expect(step(page, 'Record a message')).toBeFocused();
		await key('ArrowDown');
		await key('Enter');
		await pickIt('send a mail');
		await page.keyboard.type('office@fernhill.example');
		await key('Escape');
		await key('ArrowDown');
		await key('Enter');
		await pickIt('hang up');
		await key('Escape');
		await openEnds(page).first().focus();
		await key('Enter');
		await pickIt('hang up');
		// The button is off while the draft is still on its way, too
		const saved = page.waitForResponse(
			(r) => r.request().method() === 'PUT' && r.url().endsWith('/draft') && r.ok()
		);
		await key('Control+s');
		await saved;
		await expect(page.getByRole('button', { name: 'Save draft' })).toBeDisabled();
		await expectClosedHours(page);
		// Move: the + it can go to are marked, Enter puts it there, Ctrl+Z takes it back
		await step(page, 'Say “Our office').focus();
		await key('m');
		await expect(page.getByText('Choose where it goes')).toBeVisible();
		await expect(
			flow(page)
				.getByRole('button', { name: /^Put it here: / })
				.first()
		).toBeVisible();
		await key('Escape');
		await expect(step(page, 'Say “Our office')).toBeFocused();
		await key('Control+c');
		await expect(page.getByText('1 step copied.').first()).toBeVisible();
		await key('Control+d');
		await expect(step(page, 'Say “Our office')).toHaveCount(2);
		await key('Control+z');
		await expect(step(page, 'Say “Our office')).toHaveCount(1);
		// The copy had the keyboard and is gone: it is still in the flow
		await expect(flow(page).locator(':focus')).toHaveCount(1);
		await step(page, 'Say “Our office').focus();
		await key('Delete');
		await expect(step(page, 'Say “Our office')).toHaveCount(0);
		await key('Control+z');
		await expect(page.getByRole('button', { name: 'Save draft' })).toBeDisabled();
		await deleteFlow(page, 'E2E keyboard');
	});

	test('the order line opens readable: nothing overlaps, no line runs through a step, the map fills the window', async ({
		page
	}) => {
		for (const [width, height] of [
			[1440, 900],
			[1920, 1080]
		] as const) {
			await page.setViewportSize({ width, height });
			await openFlow(page, 'Order line');
			const box = (await page.locator('.map').boundingBox())!;
			expect((box.width * box.height) / (width * height)).toBeGreaterThanOrEqual(0.75);
			expect(
				await page.evaluate(() => document.documentElement.scrollHeight - window.innerHeight)
			).toBeLessThanOrEqual(0);
			await expect(step(page, 'When someone calls')).toBeInViewport();
			const faults = await page.evaluate(() => {
				const out: string[] = [];
				const steps = [...document.querySelectorAll('.step')].map((e) => ({
					t: e.textContent,
					r: e.getBoundingClientRect()
				}));
				steps.forEach((a, i) =>
					steps.slice(i + 1).forEach((b) => {
						if (a.r.left < b.r.right && b.r.left < a.r.right && a.r.top < b.r.bottom && b.r.top < a.r.bottom)
							out.push(`${a.t} overlaps ${b.t}`);
					})
				);
				for (const p of document.querySelectorAll<SVGPathElement>('.wire .line')) {
					const m = p.getScreenCTM()!;
					const n = p.getTotalLength();
					for (let at = 3; at < n - 3; at += 4) {
						const q = p.getPointAtLength(at).matrixTransform(m);
						const hit = steps.find(
							({ r }) => q.x > r.left + 1 && q.x < r.right - 1 && q.y > r.top + 1 && q.y < r.bottom - 1
						);
						if (hit) {
							out.push(`a line runs through ${hit.t}`);
							break;
						}
					}
				}
				return out;
			});
			expect(faults).toEqual([]);
		}
		// The words on the lines, and the step four ways lead to once
		for (const words of ['Entry fits', 'Wrong entry', 'No key', 'Answered', 'Otherwise'])
			await expect(flow(page).getByText(words, { exact: true })).toBeVisible();
		await expect(step(page, 'Put the call through to 200')).toHaveCount(1);
		await expectNoAxeViolations(page);
	});

	test('every seeded flow saves back through the editor unchanged', async ({ page, alone }) => {
		// A step has another name for a moment, and flat.spec.ts looks for the steps by name
		await alone(SEEDED_FLOWS);
		for (const name of ['Order line', 'After hours messages', 'Support triage']) {
			await openFlow(page, name);
			const before = (await draftOf(page)).draft;
			await flow(page).locator('button[data-key^="step:"]').nth(1).click();
			await page.getByText('More settings', { exact: true }).click();
			const label = page.getByRole('textbox', { name: 'Name', exact: true });
			const old = await label.inputValue();
			await label.fill(old + ' x');
			await saveDraft(page);
			await label.fill(old);
			await saveDraft(page);
			expect((await draftOf(page)).draft).toEqual(before);
		}
	});

	test('a step dragged onto a + moves there, a line dragged onto a step leads there, and nothing else jumps', async ({
		page
	}) => {
		await openFlow(page, 'Order line');
		const start = (await step(page, 'When someone calls').boundingBox())!;
		await drag(page, step(page, 'Looking it up'), plus(page, /^Add step at No key/));
		await expect(page.getByRole('button', { name: 'Undo' })).toBeEnabled();
		const said = (await step(page, 'Looking it up').boundingBox())!;
		const bye = (await step(page, /Goodbye/).boundingBox())!;
		expect(Math.abs(said.x - bye.x)).toBeLessThan(2);
		expect(said.y).toBeLessThan(bye.y);
		const now = (await step(page, 'When someone calls').boundingBox())!;
		expect(Math.hypot(now.x - start.x, now.y - start.y)).toBeLessThan(2);
		await page.getByRole('button', { name: 'Undo' }).click();
		await expect(page.getByRole('button', { name: 'Save draft' })).toBeDisabled();
		await drag(page, plus(page, /^Add step at No key/), step(page, 'Ask shop.example'));
		// Nothing leads to the goodbye any more: it is shown apart
		await expect(page.getByRole('heading', { name: 'Steps no call reaches' })).toBeVisible();
		await page.getByRole('button', { name: 'Undo' }).click();
		await expect(page.getByRole('heading', { name: 'Steps no call reaches' })).toHaveCount(0);
	});

	test('a step dragged farther down its own way moves there, also past several', async ({ page }) => {
		await page.emulateMedia({ reducedMotion: 'reduce' });
		await newFlow(page, 'E2E farther down', '876', /^An empty flow/);
		await addStep(page, openEnds(page).first(), 'Say something');
		await addStep(page, openEnds(page).first(), 'Switch the language');
		await addStep(page, openEnds(page).first(), 'Tag the call');
		await saveDraft(page);
		const order = async () => {
			const { draft } = await draftOf(page);
			return ['start', 'play', 'set_language', 'tag_call'].map((type) => leads(draft, type, 'next'));
		};
		expect(await order()).toEqual(['play', 'set_language', 'tag_call', '']);
		// Near the edge the map scrolls along with what is dragged
		const all = page.getByRole('button', { name: 'Show the whole flow' });
		await all.click();
		await drag(page, step(page, /^Say/), plus(page, /^Add step after Speak/));
		await saveDraft(page);
		expect(await order()).toEqual(['set_language', 'tag_call', 'play', '']);
		// The open end below everything that hangs under it
		await all.click();
		await drag(page, step(page, /^Speak/), openEnds(page).first());
		await saveDraft(page);
		expect(await order()).toEqual(['play', 'tag_call', '', 'set_language']);
		await deleteFlow(page, 'E2E farther down');
	});

	test('a step dropped on free room stays there with what follows it, also after a save; Tidy up puts it back', async ({
		page,
		alone
	}) => {
		await alone(SEEDED_FLOWS);
		await openFlow(page, 'Order line');
		const box = async (words: string | RegExp) => (await step(page, words).boundingBox())!;
		const shop = await box('Ask shop.example');
		const under = await box('Check which of these');
		const start = await box('When someone calls');
		await page.mouse.move(shop.x + 60, shop.y + 20);
		await page.mouse.down();
		await page.mouse.move(shop.x - 40, shop.y + 60, { steps: 6 });
		await page.mouse.move(shop.x - 57, shop.y + 71, { steps: 3 });
		await page.mouse.up();
		const placed = await box('Ask shop.example');
		// A click with an unsteady hand moves nothing, and its menu puts one step back
		await page.mouse.move(placed.x + 60, placed.y + 20);
		await page.mouse.down();
		await page.mouse.move(placed.x + 65, placed.y + 23, { steps: 3 });
		await page.mouse.up();
		expect((await box('Ask shop.example')).x).toBeCloseTo(placed.x, 0);
		await step(page, 'Ask shop.example').click({ button: 'right' });
		await page.getByRole('menuitem', { name: 'Back to its place' }).click();
		await expect(page.getByRole('button', { name: 'Tidy up' })).toHaveCount(0);
		await page.getByRole('button', { name: 'Undo' }).click();
		expect(Math.round(placed.x - shop.x)).toBe(-117);
		const along = await box('Check which of these');
		expect(Math.abs(along.x - under.x - (placed.x - shop.x))).toBeLessThan(2);
		expect(Math.abs(along.y - under.y - (placed.y - shop.y))).toBeLessThan(2);
		expect(Math.abs((await box('When someone calls')).x - start.x)).toBeLessThan(2);
		await saveDraft(page);
		await page.reload();
		await expect(flow(page)).toBeVisible();
		const [a, b] = [await box('When someone calls'), await box('Ask shop.example')];
		expect(Math.abs(b.x - a.x - (placed.x - start.x))).toBeLessThan(2);
		await page.getByRole('button', { name: 'Tidy up' }).click();
		await expect(page.getByRole('button', { name: 'Tidy up' })).toHaveCount(0);
		await expect
			.poll(async () => Math.abs((await box('Ask shop.example')).x - (await box('Looking it up')).x))
			.toBeLessThan(2);
		await saveDraft(page);
	});

	test('Escape takes a drag back: letting go afterwards places nothing', async ({ page, alone }) => {
		await alone(SEEDED_FLOWS);
		await openFlow(page, 'Order line');
		const shop = (await step(page, 'Ask shop.example').boundingBox())!;
		const start = { x: shop.x + 60, y: shop.y + 20 };
		await page.mouse.move(start.x, start.y);
		await page.mouse.down();
		await page.mouse.move(start.x - 100, start.y + 60, { steps: 6 });
		await expect
			.poll(async () => (await step(page, 'Ask shop.example').boundingBox())!.x)
			.toBeLessThan(shop.x - 50);
		await page.keyboard.press('Escape');
		await expect
			.poll(async () => (await step(page, 'Ask shop.example').boundingBox())!.x)
			.toBeCloseTo(shop.x, 0);
		await page.mouse.move(start.x - 120, start.y + 70, { steps: 3 });
		await page.mouse.up();
		expect((await step(page, 'Ask shop.example').boundingBox())!.x).toBeCloseTo(shop.x, 0);
		await expect(page.getByRole('button', { name: 'Save draft' })).toBeDisabled();
		// The step is only taken, not opened, and the next drag works as ever
		await expect(panel(page, 'Ask another system')).toHaveCount(0);
		await drag(page, step(page, 'Looking it up'), plus(page, /^Add step at No key/));
		await expect(page.getByRole('button', { name: 'Undo' })).toBeEnabled();
		await page.getByRole('button', { name: 'Undo' }).click();
	});

	test('a step from the sidebar goes on the line it is dropped at, and stands apart on free room', async ({
		page
	}) => {
		await openFlow(page, 'Order line');
		const steps = page.getByRole('region', { name: 'Steps', exact: true });
		await drag(
			page,
			steps.getByRole('button', { name: 'Record a message' }),
			plus(page, /^Add step at No key/)
		);
		await expect(step(page, 'Record a message')).toBeVisible();
		await expect(page.getByRole('heading', { name: 'Steps no call reaches' })).toHaveCount(0);
		await page.getByRole('button', { name: 'Undo' }).click();
		const map = (await page.locator('.map').boundingBox())!;
		const from = (await steps.getByRole('button', { name: 'Send a mail' }).boundingBox())!;
		const to = { x: map.x + map.width - 130, y: map.y + map.height - 120 };
		await page.mouse.move(from.x + 40, from.y + 10);
		await page.mouse.down();
		await page.mouse.move(to.x, to.y, { steps: 8 });
		await page.mouse.up();
		await expect(page.getByRole('heading', { name: 'Steps no call reaches' })).toBeVisible();
		await page.getByRole('button', { name: 'Undo' }).click();
		// By keyboard: the step is taken up and the nearest + has the keyboard
		await steps.getByRole('button', { name: 'Hang up' }).press('Enter');
		await expect(
			flow(page)
				.getByRole('button', { name: /^Put it here: / })
				.and(page.locator(':focus'))
		).toHaveCount(1);
		await page.keyboard.press('Escape');
		// The list takes a step the same way
		await show(page, 'list');
		await drag(page, steps.getByRole('button', { name: 'Record a message' }), step(page, 'Looking it up'));
		await expect(step(page, 'Record a message')).toBeVisible();
		await expect(page.getByRole('button', { name: 'Undo' })).toBeEnabled();
	});

	test('the map moves with the background, zooms with the wheel, and fits', async ({ page }) => {
		await openFlow(page, 'Order line');
		const at = async () => (await step(page, 'When someone calls').boundingBox())!;
		const a = await at();
		await page.mouse.move(320, 300);
		await page.mouse.down();
		await page.mouse.move(370, 340, { steps: 4 });
		await page.mouse.up();
		await expect.poll(async () => Math.round((await at()).x - a.x)).toBe(50);
		await page.mouse.wheel(0, -300);
		await expect.poll(async () => (await at()).width).toBeGreaterThan(a.width * 1.1);
		await page.getByRole('button', { name: 'Show the whole flow' }).click();
		await expect(step(page, 'Put the call through to 200')).toBeInViewport({ ratio: 0.99 });
		await expect(step(page, 'When someone calls')).toBeInViewport({ ratio: 0.99 });
	});

	test("a step's menu copies, pastes, duplicates and deletes, and deleting in the middle joins what is left", async ({
		page
	}) => {
		await openFlow(page, 'Order line');
		const menu = (item: string) => page.getByRole('menuitem', { name: item, exact: true });
		await step(page, 'Looking it up').click({ button: 'right' });
		await menu('Copy').click();
		await step(page, 'When someone calls').click({ button: 'right' });
		await menu('Paste after').click();
		await expect(step(page, 'Looking it up')).toHaveCount(2);
		await step(page, 'Looking it up').first().click({ button: 'right' });
		await menu('Remove').click();
		await expect(step(page, 'Looking it up')).toHaveCount(1);
		await step(page, 'Looking it up').click({ button: 'right' });
		await menu('Remove').click();
		await expect(openEnds(page)).toHaveCount(0);
		await expect(step(page, 'Looking it up')).toHaveCount(0);
		// More than the step itself goes: that is asked first
		await step(page, 'Ask shop.example').focus();
		await page.keyboard.press('Delete');
		await expect(page.getByText('2 steps follow only from it and go too.')).toBeVisible();
		await page.keyboard.press('Escape');
		await expect(step(page, 'Ask shop.example')).toHaveCount(1);
	});

	test('the list moves a step by keyboard, and goes past the heading of steps no call reaches', async ({
		page
	}) => {
		await openFlow(page, 'Order line');
		await show(page, 'list');
		await step(page, 'Looking it up').focus();
		await page.keyboard.press('m');
		await page.keyboard.press('ArrowDown');
		await page.keyboard.press('ArrowDown');
		await expect(flow(page).getByRole('button', { name: /^Answered/ })).toBeFocused();
		await page.keyboard.press('Enter');
		await expect(step(page, 'Looking it up')).toBeFocused();
		const { draft } = await draftOf(page);
		const names = await flow(page).locator('button[data-key^="step:"]').allInnerTexts();
		expect(names.findIndex((n) => /Looking it up/.test(n))).toBeGreaterThan(
			names.findIndex((n) => /Ask shop/.test(n))
		);
		await page.keyboard.press('Control+z');
		await expect(page.getByRole('button', { name: 'Save draft' })).toBeDisabled();
		expect(draft.nodes).toHaveLength(names.length);
		// The goodbye loses its way: it is under the heading, and the arrows get there
		await step(page, 'Ask for 4 to 10 digits').click();
		await page.getByText('Where it goes on', { exact: true }).click();
		await page
			.getByRole('combobox', { name: 'No key' })
			.selectOption({ label: 'Put the call through to 200' });
		await page.keyboard.press('Escape');
		await page.keyboard.press('End');
		await expect(step(page, /^Hang up.*Goodbye/)).toBeFocused();
		await page.keyboard.press('ArrowUp');
		await expect(step(page, 'Put the call through to 200')).toBeFocused();
	});

	test('on a phone a way deep in the list and where it goes on both have room', async ({ page }) => {
		await newFlow(page, 'E2E deep', '879', /^An empty flow/);
		const deep = 4;
		const label = 'Customers with a service contract who called before';
		const question = (i: number) => ({
			id: `q${i}`,
			type: 'condition',
			config: { branches: [{ id: 'yes', label, when: `caller.number == '${i}'` }] }
		});
		const ids = Array.from({ length: deep }, (_, i) => i + 1);
		const file = {
			format: 'neopbx.call_flow',
			version: 1,
			nodes: [
				{ id: 'start', type: 'start' },
				...ids.map(question),
				{ id: 'log', type: 'log', label: 'Write down who called', config: { message: 'called' } },
				{ id: 'bye', type: 'disconnect', config: { prompts: [{ prompt: 'general.goodbye' }] } }
			],
			edges: [
				{ from: 'start', port: 'next', to: 'q1' },
				...ids.flatMap((i) => [
					{ from: `q${i}`, port: 'yes', to: i < deep ? `q${i + 1}` : 'log' },
					{ from: `q${i}`, port: 'else', to: i < deep ? 'bye' : 'log' }
				]),
				{ from: 'log', port: 'next', to: 'bye' }
			]
		};
		await page.locator('input[type="file"]').setInputFiles({
			name: 'deep.json',
			mimeType: 'application/json',
			buffer: Buffer.from(JSON.stringify(file))
		});
		await confirm(page, 'Replace the draft?', 'Replace');
		await expect(step(page, 'Write down who called')).toBeVisible();
		await show(page, 'list');
		await page.setViewportSize({ width: 390, height: 844 });
		// Words that run into the + beside them, or down the page a few letters a line
		const cramped = () =>
			flow(page).evaluate((list) =>
				[...list.querySelectorAll('.row.is-branch, .row.is-jump')].flatMap((row) => {
					const tools = row.querySelector('.tools')!.getBoundingClientRect();
					return [...row.querySelectorAll('.way, .main .text')]
						.map((el) => ({ says: el.textContent, box: el.getBoundingClientRect() }))
						.filter(({ box }) => box.right > tools.left + 1 || box.height > 80)
						.map(({ says, box }) => `${says}: ${Math.round(box.width)} by ${Math.round(box.height)}`);
				})
			);
		await expect(flow(page).locator('.row.is-branch').first()).toBeVisible();
		expect(await cramped()).toEqual([]);
		expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
		await page.setViewportSize({ width: 1280, height: 720 });
		await saveDraft(page);
		await deleteFlow(page, 'E2E deep');
	});

	test('on a phone the flow opens as a list; the same flow is built there by touch, and the map pans with a finger', async ({
		browser,
		page: desk
	}) => {
		test.setTimeout(60_000);
		const context = await browser.newContext({
			storageState: await desk.context().storageState(),
			viewport: { width: 390, height: 844 },
			hasTouch: true,
			isMobile: true,
			baseURL: test.info().project.use.baseURL!
		});
		const page = await context.newPage();
		try {
			await newFlow(page, 'E2E touch', '873', /^An empty flow/);
			await page
				.getByRole('region', { name: 'What should happen when someone calls?' })
				.getByRole('button', { name: 'Check the office hours' })
				.tap();
			const close = () => page.getByRole('button', { name: 'Close', exact: true }).tap();
			const add = async (what: string) => {
				await close();
				await openEnds(page).first().tap();
				await picker(page).getByRole('option', { name: what, exact: true }).tap();
			};
			await add('Put the call through');
			await page.getByRole('combobox', { name: /^Destination/ }).selectOption({ index: 1 });
			await add('Say something');
			await page.getByRole('combobox', { name: 'What the caller hears, line 1' }).tap();
			await page.getByRole('option', { name: 'Our office is closed at the moment.' }).tap();
			await add('Record a message');
			await add('Send a mail');
			await page.getByRole('textbox', { name: 'To', exact: true }).fill('office@fernhill.example');
			await add('Hang up');
			await add('Hang up');
			await close();
			await expect(openEnds(page)).toHaveCount(0);
			await saveDraft(page);
			await expectClosedHours(page);
			await expectNoAxeViolations(page);

			await show(page, 'map');
			const at = async () => (await step(page, 'When someone calls').boundingBox())!;
			const a = await at();
			const cdp = await context.newCDPSession(page);
			const touch = (type: 'touchStart' | 'touchMove' | 'touchEnd', points: { x: number; y: number }[]) =>
				cdp.send('Input.dispatchTouchEvent', { type, touchPoints: points });
			await touch('touchStart', [{ x: 200, y: 500 }]);
			for (let i = 1; i <= 8; i++) await touch('touchMove', [{ x: 200, y: 500 - i * 15 }]);
			await touch('touchEnd', []);
			await expect.poll(async () => Math.round(a.y - (await at()).y)).toBeGreaterThan(80);
			// Two fingers apart make it larger
			const w = (await at()).width;
			await touch('touchStart', [
				{ x: 180, y: 400 },
				{ x: 220, y: 400 }
			]);
			for (let i = 1; i <= 8; i++)
				await touch('touchMove', [
					{ x: 180 - i * 8, y: 400 },
					{ x: 220 + i * 8, y: 400 }
				]);
			await touch('touchEnd', []);
			await expect.poll(async () => (await at()).width).toBeGreaterThan(w * 1.4);
			await deleteFlow(page, 'E2E touch');
		} finally {
			await context.close();
		}
	});

	test('in Arabic the map is mirrored and opens at the start of the flow', async ({ page, browser }) => {
		await openFlow(page, 'Order line');
		const url = page.url();
		const ctx = await browser.newContext({
			storageState: await page.context().storageState(),
			viewport: { width: 1440, height: 900 }
		});
		try {
			await ctx.addCookies([{ name: 'neopbx_lang', value: 'ar', url: new URL(url).origin }]);
			const p = await ctx.newPage();
			await p.goto(url);
			const start = p.locator('[data-key="step:start"]');
			await expect(start).toBeInViewport({ ratio: 0.95 });
			// The first way of a step stands on the side people start reading from
			const first = (await p.locator('[data-key="step:wait"]').boundingBox())!;
			const last = (await p.locator('[data-key="step:goodbye"]').boundingBox())!;
			expect(first.x).toBeGreaterThan(last.x);
		} finally {
			await ctx.close();
		}
	});

	test('the figures of real calls stand at the steps and lines, and Call my phone rings', async ({
		page
	}) => {
		await openFlow(page, 'Order line');
		const { nodes, edges } = (await draftOf(page)).draft;
		const start = nodes.find((n) => n.type === 'start')?.id ?? '';
		const ask = nodes.find((n) => n.type === 'input')?.id ?? '';
		const fits = edges.find((e) => e.from === ask && e.port === 'valid')!;
		await page.route('**/api/call-flows/*/figures?days=30', (route) =>
			route.fulfill({
				json: {
					success: true,
					data: {
						days: 30,
						calls: 12,
						steps: { [start]: 12 },
						ways: [{ from: fits.from, to: fits.to, calls: 9 }],
						results: { transfer: 12 }
					}
				}
			})
		);
		await more(page, 'Calls of the last 30 days', 'menuitemradio');
		await expect(flow(page).getByText('12 calls')).toBeVisible();
		await expect(flow(page).getByText('Entry fits').getByText('9 calls')).toBeVisible();
		await more(page, 'Calls hidden', 'menuitemradio');
		await expect(flow(page).getByText('12 calls')).toHaveCount(0);

		await page.route('**/api/call-flows/*/call-me', (route) =>
			route.fulfill({ json: { success: true, data: { call_id: 'c-e2e' } } })
		);
		await more(page, 'Call my phone with the draft');
		await expect(page.getByText(/This draft can place calls and send HTTP requests/)).toBeVisible();
		const ring = nextRequest(page, 'POST', /\/api\/call-flows\/\d+\/call-me$/);
		await confirm(page, 'Call my phone with the draft', 'Call my phone with the draft');
		await ring;
		await expect(page.getByText('Your phone rings. Answer it to hear the draft.').first()).toBeVisible();
	});

	test('a failed destination list is not an empty list', async ({ page, problems }) => {
		problems.allow.push(/http 503: GET .*\/api\/destinations\?|status of 503/);
		await page.route('**/api/destinations*', (route) =>
			route.fulfill({ status: 503, json: { success: false } })
		);
		await openFlow(page, 'Order line');
		await expect(page.getByText('The destinations could not be loaded.').first()).toBeVisible();
	});

	test('a try beside the map: keys on the keypad, the answer asked when the call is there, the way marked', async ({
		page
	}) => {
		await openFlow(page, 'Order line');
		await page.getByRole('button', { name: 'Try it' }).click();
		const tryIt = panel(page, 'Try it');
		const heard = tryIt.getByRole('list', { name: 'What the caller hears' });
		await expect(
			heard.getByText('“Please enter the number on your keypad, then press the hash key.”')
		).toBeVisible();
		const here = flow(page).locator('.is-here');
		await expect(here).toContainText('Ask for 4 to 10 digits');
		for (const k of ['4', '7', '1', '1']) await tryIt.getByRole('button', { name: k, exact: true }).click();
		const req = nextRequest(page, 'POST', /\/api\/call-flows\/\d+\/test$/);
		await tryIt.getByRole('button', { name: '#', exact: true }).click();
		expect((bodyOf(await req).script as { inputs: string[] }).inputs).toEqual(['4711#']);
		await expect(heard.getByText('Presses 4711#')).toBeVisible();
		// The shop's answer is asked once the call is at the request
		await expect(here).toContainText('Ask shop.example');
		await tryIt.getByRole('textbox', { name: /^Answer to/ }).fill('{"state":"shipped"}');
		await tryIt.getByRole('button', { name: 'Send this answer' }).click();
		await expect(heard.getByText('“Your order has been shipped and is on its way to you.”')).toBeVisible();
		await expect(tryIt.getByText('Ended the call')).toBeVisible();
		await expect(flow(page).locator('.is-passed')).toHaveCount(6);
		await expectNoAxeViolations(page);
		// The last answer taken back, and another one given
		await tryIt.getByRole('button', { name: 'Back' }).click();
		await tryIt.getByRole('button', { name: 'No answer' }).click();
		await expect(here).toContainText('Put the call through to 200');
		await tryIt.getByRole('button', { name: 'Close', exact: true }).click();
		await expect(flow(page).locator('.is-passed')).toHaveCount(0);
	});

	test('publishing makes the draft the next version, and a rollback publishes an old one again', async ({
		page
	}) => {
		// A flow of its own: the seeded ones keep their unpublished drafts for
		// the specs that run next to this one on the same server (#1298)
		await newFlow(page, 'E2E versions', '877', /^Menu/);
		const publish = async (note: string, version: number) => {
			await page.getByRole('button', { name: 'Publish…' }).click();
			const p = dialog(page, 'Publish the draft?');
			await p.getByRole('textbox', { name: 'Note' }).fill(note);
			await p.getByRole('button', { name: 'Publish' }).click();
			await expect(
				page.getByText(`Version ${version} published. Calls run it from now on.`).first()
			).toBeVisible();
		};
		await publish('First version', 1);
		await step(page, 'Ask for a key').click();
		await page.getByText('More settings', { exact: true }).click();
		await page.getByRole('textbox', { name: 'Name', exact: true }).fill('Choose a team');
		await saveDraft(page);
		// What the draft changes is listed before it goes live
		await page.getByRole('button', { name: 'Publish…' }).click();
		await expect(dialog(page, 'Publish the draft?').getByText('Changed: Choose a team')).toBeVisible();
		await page.keyboard.press('Escape');
		await publish('Name of the menu', 2);
		// Nothing left to publish: Publish is no filled action and does nothing (#1018)
		await expect(page.getByRole('button', { name: 'Publish…' })).toBeDisabled();
		await expect(page.getByRole('button', { name: 'Publish…' })).not.toHaveClass(/primary/);
		// Where a step stands on the map is saved, but calls run the same
		const from = await settled(page, step(page, 'Choose a team'));
		await page.mouse.move(from.x + 60, from.y + 20);
		await page.mouse.down();
		await page.mouse.move(from.x - 40, from.y + 90, { steps: 8 });
		await page.mouse.up();
		await expect(page.getByRole('button', { name: 'Save draft' })).toBeEnabled();
		await expect(page.getByRole('button', { name: 'Publish…' })).toBeDisabled();
		await saveDraft(page);
		await expect(page.getByRole('button', { name: 'Publish…' })).toBeDisabled();
		await more(page, 'Versions');
		const sheet = dialog(page, 'Versions');
		await expect(sheet.getByRole('row', { name: /Name of the menu/ })).toContainText('Calls run it');
		await sheet
			.getByRole('row', { name: /First version/ })
			.getByRole('button', { name: 'Publish again…' })
			.click();
		await confirm(page, 'Publish version 1 again?', 'Publish again');
		await expect(sheet.getByText('Version 3 published, the same as version 1.')).toBeVisible();
		await expectNoAxeViolations(page);
		await page.keyboard.press('Escape');
		await deleteFlow(page, 'E2E versions');
	});

	test.describe('a secret', () => {
		/** A secret no request names needs its host: the server says so with a 400 (#587) */
		test.use({ allowProblems: /http 400: PUT .*\/secrets\/token$|status of 400/ });

		test('a secret is kept without showing its value, and removed', async ({ page }) => {
			await openFlow(page, 'Order line');
			await more(page, 'Secrets');
			const sheet = dialog(page, 'Secrets');
			// The seeded key goes only to the shop's host (#587)
			await expect(sheet.getByRole('row', { name: /api_key/ })).toContainText('shop.example');
			await sheet.getByRole('textbox', { name: 'Name' }).fill('token');
			await sheet.getByLabel('Value').fill('e2e-only-value');
			// No request names it yet, so the server needs its host
			await sheet.getByRole('button', { name: 'Keep secret' }).click();
			await expect(sheet.getByText(/Name the host this secret may go to/)).toBeVisible();
			await sheet.getByRole('textbox', { name: 'Host' }).fill('crm.fernhill.example');
			await sheet.getByRole('button', { name: 'Keep secret' }).click();
			await expect(sheet.getByText('Secret token kept.')).toBeVisible();
			await expect(sheet.getByRole('row', { name: /token/ })).toContainText('crm.fernhill.example');
			await expect(page.getByText('e2e-only-value')).toHaveCount(0);
			await sheet.getByRole('row', { name: /token/ }).getByRole('button', { name: 'Remove…' }).click();
			await confirm(page, 'Remove the secret token?', 'Remove');
			await expect(sheet.getByRole('row', { name: /token/ })).toHaveCount(0);
		});
	});

	test('a menu option is a key, what the caller hears and where it goes, without an expression', async ({
		page
	}) => {
		await newFlow(page, 'E2E options', '871', /^Menu/);
		await step(page, 'Ask for a key').click();
		const options = page.getByRole('group', { name: 'Options' });
		await expect(options.getByRole('combobox', { name: 'What the caller hears' }).nth(1)).toHaveValue(
			'ivr.option_support'
		);
		await options.getByRole('button', { name: 'Add an option' }).click();
		const key = options.getByRole('combobox', { name: 'Key', exact: true }).nth(2);
		const says = options.getByRole('combobox', { name: 'What the caller hears' }).nth(2);
		await expect(key).toHaveValue('3');
		// A key two options have cannot be picked
		expect(await key.locator('option').allTextContents()).toEqual([
			'3',
			'4',
			'5',
			'6',
			'7',
			'8',
			'9',
			'0',
			'*',
			'#'
		]);
		await says.selectOption({ label: 'For accounts and billing, press 3.' });
		await options.getByRole('combobox', { name: 'Where it goes' }).nth(2).selectOption({ index: 2 });
		await key.selectOption('5');
		await expect(says.locator('option:checked')).toHaveText('For accounts and billing, press 5.');
		await expect(flow(page).getByText('Presses 5', { exact: true })).toBeVisible();
		await saveDraft(page);
		const { draft, findings } = await draftOf(page);
		const menu = draft.nodes.find((n) => n.id === 'menu');
		expect(menu?.config.options).toEqual(['1', '2', '5']);
		expect(menu?.config.prompts).toContainEqual({ prompt: 'ivr.option_accounts', vars: { key: "'5'" } });
		expect(draft.edges.some((e) => e.from === 'menu' && e.port === '5')).toBe(true);
		expect(findings.filter((f) => f.severity === 'error')).toEqual([]);
		await options.getByRole('button', { name: 'Remove the option on 5' }).click();
		await expect(flow(page).getByText('Presses 5', { exact: true })).toHaveCount(0);
		await expectNoAxeViolations(page);
		await deleteFlow(page, 'E2E options');
	});

	test('a condition is built from parts, reads in words on its line, and can be written instead', async ({
		page
	}) => {
		await newFlow(page, 'E2E condition', '874', /^An empty flow/);
		await addStep(page, openEnds(page), 'Check something');
		const p = panel(page, 'Check something');
		await p.getByRole('combobox', { name: 'What to check' }).selectOption('caller.number');
		await p.getByRole('combobox', { name: 'How to compare' }).selectOption('starts');
		await p.getByRole('textbox', { name: 'Compare with' }).fill('+4930');
		await expect(flow(page).getByText("The caller's number starts with +4930")).toBeVisible();
		await p.getByRole('button', { name: 'Write as expression' }).click();
		const written = p.getByRole('textbox', { name: 'Condition' });
		await expect(written).toHaveValue("starts_with(caller.number, '+4930')");
		await written.fill("len(caller.number) > 5 && caller.name == 'Lea'");
		// More than the parts can say stays an expression, as it is written
		await expect(p.getByRole('button', { name: 'Build from parts' })).toHaveCount(0);
		await expect(flow(page).getByText("len(caller.number) > 5 && caller.name == 'Lea'")).toBeVisible();
		await expectNoAxeViolations(page);
		await deleteFlow(page, 'E2E condition');
	});

	test('a problem shows at the end of its line, the count goes there, and the way is sent on', async ({
		page
	}) => {
		await openFlow(page, 'Support triage');
		await page.getByRole('button', { name: 'Publish…' }).click();
		const d = dialog(page, 'Publish the draft?');
		await expect(d.getByText(/Fix the error first/)).toBeVisible();
		await d.getByRole('button', { name: 'Show the first error' }).click();
		await expect(openEnds(page)).toBeFocused();
		await step(page, 'Ask for a key').click();
		await expect(page.getByText('Nothing happens yet at: Wrong key.')).toBeVisible();
		await page.getByRole('button', { name: '1 problem', exact: true }).click();
		await expect(openEnds(page)).toBeFocused();
		await openEnds(page).click();
		await picker(page).getByRole('option', { name: 'Go on at another step' }).click();
		await picker(page).getByRole('option', { name: 'Hang up' }).click();
		// Both ways lead to the goodbye now, so they share one line
		await expect(flow(page).getByText('No key or Wrong key')).toBeVisible();
		await saveDraft(page);
		await expect(page.getByRole('button', { name: /problems?$/ })).toHaveCount(0);
	});

	test('a setting that is empty is named at the setting, and the count puts the keyboard there', async ({
		page
	}) => {
		await newFlow(page, 'E2E mail', '884', /^Closed hours/);
		await expect(step(page, 'Check the office hours: ')).toBeVisible();
		await expect(step(page, 'Put the call through (no destination chosen yet)')).toBeVisible();
		await step(page, 'Send a mail (no address yet)').click();
		const attach = page.getByRole('combobox', { name: 'Attach the recording' });
		await expect(attach).toHaveValue('message');
		await expect(attach.locator('option')).toHaveText(['No', 'message']);
		const to = page.getByRole('textbox', { name: 'To', exact: true });
		await expect(to).toHaveAttribute('aria-invalid', 'true');
		await to.fill('{{caller.number}}@fernhill.example');
		await saveDraft(page);
		await expect(
			page.getByText('A mail with a recording goes to one address typed out here, without variables.').first()
		).toBeVisible();
		await to.fill('office@fernhill.example');
		await saveDraft(page);
		await expect(to).not.toHaveAttribute('aria-invalid', 'true');
		await page.getByRole('button', { name: '1 problem', exact: true }).click();
		await expect(page.getByRole('combobox', { name: /^Destination/ })).toBeFocused();
		await deleteFlow(page, 'E2E mail');
	});

	test('a queue check goes three ways, and a try asks how the queue looks when the call is there', async ({
		page
	}) => {
		await newFlow(page, 'E2E queue', '878', /^An empty flow/);
		await addStep(page, openEnds(page), 'Check a queue');
		await page.getByRole('combobox', { name: 'Queue' }).selectOption({ index: 1 });
		await addStep(page, openEnds(page).first(), 'Hang up');
		await addStep(page, openEnds(page).first(), 'Say something');
		await page.getByRole('combobox', { name: 'What the caller hears, line 1' }).fill('closed');
		await page.getByRole('option', { name: 'Our office is closed at the moment.' }).click();
		await addStep(page, openEnds(page).first(), 'Hang up');
		await page.getByRole('button', { name: 'Try it' }).click();
		const tryIt = panel(page, 'Try it');
		const nobody = tryIt.getByRole('button', { name: 'Nobody is logged in' });
		await expect(nobody).toBeVisible();
		const req = nextRequest(page, 'POST', /\/api\/call-flows\/\d+\/test$/);
		await nobody.click();
		const script = bodyOf(await req).script as { queues: Record<string, unknown> };
		expect(Object.values(script.queues)).toEqual([{ free: 0, logged_in: 0 }]);
		await expect(
			tryIt
				.getByRole('list', { name: 'What the caller hears' })
				.getByText('“Our office is closed at the moment.”')
		).toBeVisible();
		await tryIt.getByRole('button', { name: 'Close', exact: true }).click();
		await deleteFlow(page, 'E2E queue');
	});

	test('an SMS and a webhook event are listed by a try, which sends nothing', async ({ page }) => {
		await newFlow(page, 'E2E messages', '875', /^An empty flow/);
		await addStep(page, openEnds(page), 'Send an SMS');
		await expect(page.getByRole('textbox', { name: 'To', exact: true })).toHaveValue('{{caller.number}}');
		await page.getByRole('textbox', { name: 'Text', exact: true }).fill('Thanks for calling');
		await expect(step(page, 'SMS to the caller: Thanks for calling')).toBeVisible();
		await addStep(page, openEnds(page), 'Tell the webhooks');
		await page.getByRole('textbox', { name: 'Event name' }).fill('order_checked');
		await addStep(page, openEnds(page), 'Hang up');
		await page.getByRole('button', { name: 'Try it' }).click();
		const tryIt = panel(page, 'Try it');
		await expect(tryIt.getByRole('heading', { name: 'Messages it would send' })).toBeVisible();
		await expect(tryIt.getByText(/^SMS to \+\d+: Thanks for calling$/)).toBeVisible();
		await expect(tryIt.getByText('Webhook event order_checked', { exact: true })).toBeVisible();
		await deleteFlow(page, 'E2E messages');
	});

	test('a step runs another flow, and its two ways part in the settings', async ({ page }) => {
		await newFlow(page, 'E2E runs another', '876', /^An empty flow/);
		await addStep(page, openEnds(page), 'Run another flow');
		const flowPick = page.getByRole('combobox', { name: /^Flow/ });
		// The flow itself is not offered
		await expect(flowPick.locator('option', { hasText: 'E2E runs another' })).toHaveCount(0);
		await flowPick.selectOption({ label: 'After hours messages (681)' });
		await expect(step(page, 'Run the flow After hours messages (681)')).toBeVisible();
		await addStep(page, openEnds(page), 'Hang up');
		await step(page, 'Run the flow').click();
		await page.getByText('Where it goes on', { exact: true }).click();
		await page.getByRole('combobox', { name: 'Failed' }).selectOption({ label: 'Add step' });
		await pick(page, 'Say something');
		await expect(flow(page).getByText('Came back', { exact: true })).toBeVisible();
		await deleteFlow(page, 'E2E runs another');
	});

	test('the survey after the call hangs under the transfer; recording is asked for with a key', async ({
		page
	}) => {
		await newFlow(page, 'E2E survey', '880', /^Survey after the call/);
		await expect(step(page, 'Put the call through (no destination chosen yet)')).toBeVisible();
		await expect(flow(page).getByText('After the call', { exact: true })).toBeVisible();
		await expect(step(page, 'Ask for a key')).toBeVisible();
		await deleteFlow(page, 'E2E survey');
		await newFlow(page, 'E2E consent', '880', /^Ask before recording/);
		// Only the key 1 records (P100)
		await expect(flow(page).getByText('Presses 1', { exact: true })).toBeVisible();
		await expect(step(page, 'Record the call once someone answers')).toBeVisible();
		await step(page, 'Do not record the conversation').click();
		await expect(page.getByText('Voice messages and speech input are recorded separately.')).toBeVisible();
		await deleteFlow(page, 'E2E consent');
	});

	test('leaving with changes that are not saved asks first, and a search finds a step', async ({ page }) => {
		await openFlow(page, 'Order line');
		await page.keyboard.press('Control+f');
		await page.getByRole('searchbox', { name: 'Search in this flow' }).fill('shipped');
		await page.keyboard.press('Enter');
		await expect(flow(page).locator('.is-over')).toHaveCount(1);
		await page.keyboard.press('Escape');
		await step(page, 'Ask for 4 to 10 digits').click();
		await page.getByRole('spinbutton', { name: 'Fewest digits' }).fill('5');
		await expect(step(page, 'Ask for 5 to 10 digits')).toBeVisible();
		await page.getByRole('link', { name: 'All call flows' }).click();
		await confirm(page, 'Leave without saving?', 'Leave');
		await expect(page.getByRole('row', { name: /Order line/ })).toBeVisible();
	});
});

test.describe('call flows as a user', () => {
	test.use({ role: 'user' });

	test('the page is closed', async ({ page }) => {
		await page.goto('/call-flows');
		await expect(page.getByRole('heading', { level: 1, name: 'Call flows' })).toHaveCount(0);
	});
});
