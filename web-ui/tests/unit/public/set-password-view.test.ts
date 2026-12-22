import { cleanup, render, screen, waitFor } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { DEFAULT_POLICY } from '../../../src/lib/account/password-rules.ts';
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import { authState, fail, fakeServer, ok } from './fake-server.ts';

vi.mock('$app/paths', () => ({ resolve: (p: string) => p || '/', asset: (p: string) => '/' + p }));

const SetPasswordView = (await import('../../../src/lib/public/SetPasswordView.svelte')).default;

let server: ReturnType<typeof fakeServer>;
const token = 'f'.repeat(64);

beforeEach(() => {
	server = fakeServer();
	server.reply('GET /api/auth/state', authState({ csrf_token: 'csrf-link' }));
});

afterEach(() => {
	cleanup();
	vi.unstubAllGlobals();
});

const field = (key: string) => screen.getByLabelText(new RegExp('^' + key.replaceAll('.', '\\.')));
const heading = () => screen.getByRole('heading', { level: 1 });

describe('the password link page', () => {
	test('a usable link names the account and sets the password once', async () => {
		server.reply(
			'GET /api/auth/password-links/' + token,
			ok({
				username: 'm.hoffmann',
				display_name: 'Martin Hoffmann',
				expires_at: '2026-12-08T10:00:00.000Z',
				password_policy: DEFAULT_POLICY
			})
		);
		server.reply('POST /api/auth/password-links/' + token, ok());
		const onspent = vi.fn();
		render(SetPasswordView, { token, onspent });
		await waitFor(() => expect(field('auth.password')).toHaveFocus());
		expect(screen.getByText('password_link.intro_named')).toBeInTheDocument();
		await userEvent.type(field('auth.password'), 'new-password-1');
		await userEvent.type(field('password_rule.repeat'), 'new-password-1{Enter}');
		await waitFor(() => expect(heading()).toHaveTextContent('password_link.done_title'));
		expect(heading()).toHaveFocus();
		const sent = server.sent.find((s) => s.method === 'POST')!;
		expect(sent.body).toEqual({ password: 'new-password-1' });
		expect(sent.csrf).toBe('csrf-link');
		expect(onspent).toHaveBeenCalled();
		expect(screen.getByRole('link', { name: 'errors.go_sign_in' })).toHaveAttribute('href', '/login');
	});

	test('an account without names is named by its username', async () => {
		server.reply(
			'GET /api/auth/password-links/' + token,
			ok({
				username: 'kiosk',
				display_name: 'kiosk',
				expires_at: '2026-12-08T10:00:00.000Z',
				password_policy: DEFAULT_POLICY
			})
		);
		render(SetPasswordView, { token });
		await waitFor(() => expect(screen.getByText('password_link.intro')).toBeInTheDocument());
	});

	test('an unknown, used or expired link says so and is forgotten', async () => {
		server.reply(
			'GET /api/auth/password-links/' + token,
			fail(404, 'link_invalid', 'This link is unknown, used or expired.')
		);
		const onspent = vi.fn();
		render(SetPasswordView, { token, onspent });
		await waitFor(() => expect(heading()).toHaveTextContent('password_link.invalid_title'));
		expect(screen.getByText('password_link.unusable')).toBeInTheDocument();
		expect(onspent).toHaveBeenCalled();
		expect(screen.queryByLabelText(/^auth\.password/)).toBeNull();
	});

	test('a link spent in another tab meanwhile says so on saving', async () => {
		server.reply(
			'GET /api/auth/password-links/' + token,
			ok({
				username: 'm.hoffmann',
				display_name: 'Martin Hoffmann',
				expires_at: '2026-12-08T10:00:00.000Z',
				password_policy: DEFAULT_POLICY
			})
		);
		server.reply(
			'POST /api/auth/password-links/' + token,
			fail(404, 'link_invalid', 'This link is unknown, used or expired.')
		);
		render(SetPasswordView, { token });
		await waitFor(() => expect(field('auth.password')).toBeInTheDocument());
		await userEvent.type(field('auth.password'), 'new-password-1');
		await userEvent.type(field('password_rule.repeat'), 'new-password-1{Enter}');
		await waitFor(() => expect(heading()).toHaveTextContent('password_link.invalid_title'));
	});

	test('passwords that differ are refused before sending', async () => {
		server.reply(
			'GET /api/auth/password-links/' + token,
			ok({
				username: 'm.hoffmann',
				display_name: 'Martin Hoffmann',
				expires_at: '2026-12-08T10:00:00.000Z',
				password_policy: DEFAULT_POLICY
			})
		);
		render(SetPasswordView, { token });
		await waitFor(() => expect(field('auth.password')).toBeInTheDocument());
		await userEvent.type(field('auth.password'), 'new-password-1');
		await userEvent.type(field('password_rule.repeat'), 'new-password-2{Enter}');
		expect(screen.getByText('password_rule.differ')).toBeInTheDocument();
		expect(server.sent.filter((s) => s.method === 'POST')).toHaveLength(0);
	});

	test('without a token it says where the link comes from', async () => {
		render(SetPasswordView, { token: '' });
		await waitFor(() => expect(screen.getByText('password_link.no_link')).toBeInTheDocument());
		expect(server.sent.filter((s) => s.url.startsWith('/api/auth/password-links'))).toHaveLength(0);
	});
});
