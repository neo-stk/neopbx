/**
 * A delegated admin restricted to a non-default company must be able to create
 * records in every create/import sheet, both when they can list all companies
 * (including the default one they cannot edit) and when they cannot list
 * companies at all (departments = []).
 */
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setCsrfToken } from '#lib/api/client.ts';
import type { Department } from '#lib/api/departments.ts';
import type { MusicDepartment } from '#lib/api/media.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import { session } from '#lib/state/session.svelte.ts';
import ExtensionSheet from '../../../src/lib/extensions/ExtensionSheet.svelte';
import RoomSheet from '../../../src/routes/(console)/admin/devices/conferences/RoomSheet.svelte';
import AddSeveralSheet from '../../../src/routes/(console)/admin/devices/rooms/AddSeveralSheet.svelte';
import AnnouncementSheet from '../../../src/routes/(console)/admin/incoming-calls/announcements/AnnouncementSheet.svelte';
import ChannelSheet from '../../../src/routes/(console)/admin/messaging/discord/ChannelSheet.svelte';
import WidgetSheet from '../../../src/routes/(console)/admin/messaging/live-chat/WidgetSheet.svelte';
import EntrySheet from '../../../src/routes/(console)/admin/people/phonebook/EntrySheet.svelte';
import BoxSheet from '../../../src/routes/(console)/supervisor/calls/faxes/BoxSheet.svelte';
import SlotSheet from '../../../src/routes/(console)/supervisor/live/parking/SlotSheet.svelte';

type Strings = Parameters<typeof setStrings>[2];

const MAIN = { id: '1', name: 'Main Co', is_default: true, hide_number: false } as Department;
const BRANCH = { id: '2', name: 'Branch Co', is_default: false, hide_number: false } as Department;

const json = (data: unknown) =>
	new Response(JSON.stringify({ success: true, data }), {
		status: 200,
		headers: { 'Content-Type': 'application/json' }
	});

function allowOnlyBranch(permission: string) {
	session.isOwner = false;
	session.grants = {
		everywhere: [],
		departments: [{ id: BRANCH.id, name: BRANCH.name, permissions: [permission] }]
	};
}

function capturePosts(onPost?: (url: string, body: Record<string, unknown>) => unknown) {
	const posts: { url: string; body: Record<string, unknown> }[] = [];
	const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
		const url = String(input);
		const method = (init?.method ?? 'GET').toUpperCase();
		if (method === 'POST') {
			const body = init?.body && typeof init.body === 'string' ? JSON.parse(init.body) : {};
			posts.push({ url, body });
			return json(onPost?.(url, body) ?? { id: '99', name: 'Test', number: '400', display_name: 'Test' });
		}
		if (url.includes('/api/discord/servers'))
			return json({ items: [{ bot_id: 'b1', bot_name: 'Bot', id: 'g1', name: 'Guild' }] });
		if (url.includes('/voice-channels'))
			return json({ items: [{ id: 'vc1', name: 'Lobby', hidden: false, configured_id: '' }] });
		if (url.includes('/roles')) return json({ items: [] });
		if (url.includes('/api/numbers/free')) return json({ department_id: '2', numbers: ['201'] });
		if (url.includes('/api/fax/printers')) return json({ items: [] });
		if (url.includes('/api/music/classes')) return json({ items: [{ name: 'default' }] });
		return json({ items: [], total: 0, limit: 50, offset: 0 });
	});
	vi.stubGlobal('fetch', fetchMock);
	return posts;
}

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
	setCsrfToken('tok');
});

afterEach(() => {
	cleanup();
	vi.unstubAllGlobals();
	session.isOwner = false;
	session.grants = { everywhere: [], departments: [] };
});

test('WidgetSheet keeps non-default department_id when admin only has one company', async () => {
	allowOnlyBranch('chat.edit');
	const posts = capturePosts((_u, b) => ({ id: 'w1', name: b.name ?? 'Support' }));
	render(WidgetSheet, {
		widget: null,
		departments: [BRANCH],
		onclose: vi.fn(),
		onsaved: vi.fn()
	});
	await fireEvent.input(document.querySelector('.w-name')!, { target: { value: 'Support' } });
	await fireEvent.click(document.querySelector('button[type="submit"]')!);
	await waitFor(() => expect(posts).toHaveLength(1));
	expect(posts[0]!.body.department_id).toBe(BRANCH.id);
});

test('ChannelSheet creates Discord channel in the non-default company the admin may edit', async () => {
	allowOnlyBranch('discord.edit');
	const posts = capturePosts((_u, b) => ({ id: 'c1', name: b.name ?? 'Lobby' }));
	render(ChannelSheet, {
		channel: null,
		departments: [MAIN, BRANCH],
		onclose: vi.fn(),
		onsaved: vi.fn()
	});
	await waitFor(() => expect(screen.getByLabelText(/Name/)).toBeVisible());
	await fireEvent.input(screen.getByLabelText(/Name/), { target: { value: 'Lobby' } });
	await fireEvent.input(screen.getByLabelText(/Number/), { target: { value: '500' } });
	await fireEvent.click(document.querySelector('button[type="submit"]')!);
	await waitFor(() => expect(posts).toHaveLength(1));
	expect(posts[0]!.body.department_id).toBe(BRANCH.id);
});

