import { expect, test, type Page, type Route, type WebSocketRoute } from '@playwright/test';
import { fileURLToPath } from 'node:url';
import { CONTROL, logConsole, openApp, phone, shot, signIn, waitIdle } from './harness.ts';

/**
 * A door station (docs/doors.md) with the web caller in Chromium against
 * NeoPBX's Asterisk and call engine: the station (206) rings Ada, the page
 * shows its camera before she answers, and Open the door sends the code to
 * the station as telephone events.
 *
 * As in devices.spec.ts the page's own calls are answered here from the
 * engine's, and the opening goes to the harness's engine as the server's
 * route does; the camera's picture is a file. The console has no link to
 * Asterisk either, so the spec sends the page the call events.
 */

test.beforeEach(async ({ page }) => {
	logConsole(page);
	await waitIdle();
	await signIn(page);
});

test.afterEach(async () => {
	await waitIdle();
});

interface EngineCall {
	id: string;
	state: string;
	device_id: string;
	door: string;
	door_opens: boolean;
}

/** Answers the page's own calls, camera and opening; the returned function sends it a call event. */
async function serveDoor(page: Page): Promise<(type: string) => void> {
	const sockets: WebSocketRoute[] = [];
	await page.routeWebSocket(/\/ws\/console-events/, (ws) => void sockets.push(ws));
	await page.route('**/api/me/calls?**', async (route: Route) => {
		const engine = (await (await fetch(`${CONTROL}/own-calls/ada`)).json()) as { calls: EngineCall[] };
		const now = new Date().toISOString();
		const items = engine.calls.map((c) => ({
			id: c.id,
			state: c.state,
			direction: 'internal',
			device_id: c.device_id,
			device_name: 'Chrome on Linux',
			ringing_device_ids: c.state === 'talking' ? [] : ['7001'],
			remote: {
				extension_id: 'door',
				extension: '206',
				name: 'Front door',
				device_id: 'door1',
				number: '206',
				trunk_id: ''
			},
			called: null,
			on_hold: false,
			emergency: false,
			help_line: false,
			movable: false,
			move: null,
			...(c.door
				? { door: { extension_id: 'door', name: 'Front door', can_open: c.door_opens, camera: true } }
				: {}),
			started_at: now,
			answered_at: now
		}));
		await route.fulfill({
			json: { success: true, data: { items, total: items.length, limit: 500, offset: 0 } }
		});
	});
	await page.route('**/api/calls/*/door/picture', (route) =>
		route.fulfill({
			path: fileURLToPath(new URL('./front-door.jpg', import.meta.url)),
			contentType: 'image/jpeg'
		})
	);
	await page.route('**/api/calls/*/door/open', async (route) => {
		const id = new URL(route.request().url()).pathname.split('/')[3];
		const res = await fetch(`${CONTROL}/own-calls/ada/open-door`, {
			method: 'POST',
			body: JSON.stringify({ target: id })
		});
		await route.fulfill(
			res.ok
				? { json: { success: true, data: {} } }
				: { status: 409, json: { success: false, error: 'door_not_opened' } }
		);
	});
	return (type) => {
		for (const ws of sockets) ws.send(JSON.stringify({ type }));
	};
}

test('the door rings with its camera, and Open the door sends its code to the station', async ({ page }) => {
	const event = await serveDoor(page);
	await openApp(page, '7001');
	const station = phone('door1');
	const camera = page.getByRole('img', { name: 'Camera of Front door' });
	const open = page.getByRole('button', { name: 'Open the door' });

	const call = await station.dial('201');
	const answer = page.getByRole('button', { name: 'Answer', exact: true });
	await expect(answer).toBeVisible({ timeout: 20_000 });
	event('call.ringing');
	await expect(camera).toBeVisible();
	await expect(open).toHaveCount(0);
	await shot(page, 'door-ringing');

	await answer.click();
	await call.do('wait-answered');
	event('call.answered');
	await expect(open).toBeVisible();
	await expect(camera).toBeVisible();
	await shot(page, 'door-call');
	// On a phone the picture leaves Hang up above both tab bars: a screen of 844 px, and the
	// 40 px of Mini window, which this browser has and a phone does not
	const size = page.viewportSize()!;
	await page.setViewportSize({ width: 390, height: 884 });
	// The page draws its narrow layout a moment after the resize and then loads the picture anew:
	// measured before that, Hang up is still where the wide layout has it
	const sections = page.getByRole('navigation', { name: 'Sections' });
	await expect.poll(async () => (await sections.boundingBox())?.y ?? 0).toBeGreaterThan(442);
	await expect(camera).toBeVisible();
	const end = await page.getByRole('button', { name: 'Hang up' }).boundingBox();
	const tabs = await sections.boundingBox();
	expect(end!.y + end!.height).toBeLessThanOrEqual(tabs!.y);
	await page.setViewportSize(size);
	await expect.poll(async () => (await sections.boundingBox())?.y ?? 884).toBeLessThan(442);

	await open.click();
	await call.do('wait-dtmf', { keys: '2580' });
	await expect(page.getByText('Door opened')).toBeVisible();
	await call.do('hangup');
	await expect(open).toHaveCount(0);
});
