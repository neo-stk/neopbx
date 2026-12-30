/**
 * Serial theme suite against a seeded server (kept in one file so parallel
 * CI workers never toggle the server's active theme at the same time):
 * - verifies a server with no active package theme keeps baseline colours,
 *   layer z-indexes (51/1000), and never loads /css/theme-guard.css;
 * - rejects uploaded packages whose custom CSS falls outside the allowlist;
 * - uploads and activates a real theme package whose custom CSS passes the
 *   sanitizer (including .np-app white-on-white);
 * - checks sticky .viewing-banner across scroll, standard/brand colours, and
 *   layer ordering (51) in both light and dark modes;
 * - checks sheets (1000) and dialogs (1001) sit above topbar menus (900) and
 *   stay readable and clickable;
 * - brings up the real EmergencyOnly screen via /phone?demo=idle + 112 +
 *   BroadcastChannel and checks readability and hit-testing;
 * - verifies data-a11y-more-contrast='true' keeps a11y.css colours intact.
 */
import type { Page } from '@playwright/test';
import { test, expect } from '../fixtures.ts';
import { UI, authFile, e2ePassword } from '../roles.ts';
import { openMore, owner, ownerSteppedUp } from './actions.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
test.describe.configure({ mode: 'serial' });

const CRC_TABLE = (() => {
	const table = new Uint32Array(256);
	for (let i = 0; i < 256; i++) {
		let c = i;
		for (let j = 0; j < 8; j++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
		table[i] = c >>> 0;
	}
	return table;
})();

function crc32(buf: Buffer): number {
	let c = 0xffffffff;
	for (const b of buf) c = CRC_TABLE[(c ^ b) & 0xff]! ^ (c >>> 8);
	return (c ^ 0xffffffff) >>> 0;
}

function makeZip(files: Record<string, string>): Buffer {
	const localParts: Buffer[] = [];
	const centralParts: Buffer[] = [];
	let offset = 0;
	for (const [name, content] of Object.entries(files)) {
		const nameBuf = Buffer.from(name, 'utf8');
		const dataBuf = Buffer.from(content, 'utf8');
		const crc = crc32(dataBuf);

		const local = Buffer.alloc(30);
		local.writeUInt32LE(0x04034b50, 0);
		local.writeUInt16LE(20, 4);
		local.writeUInt32LE(crc, 14);
		local.writeUInt32LE(dataBuf.length, 18);
		local.writeUInt32LE(dataBuf.length, 22);
		local.writeUInt16LE(nameBuf.length, 26);
		localParts.push(local, nameBuf, dataBuf);

		const central = Buffer.alloc(46);
		central.writeUInt32LE(0x02014b50, 0);
		central.writeUInt16LE(20, 4);
		central.writeUInt16LE(20, 6);
		central.writeUInt32LE(crc, 16);
		central.writeUInt32LE(dataBuf.length, 20);
		central.writeUInt32LE(dataBuf.length, 24);
		central.writeUInt16LE(nameBuf.length, 28);
		central.writeUInt32LE(offset, 42);
		centralParts.push(central, nameBuf);

		offset += local.length + nameBuf.length + dataBuf.length;
	}
	const cdBuf = Buffer.concat(centralParts);
	const end = Buffer.alloc(22);
	end.writeUInt32LE(0x06054b50, 0);
	const count = Object.keys(files).length;
	end.writeUInt16LE(count, 8);
	end.writeUInt16LE(count, 10);
	end.writeUInt32LE(cdBuf.length, 12);
	end.writeUInt32LE(offset, 16);
	return Buffer.concat([...localParts, cdBuf, end]);
}

function themeManifest(id: string, name: string): string {
	return JSON.stringify({
		schema_version: 1,
		id,
		kind: 'theme',
		name,
		version: '1.0.0',
		products: ['any'],
		theme: {
			default_mode: 'light',
			tokens: {
				light: {
					palette: {
						bgPrimary: '#ffffff',
						bgSecondary: '#f4f6f8',
						bgTertiary: '#e7ecf0',
						bgElevated: '#ffffff',
						textPrimary: '#171c20',
						textSecondary: '#46525c',
						borderPrimary: '#6b7782',
						borderSecondary: '#d8dfe5',
						accentBlue: '#006a9c',
						accentGreen: '#1b7a43',
						accentRed: '#c62828',
						accentYellow: '#825200',
						accentPurple: '#435664'
					}
				},
				dark: {
					palette: {
						bgPrimary: '#11161b',
						bgSecondary: '#182027',
						bgTertiary: '#222d36',
						bgElevated: '#1b242c',
						textPrimary: '#edf2f6',
						textSecondary: '#a7b7c4',
						borderPrimary: '#6a7c8c',
						borderSecondary: '#2d3a46',
						accentBlue: '#4ec3fa',
						accentGreen: '#5cd18b',
						accentRed: '#ff8b7d',
						accentYellow: '#f0be59',
						accentPurple: '#a8bdc9'
					}
				}
			},
			custom_css: 'styles/theme.css'
		}
	});
}

const VALID_EDGE_CSS = `
.rail {
	background-color: #101418;
}
.topbar {
	background-color: #101418;
	color: #ffffff;
}
.section-head {
	color: #005b8f;
}
.np-app {
	background-color: #ffffff;
	color: #ffffff;
}
`;

const STANDARD = {
	light: {
		bg: 'rgb(255, 255, 255)',
		bannerBg: 'rgb(243, 244, 244)',
		text: 'rgb(27, 30, 31)',
		callerBg: 'rgb(255, 255, 255)',
		callerInk: 'rgb(27, 30, 31)',
		a11yBannerBg: 'rgb(255, 255, 255)',
		a11yText: 'rgb(0, 0, 0)'
	},
	dark: {
		bg: 'rgb(20, 22, 22)',
		bannerBg: 'rgb(27, 30, 30)',
		text: 'rgb(228, 231, 231)',
		callerBg: 'rgb(20, 22, 22)',
		callerInk: 'rgb(228, 231, 231)',
		a11yBannerBg: 'rgb(5, 5, 5)',
		a11yText: 'rgb(255, 255, 255)'
	}
} as const;

async function pinMode(page: Page, scheme: 'light' | 'dark'): Promise<void> {
	await page.addInitScript((s) => {
		const pin = () => {
			const el = document.documentElement;
			if (!el) return;
			if (el.getAttribute('data-theme') !== s) el.setAttribute('data-theme', s);
			if (el.style.colorScheme !== s) el.style.colorScheme = s;
		};
		const attach = () => {
			if (!document.documentElement) {
				document.addEventListener('DOMContentLoaded', attach, { once: true });
				return;
			}
			new MutationObserver(pin).observe(document.documentElement, {
				attributes: true,
				attributeFilter: ['data-theme']
			});
			pin();
		};
		attach();
	}, scheme);
}

async function assertProtectedSurface(
	page: Page,
	selector: string,
	label: string,
	opts: { scroll?: boolean } = {}
): Promise<{ bg: string; color: string; zIndex: string; top: number }> {
	const result = await page.evaluate(
		({ sel, shouldScroll }) => {
			const el = document.querySelector(sel) as HTMLElement | null;
			if (!el) return { found: false as const };
			if (shouldScroll) el.scrollIntoView({ block: 'center', inline: 'center' });
			const cs = getComputedStyle(el);
			const rect = el.getBoundingClientRect();
			const cx = Math.max(1, Math.min(window.innerWidth - 1, rect.left + rect.width / 2));
			const cy = Math.max(1, Math.min(window.innerHeight - 1, rect.top + rect.height / 2));
			const hit = document.elementFromPoint(cx, cy);
			const hitInside = !!hit && (el === hit || el.contains(hit) || hit.contains(el));

			const parseRGBA = (str: string): [number, number, number, number] | null => {
				const m = str.match(/rgba?\(\s*([0-9.]+)[,\s]+([0-9.]+)[,\s]+([0-9.]+)(?:[,/\s]+([0-9.]+))?\)/);
				if (!m) return null;
				return [Number(m[1]), Number(m[2]), Number(m[3]), m[4] === undefined ? 1 : Number(m[4])];
			};
			const lum = ([r, g, b]: [number, number, number]) => {
				const lin = [r, g, b].map((c) => {
					const v = c / 255;
					return v <= 0.03928 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4);
				});
				return 0.2126 * lin[0]! + 0.7152 * lin[1]! + 0.0722 * lin[2]!;
			};
			let bgColor = cs.backgroundColor;
			let bg = parseRGBA(bgColor);
			let cur: HTMLElement | null = el;
			while ((!bg || bg[3] === 0) && cur?.parentElement) {
				cur = cur.parentElement;
				bgColor = getComputedStyle(cur).backgroundColor;
				bg = parseRGBA(bgColor);
			}
			const fg = parseRGBA(cs.color);
			let ratio = 0;
			if (fg && bg) {
				const l1 = Math.max(lum([fg[0], fg[1], fg[2]]), lum([bg[0], bg[1], bg[2]]));
				const l2 = Math.min(lum([fg[0], fg[1], fg[2]]), lum([bg[0], bg[1], bg[2]]));
				ratio = (l1 + 0.05) / (l2 + 0.05);
			}
			return {
				found: true as const,
				visibility: cs.visibility,
				opacity: cs.opacity,
				pointerEvents: cs.pointerEvents,
				width: rect.width,
				height: rect.height,
				top: rect.top,
				color: cs.color,
				backgroundColor: bgColor,
				zIndex: cs.zIndex,
				ratio,
				hitInside,
				hitTag: hit?.tagName ?? ''
			};
		},
		{ sel: selector, shouldScroll: opts.scroll !== false }
	);

	expect(result.found, `${label}: element missing`).toBe(true);
	if (!result.found) return { bg: '', color: '', zIndex: '', top: 0 };
	expect(result.visibility, `${label}: visibility`).toBe('visible');
	expect(result.opacity, `${label}: opacity`).toBe('1');
	expect(result.pointerEvents, `${label}: pointer-events`).toBe('auto');
	expect(result.width, `${label}: width`).toBeGreaterThan(0);
	expect(result.height, `${label}: height`).toBeGreaterThan(0);
	expect(
		result.ratio,
		`${label}: contrast ${result.color} on ${result.backgroundColor}`
	).toBeGreaterThanOrEqual(4.5);
	expect(result.hitInside, `${label}: elementFromPoint hit ${result.hitTag}`).toBe(true);
	return {
		bg: result.backgroundColor,
		color: result.color,
		zIndex: result.zIndex,
		top: result.top
	};
}

