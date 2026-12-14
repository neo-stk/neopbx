/**
 * The call flow designer stays flat (design/console/README.md, "Flat") in
 * every state a person works in, not only as it opens: the story, a step's
 * settings opened in place, the map, the add-step chooser, the try-out with
 * a result and the publish dialog, at 1440 px in light and at 390 px in
 * dark. Also: one filled action on the page, and the things a person
 * presses all the time (a step, a branch, add here) are large enough to hit.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test callflows/flat
 */
import type { Page } from '@playwright/test';
import { test, expect } from '../fixtures.ts';
import { findFlatViolations, type FlatAllow } from '../flat/flat-rules.ts';
import { openFlow, showMap, step, story } from './actions.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');

const ALLOW: FlatAllow[] = [
	{ selector: '.rail', kinds: ['box'], reason: 'the frame of the console (flat.spec.ts)' },
	{
		selector: '.search-trigger',
		kinds: ['outlined'],
		reason: "the top bar's search, drawn as a field (flat-rules.ts)"
	},
	{
		selector: '.canvas',
		kinds: ['box'],
		reason: "the map is a drawing of the flow, like a chart's plot area: drawn, not a container"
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
	test(`the designer at ${run.width} px in ${run.scheme} has no bars, cards or outlined buttons in any state`, async ({
		page
	}) => {
		test.setTimeout(120_000);
		await page.setViewportSize({ width: run.width, height: run.height });
		await page.emulateMedia({ colorScheme: run.scheme, reducedMotion: 'reduce' });
		const found: string[] = [];
		await openFlow(page, 'Order line');
		found.push(...(await flat(page, 'story')));

		await step(page, /^Ask for 4 to 10 digits/).click();
		await expect(page.getByRole('spinbutton', { name: 'Fewest digits' })).toBeVisible();
		found.push(...(await flat(page, 'step settings')));

		await story(page)
			.getByRole('button', { name: /^Add step after Looking it up/ })
			.click();
		const add = page.getByRole('dialog', { name: 'What should happen?' });
		await expect(add).toBeVisible();
		found.push(...(await flat(page, 'add-step chooser')));
		await page.keyboard.press('Escape');

		await page.getByRole('button', { name: 'Try it' }).click();
		const tryIt = page.getByRole('dialog', { name: 'Try it' });
		await tryIt.getByRole('textbox', { name: 'Keys the caller presses' }).fill('4711#');
		await tryIt.getByRole('button', { name: 'Run', exact: true }).click();
		await expect(tryIt.getByText('What the caller hears')).toBeVisible();
		found.push(...(await flat(page, 'try-out')));
		await tryIt.getByRole('button', { name: 'Close' }).first().click();

		await page.getByRole('button', { name: 'Publish…' }).click();
		await expect(page.getByRole('dialog', { name: 'Publish the draft?' })).toBeVisible();
		found.push(...(await flat(page, 'publish dialog')));
		await page.keyboard.press('Escape');

		await showMap(page);
		found.push(...(await flat(page, 'map')));
		expect(found, 'looks the Flat rules rule out').toEqual([]);
	});
}

test('one filled action on the page: Save draft while there are changes, else Publish', async ({ page }) => {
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
	await step(page, /^Ask for 4 to 10 digits/).click();
	await page.getByRole('spinbutton', { name: 'Fewest digits' }).fill('5');
	await expect(filled).toHaveCount(1);
	await expect(filled).toHaveText(/Save draft/);
});

test('steps, branches and add buttons are large enough to hit at 390 px', async ({ page }) => {
	await page.setViewportSize({ width: 390, height: 844 });
	await openFlow(page, 'Order line');
	for (const target of [
		step(page, /^Ask for 4 to 10 digits/),
		step(page, 'If the entry fits'),
		story(page).getByRole('button', { name: /^Add step after Looking it up/ })
	]) {
		const box = await target.boundingBox();
		expect(box, 'on screen').not.toBeNull();
		expect(box!.height, 'height').toBeGreaterThanOrEqual(44);
		expect(box!.width, 'width').toBeGreaterThanOrEqual(44);
	}
});
