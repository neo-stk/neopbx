// @vitest-environment node
/**
 * A console built for a base (NEOPBX_UI_BASE=/pbx) stays under it when the
 * session ends or changes: the sign-in page, sign-out and the end of
 * Sign in as go to its own pages, not to the root (#40).
 */
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';

vi.mock('$app/paths', () => ({
	resolve: (p: string) => '/pbx' + (p || '/'),
	asset: (p: string) => '/pbx/' + p
}));
vi.mock('#lib/ui/dialogs.svelte.ts', () => ({ confirm: vi.fn(async () => true) }));
vi.mock('../../../src/lib/shell/api.ts', () => ({ logout: vi.fn(async () => {}), verifySession: vi.fn() }));
vi.mock('#lib/webcaller/push.ts', () => ({
	forgetPush: vi.fn(async () => true),
	browserPushSubscription: vi.fn(async () => null)
}));

const { request, setViewingAs } = await import('../../../src/lib/api/client.ts');
const { loginUrl } = await import('../../../src/lib/shell/session-guard.svelte.ts');
const { signOut } = await import('../../../src/lib/shell/sign-out.ts');
const { safeReturnPath } = await import('../../../src/lib/public/returnUrl.ts');

let assign: ReturnType<typeof vi.fn>;
let reply: Response;

beforeEach(() => {
	assign = vi.fn();
	vi.stubGlobal('location', {
		pathname: '/pbx/extensions',
		search: '?open=7',
		origin: 'http://localhost',
		href: 'http://localhost/pbx/extensions?open=7',
		assign
	});
	vi.stubGlobal('fetch', () => Promise.resolve(reply));
});
afterEach(() => {
	setViewingAs(false);
	vi.unstubAllGlobals();
});

function json(body: unknown, status: number): Response {
	return new Response(JSON.stringify(body), { status, headers: { 'content-type': 'application/json' } });
}

describe('a console under a base', () => {
	test('the session guard sends to its own sign-in page, with the way back', () => {
		expect(loginUrl('session_idle')).toBe(
			'/pbx/login?expired=1&return=%2Fpbx%2Fextensions%3Fopen%3D7&reason=session_idle'
		);
	});

	test('an ended session in the API client goes to its own sign-in page', async () => {
		reply = json({ success: false, code: 'session_idle' }, 401);
		await expect(request('/api/x')).rejects.toMatchObject({ status: 401 });
		expect(assign).toHaveBeenCalledOnce();
		expect(String(assign.mock.calls[0]![0])).toMatch(/^\/pbx\/login\?/);
	});

	test('a Sign in as that ended loads its own start page', async () => {
		setViewingAs(true);
		reply = json({ success: false, error: 'over', code: 'impersonation_ended' }, 409);
		await expect(request('/api/x', { method: 'POST', body: {} })).rejects.toMatchObject({
			code: 'impersonation_ended'
		});
		expect(assign).toHaveBeenCalledWith('/pbx');
	});

	test('sign-out goes to its own sign-in page', async () => {
		await signOut();
		expect(assign).toHaveBeenCalledWith('/pbx/login');
	});

	test('the sign-in page follows a way back only to its own pages', () => {
		expect(safeReturnPath('/pbx/extensions?open=7')).toBe('/pbx/extensions?open=7');
		expect(safeReturnPath('/pbx')).toBe('/pbx');
		for (const p of [
			'/',
			'/other',
			'/pbxother',
			'/pbx/../other',
			'/pbx/%2e%2e/other',
			'/pbx/login',
			'/pbx/setup',
			'/api/users'
		])
			expect(safeReturnPath(p), p).toBeNull();
	});
});
