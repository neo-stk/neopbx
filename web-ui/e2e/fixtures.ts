import { test as base, expect, type Page, type Request } from '@playwright/test';
import AxeBuilder from '@axe-core/playwright';
import fs from 'node:fs';
import { ALONE_WAIT, holdAlone } from './alone.ts';
import { authFile, type Role } from './roles.ts';
import { stepUpsAnswered } from './people/actions.ts';

/**
 * Every test fails on a console error, an uncaught exception, a CSP
 * violation, a failed request or an HTTP error response, unless the test
 * lists it in `allowProblems` (for tests that mock failures on purpose).
 */
export type Problems = { list: string[]; allow: RegExp[] };

/**
 * What a test allows: one pattern (test.use reads an array of two as a
 * value and its options, so several go into one pattern with |)
 */
type Allowed = RegExp | RegExp[];

/** Firefox's message for a request its service worker did not answer; the address is group 1 */
export const SW_INTERCEPT_FAILED =
	/Failed to load ‘([^’]+)’\. A ServiceWorker intercepted the request and encountered an unexpected error\./;

const HTTP_RESOURCE_FAILED = /^Failed to load resource: the server responded with a status of (\d{3})\b/;

/** One line of a failed test's timeline: ms since the test began, then what happened */
type Moment = { at: number; text: string };

/**
 * Where a request went, without its query: a query can carry a token (a
 * password link's), and the timeline is kept as a CI artifact
 */
function where(url: string): string {
	try {
		const u = new URL(url);
		return u.protocol === 'data:' || u.protocol === 'blob:' ? u.protocol : u.origin + u.pathname;
	} catch {
		return '(not a URL)';
	}
}

