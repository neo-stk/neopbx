/**
 * The parts of the voicemail pages, rendered with the real English
 * strings and answers recorded from a seeded server.
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setCsrfToken } from '../../../src/lib/api/client.ts';
import type { MyBox } from '../../../src/lib/api/voicemail.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import { session } from '../../../src/lib/state/session.svelte.ts';
import BoxSettings from '../../../src/lib/voicemail/BoxSettings.svelte';
import ForwardDialog from '../../../src/lib/voicemail/ForwardDialog.svelte';
import GreetingsPanel from '../../../src/lib/voicemail/GreetingsPanel.svelte';
import MessageSheet from '../../../src/lib/voicemail/MessageSheet.svelte';
import MessagesPanel from '../../../src/lib/voicemail/MessagesPanel.svelte';
import DialogHost from '#lib/ui/DialogHost.svelte';
import Player from '../../../src/lib/voicemail/Player.svelte';
import BoxesPage from '../../../src/routes/(console)/admin/incoming-calls/voicemail/+page.svelte';
import ServerSettings from '../../../src/lib/voicemail/ServerSettings.svelte';
import boxFixture from '../../fixtures/voicemail/box.json';
import greetings from '../../fixtures/voicemail/greetings.json';
import messages from '../../fixtures/voicemail/messages.json';
import mine from '../../fixtures/voicemail/my-boxes.json';
import settings from '../../fixtures/voicemail/settings.json';
import usage from '../../fixtures/voicemail/usage.json';
import me from '../../fixtures/accounts/me.json';
import stepUp from '../../fixtures/accounts/step-up.json';

vi.mock('$app/state', () => ({ page: { url: new URL('http://localhost/admin/incoming-calls/voicemail') } }));
vi.mock('$app/navigation', () => ({ goto: vi.fn(), beforeNavigate: vi.fn() }));

type Strings = Parameters<typeof setStrings>[2];
const vm = en.voicemail;

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
	setCsrfToken('t0k');
});

afterEach(() => {
	vi.unstubAllGlobals();
	session.isOwner = false;
	session.permissions = [];
});

const json = (body: unknown, status = 200) =>
	new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });

const ownerBox = { ...boxFixture.data, own: true } as MyBox;
const userBoxes = mine.data.items as MyBox[];

/** A fetch that answers by method and path, and records every request */
function server(routes: Record<string, (body: unknown, url: URL) => Response>) {
	const calls: { method: string; path: string; body: unknown }[] = [];
	const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
		const url = new URL(String(input), 'http://localhost');
		const method = init?.method ?? 'GET';
		const body = typeof init?.body === 'string' ? JSON.parse(init.body) : init?.body;
		calls.push({ method, path: url.pathname, body });
		const h = routes[`${method} ${url.pathname}`];
		return h ? h(body, url) : json({ success: false, error: 'not here', code: 'not_found' }, 404);
	});
	vi.stubGlobal('fetch', fetchMock);
	return calls;
}

