/**
 * The console stays flat (design/console/README.md, "Flat"): every page of
 * the owner's navigation, opened on a seeded server, has no coloured bar at
 * an element's edge, no card or panel that is not a floating layer and no
 * outlined button. Each area is walked at 1440 px in light and at 390 px in
 * dark. ALLOW names the exceptions and why each one is allowed.
 *
 * The first test checks the checker on a page of its own, so it also runs
 * against the fixture server: it must find a bar, a card and an outlined
 * button, and must not flag a row list, a field or a dialog.
 *
 * The seeded server has no calls, so the live board is also checked with
 * calls up, a caller waiting, a parked call and a listen-in of one's own:
 * live-board-calls.json, recorded from a server with a simulated Asterisk,
 * goes into the board's answer.
 */
import fs from 'node:fs';
import type { Page } from '@playwright/test';
import { test, expect } from '../fixtures.ts';
import { UI, authFile } from '../roles.ts';
import { keptSession } from '../stack.ts';
import { ALLOW, findFlatViolations, type FlatAllow, type FlatViolation } from './flat-rules.ts';

/** The web caller is walked on its own below (CALLER_PAGES) */
const NOT_CONSOLE = /^\/phone\/?$/;

/** The web caller's own pages (docs/web-caller.md), drawn by the same rules */
const CALLER_PAGES = [
	'/phone',
	'/phone/recent',
	'/phone/team',
	'/phone/chat',
	'/phone/voicemail',
	'/phone/contacts',
	'/phone/settings',
	'/phone/history',
	// The call states through the demo line (builds with the component kit, as CI's): the round keys
	// are filled discs without a frame, the other call's actions and a strip's action are pills
	'/phone?demo=incoming',
	'/phone?demo=active',
	'/phone?demo=waiting',
	'/phone?demo=two'
];

/** What the web caller may keep besides ALLOW */
const CALLER_ALLOW: FlatAllow[] = [
	...ALLOW,
	{
		selector: '.np-key',
		kinds: ['outlined'],
		reason: "the dial pad's keys are a phone's keys: round outlined keys are how people find and hit them"
	},
	{
		selector: '.phone-bottom-rail',
		kinds: ['box'],
		reason: 'the area rail at phone width is the frame of the console, as .rail is on a wide screen'
	}
];

type Area = { id: string; href: string; entries: { href: string; tabs: { href: string }[] }[] };

async function pagesOf(page: Page, area: string): Promise<string[]> {
	const r = await page.request.get(`${UI}/api/console/bootstrap`);
	expect(r.ok(), 'bootstrap').toBe(true);
	const body = (await r.json()) as { data: { nav: Area[] } };
	const nav = body.data.nav.find((a) => a.id === area);
	if (!nav) return [];
	const hrefs = new Set<string>();
	for (const e of nav.entries) {
		hrefs.add(e.href.split('#')[0]!);
		for (const t of e.tabs) hrefs.add(t.href.split('#')[0]!);
	}
	if (area === 'phone') hrefs.add('/account');
	// A call with its recording's player and a transcript (the first call of the log has neither)
	if (area === 'supervisor') hrefs.add('/supervisor/calls/seed0103');
	return [...hrefs].filter((h) => !NOT_CONSOLE.test(h));
}

async function settle(page: Page): Promise<void> {
	// A page names itself with its first heading (a tab under Messaging starts with its own h2)
	await expect(page.locator('main').getByRole('heading').first()).toBeVisible({ timeout: 15_000 });
	// Loading states end; a page that waits for the phone engine keeps one, and is checked as it is
	await page
		.waitForFunction(() => !document.querySelector('[aria-busy="true"]'), undefined, { timeout: 5_000 })
		.catch(() => undefined);
	// Nothing hovered: a hovered row's fill is a state, not a surface
	await page.mouse.move(1, page.viewportSize()!.height - 1);
	await page.waitForTimeout(250);
}