test('RoomSheet sends non-default department_id even before departments load', async () => {
	allowOnlyBranch('conference.edit');
	const posts = capturePosts((_u, b) => ({ id: 'r1', name: b.name ?? 'Standup', number: b.number }));
	render(RoomSheet, {
		room: null,
		departments: [],
		extensions: [],
		onclose: vi.fn(),
		onsaved: vi.fn()
	});
	await fireEvent.input(screen.getByLabelText(/Number/), { target: { value: '600' } });
	await fireEvent.input(screen.getByLabelText(/Name/), { target: { value: 'Standup' } });
	await fireEvent.click(screen.getByRole('button', { name: en.conferences.add }));
	await waitFor(() => expect(posts).toHaveLength(1));
	expect(posts[0]!.body.department_id).toBe(BRANCH.id);
});

test('SlotSheet sends non-default department_id even before departments load', async () => {
	allowOnlyBranch('parking.edit');
	const posts = capturePosts((_u, b) => ({ id: 's1', name: b.name ?? 'Front', number: b.number }));
	render(SlotSheet, {
		slot: null,
		departments: [],
		extensions: [],
		onclose: vi.fn(),
		onsaved: vi.fn()
	});
	await fireEvent.input(screen.getByLabelText(/Number/), { target: { value: '700' } });
	await fireEvent.input(screen.getByLabelText(/Name/), { target: { value: 'Front' } });
	await fireEvent.click(screen.getByRole('button', { name: en.parking.add }));
	await waitFor(() => expect(posts).toHaveLength(1));
	expect(posts[0]!.body.department_id).toBe(BRANCH.id);
});

test('BoxSheet creates fax box in the non-default company instead of the default one', async () => {
	allowOnlyBranch('fax.edit');
	const posts = capturePosts((_u, b) => ({ id: 'f1', name: b.name ?? 'Sales Fax' }));
	render(BoxSheet, {
		box: null,
		departments: [MAIN, BRANCH],
		extensions: [],
		people: [],
		onclose: vi.fn(),
		onsaved: vi.fn()
	});
	await fireEvent.input(screen.getByLabelText(/Name/), { target: { value: 'Sales Fax' } });
	await fireEvent.click(screen.getByRole('button', { name: en.fax.box_add }));
	await waitFor(() => expect(posts).toHaveLength(1));
	expect(posts[0]!.body.department_id).toBe(BRANCH.id);
});

test('AnnouncementSheet creates announcement in the non-default company the admin may edit', async () => {
	allowOnlyBranch('prompt.edit');
	const posts = capturePosts((_u, b) => ({ id: 'a1', name: b.name ?? 'Holiday', recordings: [] }));
	const musicDepts = [
		{ department_id: MAIN.id, name: MAIN.name },
		{ department_id: BRANCH.id, name: BRANCH.name }
	] as unknown as MusicDepartment[];
	render(AnnouncementSheet, {
		announcement: null,
		departments: musicDepts,
		editable: true,
		onclose: vi.fn(),
		onchanged: vi.fn()
	});
	await fireEvent.input(screen.getByLabelText(/Name/), { target: { value: 'Holiday' } });
	await fireEvent.click(screen.getByRole('button', { name: en.announcements.add }));
	await waitFor(() => expect(posts).toHaveLength(1));
	expect(posts[0]!.body.department_id).toBe(BRANCH.id);
});

test('ExtensionSheet creates extension in the non-default company the admin may edit', async () => {
	allowOnlyBranch('extension.edit');
	const posts = capturePosts((_u, b) => ({ id: 'x1', number: b.number ?? '205', name: b.name ?? 'Desk' }));
	render(ExtensionSheet, {
		extension: null,
		departments: [MAIN, BRANCH],
		onclose: vi.fn(),
		onsaved: vi.fn()
	});
	await fireEvent.input(screen.getAllByLabelText(/^Number/)[0]!, { target: { value: '205' } });
	await fireEvent.input(screen.getByLabelText(/^Name/), { target: { value: 'Desk' } });
	await fireEvent.click(screen.getByRole('button', { name: en.extensions.add }));
	await waitFor(() => expect(posts).toHaveLength(1));
	expect(posts[0]!.body.department_id).toBe(BRANCH.id);
});

test('AddSeveralSheet checks extensions for the non-default company the admin may edit', async () => {
	allowOnlyBranch('extension.edit');
	const posts = capturePosts(() => ({ items: [{ ok: true }] }));
	render(AddSeveralSheet, {
		departments: [MAIN, BRANCH],
		onclose: vi.fn(),
		onsaved: vi.fn()
	});
	await fireEvent.input(screen.getByLabelText(new RegExp(en.extensions.several_start)), {
		target: { value: '300' }
	});
	await fireEvent.input(screen.getByLabelText(new RegExp(en.extensions.several_count)), {
		target: { value: '1' }
	});
	await fireEvent.click(screen.getByRole('button', { name: en.extensions.check }));
	await waitFor(() => expect(posts).toHaveLength(1));
	const items = posts[0]!.body.items as { department_id?: string }[];
	expect(items[0]!.department_id).toBe(BRANCH.id);
});

test('phonebook EntrySheet creates contact in the non-default company the admin may edit', async () => {
	allowOnlyBranch('phonebook.edit');
	const posts = capturePosts(() => ({ id: 'e1', display_name: 'Anna Becker' }));
	render(EntrySheet, {
		entry: null,
		departments: [MAIN, BRANCH],
		department: '',
		onclose: vi.fn(),
		onsaved: vi.fn()
	});
	await fireEvent.input(screen.getByLabelText(en.webcaller.contacts.first_name), {
		target: { value: 'Anna' }
	});
	await fireEvent.click(screen.getByRole('button', { name: en.webcaller.contacts.add }));
	await waitFor(() => expect(posts).toHaveLength(1));
	expect(posts[0]!.body.department_id).toBe(BRANCH.id);
});