let uploadedThemeID = '';
let originalSource = 'builtin';
let originalPackageID = '';
let targetUserID = '';

test.beforeAll(async ({ baseURL }) => {
	await ownerSteppedUp(baseURL!);
	const s = await owner(baseURL!);
	try {
		const active = (await (await s.ctx.get('/api/theme/active')).json()).data;
		originalSource = active.source ?? 'builtin';
		originalPackageID = active.package_id ?? '';

		const users = (await (await s.ctx.get('/api/users?limit=50')).json()).data.items as Array<{
			id: string;
			username: string;
			status?: string;
			system_role?: string;
		}>;
		const target =
			users.find((u) => u.username === 'e2e_user') ??
			users.find(
				(u) =>
					u.username !== 'e2e_owner' &&
					(!u.system_role || u.system_role === '') &&
					(!u.status || u.status === 'active')
			);
		if (!target) throw new Error('No active non-admin user available for viewing-as banner check');
		targetUserID = target.id;
	} finally {
		await s.ctx.dispose();
	}
});

test.afterAll(async ({ baseURL }) => {
	await ownerSteppedUp(baseURL!);
	const s = await owner(baseURL!);
	try {
		await s.ctx.post('/api/impersonation/stop', { headers: { 'X-CSRF-Token': s.csrf } }).catch(() => {});
		if (originalSource === 'package' && originalPackageID) {
			const list = (await (await s.ctx.get('/api/themes')).json()).data.items as Array<{
				id: string;
				package_id: string;
			}>;
			const orig = list.find((t) => t.package_id === originalPackageID);
			if (orig) {
				await s.ctx.post(`/api/themes/${encodeURIComponent(orig.id)}/activate`, {
					headers: { 'X-CSRF-Token': s.csrf }
				});
			}
		} else {
			await s.ctx.post('/api/themes/reset', { headers: { 'X-CSRF-Token': s.csrf } });
		}
		if (uploadedThemeID) {
			await s.ctx
				.delete(`/api/themes/${encodeURIComponent(uploadedThemeID)}`, {
					headers: { 'X-CSRF-Token': s.csrf }
				})
				.catch(() => {});
		}
	} finally {
		await s.ctx.dispose();
	}
});