test.describe('the checker', () => {
	test.use({ role: 'anonymous', viewport: { width: 1024, height: 768 } });

	test('finds bars, cards and outlined buttons, and leaves rows, fields and dialogs alone', async ({
		page
	}) => {
		await page.setContent(`<!doctype html><html><body style="background:#fff;font:14px sans-serif">
			<main>
				<div id="bar" style="border-left:3px solid #9a5b00;padding:8px"><p>Bar by border</p></div>
				<div id="pseudo" style="position:relative;padding:8px"><p>Bar by pseudo element</p></div>
				<div id="card" style="background:#f6f9f1;padding:8px"><h2>Card</h2><p>On a tint</p></div>
				<div id="framed" style="border:1px solid #ccc;padding:8px"><p>Framed</p><a href="#">Go</a></div>
				<fieldset id="fs"><legend>Group</legend><label>Name <input></label></fieldset>
				<button id="outlined" style="border:1px solid #888;background:transparent">Open mail</button>
				<button id="faced" aria-label="Mute" style="border:0;background:none"><span style="display:block;width:40px;height:40px;border:1px solid #888;border-radius:50%"><svg width="20" height="20"></svg></span>Mute</button>
				<button id="person" style="border:0;background:none"><span style="display:block;width:40px;height:40px;border:1px solid #888;border-radius:50%">MN</span>Mira Novak</button>
				<button id="disc" aria-label="Hold" style="border:0;background:none"><span style="display:block;width:40px;height:40px;border:0;border-radius:50%;background:#e8e9e8"><svg width="20" height="20"></svg></span>Hold</button>
				<ul id="rows" style="list-style:none;padding:0"><li style="border-bottom:1px solid #ddd"><p>Row</p></li></ul>
				<div id="field" style="border:1px solid #888;display:flex;height:36px"><input style="border:0"><button style="border:0;background:none">x</button></div>
				<button id="primary" style="border:1px solid #1f6feb;background:#1f6feb;color:#fff">Save</button>
				<div role="dialog" style="background:#fff;border:1px solid #ccc;box-shadow:0 4px 12px #0003"><h2>Dialog</h2><p>Floats</p>
					<div style="border:1px solid #ccc;padding:8px"><p>Boxed in a dialog</p></div>
				</div>
			</main>
			<style>#pseudo::before{content:'';position:absolute;left:0;top:0;bottom:0;width:3px;background:#c0272d}</style>
		</body></html>`);
		const found = await page.evaluate(findFlatViolations, [] as FlatAllow[]);
		const by = (kind: FlatViolation['kind']) => found.filter((v) => v.kind === kind).map((v) => v.text);
		expect(by('bar')).toEqual(['Bar by border', 'Bar by pseudo element']);
		expect(by('box')).toEqual(['Card On a tint', 'Framed Go', 'Group Name', 'Boxed in a dialog']);
		// A round key's framed face is an outline; a filled disc without a frame, or initials in a circle, are not
		expect(by('outlined')).toEqual(['Open mail', 'Mute']);
		// An allowed selector takes the element out, for the kinds it names only
		const allowed = await page.evaluate(findFlatViolations, [
			{ selector: '#card', kinds: ['box'], reason: 'test' }
		] as FlatAllow[]);
		expect(allowed.some((v) => v.text === 'Card On a tint')).toBe(false);
		expect(allowed.some((v) => v.text === 'Framed Go')).toBe(true);
		// Inside an open layer only: the dialog's own surface is fine, a box in it is not
		const inLayer = await page.evaluate(findFlatViolations, { allow: [], within: '[role="dialog"]' });
		expect(inLayer.map((v) => `${v.kind} ${v.text}`)).toEqual(['box Boxed in a dialog']);
	});
});

test.describe('console pages', () => {
	test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
	// Pages are walked for their looks; requests the stack without Asterisk refuses are not this test's concern
	test.use({ allowProblems: /./ });
	test.describe.configure({ mode: 'parallel' });

	const RUNS = [
		{ width: 1440, height: 900, scheme: 'light' as const },
		{ width: 390, height: 844, scheme: 'dark' as const }
	];
	for (const area of ['admin', 'supervisor', 'phone']) {
		for (const run of RUNS) {
			test(`${area} at ${run.width} px in ${run.scheme} has no bars, cards or outlined buttons`, async ({
				page
			}) => {
				test.setTimeout(10 * 60_000);
				await page.setViewportSize({ width: run.width, height: run.height });
				await page.emulateMedia({ colorScheme: run.scheme, reducedMotion: 'reduce' });
				const found: string[] = [];
				const check = async (href: string) => {
					await page.goto(`${UI}${href}`);
					await settle(page);
					for (const v of await page.evaluate(findFlatViolations, ALLOW)) {
						found.push(`${href} ${v.kind}: ${v.path} (${v.why}) "${v.text}"`);
					}
				};
				const pages = await pagesOf(page, area);
				for (const href of pages) {
					await check(href);
					// The first item's own page under a list (a person, a number, a line)
					const detail = await page.evaluate(
						({ base, known }) => {
							for (const a of document.querySelectorAll<HTMLAnchorElement>('main a[href]')) {
								const u = new URL(a.href, location.href);
								if (u.origin !== location.origin || !u.pathname.startsWith(base + '/')) continue;
								if (known.includes(u.pathname)) continue;
								return u.pathname;
							}
							return null;
						},
						{ base: `${UI}${href}`, known: pages.map((p) => `${UI}${p}`) }
					);
					if (detail) await check(detail.slice(UI.length));
				}
				expect(found, 'looks the Flat rules rule out').toEqual([]);
			});
		}
	}
});

