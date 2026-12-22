import { cleanup, render, screen, waitFor } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import { fixtureOf, type Schema } from '../helpers/openapi.ts';
import { authState, fail, fakeServer, ok } from './fake-server.ts';

vi.mock('$app/paths', () => ({ resolve: (p: string) => p || '/', asset: (p: string) => '/' + p }));

const SetupView = (await import('../../../src/lib/public/SetupView.svelte')).default;
const { i18n } = await import('#lib/i18n/i18n.svelte.ts');

let server: ReturnType<typeof fakeServer>;

beforeEach(() => {
	server = fakeServer();
	i18n.lang = 'de';
});

afterEach(() => {
	cleanup();
	vi.unstubAllGlobals();
	i18n.lang = 'en';
});

const field = (key: string) => screen.getByLabelText(new RegExp('^' + key.replaceAll('.', '\\.')));
/** The answer of POST /api/setup: the whole account, as the server's recorded user answer has it */
const owner = ok({
	user: {
		...((fixtureOf('accounts')('user') as Schema).data as Schema),
		id: '1',
		username: 'clara',
		display_name: 'Clara Fernhill'
	}
});

async function form() {
	const go = vi.fn();
	render(SetupView, { go });
	await waitFor(() => expect(field('setup.company')).toBeInTheDocument());
	return go;
}

async function fill(password = 'long-enough-1', again = password) {
	await userEvent.type(field('setup.company'), ' Fernhill IT ');
	await userEvent.type(field('setup.first_name'), 'Clara');
	await userEvent.type(field('setup.last_name'), 'Fernhill');
	await userEvent.type(field('auth.username'), 'clara');
	await userEvent.type(field('setup.email'), 'clara@fernhill.example');
	await userEvent.type(field('auth.password'), password);
	await userEvent.type(field('password_rule.repeat'), again);
}

describe('first-run setup', () => {
	test.each([location.origin, 'https://console.example', ''])(
		'offers the browser address and sends the chosen value %s',
		async (address) => {
			server.reply('GET /api/auth/state', authState({ setup_needed: true, setup_public_url: true }));
			server.reply('POST /api/setup', { status: 201, body: owner.body });
			const go = await form();
			const input = field('settings.public_url');
			expect(input).toHaveValue(location.origin);
			if (address !== location.origin) {
				await userEvent.clear(input);
				if (address) await userEvent.type(input, address);
			}
			await fill();
			const saved = server.request('POST /api/setup');
			await userEvent.click(screen.getByRole('button', { name: 'setup.save' }));
			// The save is out before the console opens, however long the page took
			await saved;
			await waitFor(() => expect(go).toHaveBeenCalledWith('/'));
			expect(server.sent.find((request) => request.url === '/api/setup')?.body).toMatchObject({
				public_url: address
			});
		}
	);

	test('makes the owner with the page language and opens the console', async () => {
		server.reply('GET /api/auth/state', authState({ setup_needed: true, csrf_token: 'csrf-setup' }));
		server.reply('POST /api/setup', { status: 201, body: owner.body });
		const go = await form();
		expect(screen.queryByLabelText(/^settings\.public_url/)).toBeNull();
		await fill();
		await userEvent.click(screen.getByRole('button', { name: 'setup.save' }));
		await waitFor(() => expect(go).toHaveBeenCalledWith('/'));
		const sent = server.sent.find((s) => s.url === '/api/setup')!;
		expect(sent.body).toEqual({
			department_name: 'Fernhill IT',
			first_name: 'Clara',
			last_name: 'Fernhill',
			username: 'clara',
			email: 'clara@fernhill.example',
			password: 'long-enough-1',
			language: 'de'
		});
		expect(sent.csrf).toBe('csrf-setup');
	});

	test('the fields it needs, a short password and two passwords that differ are refused before sending', async () => {
		server.reply('GET /api/auth/state', authState({ setup_needed: true }));
		await form();
		await userEvent.type(field('auth.password'), 'short');
		await userEvent.click(screen.getByRole('button', { name: 'setup.save' }));
		expect(screen.getByText('setup.enter_company')).toBeInTheDocument();
		expect(screen.getByText('setup.enter_username')).toBeInTheDocument();
		expect(screen.getByText('api_errors.password_policy_too_short')).toBeInTheDocument();
		expect(field('setup.company')).toHaveFocus();
		await userEvent.clear(field('auth.password'));
		await fill('long-enough-1', 'long-enough-2');
		await userEvent.click(screen.getByRole('button', { name: 'setup.save' }));
		expect(screen.getByText('password_rule.differ')).toBeInTheDocument();
		expect(server.posted('POST /api/setup')).toHaveLength(0);
	});

	test("the server's refusal of a field is shown at that field", async () => {
		server.reply('GET /api/auth/state', authState({ setup_needed: true }));
		server.reply(
			'POST /api/setup',
			fail(400, 'username_invalid', 'A username is 1 to 64 lower-case letters.')
		);
		const go = await form();
		await fill();
		await userEvent.click(screen.getByRole('button', { name: 'setup.save' }));
		await waitFor(() => expect(field('auth.username')).toHaveAttribute('aria-invalid', 'true'));
		expect(field('auth.username')).toHaveAccessibleDescription(/A username is 1 to 64/);
		expect(go).not.toHaveBeenCalled();
	});

	test('a server set up meanwhile says so and leads to the sign-in', async () => {
		server.reply('GET /api/auth/state', authState({ setup_needed: true }));
		server.reply('POST /api/setup', fail(409, 'setup_done', 'This server is set up already.'));
		const go = await form();
		await fill();
		await userEvent.click(screen.getByRole('button', { name: 'setup.save' }));
		await waitFor(() =>
			expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent('setup.done_title')
		);
		expect(screen.getByRole('link', { name: 'errors.go_sign_in' })).toHaveAttribute('href', '/login');
		expect(go).not.toHaveBeenCalled();
	});

	test('a server that is set up shows no form', async () => {
		server.reply('GET /api/auth/state', authState({ setup_needed: false }));
		render(SetupView, { go: vi.fn() });
		await waitFor(() =>
			expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent('setup.done_title')
		);
		expect(screen.queryByLabelText(/^setup\.company/)).toBeNull();
		expect(screen.getByText('setup.done_text')).toBeInTheDocument();
	});
});