describe('MessagesPanel', () => {
	test('lists the messages with new and heard, and deletes one after asking', async () => {
		const calls = server({
			'GET /api/voicemail/boxes/1/messages': () => json(messages),
			'DELETE /api/voicemail/messages/1': () => json({ success: true })
		});
		render(DialogHost);
		render(MessagesPanel, { box: ownerBox, canDelete: true });
		expect(await screen.findByText('Lena Brandt')).toBeInTheDocument();
		expect(within(screen.getByRole('table')).getAllByText(vm.state_new).length).toBe(2);
		expect(within(screen.getByRole('table')).getAllByText(vm.state_heard).length).toBe(2);
		expect(screen.getByText(vm.unknown_caller)).toBeInTheDocument();
		await fireEvent.click(screen.getByRole('button', { name: 'Actions for the message from Lena Brandt' }));
		await fireEvent.click(await screen.findByRole('menuitem', { name: vm.delete_menu }));
		await fireEvent.click(await screen.findByRole('button', { name: vm.delete }));
		await waitFor(() =>
			expect(calls.some((c) => c.method === 'DELETE' && c.path === '/api/voicemail/messages/1')).toBe(true)
		);
	});

	test('shows the page before when the only message of the last page is deleted', async () => {
		const first = messages.data.items[0]!;
		let total = 51;
		// Page one says how many there are, page two holds the last one, then nothing
		const calls = server({
			'GET /api/voicemail/boxes/1/messages': (_body, url) => {
				const second = url.searchParams.get('offset') === '50';
				const items = second
					? total > 50
						? [{ ...first, id: '99', caller_name: 'Last Caller' }]
						: []
					: [first];
				return json({ success: true, data: { items, total, limit: 50, offset: second ? 50 : 0 } });
			},
			'DELETE /api/voicemail/messages/99': () => {
				total = 50;
				return json({ success: true });
			}
		});
		render(DialogHost);
		render(MessagesPanel, { box: ownerBox, canDelete: true });
		await screen.findByText('Lena Brandt');
		await fireEvent.click(screen.getByRole('button', { name: /next/i }));
		await screen.findByText('Last Caller');
		await fireEvent.click(screen.getByRole('button', { name: 'Actions for the message from Last Caller' }));
		await fireEvent.click(await screen.findByRole('menuitem', { name: vm.delete_menu }));
		await fireEvent.click(await screen.findByRole('button', { name: vm.delete }));
		expect(await screen.findByText('Lena Brandt')).toBeInTheDocument();
		expect(calls.filter((c) => c.method === 'DELETE')).toHaveLength(1);
	});

	test('a person who only listens gets no delete', async () => {
		server({ 'GET /api/voicemail/boxes/1/messages': () => json(messages) });
		render(MessagesPanel, { box: ownerBox, canDelete: false });
		await fireEvent.click(
			await screen.findByRole('button', { name: 'Actions for the message from Lena Brandt' })
		);
		expect(await screen.findByRole('menuitem', { name: vm.forward_menu })).toBeInTheDocument();
		expect(screen.queryByRole('menuitem', { name: vm.delete_menu })).toBeNull();
	});

	test('a failed list says so with Try again', async () => {
		server({ 'GET /api/voicemail/boxes/1/messages': () => json({ success: false, error: 'down' }, 500) });
		render(MessagesPanel, { box: ownerBox, canDelete: true });
		expect(await screen.findByText(vm.list_failed)).toBeInTheDocument();
	});
});

describe('MessageSheet', () => {
	test('playing a new message marks it heard once', async () => {
		const calls = server({
			'PATCH /api/voicemail/messages/1': () =>
				json({ success: true, data: { ...messages.data.items[0], heard: true } })
		});
		const onchanged = vi.fn();
		const { container } = render(MessageSheet, {
			message: messages.data.items[0] as never,
			box: ownerBox,
			canDelete: true,
			onclose: () => {},
			onchanged,
			onforward: () => {},
			ondelete: () => {},
			oncall: () => {}
		});
		const audio = container.ownerDocument.querySelector('audio')!;
		expect(audio.getAttribute('src')).toBe('/api/voicemail/messages/1/audio');
		await fireEvent.play(audio);
		await fireEvent.play(audio);
		await waitFor(() => expect(onchanged).toHaveBeenCalledTimes(1));
		expect(calls.filter((c) => c.method === 'PATCH')).toEqual([
			{ method: 'PATCH', path: '/api/voicemail/messages/1', body: { heard: true } }
		]);
		expect(screen.getByRole('button', { name: vm.call_back })).toBeInTheDocument();
	});
});