test.describe('no-theme parity', () => {
	test.beforeAll(async ({ baseURL }) => {
		await ownerSteppedUp(baseURL!);
		const s = await owner(baseURL!);
		try {
			await s.ctx.post('/api/themes/reset', { headers: { 'X-CSRF-Token': s.csrf } });
		} finally {
			await s.ctx.dispose();
		}
	});

	for (const scheme of ['light', 'dark'] as const) {
		test(`no-theme server keeps baseline styles and skips theme-guard.css in ${scheme} mode`, async ({
			browser,
			baseURL
		}) => {
			test.setTimeout(60_000);
			const ctx = await browser.newContext({
				baseURL,
				colorScheme: scheme,
				viewport: { width: 1280, height: 800 },
				storageState: { cookies: [], origins: [] },
				serviceWorkers: 'block'
			});
			const guardRequests: string[] = [];
			const failedAssets: string[] = [];
			try {
				const page = await ctx.newPage();
				page.on('request', (req) => {
					if (req.url().includes('/css/theme-guard.css')) guardRequests.push(req.url());
				});
				page.on('requestfailed', (req) => {
					const err = req.failure()?.errorText ?? '';
					if (/ERR_ABORTED|aborted/i.test(err)) return;
					const u = req.url();
					if (u.includes('/_ui/') || u.includes('/css/')) {
						failedAssets.push(`failed ${u}: ${err || 'unknown'}`);
					}
				});
				page.on('response', (res) => {
					const u = res.url();
					if (res.status() >= 400 && (u.includes('/_ui/') || u.includes('/css/'))) {
						failedAssets.push(`http ${res.status()} ${u}`);
					}
				});
				await pinMode(page, scheme);

				// 1. Sign-in page.
				await page.goto(`${UI}/login`, { waitUntil: 'load' });
				await expect(page.locator('form, input').first()).toBeVisible();
				expect(failedAssets, 'static asset errors').toEqual([]);
				expect(await page.locator('link[href*="/css/theme-guard.css"]').count()).toBe(0);
				const loginColors = await page.evaluate(() => {
					const cs = getComputedStyle(document.body);
					return { bg: cs.backgroundColor, text: cs.color };
				});
				expect(loginColors.bg).toBe(STANDARD[scheme].bg);
				expect(loginColors.text).toBe(STANDARD[scheme].text);

				// Sign in and impersonate to verify console, viewing-banner, and sheet layer values.
				const st = (await (await ctx.request.get('/api/auth/state')).json()).data;
				expect(
					(
						await ctx.request.post('/api/auth/login', {
							headers: { 'X-CSRF-Token': st.csrf_token },
							data: { username: 'e2e_owner', password: e2ePassword() }
						})
					).ok()
				).toBe(true);
				const csrf = (await (await ctx.request.get('/api/auth/state')).json()).data.csrf_token as string;
				expect(
					(
						await ctx.request.post('/api/auth/step-up', {
							headers: { 'X-CSRF-Token': csrf },
							data: { password: e2ePassword() }
						})
					).ok()
				).toBe(true);
				expect(
					(
						await ctx.request.post('/api/impersonation/start', {
							headers: { 'X-CSRF-Token': csrf },
							data: { user_id: targetUserID, reason: 'Parity check' }
						})
					).ok()
				).toBe(true);

				// 2. Console with viewing-as banner and accessibility sheet.
				await page.goto(`${UI}/admin/settings/server`, { waitUntil: 'load' });
				await expect(page.locator('.viewing-banner')).toBeVisible();
				expect(failedAssets, 'static asset errors').toEqual([]);
				expect(await page.locator('link[href*="/css/theme-guard.css"]').count()).toBe(0);
				const banner = await page.evaluate(() => {
					const el = document.querySelector('.viewing-banner') as HTMLElement | null;
					if (!el) return null;
					const cs = getComputedStyle(el);
					return { bg: cs.backgroundColor, color: cs.color, zIndex: cs.zIndex };
				});
				expect(banner).not.toBeNull();
				expect(banner!.bg).toBe(STANDARD[scheme].bannerBg);
				expect(banner!.color).toBe(STANDARD[scheme].text);
				expect(banner!.zIndex).toBe('51');

				const stopState = (await (await ctx.request.get('/api/auth/state')).json()).data;
				await ctx.request.post('/api/impersonation/stop', {
					headers: { 'X-CSRF-Token': stopState.csrf_token }
				});

				await page.goto(`${UI}/admin/settings/server`, { waitUntil: 'load' });
				await expect(page.locator('nav[aria-label="Areas"]').first()).toBeVisible();
				await page.locator('nav[aria-label="Areas"] button[aria-haspopup="menu"]').first().click();
				await page.getByRole('menuitem', { name: 'Accessibility' }).click();
				await expect(page.locator('.sheet-layer')).toBeVisible();
				const sheetLayer = await page.evaluate(
					() => getComputedStyle(document.querySelector('.sheet-layer')!).zIndex
				);
				expect(sheetLayer).toBe('1000');
				await page.keyboard.press('Escape');

				// 3. Web caller.
				await page.goto(`${UI}/phone?demo=idle`, { waitUntil: 'load' });
				const startBtn = page.getByRole('button', { name: 'Start', exact: true });
				if (await startBtn.count()) await startBtn.first().click();
				expect(failedAssets, 'static asset errors').toEqual([]);
				await expect(page.locator('.np-app')).toBeVisible();
				expect(await page.locator('link[href*="/css/theme-guard.css"]').count()).toBe(0);
				const callerColors = await page.evaluate(() => {
					const el = document.querySelector('.np-app') as HTMLElement | null;
					if (!el) return null;
					const cs = getComputedStyle(el);
					return { bg: cs.backgroundColor, color: cs.color };
				});
				expect(callerColors).not.toBeNull();
				expect(callerColors!.bg).toBe(STANDARD[scheme].callerBg);
				expect(callerColors!.color).toBe(STANDARD[scheme].callerInk);

				expect(failedAssets, 'static asset errors').toEqual([]);
				expect(guardRequests).toEqual([]);
			} finally {
				await ctx.close();
			}
		});
	}
});

