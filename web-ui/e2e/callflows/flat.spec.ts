/**
 * The call flow editor stays flat (design/console/README.md, "Flat") in
 * every state a person works in, not only as it opens: the map, a step's
 * settings, the step picker, a try-out, the publish dialog and the list, at
 * 1440 px in light and at 390 px in dark. Also: one filled action on the
 * page, and the things a person presses all the time are large enough to
 * hit.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test callflows/flat
 */
import type { Page } from '@playwright/test';
import { test, expect } from '../fixtures.ts';
import { findFlatViolations, type FlatAllow } from '../flat/flat-rules.ts';
import { SEEDED_FLOWS, flow, openFlow, panel, picker, plus, show, step } from './actions.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');

const ALLOW: FlatAllow[] = [
	{
		selector: '.map .world',
		kinds: ['box', 'outlined'],
		reason: "the steps on the map are drawn shapes, like a chart's plot area, not containers"
	}
];

async function flat(page: Page, where: string): Promise<string[]> {
	await page.mouse.move(1, page.viewportSize()!.height - 1);
	await page.waitForTimeout(250);
	return (await page.evaluate(findFlatViolations, ALLOW)).map(
		(v) => `${where} ${v.kind}: ${v.path} (${v.why}) "${v.text}"`
	);
}

const RUNS = [
	{ width: 1440, height: 900, scheme: 'light' as const },
	{ width: 390, height: 844, scheme: 'dark' as const }
];

for (const run of RUNS) {
	test(`the editor at ${run.width} px in ${run.scheme} has no bars, cards or outlined buttons in any state`, async ({
		page,
		alone
	}) => {
		test.setTimeout(120_000);
		await alone(SEEDED_FLOWS);
		await page.setViewportSize({ width: run.width, height: run.height });
		await page.emulateMedia({ colorScheme: run.scheme, reducedMotion: 'reduce' });
		const found: string[] = [];
		await openFlow(page, 'Order line');
		const phone = run.width < 768;
		found.push(...(await flat(page, phone ? 'list' : 'map')));

		await plus(page, /^Add step after Looking it up/).click();
		await expect(picker(page)).toBeVisible();
		found.push(...(await flat(page, 'step picker')));
		await page.keyboard.press('Escape');

		await step(page, 'Ask for 4 to 10 digits').click();
		await expect(page.getByRole('spinbutton', { name: 'Fewest digits' })).toBeVisible();
		found.push(...(await flat(page, 'step settings')));
		await page.getByRole('button', { name: 'Close', exact: true }).click();

		await page.getByRole('button', { name: 'Try it' }).click();
		const tryIt = panel(page, 'Try it');
		await expect(tryIt.getByRole('button', { name: '1', exact: true })).toBeVisible();
		found.push(...(await flat(page, 'try-out')));
		await tryIt.getByRole('button', { name: 'Close', exact: true }).click();

		await page.getByRole('button', { name: 'Publish…' }).click();
		await expect(page.getByRole('dialog', { name: 'Publish the draft?' })).toBeVisible();
		found.push(...(await flat(page, 'publish dialog')));
		await page.keyboard.press('Escape');

		await show(page, phone ? 'map' : 'list');
		found.push(...(await flat(page, phone ? 'map' : 'list')));
		expect(found, 'looks the Flat rules rule out').toEqual([]);
	});
}

test('one filled action on the page: Save draft while there are changes, else Publish', async ({
	page,
	alone
}) => {
	await alone(SEEDED_FLOWS);
	await openFlow(page, 'Order line');
	const filled = page.locator('main .btn-primary');
	// Publish is filled while the draft has something to publish; another
	// spec may have published the order line already (#1018)
	const id = /call-flows\/(\d+)/.exec(page.url())?.[1] ?? '';
	const flow = (await (await page.request.get(`/api/call-flows/${id}`)).json()) as {
		data: { draft_changed: boolean };
	};
	if (flow.data.draft_changed) {
		await expect(filled).toHaveCount(1);
		await expect(filled).toHaveText(/Publish/);
	} else {
		await expect(page.getByRole('button', { name: 'Publish…' })).toBeDisabled();
		await expect(filled).toHaveCount(0);
	}
	await step(page, 'Ask for 4 to 10 digits').click();
	await page.getByRole('spinbutton', { name: 'Fewest digits' }).fill('5');
	await expect(filled).toHaveCount(1);
	await expect(filled).toHaveText(/Save draft/);
});

test('steps, lines and add buttons are large enough to hit at 390 px', async ({ page, alone }) => {
	await alone(SEEDED_FLOWS);
	await page.setViewportSize({ width: 390, height: 844 });
	await openFlow(page, 'Order line');
	for (const target of [
		step(page, 'Ask for 4 to 10 digits'),
		flow(page).getByRole('button', { name: /^Entry fits/ }),
		plus(page, /^Add step after Looking it up/)
	]) {
		const box = await target.boundingBox();
		expect(box, 'on screen').not.toBeNull();
		expect(box!.height, 'height').toBeGreaterThanOrEqual(44);
		expect(box!.width, 'width').toBeGreaterThanOrEqual(40);
	}
});