describe('ForwardDialog', () => {
	const detached = { ...userBoxes[0]!, extension_id: null, number: '', name: '' };
	const kim = { id: '12', kind: 'extension', number: '201', name: 'Kim' };
	const page = (items: unknown[]) =>
		json({ success: true, data: { items, total: items.length, limit: 500, offset: 0 } });

	test('a detached owner can choose a recipient outside their own boxes', async () => {
		const calls = server({
			'GET /api/voicemail/forward-targets': () => page([kim]),
			'POST /api/voicemail/messages/1/forward': () =>
				json({ success: true, data: messages.data.items[0] }, 201)
		});
		render(ForwardDialog, {
			message: messages.data.items[0] as never,
			box: detached,
			onclose: vi.fn(),
			onforwarded: vi.fn()
		});
		expect(await screen.findByRole('option', { name: '201 Kim' })).toHaveValue(kim.id);
		const url = new URL(String(vi.mocked(fetch).mock.calls[0]![0]), 'http://localhost');
		expect(url.searchParams.get('source_box_id')).toBe(detached.id);
		await fireEvent.change(screen.getByRole('combobox'), { target: { value: kim.id } });
		await fireEvent.click(screen.getByRole('button', { name: vm.forward }));
		expect(calls.at(-1)).toEqual({
			method: 'POST',
			path: '/api/voicemail/messages/1/forward',
			body: { box_id: kim.id }
		});
	});

	test('an administrator never gets a detached box as a destination', async () => {
		session.isOwner = true;
		const calls = server({
			'GET /api/voicemail/boxes': () => page([detached, { ...ownerBox, ...kim }]),
			'GET /api/voicemail/forward-targets': () => page([kim])
		});
		render(ForwardDialog, {
			message: messages.data.items[0] as never,
			box: ownerBox,
			onclose: vi.fn(),
			onforwarded: vi.fn()
		});
		await screen.findByRole('option', { name: '201 Kim' });
		expect(screen.getAllByRole('option').map((option) => option.textContent)).toEqual([
			vm.forward_pick,
			'201 Kim'
		]);
		expect(calls.map((call) => call.path)).toEqual(['/api/voicemail/forward-targets']);
	});

	test('offers the other boxes and sends a copy to the one chosen', async () => {
		const calls = server({
			'GET /api/voicemail/forward-targets': () => page(userBoxes),
			'POST /api/voicemail/messages/1/forward': () =>
				json({ success: true, data: messages.data.items[0] }, 201)
		});
		const onforwarded = vi.fn();
		render(ForwardDialog, {
			message: messages.data.items[0] as never,
			box: userBoxes[0]!,
			onclose: () => {},
			onforwarded
		});
		const select = await screen.findByRole('combobox', { name: new RegExp(vm.forward_to) });
		await screen.findByRole('option', { name: '690 Support mailbox' });
		expect(screen.queryByRole('option', { name: '301 Ben Schulz' })).toBeNull();
		await fireEvent.change(select, { target: { value: '10' } });
		await fireEvent.click(screen.getByRole('button', { name: vm.forward }));
		await waitFor(() => expect(onforwarded).toHaveBeenCalled());
		expect(calls.at(-1)).toEqual({
			method: 'POST',
			path: '/api/voicemail/messages/1/forward',
			body: { box_id: '10' }
		});
	});

	test('without a choice nothing is sent', async () => {
		const calls = server({ 'GET /api/voicemail/forward-targets': () => page([]) });
		render(ForwardDialog, {
			message: messages.data.items[0] as never,
			box: userBoxes[0]!,
			onclose: () => {},
			onforwarded: () => {}
		});
		await fireEvent.click(await screen.findByRole('button', { name: vm.forward }));
		expect(await screen.findByText(vm.forward_pick, { selector: '.form-status' })).toBeInTheDocument();
		expect(calls.filter((c) => c.method === 'POST')).toEqual([]);
	});
});

describe('GreetingsPanel', () => {
	test('shows the recorded and the default greetings, and the owner may upload', async () => {
		server({ 'GET /api/voicemail/boxes/1/greetings': () => json(greetings) });
		render(GreetingsPanel, { box: ownerBox, canChange: true });
		expect(await screen.findByText(vm.greeting_uploaded_state)).toBeInTheDocument();
		expect(screen.getAllByText(vm.greeting_default).length).toBe(3);
		await fireEvent.click(screen.getByRole('button', { name: `Actions for ${vm.greeting_busy}` }));
		expect(await screen.findByRole('menuitem', { name: vm.greeting_upload })).toBeInTheDocument();
		expect(screen.queryByRole('menuitem', { name: vm.listen })).toBeNull();
	});

	test('a slow answer for the box before does not show in the one picked since', async () => {
		let slow!: (r: Response) => void;
		vi.stubGlobal(
			'fetch',
			vi.fn((url: string) =>
				String(url).includes('/boxes/1/')
					? new Promise<Response>((resolve) => (slow = resolve))
					: Promise.resolve(json({ success: true, data: { ...greetings.data, items: [] } }))
			)
		);
		const { rerender } = render(GreetingsPanel, { box: ownerBox, canChange: true });
		await rerender({ box: { ...ownerBox, id: '2' } });
		await waitFor(() => expect(screen.getAllByText(vm.greeting_default).length).toBe(4));
		slow(json(greetings));
		await new Promise((done) => setTimeout(done));
		expect(screen.queryByText(vm.greeting_uploaded_state)).toBeNull();
	});

	test('someone who only listens cannot change them', async () => {
		server({ 'GET /api/voicemail/boxes/1/greetings': () => json(greetings) });
		render(GreetingsPanel, { box: ownerBox, canChange: false });
		await fireEvent.click(
			await screen.findByRole('button', { name: `Actions for ${vm.greeting_unavailable}` })
		);
		expect(await screen.findByRole('menuitem', { name: vm.listen })).toBeInTheDocument();
		expect(screen.queryByRole('menuitem', { name: vm.greeting_upload })).toBeNull();
	});
});

