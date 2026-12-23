/**
 * The parts of the lookup providers with the real English strings and the
 * recorded answers of tests/fixtures/lookup: the contact of a call with its
 * computers, the call screen that shows it, the test dialog and the sheet
 * that adds a provider.
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import * as v from 'valibot';
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setCsrfToken } from '../../../src/lib/api/client.ts';
import { LookupProviderPage, LookupTemplatePage, type LookupContact } from '../../../src/lib/api/lookup.ts';
import { PhonebookLookup } from '../../../src/lib/api/phonebook.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import CallPanel from '../../../src/lib/caller/CallPanel.svelte';
import type { CallView } from '../../../src/lib/caller/types.ts';
import { contactOf } from '../../../src/lib/webcaller/contact.ts';
import { lookupProviders } from '../../../src/lib/webcaller/lookupsearch.svelte.ts';
import ContactSheet from '../../../src/lib/caller/ContactSheet.svelte';
import ContactPanel from '../../../src/lib/webcaller/ContactPanel.svelte';
import ProviderSheet from '../../../src/routes/(console)/admin/settings/integrations/lookup/ProviderSheet.svelte';
import TestDialog from '../../../src/routes/(console)/admin/settings/integrations/lookup/TestDialog.svelte';
import lookup from '../../fixtures/lookup/phonebook-lookup.json';
import page from '../../fixtures/lookup/providers.json';
import templatePage from '../../fixtures/lookup/templates.json';
import testFailed from '../../fixtures/lookup/test-failed.json';
import testFound from '../../fixtures/lookup/test-found.json';
import testNotFound from '../../fixtures/lookup/test-not-found.json';

type Strings = Parameters<typeof setStrings>[2];

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
	setCsrfToken('t0k');
});

afterEach(() => {
	vi.unstubAllGlobals();
});

const json = (body: unknown, status = 200) =>
	new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });

const contact = v.parse(PhonebookLookup, lookup.data).contact as LookupContact;
const providers = v.parse(LookupProviderPage, page.data).items;
const templates = v.parse(LookupTemplatePage, templatePage.data).items;

describe('ContactPanel', () => {
	test('names the provider and opens the contact and each computer there', () => {
		render(ContactPanel, { contact });
		expect(screen.getByText('From NeoDesk')).toBeInTheDocument();
		const open = screen.getByRole('link', { name: 'Open in NeoDesk' });
		expect(open).toHaveAttribute('href', contact.open_url);
		expect(open).toHaveAttribute('target', '_blank');
		expect(open).toHaveAttribute('rel', 'noopener noreferrer');

		const list = screen.getByRole('list', { name: 'Computers' });
		expect(within(list).getByText('Online')).toBeInTheDocument();
		expect(within(list).getByText('Offline')).toBeInTheDocument();
		for (const d of contact.devices) {
			const link = within(list).getByRole('link', { name: `Open a remote session to ${d.name}` });
			expect(link).toHaveAttribute('href', d.open_url);
			expect(link).toHaveAttribute('rel', 'noopener noreferrer');
		}
		expect(screen.getByText(contact.company)).toBeInTheDocument();
	});

	test('a computer without a link has no button and a contact without devices no list', () => {
		render(ContactPanel, {
			contact: { ...contact, devices: [{ id: 'x', name: 'SHELF-PC', online: null, open_url: '' }] }
		});
		expect(screen.getByText('State not known')).toBeInTheDocument();
		expect(screen.queryByRole('link', { name: /remote session/ })).toBeNull();
	});

	test('no list of computers when the provider names none', () => {
		render(ContactPanel, { contact: { ...contact, devices: [] } });
		expect(screen.queryByRole('list', { name: 'Computers' })).toBeNull();
	});
});

describe('the call screen with a contact', () => {
	const call: CallView = {
		id: 'c1',
		name: 'Nora Vogel',
		meta: 'You called +49 30 23125 700',
		seconds: 12,
		stateWord: '',
		held: false,
		heldSeconds: null,
		muted: false,
		reconnectingSeconds: null,
		quality: 'good',
		weakText: '',
		recordingSeconds: null,
		talking: true,
		movedTo: null
	};
	const features = {
		record: false,
		join: false,
		move: false,
		mini: false,
		tips: false,
		keypad: true
	};
	const noop = () => {};
	const on = {
		mute: noop,
		hold: noop,
		keypad: noop,
		audio: noop,
		transfer: noop,
		add: noop,
		record: noop,
		hangup: noop,
		swap: noop,
		join: noop,
		completeTransfer: noop,
		answerWaiting: noop,
		declineWaiting: noop,
		move: noop,
		moveBack: noop,
		mini: noop
	};

	test('shows the computers of a NeoDesk contact during the call', () => {
		render(CallPanel, { call, features, on, contact });
		expect(screen.getByRole('link', { name: 'Open a remote session to VOGEL-LAPTOP' })).toBeInTheDocument();
	});

	test('shows nothing more for a caller no provider knows', () => {
		render(CallPanel, { call: { ...call, name: '+49 30 23125 700' }, features, on, contact: null });
		expect(screen.queryByText('From NeoDesk')).toBeNull();
	});

	test('offers to add a caller nobody knows, but not one a provider knows', async () => {
		const addContact = vi.fn();
		const { rerender } = render(CallPanel, { call, features, on: { ...on, addContact }, contact: null });
		await fireEvent.click(screen.getByRole('button', { name: 'Add to contacts' }));
		expect(addContact).toHaveBeenCalledOnce();
		await rerender({ contact });
		expect(screen.queryByRole('button', { name: 'Add to contacts' })).toBeNull();
	});

	test('the call takes the contact a provider found for its number', () => {
		const found = v.parse(PhonebookLookup, lookup.data);
		expect(contactOf(found)?.devices.length).toBeGreaterThan(0);
		expect(contactOf({ ...found, source: 'company' })).toBeNull();
	});
});

describe('adding an unknown caller', () => {
	const initial = {
		first_name: 'Pia',
		last_name: 'Krause',
		company: '',
		email: '',
		numbers: { work: '+493023125702' }
	};
	const offered = [
		{ id: '7', name: 'Krause CRM', can_search: true, can_add_contact: true },
		{ id: '1', name: 'NeoDesk', can_search: true, can_add_contact: false }
	];

	afterEach(() => (lookupProviders.list = []));

	test('offers the providers that take contacts and sends the new one there', async () => {
		lookupProviders.list = offered;
		const added = { ...contact, provider_id: '7', provider_name: 'Krause CRM', name: 'Pia Krause' };
		const fetch = vi.fn(async () => json({ success: true, data: added }, 201));
		vi.stubGlobal('fetch', fetch);
		const onadded = vi.fn();
		const onsaved = vi.fn();
		render(ContactSheet, { open: true, scope: 'personal', initial, onsaved, onadded });
		const where = screen.getByRole('group', { name: 'Add to' });
		expect(
			within(where)
				.getAllByRole('button')
				.map((b) => b.textContent)
		).toEqual(['Personal', 'Krause CRM']);
		await fireEvent.click(within(where).getByRole('button', { name: 'Krause CRM' }));
		expect(screen.getByLabelText('Phone number')).toHaveValue('+49 30 23125 702');
		expect(screen.queryByLabelText('Fax')).toBeNull();
		await fireEvent.click(screen.getByRole('button', { name: 'Add contact' }));
		await waitFor(() => expect(onadded).toHaveBeenCalledWith(added));
		expect(onsaved).not.toHaveBeenCalled();
		const [url, init] = fetch.mock.calls[0] as unknown as [string, RequestInit];
		expect(url).toContain('/api/lookup/providers/7/contacts');
		expect(JSON.parse(String(init.body))).toMatchObject({ first_name: 'Pia', last_name: 'Krause' });
	});

	test('names no provider where the page did not ask for them', () => {
		lookupProviders.list = offered;
		render(ContactSheet, { open: true, scope: 'personal', chooseScope: true, initial, onsaved: () => {} });
		expect(screen.queryByRole('button', { name: 'Krause CRM' })).toBeNull();
		expect(screen.getByRole('button', { name: 'Company' })).toBeInTheDocument();
	});
});

describe('TestDialog', () => {
	const neodesk = providers[0]!;

	test('asks with the number and shows the contact and the request', async () => {
		const fetch = vi.fn(async () => json(testFound));
		vi.stubGlobal('fetch', fetch);
		render(TestDialog, { provider: neodesk, onclose: () => {} });
		await fireEvent.input(screen.getByLabelText('Number'), { target: { value: '+49 30 23125700' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Ask' }));
		await waitFor(() => expect(screen.getByText(/^Found in \d+ ms\.$/)).toBeInTheDocument());
		const [url, init] = fetch.mock.calls[0] as unknown as [string, RequestInit];
		expect(url).toContain('/api/lookup/providers/1/test');
		expect(JSON.parse(String(init.body))).toEqual({ number: '+49 30 23125700' });
		expect(screen.getByRole('link', { name: 'Open a remote session to VOGEL-LAPTOP' })).toBeInTheDocument();
		expect(
			screen.getByText(/^GET http:\/\/127\.0\.0\.1:\d+\/api\/integrations\/neopbx\/contacts/)
		).toBeInTheDocument();
	});

	test('says when the provider knows nobody with the number', async () => {
		vi.stubGlobal(
			'fetch',
			vi.fn(async () => json(testNotFound))
		);
		render(TestDialog, { provider: neodesk, onclose: () => {} });
		await fireEvent.input(screen.getByLabelText('Number'), { target: { value: '+49 30 23125799' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Ask' }));
		await waitFor(() =>
			expect(screen.getByText('The provider knows nobody with +493023125799.')).toBeInTheDocument()
		);
	});

	test('says why a provider could not answer', async () => {
		vi.stubGlobal(
			'fetch',
			vi.fn(async () => json(testFailed))
		);
		render(TestDialog, { provider: providers[1]!, onclose: () => {} });
		await fireEvent.input(screen.getByLabelText('Number'), { target: { value: '+49 30 23125700' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Ask' }));
		await waitFor(() => expect(screen.getAllByText('The provider could not be reached.').length).toBe(2));
	});

	test('asks for a number before it sends anything', async () => {
		const fetch = vi.fn();
		vi.stubGlobal('fetch', fetch);
		render(TestDialog, { provider: neodesk, onclose: () => {} });
		await fireEvent.click(screen.getByRole('button', { name: 'Ask' }));
		expect(await screen.findByText('Enter a number.')).toBeInTheDocument();
		expect(fetch).not.toHaveBeenCalled();
	});
});

describe('ProviderSheet', () => {
	test('adds NeoDesk from its template with the token', async () => {
		const fetch = vi.fn(async () => json({ success: true, data: providers[0] }));
		vi.stubGlobal('fetch', fetch);
		const onsaved = vi.fn();
		render(ProviderSheet, { templates, departments: [], onclose: () => {}, onsaved });
		await fireEvent.input(screen.getByLabelText(/^Name/), { target: { value: 'NeoDesk' } });
		await fireEvent.input(screen.getByLabelText(/^Address/), {
			target: { value: 'https://desk.fernhill.example' }
		});
		await fireEvent.input(screen.getByLabelText(/^Key, token or password/), { target: { value: 'tok-123' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Add provider' }));
		await waitFor(() => expect(onsaved).toHaveBeenCalled());
		const [url, init] = fetch.mock.calls[0] as unknown as [string, RequestInit];
		expect(url).toContain('/api/lookup/providers');
		expect(init.method).toBe('POST');
		const body = JSON.parse(String(init.body)) as Record<string, unknown>;
		expect(body).toMatchObject({
			template: 'neodesk',
			name: 'NeoDesk',
			base_url: 'https://desk.fernhill.example',
			auth_kind: 'bearer',
			secret: 'tok-123'
		});
	});

	test('a new provider with sign-in needs its secret', async () => {
		const fetch = vi.fn();
		vi.stubGlobal('fetch', fetch);
		render(ProviderSheet, { templates, departments: [], onclose: () => {}, onsaved: () => {} });
		await fireEvent.input(screen.getByLabelText(/^Name/), { target: { value: 'NeoDesk' } });
		await fireEvent.input(screen.getByLabelText(/^Address/), {
			target: { value: 'https://desk.fernhill.example' }
		});
		await fireEvent.click(screen.getByRole('button', { name: 'Add provider' }));
		expect(await screen.findByText('Enter the key, token or password for this address.')).toBeInTheDocument();
		expect(fetch).not.toHaveBeenCalled();
	});

	test('OAuth 2 asks for the client and shows the address to register', async () => {
		vi.stubGlobal(
			'fetch',
			vi.fn(async () =>
				json({
					success: true,
					data: { redirect_url: 'https://pbx.fernhill.example/api/lookup/callback/k1', redirect_key: 'k1' }
				})
			)
		);
		render(ProviderSheet, { templates, departments: [], onclose: () => {}, onsaved: () => {} });
		await fireEvent.change(screen.getByLabelText('How the server signs in'), { target: { value: 'oauth2' } });
		expect(
			await screen.findByText('https://pbx.fernhill.example/api/lookup/callback/k1')
		).toBeInTheDocument();
		expect(screen.getByLabelText(/^Authorization endpoint/)).toBeInTheDocument();
		await fireEvent.change(screen.getByLabelText('Who signs in'), {
			target: { value: 'client_credentials' }
		});
		expect(screen.queryByLabelText(/^Authorization endpoint/)).toBeNull();
		expect(screen.queryByText('https://pbx.fernhill.example/api/lookup/callback/k1')).toBeNull();
		await fireEvent.click(screen.getByRole('button', { name: 'Add provider' }));
		expect(await screen.findByText('Enter the client secret.')).toBeInTheDocument();
	});

	test('a provider with the shared address shows its own and asks whether it is registered', async () => {
		const fetch = vi.fn(async () => json({ success: true, data: providers[0] }));
		vi.stubGlobal('fetch', fetch);
		const provider = {
			...providers[0]!,
			auth_kind: 'oauth2' as const,
			oauth: {
				grant: 'authorization_code' as const,
				client_id: 'neopbx',
				authorize_url: 'https://login.example.com/authorize',
				token_url: 'https://login.example.com/token',
				scopes: '',
				client_auth: 'basic' as const,
				issuer: '',
				revoke_url: '',
				redirect_url: 'https://pbx.fernhill.example/api/lookup/callback/1',
				old_redirect: true,
				state: 'signed_in' as const,
				signed_in_at: null,
				signed_in_by: 'olivia',
				error: '',
				error_at: null
			}
		};
		const onsaved = vi.fn();
		render(ProviderSheet, { provider, templates, departments: [], onclose: () => {}, onsaved });
		expect(screen.getByText(provider.oauth.redirect_url)).toBeInTheDocument();
		await fireEvent.click(
			screen.getByRole('checkbox', { name: 'The new redirect URI is entered at the provider' })
		);
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		await waitFor(() => expect(onsaved).toHaveBeenCalled());
		const [, init] = fetch.mock.calls[0] as unknown as [string, RequestInit];
		expect(JSON.parse(String(init.body))).toMatchObject({ oauth: { old_redirect: false } });
	});

	test('a change sends only what changed and keeps the stored secret', async () => {
		const fetch = vi.fn(async () => json({ success: true, data: providers[0] }));
		vi.stubGlobal('fetch', fetch);
		const onsaved = vi.fn();
		render(ProviderSheet, { provider: providers[0], templates, departments: [], onclose: () => {}, onsaved });
		await fireEvent.input(screen.getByLabelText(/^Name/), { target: { value: 'NeoDesk support' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		await waitFor(() => expect(onsaved).toHaveBeenCalled());
		const [, init] = fetch.mock.calls[0] as unknown as [string, RequestInit];
		expect(init.method).toBe('PATCH');
		expect(JSON.parse(String(init.body))).toEqual({ name: 'NeoDesk support' });
	});
});
