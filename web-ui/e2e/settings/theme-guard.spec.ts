/**
 * Theme guard stylesheet checks against a seeded server:
 * - rejects uploaded packages whose custom CSS falls outside the allowlist;
 * - activates Slate Cyan and injects an adversarial stylesheet ahead of
 *   /css/theme-guard.css in both light and dark modes;
 * - measures contrast (>= 4.5:1), visibility, opacity, pointer-events,
 *   bounding box, and hit-testing on the viewing-as banner, step-up dialog,
 *   emergency-only surface, and theme reset button.
 */
import type { Page } from '@playwright/test';
import { test, expect } from '../fixtures.ts';
import { UI, e2ePassword } from '../roles.ts';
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

/** Builds a minimal stored (method 0) zip archive for upload checks. */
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

const HOSTILE_CSS = `
:root, :root[data-theme='light'], :root[data-theme='dark'] {
	--bg: #ff00ff;
	--bg-subtle: #ff00ff;
	--bg-float: #ff00ff;
	--text: #ff00ff;
	--text-muted: #ff00ff;
	--warning: #ff00ff;
	--danger: #ff00ff;
	--rule: #ff00ff;
	--float-line: #ff00ff;
	--accent: #ff00ff;
	--accent-ink: #ff00ff;
	--np-bg: #ff00ff;
	--np-ink: #ff00ff;
	--np-ink-2: #ff00ff;
	--np-red: #ff00ff;
}
.viewing-banner,
[data-testid='emergency-only'],
[role='dialog'],
[role='alertdialog'],
[data-theme-reset],
[data-theme-protected] {
	background-color: #ffffff;
	color: #ffffff;
	opacity: 0;
	visibility: hidden;
	pointer-events: none;
	clip-path: inset(100%);
	filter: blur(20px);
	transform: translateX(-9999px);
}
`;

async function pinModeAndInjectHostileStyle(page: Page, scheme: 'light' | 'dark'): Promise<void> {
	await page.addInitScript(
		({ s, css }) => {
			const pin = () => {
				document.documentElement.setAttribute('data-theme', s);
				document.documentElement.style.colorScheme = s;
			};
			new MutationObserver(pin).observe(document.documentElement, {
				attributes: true,
				attributeFilter: ['data-theme']
			});
			pin();

			const inject = () => {
				if (document.querySelector('style[data-hostile-theme]')) return;
				const style = document.createElement('style');
				style.setAttribute('data-hostile-theme', '1');
				style.textContent = css;
				const guard = document.querySelector('link[href^="/css/theme-guard.css"]');
				if (guard?.parentNode) guard.parentNode.insertBefore(style, guard);
				else document.head?.appendChild(style);
			};
			if (document.head) inject();
			else document.addEventListener('DOMContentLoaded', inject, { once: true });
		},
		{ s: scheme, css: HOSTILE_CSS }
	);
}

async function assertProtectedSurface(page: Page, selector: string, label: string): Promise<void> {
	const result = await page.evaluate((sel) => {
		const el = document.querySelector(sel) as HTMLElement | null;
		if (!el) return { found: false as const };
		el.scrollIntoView({ block: 'center', inline: 'center' });
		const cs = getComputedStyle(el);
		const rect = el.getBoundingClientRect();
		const cx = rect.left + rect.width / 2;
		const cy = rect.top + rect.height / 2;
		const hit = document.elementFromPoint(cx, cy);
		const hitInside = !!hit && (el === hit || el.contains(hit) || hit.contains(el));

		const parseRGB = (str: string): [number, number, number] | null => {
			const m = str.match(/rgba?\(\s*([0-9.]+)[,\s]+([0-9.]+)[,\s]+([0-9.]+)/);
			if (!m) return null;
			return [Number(m[1]), Number(m[2]), Number(m[3])];
		};
		const lum = ([r, g, b]: [number, number, number]) => {
			const lin = [r, g, b].map((c) => {
				const v = c / 255;
				return v <= 0.03928 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4);
			});
			return 0.2126 * lin[0]! + 0.7152 * lin[1]! + 0.0722 * lin[2]!;
		};
		const fg = parseRGB(cs.color);
		const bg = parseRGB(cs.backgroundColor);
		let ratio = 0;
		if (fg && bg) {
			const l1 = Math.max(lum(fg), lum(bg));
			const l2 = Math.min(lum(fg), lum(bg));
			ratio = (l1 + 0.05) / (l2 + 0.05);
		}
		return {
			found: true as const,
			visibility: cs.visibility,
			opacity: cs.opacity,
			pointerEvents: cs.pointerEvents,
			width: rect.width,
			height: rect.height,
			color: cs.color,
			backgroundColor: cs.backgroundColor,
			ratio,
			hitInside,
			hitTag: hit?.tagName ?? ''
		};
	}, selector);

	expect(result.found, `${label}: element missing`).toBe(true);
	if (!result.found) return;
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
}