describe('BoxSettings', () => {
	test('a refused PIN is caught before it is sent; a good one is saved', async () => {
		const calls = server({ 'PUT /api/voicemail/boxes/1/pin': () => json(boxFixture) });
		render(BoxSettings, { box: ownerBox, admin: false });
		await fireEvent.click(await screen.findByRole('button', { name: vm.pin_change }));
		const fields = await screen.findAllByLabelText(/PIN/);
		await fireEvent.input(screen.getByLabelText(vm.pin_new), { target: { value: '12' } });
		await fireEvent.input(screen.getByLabelText(vm.pin_again), { target: { value: '12' } });
		await fireEvent.click(screen.getByRole('button', { name: vm.pin_save }));
		expect(await screen.findByText(en.api_errors.voicemail_pin_length_invalid)).toBeInTheDocument();
		expect(calls.filter((c) => c.method === 'PUT')).toEqual([]);
		await fireEvent.input(screen.getByLabelText(vm.pin_new), { target: { value: '4826' } });
		await fireEvent.input(screen.getByLabelText(vm.pin_again), { target: { value: '4826' } });
		await fireEvent.click(screen.getByRole('button', { name: vm.pin_save }));
		await waitFor(() =>
			expect(calls.filter((c) => c.method === 'PUT')).toEqual([
				{ method: 'PUT', path: '/api/voicemail/boxes/1/pin', body: { pin: '4826' } }
			])
		);
		expect(fields.length).toBeGreaterThan(0);
	});

	test('says until when callers hear a temporary greeting', async () => {
		server({});
		const box = {
			...ownerBox,
			greetings: ['temporary' as const],
			temporary_greeting: true,
			temporary_until: '2099-01-02T08:00:00.000Z'
		};
		render(BoxSettings, { box, admin: false });
		expect(await screen.findByText(/^Callers hear it until .*2099/)).toBeInTheDocument();
	});

	test('the admin group shows only with voicemail.edit', async () => {
		server({});
		const { unmount } = render(BoxSettings, { box: ownerBox, admin: false });
		expect(screen.queryByText(vm.set_max_messages)).toBeNull();
		unmount();
		render(BoxSettings, { box: ownerBox, admin: true });
		expect(await screen.findByText(vm.set_max_messages)).toBeInTheDocument();
	});
});

describe('ServerSettings', () => {
	test('shows the saved settings and the usage', async () => {
		server({
			'GET /api/voicemail/settings': () => json(settings),
			'GET /api/voicemail/usage': () => json(usage)
		});
		render(ServerSettings);
		expect(await screen.findByText(vm.srv_max_length)).toBeInTheDocument();
		expect(await screen.findByText(/Voicemail holds 8 messages/)).toBeInTheDocument();
	});

	test('a save the server wants the password for asks for it and sends again', async () => {
		let stepped = false;
		const calls = server({
			'GET /api/voicemail/settings': () => json(settings),
			'GET /api/voicemail/usage': () => json(usage),
			'GET /api/me': () => json({ ...me, data: { ...me.data, second_factor: '' } }),
			'POST /api/auth/step-up': (body) => {
				stepped = (body as { password: string }).password === 'right';
				return json(stepUp);
			},
			'PATCH /api/voicemail/settings': (body) =>
				stepped
					? json({ ...settings, data: { ...settings.data, ...(body as object) } })
					: json({ success: false, error: 'Confirm your password first.', code: 'step_up_required' }, 403)
		});
		render(ServerSettings);
		const field = await screen.findByRole('spinbutton', { name: vm.srv_retention });
		await fireEvent.input(field, { target: { value: '90' } });
		await fireEvent.click(screen.getAllByRole('button', { name: /Save/ })[0]!);
		const dialog = await screen.findByRole('dialog', { name: 'Confirm it is you' });
		await fireEvent.input(within(dialog).getByLabelText(/Your password/), { target: { value: 'right' } });
		await fireEvent.click(within(dialog).getByRole('button', { name: 'Confirm' }));
		await waitFor(() => expect(calls.filter((c) => c.method === 'PATCH')).toHaveLength(2));
		expect(calls.filter((c) => c.method === 'PATCH')[1]?.body).toEqual({ retention_days: 90 });
	});
});