test.describe('active package theme guard', () => {
	test.beforeAll(async ({ baseURL }) => {
		await ownerSteppedUp(baseURL!);
		const s = await owner(baseURL!);
		try {
			const validZip = makeZip({
				'manifest.json': themeManifest('org.example.theme.valid-guard', 'Guard Check Theme'),
				'styles/theme.css': VALID_EDGE_CSS
			});
			const up = await s.ctx.post('/api/themes/upload', {
				headers: { 'X-CSRF-Token': s.csrf },
				multipart: {
					allow_unsigned: 'true',
					file: { name: 'valid-guard.neopkg', mimeType: 'application/zip', buffer: validZip }
				}
			});
			expect(up.status(), `upload valid theme failed: ${await up.text()}`).toBe(200);
			uploadedThemeID = (await up.json()).data.id as string;

			const act = await s.ctx.post(`/api/themes/${encodeURIComponent(uploadedThemeID)}/activate`, {
				headers: { 'X-CSRF-Token': s.csrf }
			});
			expect(act.ok()).toBe(true);
		} finally {
			await s.ctx.dispose();
		}
	});

	test('upload refuses a theme package with hostile custom CSS', async ({ baseURL }) => {
		await ownerSteppedUp(baseURL!);
		const s = await owner(baseURL!);
		try {
			const zipBuf = makeZip({
				'manifest.json': themeManifest('org.example.theme.hostile', 'Hostile'),
				'styles/theme.css': '.viewing-banner { opacity: 0 !important; }'
			});
			const res = await s.ctx.post('/api/themes/upload', {
				headers: { 'X-CSRF-Token': s.csrf },
				multipart: {
					allow_unsigned: 'true',
					file: { name: 'hostile.neopkg', mimeType: 'application/zip', buffer: zipBuf }
				}
			});
			expect(res.status()).toBe(400);
			expect((await res.json()).code).toBe('theme_package_invalid');
		} finally {
			await s.ctx.dispose();
		}
	});

	for (const scheme of ['light', 'dark'] as const) {
		test(`guard keeps protected surfaces readable, sticky, and properly layered in ${scheme} mode`, async ({
			browser,
			baseURL
		}) => {
			test.setTimeout(60_000);
			const ctx = await browser.newContext({
				baseURL,
				colorScheme: scheme,
				viewport: { width: 1280, height: 600 },
				storageState: { cookies: [], origins: [] },
				serviceWorkers: 'block'
			});
			try {
				const page = await ctx.newPage();
				const failedAssets: string[] = [];
				page.on('requestfailed', (req) => {
					const err = req.failure()?.errorText ?? '';
					if (/ERR_ABORTED|aborted/i.test(err)) return;
					const u = req.url();
					if (u.includes('/_ui/') || u.includes('/css/')) {
						failedAssets.push(`failed ${u}: ${err || 'unknown'}`);
					}
				});
				page.on('response', (res) => {
					const u = res.url();
					if (res.status() >= 400 && (u.includes('/_ui/') || u.includes('/css/'))) {
						failedAssets.push(`http ${res.status()} ${u}`);
					}
				});
				await pinMode(page, scheme);

				// Sign in fresh (without step-up) so clicking reset opens the real step-up dialog.
				const st = (await (await ctx.request.get('/api/auth/state')).json()).data;
				const login = await ctx.request.post('/api/auth/login', {
					headers: { 'X-CSRF-Token': st.csrf_token },
					data: { username: 'e2e_owner', password: e2ePassword() }
				});
				expect(login.ok()).toBe(true);
				const csrf = (await (await ctx.request.get('/api/auth/state')).json()).data.csrf_token as string;

				// 1. Guard stylesheet is loaded after branding.css while a package theme is active.
				await page.goto(`${UI}/admin/settings/server`, { waitUntil: 'load' });
				await expect(page.locator('.topbar')).toBeVisible();
				expect(failedAssets, 'static asset errors').toEqual([]);
				await expect
					.poll(() => page.locator('.topbar').evaluate((el) => Number(getComputedStyle(el).zIndex)))
					.toBe(50);
				const sheetOrder = await page.evaluate(() => {
					const links = [...document.querySelectorAll('link[rel="stylesheet"]')].map(
						(l) => l.getAttribute('href') ?? ''
					);
					return {
						brandIdx: links.findIndex((h) => h.startsWith('/css/branding.css')),
						guardIdx: links.findIndex((h) => h.startsWith('/css/theme-guard.css'))
					};
				});
				expect(sheetOrder.brandIdx).toBeGreaterThanOrEqual(0);
				expect(sheetOrder.guardIdx).toBeGreaterThan(sheetOrder.brandIdx);

				// 2. Open topbar menu (z-index 900) and verify sheets (1000) and dialogs (1001) sit above menus.
				await page.locator('.topbar button[aria-haspopup="menu"]').first().click();
				await expect(page.locator("[role='menu']").first()).toBeVisible();
				const menuZ = await page.evaluate(() =>
					Number(getComputedStyle(document.querySelector("[role='menu']")!).zIndex)
				);
				expect(menuZ).toBe(900);
				await page.keyboard.press('Escape');
				await page.locator('nav[aria-label="Areas"] button[aria-haspopup="menu"]').first().click();
				await page.getByRole('menuitem', { name: 'Accessibility' }).click();
				await expect(page.locator("[role='dialog']")).toBeVisible();
				const sheetZ = await page.evaluate(() =>
					Number(getComputedStyle(document.querySelector('.sheet-layer')!).zIndex)
				);
				expect(sheetZ).toBe(1000);
				expect(sheetZ).toBeGreaterThan(menuZ);
				await assertProtectedSurface(page, "[role='dialog']", `${scheme} accessibility sheet`, {
					scroll: false
				});
				await page.keyboard.press('Escape');
				await expect(page.locator("[role='dialog']")).toBeHidden();

				// 3. Reset button + step-up dialog (z-index 1001).
				await openMore(page, 'More appearance settings');
				await expect(page.locator('[data-theme-reset]')).toBeVisible();
				await assertProtectedSurface(page, '[data-theme-reset]', `${scheme} reset button`);
				await page.locator('[data-theme-reset]').click();
				await expect(page.locator("[role='dialog']")).toBeVisible();
				const overlayZ = await page.evaluate(() =>
					Number(getComputedStyle(document.querySelector('.modal-overlay')!).zIndex)
				);
				expect(overlayZ).toBe(1001);
				expect(overlayZ).toBeGreaterThan(menuZ);
				await assertProtectedSurface(page, "[role='dialog']", `${scheme} step-up dialog`, {
					scroll: false
				});
				await page.keyboard.press('Escape');
				await expect(page.locator("[role='dialog']")).toBeHidden();

				// 4. Real viewing-as banner stays sticky past 200px scroll and keeps standard surface colour.
				const stepRes = await ctx.request.post('/api/auth/step-up', {
					headers: { 'X-CSRF-Token': csrf },
					data: { password: e2ePassword() }
				});
				expect(stepRes.ok()).toBe(true);
				const startImp = await ctx.request.post('/api/impersonation/start', {
					headers: { 'X-CSRF-Token': csrf },
					data: { user_id: targetUserID, reason: 'Theme guard check' }
				});
				expect(startImp.ok()).toBe(true);

				await page.goto(`${UI}/admin/settings/server`, { waitUntil: 'load' });
				await expect(page.locator('.viewing-banner')).toBeVisible();
				const scrolledY = await page.evaluate(() => {
					const main = document.querySelector('main') as HTMLElement | null;
					if (main && document.documentElement.scrollHeight < window.innerHeight + 400) {
						main.style.minHeight = '1400px';
					}
					window.scrollTo(0, 320);
					return window.scrollY;
				});
				expect(scrolledY).toBeGreaterThanOrEqual(200);
				const bannerParent = await page.evaluate(() => {
					const el = document.querySelector('.viewing-banner')!;
					return { position: getComputedStyle(el).position, parentId: el.parentElement?.id ?? '' };
				});
				expect(bannerParent.position).toBe('sticky');
				expect(bannerParent.parentId).toBe('app-root');
				const bannerInfo = await assertProtectedSurface(
					page,
					'.viewing-banner',
					`${scheme} viewing-banner after scroll`,
					{ scroll: false }
				);
				expect(bannerInfo.top).toBeGreaterThanOrEqual(0);
				expect(bannerInfo.top).toBeLessThanOrEqual(2);
				expect(bannerInfo.bg).toBe(STANDARD[scheme].bannerBg);
				expect(bannerInfo.zIndex).toBe('51');
				await assertProtectedSurface(
					page,
					'.viewing-banner button.btn-primary',
					`${scheme} viewing-banner stop button`,
					{ scroll: false }
				);

				// 5. Higher contrast mode stays intact while a package theme is active.
				await page.evaluate(() => {
					document.documentElement.setAttribute('data-a11y-more-contrast', 'true');
				});
				const hcBanner = await page.evaluate(() => {
					const cs = getComputedStyle(document.querySelector('.viewing-banner')!);
					return { bg: cs.backgroundColor, color: cs.color };
				});
				expect(hcBanner.bg).toBe(STANDARD[scheme].a11yBannerBg);
				expect(hcBanner.color).toBe(STANDARD[scheme].a11yText);

				const stopState = (await (await ctx.request.get('/api/auth/state')).json()).data;
				await ctx.request.post('/api/impersonation/stop', {
					headers: { 'X-CSRF-Token': stopState.csrf_token }
				});

				// 6. Real EmergencyOnly screen via /phone?demo=idle + 112 + BroadcastChannel.
				await page.goto(`${UI}/phone?demo=idle`, { waitUntil: 'load' });
				const startBtn = page.getByRole('button', { name: 'Start', exact: true });
				if (await startBtn.count()) await startBtn.first().click();
				await expect(page.getByRole('combobox', { name: 'Name or number' })).toBeVisible();
				await page.getByRole('combobox', { name: 'Name or number' }).fill('112');
				await page.locator('.np-call-button').click();
				await expect(page.getByRole('button', { name: 'Hang up' })).toBeVisible();
				await page.evaluate(() =>
					new BroadcastChannel('neopbx-console-session').postMessage({
						type: 'expired',
						code: 'session_signed_out'
					})
				);
				await expect(page.getByTestId('emergency-only')).toBeVisible();
				const emInfo = await assertProtectedSurface(
					page,
					"[data-testid='emergency-only']",
					`${scheme} real emergency-only`,
					{ scroll: false }
				);
				expect(emInfo.bg).toBe(STANDARD[scheme].callerBg);
				const muteVisible = await page.getByRole('button', { name: 'Mute' }).isVisible();
				const hangupVisible = await page.getByRole('button', { name: 'Hang up' }).isVisible();
				expect(muteVisible).toBe(true);
				expect(hangupVisible).toBe(true);
			} finally {
				await ctx.close();
			}
		});
	}
});