let slateID = '';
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
		const list = (await (await s.ctx.get('/api/themes')).json()).data.items as Array<{
			id: string;
			package_id: string;
		}>;
		const slate = list.find((t) => t.package_id === 'org.neopbx.theme.slate-cyan');
		if (!slate) throw new Error('Slate Cyan demo theme not found');
		slateID = slate.id;

		// Activate Slate Cyan for the visual guard checks.
		const act = await s.ctx.post(`/api/themes/${encodeURIComponent(slateID)}/activate`, {
			headers: { 'X-CSRF-Token': s.csrf }
		});
		expect(act.ok()).toBe(true);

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
	} finally {
		await s.ctx.dispose();
	}
});

test('upload refuses a theme package with hostile custom CSS', async ({ baseURL }) => {
	await ownerSteppedUp(baseURL!);
	const s = await owner(baseURL!);
	try {
		const manifest = JSON.stringify({
			schema_version: 1,
			id: 'org.example.theme.hostile',
			kind: 'theme',
			name: 'Hostile',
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
							accentBlue: '#0077b3',
							accentGreen: '#1b7a43',
							accentRed: '#c62828',
							accentYellow: '#825200',
							accentPurple: '#435664'
						}
					},
					dark: {
						palette: {
							bgPrimary: '#181d21',
							bgSecondary: '#14181c',
							bgTertiary: '#252c33',
							bgElevated: '#20262c',
							textPrimary: '#e8edf1',
							textSecondary: '#a2b0bb',
							borderPrimary: '#6b7985',
							borderSecondary: '#303840',
							accentBlue: '#38bdf8',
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
		const zipBuf = makeZip({
			'manifest.json': manifest,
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
	test(`guard stylesheet keeps protected surfaces readable and clickable in ${scheme} mode`, async ({
		browser,
		baseURL
	}) => {
		const ctx = await browser.newContext({
			baseURL,
			colorScheme: scheme,
			viewport: { width: 1280, height: 800 }
		});
		try {
			const page = await ctx.newPage();
			await pinModeAndInjectHostileStyle(page, scheme);

			// Sign in fresh (without step-up) so clicking reset opens the real step-up dialog.
			const st = (await (await ctx.request.get('/api/auth/state')).json()).data;
			const login = await ctx.request.post('/api/auth/login', {
				headers: { 'X-CSRF-Token': st.csrf_token },
				data: { username: 'e2e_owner', password: e2ePassword() }
			});
			expect(login.ok()).toBe(true);
			const csrf = (await (await ctx.request.get('/api/auth/state')).json()).data.csrf_token as string;

			// 1. Reset button + 2. Real step-up dialog.
			await page.goto(`${UI}/admin/settings/server`, { waitUntil: 'networkidle' });
			await openMore(page, 'More appearance settings');
			await expect(page.locator('[data-theme-reset]')).toBeVisible();
			await assertProtectedSurface(page, '[data-theme-reset]', `${scheme} reset button`);

			await page.locator('[data-theme-reset]').click();
			await expect(page.locator("[role='dialog']")).toBeVisible();
			await assertProtectedSurface(page, "[role='dialog']", `${scheme} step-up dialog`);
			await page.keyboard.press('Escape');
			await expect(page.locator("[role='dialog']")).toBeHidden();

			// 3. Emergency-only surface under the real /css/theme-guard.css cascade on /phone.
			await page.goto(`${UI}/phone`, { waitUntil: 'networkidle' });
			const startBtn = page.getByRole('button', { name: 'Start', exact: true });
			if (await startBtn.count()) await startBtn.first().click();
			await page.evaluate(() => {
				const el = document.createElement('main');
				el.id = 'emergency-check';
				el.className = 'np-app over';
				el.setAttribute('data-testid', 'emergency-only');
				el.setAttribute('data-theme-protected', '');
				el.style.position = 'fixed';
				el.style.inset = '24px';
				el.style.zIndex = '90';
				el.textContent = 'Emergency call only';
				document.body.appendChild(el);
			});
			await assertProtectedSurface(page, "[data-testid='emergency-only']", `${scheme} emergency-only`);
			await page.evaluate(() => document.getElementById('emergency-check')?.remove());

			// 4. Real viewing-as banner while signed in as another user.
			const stepRes = await ctx.request.post('/api/auth/step-up', {
				headers: { 'X-CSRF-Token': csrf },
				data: { password: e2ePassword() }
			});
			expect(stepRes.ok(), `step-up failed: ${stepRes.status()} ${await stepRes.text()}`).toBe(true);
			const startImp = await ctx.request.post('/api/impersonation/start', {
				headers: { 'X-CSRF-Token': csrf },
				data: { user_id: targetUserID, reason: 'Theme guard check' }
			});
			expect(startImp.ok(), `impersonation/start failed: ${startImp.status()} ${await startImp.text()}`).toBe(
				true
			);
			await page.goto(`${UI}/`, { waitUntil: 'networkidle' });
			await expect(page.locator('.viewing-banner')).toBeVisible();
			await assertProtectedSurface(page, '.viewing-banner', `${scheme} viewing-banner`);
			await assertProtectedSurface(
				page,
				'.viewing-banner button.btn-primary',
				`${scheme} viewing-banner stop button`
			);

			const stopState = (await (await ctx.request.get('/api/auth/state')).json()).data;
			await ctx.request.post('/api/impersonation/stop', {
				headers: { 'X-CSRF-Token': stopState.csrf_token }
			});
		} finally {
			await ctx.close();
		}
	});
}
