/**
 * A console start without an answer from the server says that the server
 * cannot be reached and tries again by itself, with a growing pause. The
 * sentence stays while it tries, so the screen does not flash back to the
 * empty frame, and the console starts once the server answers (#974).
 */
import { render, screen } from '@testing-library/svelte';
import { afterEach, expect, test, vi } from 'vitest';

const state = vi.hoisted(() => ({
	session: null as unknown as { ready: boolean; error: string | null },
	tries: 0,
	answerFrom: 3
}));

vi.mock('$app/paths', () => ({ resolve: (p: string) => p || '/', asset: (p: string) => '/' + p }));
vi.mock('$app/state', () => ({ page: { url: new URL('http://localhost/devices') } }));
vi.mock('#lib/state/session.svelte.ts', async (orig) => {
	const real = await orig<typeof import('../../../src/lib/state/session.svelte.ts')>();
	state.session = real.session;
	return {
		session: real.session,
		sectionDenied: () => false,
		startRefusedFor: real.startRefusedFor,
		startRefusedByAddress: real.startRefusedByAddress,
		startUnreachableFor: real.startUnreachableFor,
		startSession: vi.fn(async () => {
			state.tries++;
			if (state.tries < state.answerFrom) throw new TypeError('Failed to fetch');
			state.session.ready = true;
		})
	};
});
vi.mock('#lib/shell/Shell.svelte', () => ({ default: () => {} }));
vi.mock('#lib/shell/NoAccess.svelte', () => ({ default: () => {} }));
vi.mock('#lib/shell/session-guard.svelte.ts', () => ({ goLogin: () => {} }));
vi.mock('#lib/state/presence.svelte.ts', () => ({ initPresence: () => {} }));
vi.mock('#lib/state/theme.svelte.ts', () => ({ initTheme: () => {} }));
vi.mock('#lib/account/address-prompt.ts', () => ({ promptAddressOnce: async () => {} }));

afterEach(() => vi.useRealTimers());

test('no answer: says why, tries again by itself with a growing pause, without a flash', async () => {
	vi.useFakeTimers();
	const Layout = (await import('../../../src/routes/(console)/+layout.svelte')).default;
	render(Layout, { props: { children: (() => {}) as never } });

	await vi.advanceTimersByTimeAsync(0);
	expect(state.tries).toBe(1);
	expect(screen.getByRole('alert')).toHaveTextContent('The server cannot be reached. Next try in 5 s.');

	await vi.advanceTimersByTimeAsync(4_900);
	expect(state.tries).toBe(1);
	await vi.advanceTimersByTimeAsync(100);
	expect(state.tries).toBe(2);
	expect(document.querySelector('.start-frame')).toBeNull();
	expect(screen.getByRole('alert')).toHaveTextContent('Next try in 10 s.');

	await vi.advanceTimersByTimeAsync(10_000);
	expect(state.tries).toBe(3);
	expect(state.session.ready).toBe(true);
	expect(state.session.error).toBeNull();
});

test('the pause grows and stops growing at a minute; other failures are not "unreachable"', async () => {
	const { startUnreachableFor } = await vi.importActual<
		typeof import('../../../src/lib/state/session.svelte.ts')
	>('../../../src/lib/state/session.svelte.ts');
	const { ApiError } = await import('#lib/api/client.ts');
	const down = new TypeError('Failed to fetch');
	expect([0, 1, 2, 3, 4, 9].map((n) => startUnreachableFor(down, n))).toEqual([5, 10, 20, 40, 60, 60]);
	expect(startUnreachableFor(new ApiError('HTTP 502', 502), 0)).toBe(5);
	expect(startUnreachableFor(new ApiError('HTTP 500', 500), 0)).toBeNull();
	expect(startUnreachableFor(new ApiError('HTTP 429', 429), 0)).toBeNull();
});
