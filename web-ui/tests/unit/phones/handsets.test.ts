/**
 * The handsets of a DECT base on its page: one row per handset the model
 * pairs, handset 1 the base's own extension, and removing a handset's
 * extension sends DELETE for that handset only. A base with hundreds of
 * slots lists the handsets with an extension and the next free one.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setCsrfToken } from '../../../src/lib/api/client.ts';
import type { Phone, PhoneModel } from '../../../src/lib/api/phones.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import { confirm } from '#lib/ui/dialogs.svelte.ts';
import HandsetList from '../../../src/lib/phones/HandsetList.svelte';
import models from '../../fixtures/phones/models.json';
import phoneFixture from '../../fixtures/phones/phone.json';

vi.mock('#lib/ui/dialogs.svelte.ts', () => ({ confirm: vi.fn(async () => true) }));

type Strings = Parameters<typeof setStrings>[2];

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
	setCsrfToken('t0k');
});
afterEach(() => vi.unstubAllGlobals());

const base: Phone = {
	...(phoneFixture.data as unknown as Phone),
	model: 'grandstream-dp752',
	vendor: 'grandstream',
	handsets: [
		{
			slot: 3,
			device_id: '9',
			device_name: 'Handset 3',
			extension_number: '203',
			extension_name: 'Ben Krause'
		}
	]
};
const dp752: PhoneModel = {
	...(models.data.items[0] as unknown as PhoneModel),
	id: 'grandstream-dp752',
	dect_handsets: 5
};

describe('HandsetList', () => {
	test('one row per handset, handset 1 is the base and only the others can change', () => {
		render(HandsetList, { phone: base, model: dp752, canEdit: true, onchanged: () => {} });
		const rows = screen.getAllByRole('listitem');
		expect(rows).toHaveLength(5);
		expect(rows[0]).toHaveTextContent('Handset 1');
		expect(rows[0]).toHaveTextContent('202');
		expect(rows[0]!.querySelector('button')).toBeNull();
		expect(rows[1]).toHaveTextContent(en.phones.handset_empty);
		expect(rows[1]).toHaveTextContent(en.phones.handset_assign);
		expect(rows[2]).toHaveTextContent('203');
		expect(rows[2]).toHaveTextContent(en.phones.handset_remove);
	});

	test("handsets past the base's ten sets of settings are named (#2616)", () => {
		render(HandsetList, {
			phone: { ...base, handsets_over_sets: [12, 14] },
			model: dp752,
			canEdit: false,
			onchanged: () => {}
		});
		expect(screen.getByText(en.phones.handsets_over_sets.replace('{slots}', '12, 14'))).toBeInTheDocument();
	});

	test("each row's buttons name their handset to a screen reader", () => {
		render(HandsetList, { phone: base, model: dp752, canEdit: true, onchanged: () => {} });
		const remove = screen.getByRole('button', { name: en.phones.handset_remove });
		const slot = document.getElementById(remove.getAttribute('aria-describedby') ?? '');
		expect(slot?.textContent).toBe(en.phones.handset_line.replace('{slot}', '3'));
		for (const b of screen.getAllByRole('button'))
			expect(b.getAttribute('aria-describedby')).toMatch(/^handset-slot-\d$/);
	});

	test('a handset whose extension moved to another department can be freed (#1118)', async () => {
		const moved: Phone = {
			...base,
			handsets: [{ slot: 4, device_id: '12', device_name: '', extension_number: '', extension_name: '' }]
		};
		const calls: string[] = [];
		vi.stubGlobal(
			'fetch',
			vi.fn(async (url: string, init?: RequestInit) => {
				calls.push(`${init?.method} ${url}`);
				return new Response(
					JSON.stringify({ success: true, data: { ...moved, handsets: [], resync_error: 'asterisk_off' } }),
					{ status: 200, headers: { 'Content-Type': 'application/json' } }
				);
			})
		);
		render(HandsetList, { phone: moved, model: dp752, canEdit: true, onchanged: () => {} });
		const row = screen.getAllByRole('listitem')[3]!;
		expect(row).toHaveTextContent(en.phones.handset_other_department);
		await fireEvent.click(screen.getByRole('button', { name: en.phones.handset_remove }));
		await waitFor(() => expect(calls).toEqual(['DELETE /api/phones/1/handsets/4']));
	});

	test('without device.edit nothing can be changed', () => {
		render(HandsetList, { phone: base, model: dp752, canEdit: false, onchanged: () => {} });
		expect(screen.queryAllByRole('button')).toHaveLength(0);
	});

	test('removing a handset sends DELETE for that handset, on the copy it shows (#1383), and hands the new phone on', async () => {
		const calls: string[] = [];
		const versions: (string | null)[] = [];
		vi.stubGlobal(
			'fetch',
			vi.fn(async (url: string, init?: RequestInit) => {
				calls.push(`${init?.method} ${url}`);
				versions.push(new Headers(init?.headers).get('If-Match'));
				return new Response(JSON.stringify({ success: true, data: { ...base, handsets: [] } }), {
					status: 200,
					headers: { 'Content-Type': 'application/json' }
				});
			})
		);
		const changed = vi.fn();
		const { rerender } = render(HandsetList, {
			phone: base,
			model: dp752,
			canEdit: true,
			onchanged: changed
		});
		vi.mocked(confirm).mockImplementationOnce(async () => {
			await rerender({ phone: { ...base, updated_at: '2026-12-10T00:00:00.000Z' } });
			return true;
		});
		await fireEvent.click(screen.getByRole('button', { name: en.phones.handset_remove }));
		await waitFor(() => expect(changed).toHaveBeenCalledOnce());
		expect(calls).toEqual(['DELETE /api/phones/1/handsets/3']);
		expect(versions).toEqual([`"${base.updated_at}"`]);
		expect(changed.mock.calls[0]![0].handsets).toEqual([]);
	});

	test('a base with hundreds of slots lists the handsets in use and the next free one', () => {
		const m900: PhoneModel = { ...dp752, id: 'snom-m900', dect_handsets: 1000 };
		const busy: Phone = {
			...base,
			handsets: [9, 2].map((slot) => ({
				slot,
				device_id: String(slot + 10),
				device_name: '',
				extension_number: String(200 + slot),
				extension_name: 'Lena Meyer'
			}))
		};
		render(HandsetList, { phone: busy, model: m900, canEdit: true, onchanged: () => {} });
		const rows = screen.getAllByRole('listitem');
		expect(rows.map((r) => r.dataset.slot)).toEqual(['1', '2', '3', '9']);
		expect(rows[2]).toHaveTextContent(en.phones.handset_empty);
		expect(rows[2]).toHaveTextContent(en.phones.handset_assign);
	});

	test("the next free handset's sheet takes any free number and refuses a taken one", async () => {
		const m900: PhoneModel = { ...dp752, id: 'snom-m900', dect_handsets: 1000 };
		const busy: Phone = {
			...base,
			handsets: [
				{ slot: 2, device_id: '12', device_name: '', extension_number: '202', extension_name: 'Ben' }
			]
		};
		const stamp = '2026-12-05T10:00:00.000Z';
		const extension = {
			id: '7',
			number: '203',
			department_id: busy.department_id,
			account_id: null,
			account_name: '',
			name: 'Lena Meyer',
			enabled: true,
			outbound_caller_id: '',
			emergency_caller_id: '',
			outbound_calls: 'all',
			hide_in_phonebook: false,
			recording_mail: false,
			recording_transcripts: 'server',
			voicemail_transcripts: 'server',
			prompt_set_id: '',
			show_number: 'department',
			forwarded_caller: 'server',
			ring_seconds: 0,
			devices: 1,
			created_at: stamp,
			updated_at: stamp
		};
		const device = {
			id: '40',
			extension_id: '7',
			department_id: busy.department_id,
			name: 'Desk phone',
			kind: 'desk_phone',
			transport: 'udp',
			sip_username: 'dev-40',
			emergency_caller_id: '',
			enabled: true,
			credential_expires_at: null,
			client_kind: '',
			last_seen_at: null,
			created_at: stamp,
			updated_at: stamp
		};
		const sent: { url: string; version: string | null }[] = [];
		const json = (body: unknown) =>
			new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } });
		const page = (items: unknown[]) =>
			json({ success: true, data: { items, total: items.length, limit: 500, offset: 0 } });
		vi.stubGlobal(
			'fetch',
			vi.fn(async (url: string, init?: RequestInit) => {
				if (init?.method === 'PUT') {
					sent.push({ url, version: new Headers(init.headers).get('If-Match') });
					return json({ success: true, data: busy });
				}
				if (url.includes('/api/extensions')) return page([extension]);
				if (url.includes('/api/devices')) return page([device]);
				return json({ success: false });
			})
		);
		const { rerender } = render(HandsetList, {
			phone: busy,
			model: m900,
			canEdit: true,
			onchanged: () => {}
		});
		await fireEvent.click(screen.getByRole('button', { name: en.phones.handset_assign }));
		await rerender({ phone: { ...busy, updated_at: '2026-12-10T00:00:00.000Z' } });
		const slot = screen.getByRole('textbox', { name: new RegExp(en.phones.handset_number) });
		expect(slot).toHaveValue('3');
		await screen.findByRole('option', { name: '203 Lena Meyer' });
		await fireEvent.change(screen.getByRole('combobox', { name: /Extension/ }), { target: { value: '7' } });
		// Only a base with one transport for all its handsets takes the device along (#2616)
		await screen.findByRole('option', { name: 'Desk phone' });
		expect(screen.queryByText(en.phones.handset_follows_base)).toBeNull();
		await rerender({ model: { ...m900, shared_sip_settings: true } });
		expect(screen.getByText(en.phones.handset_follows_base)).toBeInTheDocument();
		const refused = en.phones.handset_number_invalid.replace('{max}', '1000');
		for (const taken of ['2', '1', '1001', 'x']) {
			await fireEvent.input(slot, { target: { value: taken } });
			await fireEvent.click(screen.getByRole('button', { name: en.phones.handset_save }));
			expect(await screen.findByText(refused)).toBeInTheDocument();
		}
		expect(sent).toEqual([]);
		await fireEvent.input(slot, { target: { value: '740' } });
		await fireEvent.click(screen.getByRole('button', { name: en.phones.handset_save }));
		await waitFor(() =>
			expect(sent).toEqual([{ url: '/api/phones/1/handsets/740', version: `"${busy.updated_at}"` }])
		);
	});

	test('a removal on an older copy loads the phone again instead of only saying so (#1247)', async () => {
		vi.stubGlobal(
			'fetch',
			vi.fn(
				async () =>
					new Response(
						JSON.stringify({ success: false, code: 'changed_meanwhile', error: 'changed meanwhile' }),
						{ status: 412, headers: { 'Content-Type': 'application/json' } }
					)
			)
		);
		const changed = vi.fn();
		const stale = vi.fn();
		render(HandsetList, { phone: base, model: dp752, canEdit: true, onchanged: changed, onstale: stale });
		await fireEvent.click(screen.getByRole('button', { name: en.phones.handset_remove }));
		await waitFor(() => expect(stale).toHaveBeenCalledOnce());
		expect(changed).not.toHaveBeenCalled();
	});
});