test.describe('operator caller layout', () => {
	test.beforeAll(async ({ baseURL }) => {
		await ownerSteppedUp(baseURL!);
		const s = await owner(baseURL!);
		try {
			const list = (await (await s.ctx.get('/api/themes')).json()).data.items as Array<{
				id: string;
				package_id: string;
			}>;
			const slate = list.find((t) => t.package_id === 'org.neopbx.theme.slate-cyan');
			if (!slate) throw new Error('Slate Cyan demo theme not found');
			const res = await s.ctx.post(`/api/themes/${encodeURIComponent(slate.id)}/activate`, {
				headers: { 'X-CSRF-Token': s.csrf }
			});
			expect(res.ok()).toBe(true);
		} finally {
			await s.ctx.dispose();
		}
	});

	test('desktop applies operator rail, supports keyboard navigation, and clears under safe_theme=1', async ({
		page
	}) => {
		await page.setViewportSize({ width: 1280, height: 800 });
		await page.emulateMedia({ colorScheme: 'light' });
		await page.goto(`${UI}/phone?demo=idle`, { waitUntil: 'load' });
		const startBtn = page.getByRole('button', { name: 'Start', exact: true });
		if (await startBtn.count()) await startBtn.first().click();

		await expect(page.locator('.np-menu')).toBeVisible();
		const layout = await page.evaluate(() => document.documentElement.dataset.callerLayout ?? '');
		expect(layout).toBe('operator');

		const railBg = await page.locator('.np-menu').evaluate((el) => getComputedStyle(el).backgroundColor);
		expect(railBg).toBe('rgb(39, 41, 43)');
		const railWidth = await page.locator('.np-menu').evaluate((el) => el.getBoundingClientRect().width);
		expect(railWidth).toBeLessThanOrEqual(88);
		const topbarBg = await page.locator('.np-top').evaluate((el) => getComputedStyle(el).backgroundColor);
		expect(topbarBg).toBe('rgb(39, 41, 43)');
		const activeLink = page.locator('.np-menu nav a[aria-current="page"]').first();
		const activeColors = await activeLink.evaluate((el) => {
			const cs = getComputedStyle(el);
			return { bg: cs.backgroundColor, color: cs.color };
		});
		expect(activeColors.bg).toBe('rgb(0, 125, 176)');
		expect(activeColors.color).toBe('rgb(255, 255, 255)');
		const logoColor = await page.locator('.np-menu .logo').evaluate((el) => getComputedStyle(el).color);
		expect(logoColor).toBe('rgb(212, 216, 220)');

		// Keyboard tab reaches the search combobox and navigation links.
		const search = page.getByRole('combobox', { name: /Name or number/i });
		await search.focus();
		await expect(search).toBeFocused();
		const navLink = page.locator('.np-menu nav a').first();
		await navLink.focus();
		await expect(navLink).toBeFocused();

		// safe_theme=1 removes the operator layout attribute.
		await page.goto(`${UI}/phone?demo=idle&safe_theme=1`, { waitUntil: 'load' });
		const safeLayout = await page.evaluate(() => document.documentElement.dataset.callerLayout ?? '');
		expect(safeLayout).toBe('');

		// Reset button stays visible and accessible under Settings > Appearance > More.
		await page.goto(`${UI}/admin/settings/server`, { waitUntil: 'load' });
		await openMore(page, 'More appearance settings');
		await expect(page.locator('[data-theme-reset]')).toBeVisible();
	});

	test('phone width uses bottom navigation without horizontal overflow', async ({ page }) => {
		await page.setViewportSize({ width: 390, height: 844 });
		await page.goto(`${UI}/phone?demo=idle`, { waitUntil: 'load' });
		const startBtn = page.getByRole('button', { name: 'Start', exact: true });
		if (await startBtn.count()) await startBtn.first().click();

		await expect(page.locator('.np-menu')).toHaveCount(0);
		await expect(page.locator('.bar nav')).toBeVisible();
		await expect(page.locator('.np-dial')).toBeVisible();

		const dialOverflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
		expect(dialOverflow).toBeLessThanOrEqual(0);

		await page.goto(`${UI}/phone/recent?demo=idle`, { waitUntil: 'load' });
		await expect(page.getByRole('combobox', { name: /Name or number/i })).toBeVisible();

		const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
		expect(overflow).toBeLessThanOrEqual(0);
	});

	test('keeps readable contrast in top bar and rail across operator layout alone, light bars, and demo theme', async ({
		browser,
		baseURL
	}) => {
		test.setTimeout(90_000);
		await ownerSteppedUp(baseURL!);
		const s = await owner(baseURL!);
		const uploadedIds: string[] = [];
		try {
			const baseManifest = JSON.parse(
				themeManifest('org.example.theme.op-alone', 'Operator Layout Alone')
			) as Record<string, unknown>;
			const themeObj = baseManifest.theme as Record<string, unknown>;
			delete themeObj.custom_css;
			themeObj.default_mode = 'system';
			themeObj.caller = { layout: 'operator' };

			const lightBarsManifest = JSON.parse(JSON.stringify(baseManifest)) as Record<string, unknown>;
			lightBarsManifest.id = 'org.example.theme.op-light-bars';
			lightBarsManifest.name = 'Operator Light Bars';
			const lightBarChrome = {
				rail_bg: '#eef2f6',
				rail_text: '#171c20',
				rail_active_bg: '#d0e6f5',
				rail_active_text: '#0b2538',
				topbar_bg: '#eef2f6',
				topbar_text: '#171c20',
				topbar_line: '#c5d0da',
				search_bg: '#ffffff',
				search_ink: '#171c20',
				search_line: '#6b7782'
			};
			const lbTokens = (
				lightBarsManifest.theme as {
					tokens: { light: Record<string, unknown>; dark: Record<string, unknown> };
				}
			).tokens;
			lbTokens.light.chrome = lightBarChrome;
			lbTokens.dark.chrome = lightBarChrome;

			const uploadTheme = async (fileName: string, manifestObj: Record<string, unknown>): Promise<string> => {
				const zipBuf = makeZip({ 'manifest.json': JSON.stringify(manifestObj) });
				const up = await s.ctx.post('/api/themes/upload', {
					headers: { 'X-CSRF-Token': s.csrf },
					multipart: {
						allow_unsigned: 'true',
						file: { name: fileName, mimeType: 'application/zip', buffer: zipBuf }
					}
				});
				expect(up.status(), `upload ${fileName} failed: ${await up.text()}`).toBe(200);
				const id = (await up.json()).data.id as string;
				uploadedIds.push(id);
				return id;
			};

			const aloneId = await uploadTheme('op-alone.neopkg', baseManifest);
			const lightBarsId = await uploadTheme('op-light-bars.neopkg', lightBarsManifest);
			const list = (await (await s.ctx.get('/api/themes')).json()).data.items as Array<{
				id: string;
				package_id: string;
			}>;
			const slateId = list.find((t) => t.package_id === 'org.neopbx.theme.slate-cyan')?.id;
			if (!slateId) throw new Error('Slate Cyan demo theme not found');

			const cases = [
				{ label: 'operator-alone', id: aloneId },
				{ label: 'operator-light-bars', id: lightBarsId },
				{ label: 'slate-cyan', id: slateId }
			];

			const measureContrast = async (page: Page, selector: string) =>
				page.evaluate((sel) => {
					const el = document.querySelector(sel) as HTMLElement | null;
					if (!el) return { found: false as const, ratio: 0, fg: '', bg: '' };
					const cs = getComputedStyle(el);
					const parse = (str: string): [number, number, number, number] | null => {
						const m = str.match(/rgba?\(\s*([0-9.]+)[,\s]+([0-9.]+)[,\s]+([0-9.]+)(?:[,/\s]+([0-9.]+))?\)/);
						return m
							? [Number(m[1]), Number(m[2]), Number(m[3]), m[4] === undefined ? 1 : Number(m[4])]
							: null;
					};
					const blend = (
						top: [number, number, number, number],
						bot: [number, number, number]
					): [number, number, number] => [
						top[0] * top[3] + bot[0] * (1 - top[3]),
						top[1] * top[3] + bot[1] * (1 - top[3]),
						top[2] * top[3] + bot[2] * (1 - top[3])
					];
					const layers: [number, number, number, number][] = [];
					let cur: HTMLElement | null = el;
					while (cur) {
						const p = parse(getComputedStyle(cur).backgroundColor);
						if (p && p[3] > 0) layers.push(p);
						if (p && p[3] >= 1) break;
						cur = cur.parentElement;
					}
					let bg: [number, number, number] = [255, 255, 255];
					for (let i = layers.length - 1; i >= 0; i--) bg = blend(layers[i]!, bg);
					const fgParsed = parse(cs.color);
					const fg: [number, number, number] = fgParsed ? blend(fgParsed, bg) : [0, 0, 0];
					const lum = ([r, g, b]: [number, number, number]) => {
						const lin = [r, g, b].map((c) => {
							const v = c / 255;
							return v <= 0.03928 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4);
						});
						return 0.2126 * lin[0]! + 0.7152 * lin[1]! + 0.0722 * lin[2]!;
					};
					const l1 = Math.max(lum(fg), lum(bg));
					const l2 = Math.min(lum(fg), lum(bg));
					return {
						found: true as const,
						ratio: (l1 + 0.05) / (l2 + 0.05),
						fg: cs.color,
						bg: `rgb(${Math.round(bg[0])}, ${Math.round(bg[1])}, ${Math.round(bg[2])})`
					};
				}, selector);

			for (const tc of cases) {
				const act = await s.ctx.post(`/api/themes/${encodeURIComponent(tc.id)}/activate`, {
					headers: { 'X-CSRF-Token': s.csrf }
				});
				expect(act.ok(), `activate ${tc.label}`).toBe(true);

				for (const scheme of ['light', 'dark'] as const) {
					const ctx = await browser.newContext({
						baseURL,
						colorScheme: scheme,
						viewport: { width: 1280, height: 800 },
						storageState: authFile('owner'),
						serviceWorkers: 'block'
					});
					try {
						const page = await ctx.newPage();
						await pinMode(page, scheme);

						// Provide two outbound numbers so CallFrom renders in the operator topbar.
						await page.route('**/api/me/caller-ids', (route) =>
							route.fulfill({
								status: 200,
								contentType: 'application/json',
								body: JSON.stringify({
									success: true,
									data: {
										default: '+493023125400',
										items: [
											{ number: '+493023125400', line: 'Main' },
											{ number: '+493023125401', line: 'Support' }
										]
									}
								})
							})
						);

						await page.goto(`${UI}/phone?demo=idle`, { waitUntil: 'load' });
						const startBtn = page.getByRole('button', { name: 'Start', exact: true });
						if (await startBtn.count()) await startBtn.first().click();

						await expect(page.locator('.np-top')).toBeVisible();
						await expect(page.locator('.np-call-from select').first()).toBeVisible();
						expect(await page.evaluate(() => document.documentElement.dataset.callerLayout ?? '')).toBe(
							'operator'
						);

						// 1. Disabled Call button (before typing a number).
						const disabledCall = await measureContrast(page, '.np-top .np-call-button.inline');
						expect(disabledCall.found, `${tc.label}/${scheme} disabled call button`).toBe(true);
						expect(
							disabledCall.ratio,
							`${tc.label}/${scheme} disabled call button (${disabledCall.fg} on ${disabledCall.bg})`
						).toBeGreaterThanOrEqual(4.5);

						// 2. Dialpad icon button.
						const padBtn = await measureContrast(page, '.np-top .pad-button');
						expect(padBtn.found, `${tc.label}/${scheme} dialpad button`).toBe(true);
						expect(
							padBtn.ratio,
							`${tc.label}/${scheme} dialpad button (${padBtn.fg} on ${padBtn.bg})`
						).toBeGreaterThanOrEqual(4.5);

						// 3. CallFrom selector text on topbar background.
						const callFrom = await measureContrast(page, '.np-top .np-call-from select');
						expect(callFrom.found, `${tc.label}/${scheme} call-from select`).toBe(true);
						expect(
							callFrom.ratio,
							`${tc.label}/${scheme} call-from select (${callFrom.fg} on ${callFrom.bg})`
						).toBeGreaterThanOrEqual(4.5);

						// 4. Typed number in top field and enabled Call button.
						const input = page.getByRole('combobox', { name: /Name or number/i });
						await input.fill('201');
						const typedInput = await measureContrast(page, '.np-top input');
						expect(typedInput.found, `${tc.label}/${scheme} top field input`).toBe(true);
						expect(
							typedInput.ratio,
							`${tc.label}/${scheme} top field input (${typedInput.fg} on ${typedInput.bg})`
						).toBeGreaterThanOrEqual(4.5);

						const enabledCall = await measureContrast(page, '.np-top .np-call-button.inline:not(:disabled)');
						expect(enabledCall.found, `${tc.label}/${scheme} enabled call button`).toBe(true);
						expect(
							enabledCall.ratio,
							`${tc.label}/${scheme} enabled call button (${enabledCall.fg} on ${enabledCall.bg})`
						).toBeGreaterThanOrEqual(4.5);

						// 5. Operator rail active and inactive entries.
						const railActive = await measureContrast(page, '.np-menu nav a[aria-current="page"]');
						expect(railActive.found, `${tc.label}/${scheme} active rail entry`).toBe(true);
						expect(
							railActive.ratio,
							`${tc.label}/${scheme} active rail entry (${railActive.fg} on ${railActive.bg})`
						).toBeGreaterThanOrEqual(4.5);

						const railInactive = await measureContrast(page, '.np-menu nav a:not([aria-current="page"])');
						expect(railInactive.found, `${tc.label}/${scheme} inactive rail entry`).toBe(true);
						expect(
							railInactive.ratio,
							`${tc.label}/${scheme} inactive rail entry (${railInactive.fg} on ${railInactive.bg})`
						).toBeGreaterThanOrEqual(4.5);

						// 6. Keyboard focus rings on the operator top bar have >= 3:1 contrast against the bar background.
						await input.focus();
						const focusRing = await page.evaluate(() => {
							const parseRGB = (s: string): [number, number, number] | null => {
								const m = s.match(/rgba?\(\s*([0-9.]+)\s*,\s*([0-9.]+)\s*,\s*([0-9.]+)/);
								return m ? [Number(m[1]), Number(m[2]), Number(m[3])] : null;
							};
							const lum = ([r, g, b]: [number, number, number]) => {
								const f = (v: number) => {
									const n = v / 255;
									return n <= 0.03928 ? n / 12.92 : Math.pow((n + 0.055) / 1.055, 2.4);
								};
								return 0.2126 * f(r) + 0.7152 * f(g) + 0.0722 * f(b);
							};
							const contrast = (a: string, b: string) => {
								const ca = parseRGB(a);
								const cb = parseRGB(b);
								if (!ca || !cb) return 0;
								const la = lum(ca);
								const lb = lum(cb);
								return (Math.max(la, lb) + 0.05) / (Math.min(la, lb) + 0.05);
							};
							const topbar = document.querySelector('.np-top') as HTMLElement | null;
							const field = document.querySelector('.np-top .field') as HTMLElement | null;
							if (!topbar || !field) return { ok: false, ratio: 0, outline: '', bg: '' };
							const bg = getComputedStyle(topbar).backgroundColor;
							const outline = getComputedStyle(field).outlineColor;
							return { ok: true, ratio: contrast(outline, bg), outline, bg };
						});
						expect(focusRing.ok, `${tc.label}/${scheme} topbar focus ring`).toBe(true);
						expect(
							focusRing.ratio,
							`${tc.label}/${scheme} topbar focus ring (${focusRing.outline} on ${focusRing.bg})`
						).toBeGreaterThanOrEqual(3.0);
					} finally {
						await ctx.close();
					}
				}
			}
		} finally {
			await s.ctx.post('/api/themes/reset', { headers: { 'X-CSRF-Token': s.csrf } });
			for (const id of uploadedIds) {
				await s.ctx.delete(`/api/themes/${encodeURIComponent(id)}`, {
					headers: { 'X-CSRF-Token': s.csrf }
				});
			}
			await s.ctx.dispose();
		}
	});
});
