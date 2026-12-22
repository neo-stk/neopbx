/**
 * The parts of the sign-in settings with the real English strings: the
 * group map editor and the provider sheet (the provider list and the
 * directory are tested on their page, tests/unit/settings/security-page.test.ts). Requests go to a fake server that keeps what they sent.
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setCsrfToken } from '../../../src/lib/api/client.ts';
import DialogHost from '#lib/ui/DialogHost.svelte';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import GroupMapEditor from '../../../src/lib/identity/GroupMapEditor.svelte';
import ProviderSheet from '../../../src/lib/identity/ProviderSheet.svelte';
import { choices } from '../../../src/lib/identity/choices.svelte.ts';
import { session } from '../../../src/lib/state/session.svelte.ts';
import { fakeServer, ok } from '../public/fake-server.ts';
import providers from '../../fixtures/identity/providers.json';
import departments from '../../fixtures/accounts/departments.json';
import roles from '../../fixtures/accounts/roles.json';

type Strings = Parameters<typeof setStrings>[2];

let server: ReturnType<typeof fakeServer>;

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
	setCsrfToken('t0k');
	session.isOwner = true;
	session.permissions = ['integration.view', 'integration.edit', 'role.view', 'department.view'];
	choices.loaded = false;
	server = fakeServer();
	server.reply('GET /api/departments', { body: departments }, { body: departments });
	server.reply('GET /api/roles', { body: roles }, { body: roles });
});

afterEach(() => {
	vi.unstubAllGlobals();
	session.isOwner = false;
	session.permissions = [];
});

const roleOptions = [
	{ value: 'manager', label: 'Manager' },
	{ value: 'user', label: 'User' },
	{ value: 'system_admin', label: 'System admin' }
];
const deptOptions = [
	{ value: '1', label: 'Fernhill IT' },
	{ value: '2', label: 'Support' }
];

describe('GroupMapEditor', () => {
	test('adds a rule, hides the department for a system role and says what a rule lacks', async () => {
		const onchange = vi.fn();
		const { rerender } = render(GroupMapEditor, {
			id: 'map',
			rows: [],
			roles: roleOptions,
			departments: deptOptions,
			systemRoles: ['system_admin'],
			onchange
		});
		expect(screen.getByText('No rules. Everyone gets the default role.')).toBeInTheDocument();
		await fireEvent.click(screen.getByRole('button', { name: 'Add rule' }));
		expect(onchange).toHaveBeenLastCalledWith([{ group: '', role: 'manager', department_id: '1' }]);

		await rerender({ rows: [{ group: '', role: 'system_admin', department_id: '' }] });
		expect(screen.getByText('Enter a group.')).toBeInTheDocument();
		expect(screen.queryByRole('combobox', { name: 'Department of rule 1' })).toBeNull();
		expect(screen.getByText('In every department')).toBeInTheDocument();

		await rerender({ rows: [{ group: 'it', role: 'manager', department_id: '' }] });
		expect(screen.getByText('Pick a department for this role.')).toBeInTheDocument();
		await fireEvent.click(screen.getByRole('button', { name: 'Remove rule 1' }));
		expect(onchange).toHaveBeenLastCalledWith([]);
	});
});

describe('ProviderSheet', () => {
	test('a new provider: checks the fields, then sends them with the secret and PKCE on', async () => {
		const created = providers.data.items[0]!;
		server.reply('POST /api/settings/oidc/providers', ok(created));
		server.reply(
			'GET /api/settings/oidc/redirect-url',
			ok({ redirect_url: 'https://pbx.fernhill.example/api/auth/oidc/callback' })
		);
		const onsaved = vi.fn();
		render(ProviderSheet, { provider: null, onclose: vi.fn(), onsaved });
		await screen.findByRole('combobox', { name: /Default department/ });
		await fireEvent.click(screen.getByRole('button', { name: 'Add provider' }));
		expect(await screen.findByText('Enter a name.')).toBeInTheDocument();
		expect(server.posted('POST /api/settings/oidc/providers')).toEqual([]);

		await userEvent.type(screen.getByRole('textbox', { name: /^Name/ }), 'Fernhill Login');
		await userEvent.type(
			screen.getByRole('textbox', { name: /^Issuer URL/ }),
			'https://login.fernhill.example/realms/fernhill'
		);
		await userEvent.type(screen.getByRole('textbox', { name: /^Client ID/ }), 'neopbx');
		await userEvent.type(screen.getByLabelText(/^Client secret/), 'shh');
		await fireEvent.click(screen.getByRole('button', { name: 'Add provider' }));
		await waitFor(() => expect(onsaved).toHaveBeenCalledTimes(1));
		const body = server.posted('POST /api/settings/oidc/providers')[0]!;
		expect(body).toMatchObject({
			name: 'Fernhill Login',
			issuer_url: 'https://login.fernhill.example/realms/fernhill',
			client_id: 'neopbx',
			client_secret: 'shh',
			use_pkce: true,
			default_department_id: '1'
		});
		// The callback to register at the provider is the server's, on the
		// console address, not the browser's (#236)
		expect(screen.getByText('https://pbx.fernhill.example/api/auth/oidc/callback')).toBeInTheDocument();
	});

	test('a change sends only what changed; the stored secret stays', async () => {
		const p = providers.data.items[0]!;
		server.reply('PATCH /api/settings/oidc/providers/' + p.id, ok(p));
		render(ProviderSheet, { provider: p as never, onclose: vi.fn(), onsaved: vi.fn() });
		await screen.findByRole('combobox', { name: /Default department/ });
		expect(screen.getByText('A secret is stored. Type a new one to replace it.')).toBeInTheDocument();
		await fireEvent.click(screen.getByRole('checkbox', { name: /Show on the sign-in page/ }));
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		await waitFor(() => expect(server.posted('PATCH /api/settings/oidc/providers/')).toHaveLength(1));
		expect(server.posted('PATCH /api/settings/oidc/providers/')[0]).toEqual({ enabled: !p.enabled });
	});

	test('uploads an icon as a file, previews it and confirms removal', async () => {
		const p = providers.data.items[0]!;
		const path = `/api/settings/oidc/providers/${p.id}/icon`;
		const icon = { icon_set: true, icon_url: `${path}?v=new` };
		const oniconchange = vi.fn();
		server.reply(`PUT ${path}`, ok(icon));
		server.reply(`DELETE ${path}`, ok());
		render(DialogHost);
		render(ProviderSheet, { provider: p as never, onclose: vi.fn(), onsaved: vi.fn(), oniconchange });
		const input = screen.getByLabelText('Sign-in button icon');
		const file = new File(['image'], 'icon.svg', { type: 'image/svg+xml' });
		await fireEvent.change(input, { target: { files: [file] } });
		const preview = await screen.findByRole('img', { name: 'Sign-in button icon preview' });
		expect(preview).toHaveAttribute('src', icon.icon_url);
		expect(server.sent.find((r) => r.method === 'PUT')).toMatchObject({ file, csrf: 't0k' });
		expect(oniconchange).toHaveBeenLastCalledWith(p.id, icon);

		await fireEvent.click(screen.getByRole('button', { name: 'Remove icon…' }));
		const confirmation = await screen.findByRole('dialog', {
			name: 'Remove the icon from this sign-in button?'
		});
		await fireEvent.click(within(confirmation).getByRole('button', { name: 'Remove' }));
		await waitFor(() => expect(preview).not.toBeInTheDocument());
		expect(server.sent.find((r) => r.method === 'DELETE')?.url).toBe(path);
		expect(oniconchange).toHaveBeenLastCalledWith(p.id, { icon_set: false, icon_url: '' });
	});

	test("Test discovery says what it found, or the server's sentence", async () => {
		server.reply(
			'POST /api/settings/oidc/discover',
			ok({
				issuer: 'https://login.fernhill.example/realms/fernhill',
				authorization_endpoint: 'a',
				token_endpoint: 't',
				userinfo_endpoint: 'u',
				jwks_uri: 'j',
				end_session_endpoint: '',
				signing_keys: 2,
				kind: 'keycloak',
				asks_auth_time: true
			}),
			{
				status: 502,
				body: {
					success: false,
					error: 'The server may not connect to this address.',
					code: 'target_not_allowed'
				}
			}
		);
		render(ProviderSheet, { provider: null, onclose: vi.fn(), onsaved: vi.fn() });
		await userEvent.type(
			screen.getByRole('textbox', { name: /^Issuer URL/ }),
			'https://login.fernhill.example/realms/fernhill'
		);
		await fireEvent.click(screen.getByRole('button', { name: 'Test discovery' }));
		expect(
			await screen.findByText(
				'Discovery works: issuer https://login.fernhill.example/realms/fernhill, 2 signing keys.'
			)
		).toBeInTheDocument();
		await fireEvent.click(screen.getByRole('button', { name: 'Test discovery' }));
		expect(await screen.findByText('The server may not connect to this address.')).toBeInTheDocument();
	});

	test('Test discovery of Microsoft Entra ID says to add auth_time, with the docs', async () => {
		server.reply(
			'POST /api/settings/oidc/discover',
			ok({
				issuer: 'https://login.microsoftonline.com/0f1e2d3c-4b5a-6978-8a9b-0c1d2e3f4a5b/v2.0',
				authorization_endpoint: 'a',
				token_endpoint: 't',
				userinfo_endpoint: 'u',
				jwks_uri: 'j',
				end_session_endpoint: '',
				signing_keys: 3,
				kind: 'microsoft_entra_id',
				asks_auth_time: false
			})
		);
		render(ProviderSheet, { provider: null, onclose: vi.fn(), onsaved: vi.fn() });
		expect(screen.queryByText(/optional claim auth_time/)).toBeNull();
		await userEvent.type(screen.getByRole('textbox', { name: /^Name/ }), 'Fernhill Entra');
		await userEvent.type(
			screen.getByRole('textbox', { name: /^Issuer URL/ }),
			'https://login.microsoftonline.com/0f1e2d3c-4b5a-6978-8a9b-0c1d2e3f4a5b/v2.0'
		);
		await fireEvent.click(screen.getByRole('button', { name: 'Test discovery' }));
		expect(
			await screen.findByText(
				/Microsoft Entra ID sends the sign-in time only after you add the optional claim auth_time to the ID token of this app registration\. Without it, nobody can confirm a protected change through Fernhill Entra\./
			)
		).toBeInTheDocument();
		expect(screen.getByRole('link', { name: 'How to change it' })).toHaveAttribute(
			'href',
			'https://neopbx.org/docs/administration/provider-check#microsoft-entra-id'
		);
	});

	test('a provider whose last sign-in carried no auth_time says so on its sheet', async () => {
		const p = {
			...providers.data.items[0]!,
			auth_time_claim: 'missing' as const,
			refresh_token_sent: 'missing' as const,
			kind: ''
		};
		render(ProviderSheet, { provider: p, onclose: vi.fn(), onsaved: vi.fn() });
		expect(
			await screen.findByText(
				new RegExp(
					`The last sign-in through ${p.name} carried no sign-in time, so nobody can confirm a protected change through it\\. Let ${p.name} send auth_time in the ID token\\.`
				)
			)
		).toBeInTheDocument();
		expect(screen.getByRole('link', { name: 'How to change it' })).toHaveAttribute(
			'href',
			'https://neopbx.org/docs/administration/provider-check#what-neopbx-asks-for'
		);
		// Nor a refresh token, which the hours between two checks need
		expect(screen.getByText(/brought no refresh token, so the server cannot ask/)).toBeInTheDocument();
		// The addresses to register at the provider
		expect(screen.getByText(p.backchannel_logout_url)).toBeInTheDocument();
	});
});
