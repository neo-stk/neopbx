/**
 * While an admin views the console as someone, the click to call page
 * neither pairs nor lists that person's paired browsers: it says that this
 * is not possible while viewing as someone, not that the list failed (#1045).
 */
import { render, screen } from '@testing-library/svelte';
import { afterEach, expect, test, vi } from 'vitest';
import { ApiError } from '#lib/api/client.ts';
import { session } from '#lib/state/session.svelte.ts';

const listTokens = vi.fn(async () => {
	throw new ApiError('You may not do this.', 403, { code: 'permission_denied' });
});
vi.mock('#lib/api/tokens.ts', () => ({ listTokens, revokeToken: vi.fn() }));
vi.mock('#lib/api/clicktocall.ts', () => ({
	checkPairing: vi.fn(),
	decidePairing: vi.fn(),
	getClickToCallProfile: vi.fn(async () => ({ extension: { number: '201' } }))
}));

const Page = (await import('../../../src/routes/(console)/phone/click-to-call/ClickToCallPage.svelte'))
	.default;

afterEach(() => {
	session.impersonation = null;
	listTokens.mockClear();
});

test('viewing as someone: the paired browsers say why they are not shown, no list failure', async () => {
	session.impersonation = {
		admin_id: '1',
		admin_name: 'owner',
		expires_at: '2026-12-21T10:00:00.000Z',
		can_extend: true
	} as unknown as typeof session.impersonation;
	render(Page);
	const browsers = await screen.findByRole('region', { name: 'clicktocall.browsers_title' });
	expect(browsers).toHaveTextContent('api_errors.not_while_impersonating');
	expect(browsers).not.toHaveTextContent('You may not do this.');
	expect(listTokens).not.toHaveBeenCalled();
});

test('signed in as oneself: the list loads', async () => {
	render(Page);
	await vi.waitFor(() => expect(listTokens).toHaveBeenCalledOnce());
});
