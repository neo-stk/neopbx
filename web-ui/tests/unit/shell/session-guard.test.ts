import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';

const assign = vi.fn();

beforeEach(() => {
	vi.resetModules();
	assign.mockReset();
	localStorage.clear();
	vi.stubGlobal('location', {
		pathname: '/app/extensions',
		search: '?open=201',
		origin: 'http://localhost',
		href: 'http://localhost/app/extensions?open=201',
		assign
	});
	vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response('{}', { status: 200 })));
	vi.useFakeTimers();
});

afterEach(async () => {
	const g = await import('../../../src/lib/shell/session-guard.svelte.ts');
	g.stopGuard();
	vi.useRealTimers();
	vi.unstubAllGlobals();
});

describe('session guard', () => {
	test('another tab ending the session sends this one to sign-in, with the way back', async () => {
		const g = await import('../../../src/lib/shell/session-guard.svelte.ts');
		g.startGuard(null);
		window.dispatchEvent(new StorageEvent('storage', { key: g.EXPIRED_KEY, newValue: '{"at":1}' }));
		expect(assign).toHaveBeenCalledTimes(1);
		const url = new URL(assign.mock.calls[0]![0] as string, 'http://localhost');
		expect(url.pathname).toBe('/login');
		expect(url.searchParams.get('expired')).toBe('1');
		expect(url.searchParams.get('return')).toBe('/app/extensions?open=201');
	});

	test('another tab told its session was signed out elsewhere passes the reason on, so this one says the same (A239)', async () => {
		const g = await import('../../../src/lib/shell/session-guard.svelte.ts');
		g.startGuard(null);
		window.dispatchEvent(
			new StorageEvent('storage', { key: g.EXPIRED_KEY, newValue: '{"at":1,"code":"session_signed_out"}' })
		);
		const url = new URL(assign.mock.calls[0]![0] as string, 'http://localhost');
		expect(url.searchParams.get('reason')).toBe('session_signed_out');
	});

	test('an emergency call here ends before the page leaves for sign-in (#2840)', async () => {
		const g = await import('../../../src/lib/shell/session-guard.svelte.ts');
		const { keepForEmergency } = await import('../../../src/lib/state/keep-page.ts');
		g.startGuard(null);
		const over = keepForEmergency();
		g.goLogin('session_signed_out');
		expect(assign).not.toHaveBeenCalled();
		over();
		expect(assign).toHaveBeenCalledTimes(1);
	});

	test('other storage keys do nothing', async () => {
		const g = await import('../../../src/lib/shell/session-guard.svelte.ts');
		g.startGuard(null);
		window.dispatchEvent(new StorageEvent('storage', { key: 'neopbx_theme_choice', newValue: 'dark' }));
		expect(assign).not.toHaveBeenCalled();
	});

	test('ending the session here tells the other tabs (old key and channel)', async () => {
		const g = await import('../../../src/lib/shell/session-guard.svelte.ts');
		g.startGuard(null);
		const received: unknown[] = [];
		const other = typeof BroadcastChannel === 'function' ? new BroadcastChannel(g.CHANNEL) : null;
		if (other) other.onmessage = (e) => received.push(e.data);
		g.broadcastExpired('logout');
		expect(JSON.parse(localStorage.getItem('neopbx_session_expired')!)).toMatchObject({ code: 'logout' });
		if (other) {
			await vi.waitFor(() => expect(received).toEqual([{ type: 'expired', code: 'logout' }]), {
				timeout: 1000
			});
			other.close();
		}
	});

	test('a 401 anywhere goes to sign-in once and tells the other tabs', async () => {
		const g = await import('../../../src/lib/shell/session-guard.svelte.ts');
		const client = await import('../../../src/lib/api/client.ts');
		g.startGuard(null);
		// A fresh response per request, as fetch gives (a body can be read once)
		vi.mocked(fetch).mockImplementation(() =>
			Promise.resolve(
				new Response('{"code":"session_idle"}', {
					status: 401,
					headers: { 'Content-Type': 'application/json' }
				})
			)
		);
		await expect(client.request('/api/x')).rejects.toMatchObject({ status: 401 });
		await expect(client.request('/api/y')).rejects.toMatchObject({ status: 401 });
		expect(assign).toHaveBeenCalledTimes(1);
		expect(new URL(assign.mock.calls[0]![0] as string, 'http://localhost').searchParams.get('reason')).toBe(
			'session_idle'
		);
		expect(localStorage.getItem('neopbx_session_expired')).toContain('session_idle');
	});

	test('activity here reaches the server at most once a minute, the last one late', async () => {
		const g = await import('../../../src/lib/shell/session-guard.svelte.ts');
		g.startGuard({ idle_timeout_ms: 30 * 60_000, warn_before_ms: 60_000, max_age_ms: 0 });
		vi.mocked(fetch).mockClear();
		vi.mocked(fetch).mockImplementation(() =>
			Promise.resolve(new Response('{"success":true}', { headers: { 'Content-Type': 'application/json' } }))
		);
		const pings = () =>
			vi
				.mocked(fetch)
				.mock.calls.filter(([url]) => String(url).startsWith('/api/auth/verify'))
				.map(([, init]) => (init?.headers as Record<string, string>)['X-NeoPBX-Background']);
		// The guard pinged when it started; a key right away doesn't ping again
		document.dispatchEvent(new Event('keydown'));
		expect(pings()).toEqual([]);
		await vi.advanceTimersByTimeAsync(61_000);
		// The key press reaches the server when the minute is over, as activity
		expect(pings()).toEqual([undefined]);
		await vi.advanceTimersByTimeAsync(5 * 60_000);
		// No more activity: only the 5-minute sync, which doesn't count
		expect(pings()).toEqual([undefined, '1']);
		document.dispatchEvent(new Event('mousedown'));
		expect(pings()).toEqual([undefined, '1', undefined]);
	});

	test('starting pings the server as activity once, so the page load is stored', async () => {
		const g = await import('../../../src/lib/shell/session-guard.svelte.ts');
		g.startGuard({ idle_timeout_ms: 30 * 60_000, warn_before_ms: 60_000, max_age_ms: 0 });
		const pings = vi
			.mocked(fetch)
			.mock.calls.filter(([url]) => String(url).startsWith('/api/auth/verify'))
			.map(([, init]) => (init?.headers as Record<string, string>)['X-NeoPBX-Background']);
		expect(pings).toEqual([undefined]);
	});

	test('idle: a warning before the timeout, hidden again by any activity', async () => {
		const g = await import('../../../src/lib/shell/session-guard.svelte.ts');
		g.startGuard({ idle_timeout_ms: 120_000, warn_before_ms: 30_000, max_age_ms: 0 });
		await vi.advanceTimersByTimeAsync(89_000);
		expect(g.guard.warning).toBeNull();
		await vi.advanceTimersByTimeAsync(1_500);
		expect(g.guard.warning).toBe(30);
		document.dispatchEvent(new Event('keydown'));
		expect(g.guard.warning).toBeNull();
	});

	test('a "Remember me" session of 30 days warns near its end, not at once (setTimeout keeps at most 24.8 days)', async () => {
		const g = await import('../../../src/lib/shell/session-guard.svelte.ts');
		const day = 24 * 3_600_000;
		g.startGuard({ idle_timeout_ms: 30 * day, warn_before_ms: 60_000, max_age_ms: 30 * day });
		await vi.advanceTimersByTimeAsync(1_000);
		expect(g.guard.warning).toBeNull();
		await vi.advanceTimersByTimeAsync(30 * day - 62_000);
		expect(g.guard.warning).toBeNull();
		await vi.advanceTimersByTimeAsync(2_000);
		expect(g.guard.warning).toBe(60);
	});

	test('at the end of the idle time a failed check (502, network) signs nobody out and is tried again', async () => {
		const g = await import('../../../src/lib/shell/session-guard.svelte.ts');
		g.startGuard({ idle_timeout_ms: 120_000, warn_before_ms: 30_000, max_age_ms: 0 });
		vi.mocked(fetch).mockImplementation(() => Promise.resolve(new Response('bad gateway', { status: 502 })));
		await vi.advanceTimersByTimeAsync(125_000);
		expect(assign).not.toHaveBeenCalled();
		const checks = () =>
			vi.mocked(fetch).mock.calls.filter(([url]) => String(url).startsWith('/api/auth/verify')).length;
		const before = checks();
		expect(before).toBeGreaterThan(0);
		vi.mocked(fetch).mockImplementation(() => Promise.reject(new TypeError('offline')));
		await vi.advanceTimersByTimeAsync(60_000);
		expect(checks()).toBeGreaterThan(before);
		expect(assign).not.toHaveBeenCalled();
	});

	test('a passed check after another tab kept the session alive hides the warning and waits again', async () => {
		const g = await import('../../../src/lib/shell/session-guard.svelte.ts');
		g.startGuard({ idle_timeout_ms: 120_000, warn_before_ms: 30_000, max_age_ms: 0 });
		await vi.advanceTimersByTimeAsync(91_000);
		expect(g.guard.warning).not.toBeNull();
		vi.mocked(fetch).mockImplementation(() =>
			Promise.resolve(
				new Response(
					JSON.stringify({
						success: true,
						data: {
							last_activity_at: new Date(Date.now() + 20_000).toISOString(),
							idle_timeout_ms: 120_000,
							warn_before_ms: 30_000,
							max_age_ms: 0,
							absolute_expires_at: null,
							server_now: new Date().toISOString()
						}
					}),
					{
						headers: { 'Content-Type': 'application/json' }
					}
				)
			)
		);
		await vi.advanceTimersByTimeAsync(30_000);
		expect(g.guard.warning).toBeNull();
		expect(assign).not.toHaveBeenCalled();
		// The other tab's activity counts: the warning comes again before its idle time ends
		await vi.advanceTimersByTimeAsync(112_000);
		expect(g.guard.warning).not.toBeNull();
	});
});
