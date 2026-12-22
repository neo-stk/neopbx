/**
 * The live board's people against the fixture server (NEOPBX_FIXTURES=1):
 * they load once and follow the events, and since no event says that
 * someone was added, renamed, moved or removed, a reload of the board
 * loads them again once they are a minute old.
 */
import type { WebSocketRoute } from '@playwright/test';
import { test, expect } from '../fixtures.ts';
import { bodyOf, dialog, nextRequest, open } from '../people/actions.ts';

test.skip(process.env.NEOPBX_FIXTURES !== '1', 'the sample data is the fixture server’s');

test('a reload of the board loads its people again once they are a minute old (#850)', async ({ page }) => {
	await page.clock.install();
	let socket: WebSocketRoute | undefined;
	await page.routeWebSocket(/\/ws\/console-events/, (ws) => {
		socket = ws;
	});
	let boards = 0;
	let people = 0;
	page.on('request', (r) => {
		const path = new URL(r.url()).pathname;
		if (path === '/api/supervisor/live') boards++;
		if (path === '/api/supervisor/live/people') people++;
	});
	await open(page, '/supervisor/live', 'Live');
	await expect.poll(() => people).toBe(1);
	await expect.poll(() => socket).toBeTruthy();
	const callEnds = () => socket!.send(JSON.stringify({ type: 'call.ended', call: { id: 'gone' } }));

	// A reload soon after keeps the people
	const first = boards;
	callEnds();
	await page.clock.runFor(1_000);
	await expect.poll(() => boards).toBe(first + 1);
	expect(people).toBe(1);

	// A minute later the reload brings them again
	await page.clock.fastForward(61_000);
	callEnds();
	await page.clock.runFor(1_000);
	await expect.poll(() => boards).toBe(first + 2);
	await expect.poll(() => people).toBe(2);
});

test('sets a colleague’s status from the board and shows the list in one line each', async ({ page }) => {
	const status = (over: Record<string, unknown> = {}) => ({
		success: true,
		data: {
			extension_id: '2',
			number: '201',
			name: 'Jonas Weber',
			department_id: '1',
			status: 'available',
			message: '',
			until: null,
			revert_to: 'available',
			on_call: false,
			names: { custom_1: '', custom_2: '' },
			changed_at: null,
			...over
		}
	});
	await page.route(/\/api\/extensions\/\d+\/status$/, (route) =>
		route.fulfill({
			json:
				route.request().method() === 'PUT'
					? status(route.request().postDataJSON() as Record<string, unknown>)
					: status()
		})
	);
	await open(page, '/supervisor/live', 'Live');
	const agents = page.getByRole('region', { name: 'Agents' }).last();
	await agents
		.getByRole('button', { name: /^Actions for / })
		.first()
		.click();
	await page.getByRole('menuitem', { name: 'Set status' }).click();
	const sheet = dialog(page, '201 Jonas Weber');
	await sheet.getByRole('radio', { name: /^Away/ }).check();
	await sheet.getByLabel(/^Message/).fill('Back at 2 pm');
	const saved = nextRequest(page, 'PUT', /^\/api\/extensions\/\d+\/status$/);
	await sheet.getByRole('button', { name: 'Set status' }).click();
	expect(bodyOf(await saved)).toEqual({ status: 'away', message: 'Back at 2 pm' });
	await expect(sheet.getByText('Status set to Away.')).toBeVisible();
	await page.keyboard.press('Escape');

	const row = agents.locator('.agent-row').first();
	const tall = (await row.boundingBox())!.height;
	const compact = page.getByRole('button', { name: 'Compact' });
	await compact.click();
	await expect(compact).toHaveAttribute('aria-pressed', 'true');
	expect((await row.boundingBox())!.height).toBeLessThan(tall);
	await page.reload();
	await expect(page.getByRole('button', { name: 'Compact' })).toHaveAttribute('aria-pressed', 'true');
});
