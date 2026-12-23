/**
 * Settings > Sign-in and security as the console shows it (the section's
 * page with its parts), with the real English strings. The answers are
 * fixtures recorded from a seeded server, served by a fake server that
 * keeps what the page sent.
 *
 * - the providers, addresses, weak passwords and department limits are
 *   rows inside the column, not tables
 * - the thresholds save in seconds through the section's Save bar
 * - the directory never shows its stored password, warns without TLS, and
 *   its Test connection comes after the settings it tests and tests the
 *   values on the page
 * - help that only repeats a setting's name is gone
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setCsrfToken } from '../../../src/lib/api/client.ts';
import { choices } from '../../../src/lib/identity/choices.svelte.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import { session } from '../../../src/lib/state/session.svelte.ts';
import SecurityPage from '../../../src/routes/(console)/admin/settings/security/+page.svelte';
import DialogHost from '#lib/ui/DialogHost.svelte';
import { fail, fakeServer, ok, type Reply } from '../public/fake-server.ts';
import accountSettings from '../../fixtures/accounts/account-settings.json';
import departments from '../../fixtures/accounts/departments.json';
import roles from '../../fixtures/accounts/roles.json';
import ldap from '../../fixtures/identity/ldap.json';
import providers from '../../fixtures/identity/providers.json';
import addresses from '../../fixtures/security/addresses.json';
import callLimits from '../../fixtures/security/call-limits.json';
import policy from '../../fixtures/security/password-policy.json';
import settings from '../../fixtures/security/settings.json';
import status from '../../fixtures/security/status.json';

type Strings = Parameters<typeof setStrings>[2];

let server: ReturnType<typeof fakeServer>;

const page = (items: unknown[] = []) => ok({ items, total: items.length, limit: 100, offset: 0 });

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
	setCsrfToken('t0k');
	session.isOwner = true;
	session.permissions = ['server.config', 'integration.view', 'integration.edit', 'account.sessions'];
	choices.loaded = false;
	server = fakeServer();
});

afterEach(() => {
	vi.unstubAllGlobals();
	session.isOwner = false;
	session.permissions = [];
});

interface Over {
	addresses?: Reply;
	providers?: Reply;
	ldap?: unknown;
}

/** The answers the page and its parts ask for once */
function serve(over: Over = {}) {
	server.reply('GET /api/settings/accounts', { body: accountSettings });
	server.reply('GET /api/security/password-policy', { body: policy });
	server.reply('GET /api/security/settings', { body: settings });
	server.reply('GET /api/security/call-limits', { body: callLimits });
	server.reply(
		'GET /api/security/countries',
		ok([
			{ code: '31', regions: ['NL'] },
			{ code: '41', regions: ['CH'] },
			{ code: '43', regions: ['AT'] }
		])
	);
	server.reply('GET /api/security/weak-passwords', page());
	server.reply('GET /api/settings/ldap', { body: over.ldap ?? ldap });
	server.reply('GET /api/departments', { body: departments }, { body: departments });
	server.reply('GET /api/roles', { body: roles }, { body: roles });
	server.reply('GET /api/settings/oidc/providers', over.providers ?? { body: providers });
	server.reply('GET /api/sessions', page());
	server.reply('GET /api/security/addresses', over.addresses ?? { body: addresses });
	server.reply('GET /api/security/status', { body: status });
}

const bar = () => screen.findByRole('region', { name: 'Unsaved changes' });