// The call flows' list opens a flow from a table row, which the walk above does not follow
test.describe('the call flow designer', () => {
	test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
	test.use({ allowProblems: /./ });
	test.describe.configure({ mode: 'parallel' });

	const RUNS = [
		{ width: 1440, height: 900, scheme: 'light' as const },
		{ width: 390, height: 844, scheme: 'dark' as const }
	];
	for (const run of RUNS) {
		test(`a flow's story and map at ${run.width} px in ${run.scheme} have no bars, cards or outlined buttons`, async ({
			page
		}) => {
			await page.setViewportSize({ width: run.width, height: run.height });
			await page.emulateMedia({ colorScheme: run.scheme, reducedMotion: 'reduce' });
			const found: string[] = [];
			const check = async (where: string) => {
				await settle(page);
				for (const v of await page.evaluate(findFlatViolations, ALLOW)) {
					found.push(`${where} ${v.kind}: ${v.path} (${v.why}) "${v.text}"`);
				}
			};
			await page.goto(`${UI}/admin/incoming-calls/call-flows`);
			await settle(page);
			await page
				.locator('main')
				.getByRole('row', { name: /Order line/ })
				.click();
			await expect(page.locator('main h1')).toHaveText('Order line');
			await check('story');
			await page.getByRole('button', { name: /^Ask for 4 to 10 digits/ }).click();
			await check('a step opened');
			await page.getByRole('tab', { name: 'Map' }).click();
			await expect(page.getByRole('group', { name: 'Canvas' })).toBeVisible();
			await check('map');
			expect(found, 'looks the Flat rules rule out').toEqual([]);
		});
	}
});

test.describe('web caller pages', () => {
	test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
	test.use({ allowProblems: /./ });
	test.describe.configure({ mode: 'parallel' });

	const RUNS = [
		{ width: 1440, height: 900, scheme: 'light' as const },
		{ width: 390, height: 844, scheme: 'dark' as const }
	];
	for (const run of RUNS) {
		test(`the caller at ${run.width} px in ${run.scheme} has no bars, cards or outlined buttons`, async ({
			page
		}) => {
			test.setTimeout(5 * 60_000);
			await page.addInitScript(() => localStorage.setItem('neopbx_caller_first_run', 'done'));
			await page.setViewportSize({ width: run.width, height: run.height });
			await page.emulateMedia({ colorScheme: run.scheme, reducedMotion: 'reduce' });
			const found: string[] = [];
			for (const href of CALLER_PAGES) {
				await page.goto(`${UI}${href}`);
				await expect(page.locator('.np-app')).toBeVisible({ timeout: 15_000 });
				await page
					.waitForFunction(() => !document.querySelector('[aria-busy="true"]'), undefined, { timeout: 5_000 })
					.catch(() => undefined);
				// A demo call comes up a moment after the page; two calls need the second answered
				if (href.includes('demo=')) {
					await expect(page.locator('.np-incoming, .np-call').first()).toBeVisible({ timeout: 10_000 });
					if (href.endsWith('=two')) {
						// The demo answers the second call itself 100 ms after it rings: the
						// button can go while the click waits for it, which is fine
						const take = page.getByRole('button', { name: 'Hold and answer' });
						if (await take.isVisible()) await take.click({ timeout: 2_000 }).catch(() => undefined);
						await expect(page.locator('.np-call .other')).toBeVisible();
					}
				}
				await page.mouse.move(1, run.height - 1);
				await page.waitForTimeout(250);
				for (const v of await page.evaluate(findFlatViolations, CALLER_ALLOW)) {
					found.push(`${href} ${v.kind}: ${v.path} (${v.why}) "${v.text}"`);
				}
			}
			expect(found, 'looks the Flat rules rule out').toEqual([]);
		});
	}
});

