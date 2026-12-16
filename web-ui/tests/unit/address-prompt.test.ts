import { beforeEach, describe, expect, test, vi } from 'vitest';

const me = { email: 'olivia@fernhill-it.example', email_pending: '', email_confirm_for_reset: true };
const api = {
	getMe: vi.fn(async () => ({ ...me })),
	sendEmailConfirmation: vi.fn(async () => ({ ...me }))
};
vi.mock('#lib/api/me.ts', async (original) => ({ ...(await original<object>()), ...api }));

const { markSignedIn, promptAddressOnce } = await import('../../src/lib/account/address-prompt.ts');
const { toasts, dismissAll } = await import('#lib/ui/toasts.svelte.ts');

beforeEach(() => {
	sessionStorage.clear();
	dismissAll();
	api.getMe.mockImplementation(async () => ({ ...me }));
	api.sendEmailConfirmation.mockClear();
});

describe('the address prompt after a sign-in', () => {
	test('says once after each sign-in that a reset waits for the address, with the action that mails the link', async () => {
		await promptAddressOnce();
		expect(toasts.items).toHaveLength(0);

		markSignedIn();
		await promptAddressOnce();
		expect(toasts.items).toHaveLength(1);
		const [prompt] = toasts.items;
		expect(prompt?.type).toBe('warning');
		expect(prompt?.message).toBe('account.email_confirm_for_reset');
		prompt?.action?.onclick();
		expect(api.sendEmailConfirmation).toHaveBeenCalledTimes(1);
		await vi.waitFor(() => expect(toasts.items.some((x) => x.type === 'info')).toBe(true));

		// A start without a new sign-in says nothing
		dismissAll();
		await promptAddressOnce();
		expect(toasts.items).toHaveLength(0);
	});

	test('says nothing when a reset reaches the address or a change waits for its link', async () => {
		for (const answer of [{ email_confirm_for_reset: false }, { email_pending: 'new@fernhill-it.example' }]) {
			api.getMe.mockImplementation(async () => ({ ...me, ...answer }));
			markSignedIn();
			await promptAddressOnce();
			expect(toasts.items).toHaveLength(0);
		}
	});
});