export const test = base.extend<{
	problems: Problems;
	timeline: undefined;
	role: Role | 'anonymous';
	allowProblems: Allowed;
	alone: (what: string) => Promise<void>;
}>({
	/** Whose kept session the page has; 'anonymous' for none (the public pages) */
	role: ['owner', { option: true }],
	allowProblems: [[], { option: true }],
	/** Waits until no test of another file holds `what`, and holds it until this test ends (alone.ts) */
	alone: async ({ page: _page }, use, info) => {
		const held: (() => void)[] = [];
		await use(async (what) => {
			const limit = info.timeout;
			const began = Date.now();
			info.setTimeout(limit + ALONE_WAIT);
			held.push(await holdAlone(what));
			info.setTimeout(limit + Date.now() - began);
		});
		for (const giveBack of held) giveBack();
	},
	storageState: async ({ role }, use, info) => {
		// The fixture server (NEOPBX_FIXTURES=1) answers as a signed-in owner without a session
		if (process.env.NEOPBX_FIXTURES === '1' || role === 'anonymous') {
			await use({ cookies: [], origins: [] });
			return;
		}
		const available: string[] = fs.existsSync('e2e/.auth/available.json')
			? JSON.parse(fs.readFileSync('e2e/.auth/available.json', 'utf8'))
			: [];
		info.skip(!available.includes(role), `no e2e session for ${role}`);
		await use(authFile(role));
	},
	/**
	 * A failed test leaves timeline.txt next to its screenshot: the page's
	 * navigations, requests (method, address without the query, status and
	 * time; no headers or bodies) and console messages, in order. The CI
	 * keeps test-results but not the traces, which hold the sign-ins'
	 * passwords.
	 */
	timeline: [
		async ({ page }, use, info) => {
			const start = Date.now();
			const moments: Moment[] = [];
			const note = (text: string) => moments.push({ at: Date.now() - start, text });
			const began = new Map<Request, number>();
			page.on('framenavigated', (f) => {
				if (f === page.mainFrame()) note(`navigated ${where(f.url())}`);
			});
			page.on('request', (r) => {
				began.set(r, Date.now());
				note(`→ ${r.method()} ${where(r.url())}`);
			});
			const took = (r: Request) => {
				const t = began.get(r);
				began.delete(r);
				return t === undefined ? '' : ` ${Date.now() - t} ms`;
			};
			page.on('requestfinished', async (r) => {
				const status = (await r.response().catch(() => null))?.status() ?? '-';
				note(`← ${status} ${r.method()} ${where(r.url())}${took(r)}`);
			});
			page.on('requestfailed', (r) =>
				note(`✗ ${r.method()} ${where(r.url())} ${r.failure()?.errorText ?? ''}${took(r)}`)
			);
			page.on('console', (m) => note(`console ${m.type()}: ${m.text()}`));
			page.on('pageerror', (e) => note(`pageerror: ${e.message}`));
			await use(undefined);
			if (info.status === info.expectedStatus) return;
			for (const r of began.keys()) note(`… still open: ${r.method()} ${where(r.url())}`);
			const lines = moments.map((m) => `${String(m.at).padStart(7)} ${m.text}`);
			fs.writeFileSync(info.outputPath('timeline.txt'), lines.join('\n') + '\n');
		},
		{ auto: true }
	],
	problems: [
		async ({ page, allowProblems }, use) => {
			const problems: Problems = {
				list: [],
				allow: Array.isArray(allowProblems) ? allowProblems : [allowProblems]
			};
			await page.addInitScript(() => {
				document.addEventListener('securitypolicyviolation', (e) => {
					console.error(`CSP violation: ${e.violatedDirective} ${e.blockedURI}`);
				});
			});
			const refused: { text: string; code: Promise<string | undefined> }[] = [];
			// Firefox says a request its service worker answered "encountered an
			// unexpected error" when a navigation aborts it during the answer, even
			// one answered from the cache. Such a message counts only when no
			// request for its address was aborted (checked at the end: the two
			// events come in either order)
			const networkMessages: { key: string; text: string }[] = [];
			const networkEvents = new Map<string, number>();
			function recordEvent(key: string) {
				networkEvents.set(key, (networkEvents.get(key) ?? 0) + 1);
			}
			page.on('console', (m) => {
				if (m.type() !== 'error') return;
				const failed = HTTP_RESOURCE_FAILED.exec(m.text());
				const url = m.location().url;
				if (failed && url) {
					networkMessages.push({ key: `${failed[1]} ${url}`, text: `${m.text()} ${url}` });
					return;
				}
				const sw = SW_INTERCEPT_FAILED.exec(m.text());
				if (sw) {
					networkMessages.push({ key: `aborted ${sw[1]}`, text: m.text() });
					return;
				}
				// Firefox also logs a font download that a navigation away aborted
				// (status NS_BINDING_ABORTED); like the aborted request below, no failure
				if (/downloadable font: download failed .*status=2152398850\b/.test(m.text())) return;
				// The init script above runs in every frame; in a frame sandboxed
				// without scripts (a mail preview) Chromium blocks it and says so
				if (
					/^Blocked script execution in 'about:srcdoc' because the document's frame is sandboxed/.test(
						m.text()
					)
				)
					return;
				problems.list.push('console: ' + m.text());
			});
			page.on('pageerror', (e) => problems.list.push('pageerror: ' + e.message));
			page.on('requestfailed', (r) => {
				const err = r.failure()?.errorText ?? '';
				// Navigations away and closed sockets abort requests; they are not failures
				if (/ERR_ABORTED|NS_BINDING_ABORTED|aborted/i.test(err)) {
					recordEvent(`aborted ${r.url()}`);
					return;
				}
				problems.list.push(`failed: ${r.method()} ${r.url()} ${err}`);
			});
			page.on('response', (r) => {
				if (r.status() < 400) return;
				const text = `http ${r.status()}: ${r.request().method()} ${r.url()}`;
				if (r.status() === 403) {
					const code = r.json().then(
						(b: { code?: string }) => b.code,
						() => undefined
					);
					refused.push({ text, code });
				} else problems.list.push(text);
				recordEvent(`${r.status()} ${r.url()}`);
			});
			await use(problems);
			for (const { text, code } of refused)
				if ((await code) !== 'step_up_required' || !stepUpsAnswered.has(page)) problems.list.push(text);
			for (const { key, text } of networkMessages) {
				const remaining = networkEvents.get(key) ?? 0;
				if (remaining > 0) networkEvents.set(key, remaining - 1);
				else problems.list.push('console: ' + text);
			}
			const left = problems.list.filter((p) => !problems.allow.some((re) => re.test(p)));
			expect(left, 'console errors, CSP violations or failed requests').toEqual([]);
		},
		{ auto: true }
	]
});

export { expect };

/**
 * axe with the WCAG 2.2 AA rules (2.0 and 2.1 included); fails the test on
 * any violation. `disable` names rules a test checks another way (axe
 * computes contrast from the page's own colours, not from the system
 * colours of forced colours).
 */
export async function expectNoAxeViolations(
	page: Page,
	include?: string,
	disable: string[] = []
): Promise<void> {
	await settledMotion(page);
	let builder = new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa']);
	if (include) builder = builder.include(include);
	if (disable.length) builder = builder.disableRules(disable);
	// A frame sandboxed without scripts (a mail preview) can't run axe:
	// entering it stalls the run.
	builder = builder.exclude('iframe[sandbox]');
	const result = await builder.analyze();
	const summary = result.violations.map(
		(v) => `${v.id}: ${v.nodes.map((n) => n.target.join(' ')).join(', ')}`
	);
	expect(summary, 'axe violations').toEqual([]);
}

/**
 * Waits until transitions and animations that end have ended (a dialog
 * fades in over 120 ms): axe measures colours, and half-way through a fade
 * a button's text has less contrast than it ends with. Spinners and other
 * endless animations are not waited for.
 */
async function settledMotion(page: Page): Promise<void> {
	await page.evaluate(async () => {
		const ending = document
			.getAnimations()
			.filter((a) => a.playState === 'running' && a.effect?.getComputedTiming().iterations !== Infinity)
			.map((a) => a.finished.catch(() => undefined));
		await Promise.race([Promise.all(ending), new Promise((done) => setTimeout(done, 2_000))]);
	});
}