describe('Lists on Sign-in and security', () => {
	test('lists the addresses with what they do, why and when they end, as rows', async () => {
		serve();
		render(SecurityPage);
		const list = await screen.findByRole('list', { name: 'Blocked and allowed addresses' });
		await waitFor(() => expect(list).toHaveTextContent('203.0.113.0/24'));
		expect(within(list).getByText(/Scanner network seen on the test instance/)).toBeInTheDocument();
		expect(list).toHaveTextContent('Wrong SIP passwords');
		expect(within(list).getAllByText('Blocked').length).toBeGreaterThan(1);
		expect(within(list).getByText('Allowed')).toBeInTheDocument();
		expect(list).toHaveTextContent('Ends');
		// An address without an end says so instead of an empty place
		expect(list).toHaveTextContent('Never ends');
		expect(screen.getByText(/Your address: 127\.0\.0\.1\./)).toBeInTheDocument();
		expect(screen.getByText(/Automatic SIP blocks are off/)).toBeInTheDocument();
		expect(screen.queryByRole('table', { name: 'Blocked and allowed addresses' })).toBeNull();
	});

	test('removes the picked addresses at once, and every entry of a source', async () => {
		serve();
		const again = [{ body: addresses }, { body: addresses }, { body: addresses }];
		server.reply('GET /api/security/addresses', ...again);
		server.reply('GET /api/security/status', { body: status }, { body: status }, { body: status });
		server.reply('POST /api/security/addresses/remove', ok({ removed: 2 }), ok({ removed: 1 }));
		render(SecurityPage);
		render(DialogHost);
		const user = userEvent.setup();
		const [a, b] = addresses.data.items;
		await user.click(await screen.findByRole('checkbox', { name: `Select ${a!.address}` }));
		await user.click(screen.getByRole('checkbox', { name: `Select ${b!.address}` }));
		await user.click(screen.getByRole('button', { name: 'Remove…' }));
		await user.click(await screen.findByRole('button', { name: 'Remove' }));
		await waitFor(() =>
			expect(server.posted('POST /api/security/addresses/remove')).toEqual([{ ids: [a!.id, b!.id] }])
		);
		await user.selectOptions(screen.getByRole('combobox', { name: 'Source' }), 'sip_password');
		await user.click(await screen.findByRole('button', { name: /^Remove all/ }));
		await user.click(await screen.findByRole('button', { name: 'Remove' }));
		await waitFor(() =>
			expect(server.posted('POST /api/security/addresses/remove')[1]).toEqual({ source: 'sip_password' })
		);
	});

	test('says so when no address is on the list, and when the list fails', async () => {
		serve({ addresses: ok({ items: [], total: 0, limit: 50, offset: 0 }) });
		const { unmount } = render(SecurityPage);
		expect(await screen.findByText('No address is blocked or allowed.')).toBeInTheDocument();
		unmount();
		serve({ addresses: fail(500, 'internal') });
		render(SecurityPage);
		expect(await screen.findByText('The address list could not be loaded.')).toBeInTheDocument();
	});

	test('offers no changes to the addresses without write access', async () => {
		session.isOwner = false;
		session.access = {
			catalog: [{ key: 'settings', read: 'server.config', write: 'server.config' }],
			sections: { settings: 'read' }
		} as unknown as typeof session.access;
		serve();
		try {
			render(SecurityPage);
			await screen.findByRole('list', { name: 'Blocked and allowed addresses' });
			const group = document.getElementById('addresses-list')!;
			expect(within(group).queryByRole('button', { name: 'Add address' })).toBeNull();
			expect(within(group).queryByRole('button', { name: /^Actions for/ })).toBeNull();
		} finally {
			session.access = null;
		}
	});

	test('lists the providers with their state and linked accounts, as rows', async () => {
		serve();
		render(SecurityPage);
		const first = providers.data.items[0]!;
		const list = await screen.findByRole('list', { name: 'Identity providers' });
		await waitFor(() => expect(list).toHaveTextContent(first.name));
		expect(list).toHaveTextContent(first.issuer_url);
		expect(within(list).getByText('On the sign-in page')).toBeInTheDocument();
		expect(list).toHaveTextContent('0 accounts');
		expect(screen.getByRole('button', { name: 'Add provider' })).toBeInTheDocument();
		expect(screen.queryByRole('table', { name: 'Identity providers' })).toBeNull();
	});

	test('says so when there is no provider, and offers no button without integration.edit', async () => {
		session.isOwner = false;
		session.permissions = ['integration.view'];
		serve({ providers: page() });
		render(SecurityPage);
		expect(await screen.findByText('No provider yet.')).toBeInTheDocument();
		expect(screen.queryByRole('button', { name: 'Add provider' })).toBeNull();
	});

	test('a failed load of the providers says so with Try again', async () => {
		serve({ providers: fail(500, 'internal', 'x') });
		render(SecurityPage);
		expect(await screen.findByText('Could not load the providers.')).toBeInTheDocument();
	});

	test('shows each department with the limits that apply and whether they are its own', async () => {
		serve();
		render(SecurityPage);
		const list = await screen.findByRole('list', { name: 'Departments' });
		const sales = within(list).getByText('Sales').closest('li')!;
		expect(sales).toHaveTextContent('Own limits');
		expect(sales).toHaveTextContent('2 calls at once');
		const support = within(list).getByText('Support').closest('li')!;
		expect(support).toHaveTextContent("The server's limits");
		expect(support).toHaveTextContent('3 calls at once');
		expect(support).toHaveTextContent('Netherlands, Switzerland, and Austria');
		expect(screen.getByLabelText('Longest outside call in minutes')).toHaveValue(180);
		expect(document.querySelector('.is-wide-group')).toBeNull();
	});
});

describe('One Save bar', () => {
	test('shows the thresholds in minutes and saves the change in seconds', async () => {
		serve();
		server.reply('PATCH /api/security/settings', ok({ ...settings.data, sip_block_seconds: 1800 }));
		render(SecurityPage);
		const block = (await screen.findAllByLabelText('Block time in minutes'))[0]!;
		expect(block).toHaveValue(1440);
		await fireEvent.input(block, { target: { value: '30' } });
		await userEvent.click(within(await bar()).getByRole('button', { name: 'Save changes' }));
		await waitFor(() => expect(server.posted('PATCH /api/security/settings')).toHaveLength(1));
		expect(server.posted('PATCH /api/security/settings')[0]).toEqual({ sip_block_seconds: 1800 });
	});
});