describe('first-run setup on the VM image', () => {
	test('asks for the setup code first and sends it', async () => {
		server.reply('GET /api/auth/state', authState({ setup_needed: true, setup_code_required: true }));
		server.reply('POST /api/setup', { status: 201, body: owner.body });
		const go = await form();
		await fill();
		await userEvent.click(screen.getByRole('button', { name: 'setup.save' }));
		expect(screen.getByText('setup.enter_code')).toBeInTheDocument();
		expect(field('setup.code')).toHaveFocus();
		expect(server.posted('POST /api/setup')).toHaveLength(0);
		await userEvent.type(field('setup.code'), ' k7qm-4xpd ');
		await userEvent.click(screen.getByRole('button', { name: 'setup.save' }));
		await waitFor(() => expect(go).toHaveBeenCalledWith('/'));
		expect(server.sent.find((s) => s.url === '/api/setup')!.body).toMatchObject({ setup_code: 'k7qm-4xpd' });
	});

	test('a wrong code is shown at the code field', async () => {
		server.reply('GET /api/auth/state', authState({ setup_needed: true, setup_code_required: true }));
		server.reply('POST /api/setup', fail(403, 'setup_code_wrong', 'The setup code is wrong.'));
		const go = await form();
		await userEvent.type(field('setup.code'), 'AAAA-AAAA');
		await fill();
		await userEvent.click(screen.getByRole('button', { name: 'setup.save' }));
		await waitFor(() => expect(field('setup.code')).toHaveAttribute('aria-invalid', 'true'));
		expect(field('setup.code')).toHaveAccessibleDescription(/The setup code is wrong/);
		expect(go).not.toHaveBeenCalled();
	});

	test('without the setting there is no code field', async () => {
		server.reply('GET /api/auth/state', authState({ setup_needed: true }));
		await form();
		expect(screen.queryByLabelText(/^setup\.code/)).toBeNull();
	});
});
