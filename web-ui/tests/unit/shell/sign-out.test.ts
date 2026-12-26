/**
 * Sign out asks first; once the server has ended the session, this tab
 * stops its watch, closes its socket, forgets the bell, tells the other
 * tabs and goes to the sign-in page. A failed sign-out keeps everything.
 */
import { beforeEach, describe, expect, test, vi } from 'vitest';

const answer = { ok: true };
vi.mock('#lib/ui/dialogs.svelte.ts', () => ({ confirm: vi.fn(async () => answer.ok) }));
const toast = { error: vi.fn() };
vi.mock('#lib/ui/toasts.svelte.ts', () => ({ toast }));
const logout = vi.fn(async () => {});
vi.mock('../../../src/lib/shell/api.ts', () => ({ logout }));
const guard = { broadcastExpired: vi.fn(), stopGuard: vi.fn() };
vi.mock('../../../src/lib/shell/session-guard.svelte.ts', () => guard);
const live = { resetLiveEvents: vi.fn() };
vi.mock('../../../src/lib/shell/live-events.svelte.ts', () => live);
const bell = { resetNotifications: vi.fn() };
vi.mock('../../../src/lib/shell/notifications.svelte.ts', () => bell);
const push = { forgetPush: vi.fn(async () => true), browserPushSubscription: vi.fn(async () => null) };
vi.mock('#lib/webcaller/push.ts', () => push);

const { keepForEmergency } = await import('#lib/state/keep-page.ts');
const { sessionOver } = await import('../../../src/lib/shell/session-over.svelte.ts');
const { onSignOut, signOut } = await import('../../../src/lib/shell/sign-out.ts');

describe('sign-out', () => {
	beforeEach(() => {
		vi.clearAllMocks();
		answer.ok = true;
		logout.mockImplementation(async () => {});
		vi.stubGlobal('location', { ...window.location, assign: vi.fn() });
	});

	test('ends everything of this tab, tells the others and goes to sign-in', async () => {
		await signOut();
		expect(logout).toHaveBeenCalledOnce();
		expect(guard.stopGuard).toHaveBeenCalledOnce();
		expect(live.resetLiveEvents).toHaveBeenCalledOnce();
		expect(bell.resetNotifications).toHaveBeenCalledOnce();
		expect(guard.broadcastExpired).toHaveBeenCalledWith('logout');
		// This browser gets no more push notifications of the person (#464)
		expect(push.forgetPush).toHaveBeenCalledWith(push.browserPushSubscription);
		expect(location.assign).toHaveBeenCalledWith('/login');
	});

	test('the web caller ends its calls before the session ends, which closes its socket (#1834)', async () => {
		const order: string[] = [];
		let hungUp: () => void = () => undefined;
		const off = onSignOut(
			() =>
				new Promise<void>((resolve) => {
					order.push('calls end');
					hungUp = () => {
						order.push('hang-ups answered');
						resolve();
					};
				})
		);
		logout.mockImplementation(async () => {
			order.push('logout');
		});
		const done = signOut();
		await vi.waitFor(() => expect(order).toEqual(['calls end']));
		hungUp();
		await done;
		off();
		expect(order).toEqual(['calls end', 'hang-ups answered', 'logout']);
	});

	test('during an emergency call the server knows at once and only the call is left; the page leaves after it (#2598)', async () => {
		const over = keepForEmergency();
		await signOut();
		expect(logout).toHaveBeenCalledOnce();
		expect(guard.broadcastExpired).toHaveBeenCalledWith('logout');
		expect(sessionOver).toMatchObject({ shown: true, signedIn: true });
		expect(location.assign).not.toHaveBeenCalled();
		over();
		expect(location.assign).toHaveBeenCalledExactlyOnceWith('/login');
		expect(logout).toHaveBeenCalledOnce();
		sessionOver.shown = false;
	});

	test('a sign-out the server did not take leaves the page as it is, also during an emergency call', async () => {
		const over = keepForEmergency();
		logout.mockRejectedValueOnce(new Error('offline'));
		await signOut();
		expect(toast.error).toHaveBeenCalledWith('errors.logout_failed');
		expect(sessionOver.shown).toBe(false);
		over();
		expect(location.assign).not.toHaveBeenCalled();
	});

	test('a session from a provider that signs out there too goes on to the provider', async () => {
		logout.mockImplementation(
			async () => ({ provider_sign_out_url: 'https://login.fernhill.example/logout' }) as never
		);
		await signOut();
		expect(location.assign).toHaveBeenCalledWith('https://login.fernhill.example/logout');
	});

	test('nothing happens when the question is answered no', async () => {
		answer.ok = false;
		await signOut();
		expect(logout).not.toHaveBeenCalled();
		expect(location.assign).not.toHaveBeenCalled();
	});

	test('a failed sign-out says so and keeps the session here', async () => {
		logout.mockImplementation(async () => {
			throw new Error('offline');
		});
		await signOut();
		expect(toast.error).toHaveBeenCalledWith('errors.logout_failed');
		expect(guard.stopGuard).not.toHaveBeenCalled();
		expect(push.forgetPush).not.toHaveBeenCalled();
		expect(location.assign).not.toHaveBeenCalled();
	});
});