describe('Delete all messages', () => {
	test('a manager without server.config finds it, sends the confirmation once the box is ticked', async () => {
		session.permissions = ['voicemail.view', 'voicemail.edit'];
		const calls = server({
			'GET /api/voicemail/boxes': () =>
				json({ success: true, data: { items: [], total: 0, limit: 50, offset: 0 } }),
			'POST /api/voicemail/purge': () => json({ success: true, data: { messages: 8, boxes: 3 } })
		});
		render(DialogHost);
		render(BoxesPage);
		await fireEvent.click(await screen.findByRole('button', { name: en.extensions.more }));
		await fireEvent.click(await screen.findByRole('menuitem', { name: vm.purge }));
		const go = await screen.findByRole('button', { name: vm.purge_confirm });
		expect(go).toBeDisabled();
		expect(calls.some((c) => c.method === 'POST')).toBe(false);
		await fireEvent.click(screen.getByRole('checkbox', { name: vm.purge_check }));
		await fireEvent.click(go);
		await waitFor(() => expect(calls.find((c) => c.method === 'POST')?.body).toEqual({ confirm: true }));
	});

	test('is not there for someone who may only see the mailboxes', async () => {
		session.permissions = ['voicemail.view'];
		server({
			'GET /api/voicemail/boxes': () =>
				json({ success: true, data: { items: [], total: 0, limit: 50, offset: 0 } })
		});
		render(BoxesPage);
		await screen.findByText(vm.boxes_empty);
		expect(screen.queryByRole('button', { name: en.extensions.more })).toBeNull();
	});
});

describe('Deleting a shared mailbox', () => {
	test('asks again with the messages there are now when one came in before the answer', async () => {
		session.permissions = ['voicemail.view', 'voicemail.edit'];
		const shared = {
			...boxFixture.data,
			id: '9',
			kind: 'shared',
			extension_id: null,
			number: '600',
			name: 'Support'
		};
		let there = 0;
		const deleted: string[] = [];
		vi.stubGlobal('fetch', async (input: RequestInfo | URL, init?: RequestInit) => {
			const url = new URL(String(input), 'http://localhost');
			if (url.pathname === '/api/voicemail/boxes')
				return json({
					success: true,
					data: { items: [{ ...shared, total_messages: 0 }], total: 1, limit: 50, offset: 0 }
				});
			if (url.pathname !== '/api/voicemail/boxes/9')
				return json({ success: false, error: '', code: 'not_found' }, 404);
			if (init?.method !== 'DELETE') {
				expect(url.search).toBe('?messages_revision=true');
				return json({
					success: true,
					data: { ...shared, total_messages: there, messages_revision: `with-${there}` }
				});
			}
			const version = (init.headers as Record<string, string>)['If-Match'] ?? '';
			deleted.push(version);
			return version === `"with-${there}"`
				? json({ success: true })
				: json({ success: false, error: 'changed', code: 'changed_meanwhile' }, 412);
		});
		render(DialogHost);
		render(BoxesPage);
		await fireEvent.click(await screen.findByRole('button', { name: /600 Support/ }));
		await fireEvent.click(await screen.findByRole('menuitem', { name: vm.box_delete_menu }));
		expect(await screen.findByText(/^Delete 600 Support with its 0 messages/)).toBeInTheDocument();
		there = 1;
		await fireEvent.click(screen.getByRole('button', { name: vm.box_delete }));
		expect(
			await screen.findByText(/changed meanwhile.*Delete 600 Support with its 1 messages/)
		).toBeInTheDocument();
		expect(deleted).toEqual(['"with-0"']);
		await fireEvent.click(screen.getByRole('button', { name: vm.box_delete }));
		await waitFor(() => expect(deleted).toEqual(['"with-0"', '"with-1"']));
	});
});

describe('Player', () => {
	test('names the player and reports the first play only', async () => {
		const onplay = vi.fn();
		const { container } = render(Player, { src: '/x.wav', label: 'Message from Lena', onplay });
		const audio = container.querySelector('audio')!;
		expect(screen.getByRole('group', { name: 'Message from Lena' })).toBeTruthy();
		expect(screen.getByRole('button', { name: 'Play recording' })).toBeTruthy();
		await fireEvent.play(audio);
		await fireEvent.play(audio);
		expect(onplay).toHaveBeenCalledTimes(1);
	});
});