describe('Directory', () => {
	test('shows the saved settings, never the bind password, and tests with the values on the page', async () => {
		serve();
		server.reply(
			'POST /api/settings/ldap/test',
			ok({
				found: true,
				username: 'lea',
				display_name: 'Lea Brandt',
				email: '',
				dn: 'uid=lea',
				groups: ['reception'],
				entry_id_attribute: 'entryUUID'
			})
		);
		render(SecurityPage);
		const host = await screen.findByRole('textbox', { name: 'Host' });
		expect(host).toHaveValue(ldap.data.host);
		expect(screen.getByLabelText('Service account password')).toHaveValue('');
		expect(screen.getByText('A password is stored. Type a new one to replace it.')).toBeInTheDocument();

		await fireEvent.input(host, { target: { value: 'dc2.fernhill.example' } });
		await userEvent.type(screen.getByRole('textbox', { name: 'Username to look up' }), 'lea');
		await userEvent.click(screen.getByRole('button', { name: 'Test connection' }));
		expect(
			await screen.findByText('Found Lea Brandt. Groups: reception. Unique ID: entryUUID.')
		).toBeInTheDocument();
		expect(server.posted('POST /api/settings/ldap/test')[0]).toEqual({
			host: 'dc2.fernhill.example',
			username: 'lea'
		});
	});

	test('saves the hold-back share and refuses one over 100', async () => {
		serve();
		server.reply('PATCH /api/settings/ldap', ok({ ...ldap.data, hold_back_percent: 10 }));
		render(SecurityPage);
		const share = await screen.findByLabelText('Hold back from (%)');
		expect(share).toHaveValue(50);
		expect(screen.getByLabelText('Not checked for (hours)')).toHaveValue(24);
		await fireEvent.input(share, { target: { value: '101' } });
		expect(await screen.findByText('Type a whole number from 1 to 100.')).toBeInTheDocument();
		await fireEvent.input(share, { target: { value: '10' } });
		await userEvent.click(within(await bar()).getByRole('button', { name: 'Save changes' }));
		await waitFor(() => expect(server.posted('PATCH /api/settings/ldap')).toHaveLength(1));
		expect(server.posted('PATCH /api/settings/ldap')[0]).toEqual({ hold_back_percent: 10 });
	});

	test('says why the last directory sync changed nothing, and refuses hours it cannot keep', async () => {
		const sync = {
			at: '2026-12-05T09:00:00.000Z',
			failed: false,
			held: 'roles',
			people: 12,
			accounts: 9,
			missing: 0
		};
		serve({
			ldap: ok({
				...ldap.data,
				last_sync: { ...sync, updated: 0, roles: 7, created: 0, skipped: 0 }
			}).body
		});
		render(SecurityPage);
		expect(await screen.findByText(/the roles of 7 of 9 accounts would change at once/)).toBeInTheDocument();
		const hours = screen.getByLabelText('Update accounts from the directory every (hours)');
		await fireEvent.input(hours, { target: { value: '169' } });
		expect(await screen.findByText('Type a whole number of hours from 0 to 168.')).toBeInTheDocument();
		await fireEvent.input(hours, { target: { value: '6' } });
		await fireEvent.input(screen.getByRole('textbox', { name: 'Base DN' }), { target: { value: '' } });
		expect(await screen.findByText(/The directory sync needs a base DN/)).toBeInTheDocument();
	});

	test('Test connection comes after the switch, the host and every other setting it tests', async () => {
		serve();
		render(SecurityPage);
		const button = await screen.findByRole('button', { name: 'Test connection' });
		const user = screen.getByRole('textbox', { name: 'Username to look up' });
		for (const name of ['Sign in with the directory', 'Host', 'Port', 'Base DN', 'Group filter']) {
			const field = screen.getByLabelText(name);
			const after = field.compareDocumentPosition(user) & Node.DOCUMENT_POSITION_FOLLOWING;
			expect(after, `"Username to look up" after ${name}`).toBeTruthy();
		}
		expect(user.compareDocumentPosition(button) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
	});

	test('warns when the connection is not encrypted', async () => {
		serve({ ldap: { ...ldap, data: { ...ldap.data, security: 'none' } } });
		render(SecurityPage);
		expect(
			await screen.findByText('Without TLS, passwords cross the network unencrypted.')
		).toBeInTheDocument();
	});
});

describe('Help only where the reader needs it', () => {
	const help = (label: string) =>
		screen.getByLabelText(label).closest('.setting-row')?.querySelector('.setting-help');

	test('a setting whose name says it all has no help line; one with a range or a consequence keeps it', async () => {
		serve();
		render(SecurityPage);
		await screen.findByRole('textbox', { name: 'Host' });
		for (const label of ['Remember me for days', 'Lockout minutes', 'Host', 'Security', 'E-mail attribute']) {
			expect(help(label), `help under ${label}`).toBeFalsy();
		}
		expect(help('Require a second factor')).toBeFalsy();
		expect(help('A digit')).toBeFalsy();
		expect(help('Sign out after idle minutes')).toHaveTextContent('0: never');
		expect(help('Sign out after idle minutes')).toHaveTextContent('1 minute');
		expect(help('Session length in hours')).toHaveTextContent('1 hour');
		expect(help('Fewest characters')).toHaveTextContent('8 to 128');
		expect(help('Port')).toHaveTextContent('636 for LDAPS');
	});
});