test.describe('the live board with calls', () => {
	test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
	test.use({ allowProblems: /./ });

	const calls = JSON.parse(
		fs.readFileSync(new URL('./live-board-calls.json', import.meta.url), 'utf8')
	) as Record<string, unknown>;

	for (const run of [
		{ width: 1440, height: 900, scheme: 'light' as const },
		{ width: 390, height: 844, scheme: 'dark' as const }
	]) {
		test(`at ${run.width} px in ${run.scheme} has no bars, cards or outlined buttons, nor has its transfer sheet`, async ({
			page
		}) => {
			await page.route(
				(url) => url.pathname === `${UI}/api/supervisor/live`,
				async (route) => {
					const res = await route.fetch();
					const body = (await res.json()) as { data: Record<string, unknown> };
					await route.fulfill({ response: res, json: { ...body, data: { ...body.data, ...calls } } });
				}
			);
			await page.setViewportSize({ width: run.width, height: run.height });
			await page.emulateMedia({ colorScheme: run.scheme, reducedMotion: 'reduce' });
			await page.goto(`${UI}/supervisor/live`);
			await settle(page);
			const card = page.locator('.call-card[data-call-id]', { hasText: 'Ben Schulz' });
			await expect(card.getByRole('button', { name: 'End' })).toBeVisible();
			const found = (await page.evaluate(findFlatViolations, ALLOW)).map(
				(v) => `${v.kind}: ${v.path} (${v.why}) "${v.text}"`
			);
			await card.getByRole('button', { name: 'Transfer' }).click();
			await expect(page.getByRole('dialog', { name: 'Transfer call' })).toBeVisible();
			await page.waitForTimeout(400);
			for (const v of await page.evaluate(findFlatViolations, ALLOW)) {
				found.push(`transfer sheet ${v.kind}: ${v.path} (${v.why}) "${v.text}"`);
			}
			expect(found, 'looks the Flat rules rule out').toEqual([]);
		});
	}
});

test.describe('pages outside the console', () => {
	test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
	test.use({ role: 'anonymous', allowProblems: /./ });

	/** Signed out: sign-in, a password link, an invitation, the error page, a kiosk and a meeting's guest page */
	async function pages(baseURL: string): Promise<string[]> {
		const owner = await keptSession(baseURL, authFile('owner'));
		const room = (await (await owner.ctx.get('/api/meetings/personal')).json()) as { data: { link: string } };
		await owner.ctx.dispose();
		return [
			'/login',
			'/set-password',
			'/invite',
			'/error/404',
			'/error/500',
			'/kiosk',
			`/meet/${room.data.link}`
		];
	}

	for (const run of [
		{ width: 1440, height: 900, scheme: 'light' as const },
		{ width: 390, height: 844, scheme: 'dark' as const }
	]) {
		test(`at ${run.width} px in ${run.scheme} have no bars, cards or outlined buttons`, async ({
			page,
			baseURL
		}) => {
			test.setTimeout(3 * 60_000);
			await page.setViewportSize({ width: run.width, height: run.height });
			await page.emulateMedia({ colorScheme: run.scheme, reducedMotion: 'reduce' });
			const found: string[] = [];
			for (const href of await pages(baseURL!)) {
				await page.goto(`${UI}${href}`);
				// The kiosk page without a token has only its sentence, no heading
				await expect(page.locator('main').first()).toBeVisible({ timeout: 15_000 });
				await expect(page.locator('main').first()).not.toBeEmpty();
				await page.waitForTimeout(500);
				for (const v of await page.evaluate(findFlatViolations, ALLOW)) {
					found.push(`${href} ${v.kind}: ${v.path} (${v.why}) "${v.text}"`);
				}
			}
			expect(found, 'looks the Flat rules rule out').toEqual([]);
		});
	}
});

test.describe('a page a role may not open', () => {
	test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
	test.use({ role: 'user', allowProblems: /./ });

	test('names the start page it leads to, and is flat (#791)', async ({ page }) => {
		await page.goto(`${UI}/admin/people`);
		await expect(
			page.getByRole('heading', { level: 1, name: "You don't have access to this page" })
		).toBeVisible();
		await expect(page.getByRole('link', { name: 'Go to Phone' })).toHaveAttribute('href', `${UI}/phone`);
		expect(await page.evaluate(findFlatViolations, ALLOW)).toEqual([]);
	});
});
