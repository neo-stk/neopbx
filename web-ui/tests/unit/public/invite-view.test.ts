import { cleanup, render, screen, waitFor } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { DEFAULT_POLICY } from '../../../src/lib/account/password-rules.ts';
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import { appLink, secretFromHash } from '../../../src/lib/public/invite-token.ts';
import { authState, fail, fakeServer, ok } from './fake-server.ts';

vi.mock('$app/paths', () => ({ resolve: (p: string) => p || '/', asset: (p: string) => '/' + p }));

const InviteView = (await import('../../../src/lib/public/InviteView.svelte')).default;

let server: ReturnType<typeof fakeServer>;
const secret = 'ab'.repeat(32);

beforeEach(() => {
	server = fakeServer();
	server.reply('GET /api/auth/state', authState({ csrf_token: 'csrf-invite' }));
});

afterEach(() => {
	cleanup();
	vi.unstubAllGlobals();
});

const field = (key: string) => screen.getByLabelText(new RegExp('^' + key.replaceAll('.', '\\.')));
const heading = () => screen.getByRole('heading', { level: 1 });

describe('the secret of an invitation', () => {
	test('is read from the fragment the server writes', () => {
		expect(secretFromHash('#secret=' + secret + '&v=1')).toBe(secret);
		expect(secretFromHash('#v=1&secret=' + secret)).toBe(secret);
	});

	test('anything else gives none', () => {
		for (const hash of [
			'',
			'#' + secret,
			'#v=2&secret=' + secret,
			'#v=1&secret=' + secret.toUpperCase(),
			'#v=1&secret=' + secret.slice(2),
			'#v=1&secret=' + secret + '&secret=' + secret
		]) {
			expect(secretFromHash(hash), hash).toBe('');
		}
	});

	test('the app link names this server and the same secret', () => {
		const url = new URL(appLink('https://pbx.example.com', secret).replace('neopbx://', 'https://'));
		expect(appLink('https://pbx.example.com', secret).startsWith('neopbx://invite#')).toBe(true);
		const params = new URLSearchParams(url.hash.slice(1));
		expect(params.get('server')).toBe('https://pbx.example.com');
		expect(params.get('secret')).toBe(secret);
		expect(params.get('v')).toBe('1');
	});
});

describe('the invitation page', () => {
	test('a working invitation names the account, offers the app and sets the password once', async () => {
		server.reply(
			'POST /api/auth/invitation',
			ok({
				username: 'n.berg',
				display_name: 'Nora Berg',
				expires_at: '2026-12-09T10:00:00.000Z',
				password_policy: DEFAULT_POLICY
			})
		);
		server.reply('POST /api/auth/invitation/password', ok());
		const onspent = vi.fn();
		render(InviteView, { secret, onspent });
		await waitFor(() => expect(screen.getByText('invite.intro')).toBeInTheDocument());
		const open = screen.getByRole('link', { name: 'invite.open_app' });
		expect(open.getAttribute('href')).toMatch(/^neopbx:\/\/invite#/);
		expect(open.getAttribute('href')).toContain('secret=' + secret);
		const peek = server.sent.find((s) => s.url === '/api/auth/invitation')!;
		expect(peek.body).toEqual({ secret });
		expect(server.sent.every((s) => !s.url.includes(secret))).toBe(true);

		await userEvent.type(field('auth.password'), 'a long phrase for nora');
		await userEvent.type(field('password_rule.repeat'), 'a long phrase for nora{Enter}');
		await waitFor(() => expect(heading()).toHaveTextContent('password_link.done_title'));
		const sent = server.sent.find((s) => s.url === '/api/auth/invitation/password')!;
		expect(sent.body).toEqual({ secret, password: 'a long phrase for nora' });
		expect(sent.csrf).toBe('csrf-invite');
		expect(onspent).toHaveBeenCalled();
	});

	test('an invitation that does not work says so and is forgotten', async () => {
		server.reply('POST /api/auth/invitation', fail(404, 'invitation_invalid', 'This code does not work.'));
		const onspent = vi.fn();
		render(InviteView, { secret, onspent });
		await waitFor(() => expect(heading()).toHaveTextContent('invite.invalid_title'));
		expect(screen.getByText('invite.invalid_text')).toBeInTheDocument();
		expect(onspent).toHaveBeenCalled();
		expect(screen.queryByRole('link', { name: 'invite.open_app' })).toBeNull();
	});

	test('an invitation used in the app meanwhile says so on saving', async () => {
		server.reply(
			'POST /api/auth/invitation',
			ok({
				username: 'n.berg',
				display_name: 'Nora Berg',
				expires_at: '2026-12-09T10:00:00.000Z',
				password_policy: DEFAULT_POLICY
			})
		);
		server.reply(
			'POST /api/auth/invitation/password',
			fail(404, 'invitation_invalid', 'This code does not work.')
		);
		render(InviteView, { secret });
		await waitFor(() => expect(field('auth.password')).toBeInTheDocument());
		await userEvent.type(field('auth.password'), 'a long phrase for nora');
		await userEvent.type(field('password_rule.repeat'), 'a long phrase for nora{Enter}');
		await waitFor(() => expect(heading()).toHaveTextContent('invite.invalid_title'));
	});

	test('without a code the page asks for the link', async () => {
		render(InviteView, { secret: '' });
		await waitFor(() => expect(screen.getByText('invite.no_code')).toBeInTheDocument());
		expect(server.sent.filter((s) => s.url.startsWith('/api/auth/invitation'))).toHaveLength(0);
	});
});
