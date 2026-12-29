/** The desk phone and handset sheets take only a device of the extension that is picked now */
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import type { Phone, PhoneModel, PhoneVendor } from '#lib/api/phones.ts';
import { setCsrfToken } from '#lib/api/client.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import HandsetSheet from '#lib/phones/HandsetSheet.svelte';
import PhoneSheet from '#lib/phones/PhoneSheet.svelte';
import models from '../../fixtures/phones/models.json';
import recorded from '../../fixtures/phones/phone.json';
import vendors from '../../fixtures/phones/vendors.json';

const phone = { ...recorded.data, device_id: '30', handsets: [] } as unknown as Phone;
const stamp = '2026-12-05T10:00:00.000Z';
const json = (body: unknown, status = 200) =>
	new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
const page = (items: unknown[]) =>
	json({ success: true, data: { items, total: items.length, limit: 500, offset: 0 } });
const extension = (id: string, number: string) => ({
	id,
	number,
	department_id: phone.department_id,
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
});
const device = (id: string, extensionId: string) => ({
	id,
	extension_id: extensionId,
	department_id: phone.department_id,
	name: `Desk phone ${id}`,
	kind: 'desk_phone',
	transport: 'udp',
	sip_username: `dev-${id}`,
	emergency_caller_id: '',
	enabled: true,
	credential_expires_at: null,
	client_kind: '',
	last_seen_at: null,
	created_at: stamp,
	updated_at: stamp
});

/** What was saved, and the answers of extension 8's devices, which the test gives itself */
let saved: Record<string, unknown>[] = [];
let answers: ((r: Response) => void)[] = [];

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Parameters<typeof setStrings>[2]);
	setCsrfToken('t0k');
	saved = [];
	answers = [];
	vi.stubGlobal(
		'fetch',
		vi.fn((url: string, init?: RequestInit) => {
			if (init?.method === 'PATCH' || init?.method === 'PUT') {
				saved.push(JSON.parse(String(init.body)) as Record<string, unknown>);
				return Promise.resolve(json(recorded));
			}
			if (url.includes('/api/extensions'))
				return Promise.resolve(page([extension('7', '203'), extension('8', '204')]));
			if (url.includes('extension_id=7')) return Promise.resolve(page([device('40', '7')]));
			if (url.includes('extension_id=8')) return new Promise<Response>((done) => answers.push(done));
			return Promise.resolve(page([]));
		})
	);
});
afterEach(() => vi.unstubAllGlobals());

const pick = (id: string) =>
	fireEvent.change(screen.getByRole('combobox', { name: /Extension/ }), { target: { value: id } });

const sheets = [
	{
		name: 'PhoneSheet',
		save: en.phones.save,
		open: () =>
			render(PhoneSheet, {
				phone,
				models: models.data.items as unknown as PhoneModel[],
				vendors: vendors.data.items as unknown as PhoneVendor[],
				onclose: () => {},
				onsaved: () => {}
			})
	},
	{
		name: 'HandsetSheet',
		save: en.phones.handset_save,
		open: () => render(HandsetSheet, { phone, slot: 2, onclose: () => {}, onsaved: () => {} })
	}
];

describe.each(sheets)('$name', ({ open, save }) => {
	test('never saves the device of the extension picked before', async () => {
		open();
		await screen.findByRole('option', { name: '204 Lena Meyer' });
		await pick('7');
		await waitFor(() => expect(screen.getByRole('combobox', { name: /^Device/ })).toHaveValue('40'));

		// The other extension's devices are on their way, then cannot be read
		await pick('8');
		await waitFor(() => expect(answers).toHaveLength(1));
		await fireEvent.click(screen.getByRole('button', { name: save }));
		expect(await screen.findByText(en.phones.device_required)).toBeInTheDocument();
		answers[0]!(json({ success: false, error: 'no' }, 500));
		const again = await screen.findByRole('button', { name: en.errors.try_again });
		await fireEvent.click(screen.getByRole('button', { name: save }));
		expect(saved).toEqual([]);

		await fireEvent.click(again);
		await waitFor(() => expect(answers).toHaveLength(2));
		answers[1]!(page([device('50', '8')]));
		await waitFor(() => expect(screen.getByRole('combobox', { name: /^Device/ })).toHaveValue('50'));
		await fireEvent.click(screen.getByRole('button', { name: save }));
		await waitFor(() => expect(saved).toHaveLength(1));
		expect(saved[0]).toMatchObject({ device_id: '50' });
	});
});

test('a phone does not stay silently where it is when the extension has no device for it', async () => {
	sheets[0]!.open();
	await screen.findByRole('option', { name: '204 Lena Meyer' });
	await pick('8');
	await waitFor(() => expect(answers).toHaveLength(1));
	answers[0]!(page([]));
	await fireEvent.click(screen.getByRole('button', { name: en.phones.save }));
	expect(await screen.findByText(en.phones.device_required)).toBeInTheDocument();
	expect(saved).toEqual([]);

	// Back to no extension: the phone keeps its own device
	await pick('');
	await fireEvent.click(screen.getByRole('button', { name: en.phones.save }));
	await waitFor(() => expect(saved).toHaveLength(1));
	expect(saved[0]).not.toHaveProperty('device_id');
});
