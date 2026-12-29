/**
 * The add sheet, the fetch log and the provisioning settings, rendered with
 * the real English strings and the recorded server answers.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setCsrfToken } from '../../../src/lib/api/client.ts';
import type { Phone, PhoneModel, PhoneVendor } from '../../../src/lib/api/phones.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import FetchLog from '../../../src/lib/phones/FetchLog.svelte';
import ModelCatalogue from '../../../src/lib/phones/ModelCatalogue.svelte';
import PhoneSheet from '../../../src/lib/phones/PhoneSheet.svelte';
import ProvisioningSettingsForm from '../../../src/lib/phones/ProvisioningSettingsForm.svelte';
import { session } from '../../../src/lib/state/session.svelte.ts';
import fetches from '../../fixtures/phones/fetches.json';
import models from '../../fixtures/phones/models.json';
import phone from '../../fixtures/phones/phone.json';
import settings from '../../fixtures/phones/settings.json';
import vendors from '../../fixtures/phones/vendors.json';

type Strings = Parameters<typeof setStrings>[2];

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

const stamp = '2026-12-05T10:00:00.000Z';
const extension = {
	id: '7',
	number: '203',
	department_id: '1',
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
const device = (id: string, kind = 'desk_phone') => ({
	id,
	extension_id: '7',
	department_id: '1',
	name: kind === 'desk_phone' ? 'Desk phone' : 'Web caller',
	kind,
	transport: kind === 'desk_phone' ? 'udp' : 'ws',
	sip_username: `dev-${id}`,
	emergency_caller_id: '',
	enabled: true,
	credential_expires_at: null,
	client_kind: '',
	last_seen_at: null,
	created_at: stamp,
	updated_at: stamp
});
const page = (items: unknown[]) => ({
	success: true,
	data: { items, total: items.length, limit: 500, offset: 0 }
});

describe('PhoneSheet', () => {
	const modelList = models.data.items as unknown as PhoneModel[];
	const vendorList = vendors.data.items as unknown as PhoneVendor[];

	function stub(sent: { url: string; body: unknown }[], devices: unknown[]) {
		vi.stubGlobal(
			'fetch',
			vi.fn(async (url: string, init?: RequestInit) => {
				if (init?.method === 'POST') {
					const body = JSON.parse(String(init.body)) as Record<string, unknown>;
					sent.push({ url, body });
					if (url.includes('/api/devices'))
						return json(
							{
								success: true,
								data: {
									...device('41'),
									sip_password: 'x',
									sip_server: 'pbx.fernhill.example',
									sip_port: 5060
								}
							},
							201
						);
					return json(phone, 201);
				}
				if (url.includes('/api/extensions')) return json(page([extension]));
				if (url.includes('/api/devices')) return json(page(devices));
				return json({ success: false, error: 'unexpected' }, 404);
			})
		);
	}

	test('editing a phone sends the version the sheet opened on even after a refresh', async () => {
		const original = { ...phone.data, device_id: null } as unknown as Phone;
		const versions: (string | null)[] = [];
		vi.stubGlobal(
			'fetch',
			vi.fn(async (_url: string, init?: RequestInit) => {
				if (init?.method !== 'PATCH') return json(page([]));
				versions.push(new Headers(init.headers).get('If-Match'));
				return json({ success: false, code: 'changed_meanwhile', error: 'changed meanwhile' }, 412);
			})
		);
		const onstale = vi.fn();
		const onsaved = vi.fn();
		const { rerender } = render(PhoneSheet, {
			phone: original,
			models: modelList,
			vendors: vendorList,
			onclose: () => {},
			onsaved,
			onstale
		});
		await rerender({ phone: { ...original, updated_at: '2026-12-10T00:00:00.000Z' } });
		await fireEvent.click(screen.getByRole('button', { name: en.phones.save }));
		await waitFor(() => expect(onstale).toHaveBeenCalledOnce());
		expect(versions).toEqual([`"${original.updated_at}"`]);
		expect(onsaved).not.toHaveBeenCalled();
	});

	test("adds a phone with a scanned MAC address on the extension's desk phone", async () => {
		const sent: { url: string; body: unknown }[] = [];
		stub(sent, [device('40'), device('42', 'web')]);
		const onsaved = vi.fn();
		render(PhoneSheet, { phone: null, models: modelList, vendors: vendorList, onclose: () => {}, onsaved });
		const first = modelList[0]!;
		await fireEvent.change(screen.getByRole('combobox', { name: /Vendor/ }), {
			target: { value: first.vendor }
		});
		await fireEvent.change(screen.getByRole('combobox', { name: /^Model/ }), { target: { value: first.id } });
		expect(await screen.findByText(en.phones.cap_lines)).toBeInTheDocument();
		await fireEvent.input(screen.getByRole('textbox', { name: /MAC address/ }), {
			target: { value: 'MAC: 80-5E-C0-A1-B2-09' }
		});
		expect(await screen.findByText('Read as 80:5e:c0:a1:b2:09.')).toBeInTheDocument();
		// The extensions load after the sheet opens: wait for the option
		await screen.findByRole('option', { name: '203 Lena Meyer' });
		await fireEvent.change(screen.getByRole('combobox', { name: /Extension/ }), {
			target: { value: '7' }
		});
		await waitFor(() => expect(screen.getByRole('combobox', { name: /^Device/ })).toHaveValue('40'));
		await fireEvent.click(screen.getByRole('button', { name: en.phones.add }));
		await waitFor(() => expect(sent).toHaveLength(1));
		expect(sent[0]!.url).toContain('/api/phones');
		expect(sent[0]!.body).toMatchObject({ mac: '80:5e:c0:a1:b2:09', model: first.id, device_id: '40' });
		await waitFor(() => expect(onsaved).toHaveBeenCalled());
	});

	test('has no camera button where the browser reads no barcodes', async () => {
		stub([], []);
		render(PhoneSheet, {
			phone: null,
			models: modelList,
			vendors: vendorList,
			onclose: () => {},
			onsaved: () => {}
		});
		await screen.findByRole('option', { name: '203 Lena Meyer' });
		expect(screen.queryByRole('button', { name: en.phones.scan_camera })).toBeNull();
	});

	test('reads the MAC address off the label with the camera and switches it off again (#433)', async () => {
		stub([], []);
		// What each look at the picture finds: nothing, two phones, then the label
		const looks = [[], ['805EC0A1B209', '805EC0A1B20A'], ['S/N 3148019090012345', 'MAC:805EC0A1B209']];
		vi.stubGlobal(
			'BarcodeDetector',
			class {
				static getSupportedFormats = async () => ['code_128', 'ean_13'];
				detect = async () => (looks.shift() ?? []).map((rawValue) => ({ rawValue }));
			}
		);
		const track = { stop: vi.fn() };
		vi.stubGlobal(
			'navigator',
			Object.assign(Object.create(navigator) as Navigator, {
				mediaDevices: { getUserMedia: async () => ({ getTracks: () => [track] }) }
			})
		);
		vi.spyOn(HTMLMediaElement.prototype, 'play').mockResolvedValue();
		render(PhoneSheet, {
			phone: null,
			models: modelList,
			vendors: vendorList,
			onclose: () => {},
			onsaved: () => {}
		});
		await fireEvent.click(await screen.findByRole('button', { name: en.phones.scan_camera }));
		expect(await screen.findByText(en.phones.scan_several)).toBeInTheDocument();
		await waitFor(() =>
			expect(screen.getByRole('textbox', { name: /MAC address/ })).toHaveValue('80:5e:c0:a1:b2:09')
		);
		expect(screen.queryByText(en.phones.scan_hint)).toBeNull();
		expect(track.stop).toHaveBeenCalled();
	});

	test('asks the server for a new desk phone device with the phone when the extension has none (#469)', async () => {
		const sent: { url: string; body: unknown }[] = [];
		stub(sent, [device('42', 'web')]);
		render(PhoneSheet, {
			phone: null,
			models: modelList,
			vendors: vendorList,
			onclose: () => {},
			onsaved: () => {}
		});
		const first = modelList[0]!;
		await fireEvent.change(screen.getByRole('combobox', { name: /Vendor/ }), {
			target: { value: first.vendor }
		});
		await fireEvent.change(screen.getByRole('combobox', { name: /^Model/ }), { target: { value: first.id } });
		await fireEvent.input(screen.getByRole('textbox', { name: /MAC address/ }), {
			target: { value: '805ec0a1b209' }
		});
		// The extensions load after the sheet opens: wait for the option
		await screen.findByRole('option', { name: '203 Lena Meyer' });
		await fireEvent.change(screen.getByRole('combobox', { name: /Extension/ }), {
			target: { value: '7' }
		});
		await waitFor(() =>
			expect(screen.getByRole('radio', { name: new RegExp(en.phones.device_new) })).toBeChecked()
		);
		await fireEvent.click(screen.getByRole('button', { name: en.phones.add }));
		// One request: a refused phone leaves no device behind
		await waitFor(() => expect(sent).toHaveLength(1));
		expect(sent[0]!.url).toContain('/api/phones');
		expect(sent[0]!.body).toMatchObject({ mac: '80:5e:c0:a1:b2:09', new_device: { extension_id: '7' } });
		expect(sent[0]!.body).not.toHaveProperty('device_id');
	});

	test('a MAC address that is not one is refused before anything is sent', async () => {
		const sent: { url: string; body: unknown }[] = [];
		stub(sent, [device('40')]);
		render(PhoneSheet, {
			phone: null,
			models: modelList,
			vendors: vendorList,
			onclose: () => {},
			onsaved: () => {}
		});
		await fireEvent.change(screen.getByRole('combobox', { name: /^Model/ }), {
			target: { value: modelList[0]!.id }
		});
		await fireEvent.input(screen.getByRole('textbox', { name: /MAC address/ }), {
			target: { value: '12345' }
		});
		await fireEvent.click(screen.getByRole('button', { name: en.phones.add }));
		expect(await screen.findByText(en.phones.mac_invalid)).toBeInTheDocument();
		expect(sent).toHaveLength(0);
	});
});

describe('ModelCatalogue', () => {
	test('a model a real phone was tested on says so, the others do not, and each shows its firmware line', () => {
		const all = models.data.items as unknown as PhoneModel[];
		const tested: PhoneModel = { ...all[0]!, firmware: '2.12', tested_firmware: '2.12.24.19' };
		const untested: PhoneModel = { ...all[1]!, firmware: '' };
		render(ModelCatalogue, {
			vendors: vendors.data.items as unknown as PhoneVendor[],
			models: [tested, untested]
		});
		const testedRow = screen.getByText(tested.name, { selector: '.model-name' }).closest('tr')!;
		const untestedRow = screen.getByText(untested.name, { selector: '.model-name' }).closest('tr')!;
		expect(testedRow).toHaveTextContent(en.phones.model_tested);
		expect(testedRow).toHaveTextContent('2.12');
		expect(untestedRow).not.toHaveTextContent(en.phones.model_tested);
		expect(untestedRow).toHaveTextContent(en.phones.cap_none);
	});
});

describe('FetchLog', () => {
	test('a missing certificate names the action on the phone page', async () => {
		const entry = { ...fetches.data.items[0], reason: 'certificate_required' };
		vi.stubGlobal(
			'fetch',
			vi.fn(async () => json(page([entry])))
		);
		render(FetchLog, { phoneId: '1' });
		expect(await screen.findByText(en.phones.reason_certificate_required)).toHaveTextContent(
			en.phones.reset_certificate
		);
	});

	test('says each answer and its reason in words', async () => {
		vi.stubGlobal(
			'fetch',
			vi.fn(async () => json(fetches))
		);
		render(FetchLog, {});
		expect(await screen.findByText(en.phones.reason_unknown_phone)).toBeInTheDocument();
		expect(screen.getAllByText(en.phones.reason_config).length).toBeGreaterThan(0);
		expect(screen.getAllByText(en.phones.refused).length).toBeGreaterThan(0);
		// A fetch that named itself differently is marked (P98)
		expect(screen.getAllByText(en.phones.fetch_identity_changed)).toHaveLength(1);
	});

	test('a failed load says so and offers to try again', async () => {
		vi.stubGlobal(
			'fetch',
			vi.fn(async () => json({ success: false, error: 'Down for a moment.' }, 500))
		);
		render(FetchLog, { phoneId: '1' });
		expect(await screen.findByText(/Down for a moment|could not be loaded/)).toBeInTheDocument();
	});
});

describe('ProvisioningSettingsForm', () => {
	test('warns about an untrusted proxy and saves after the step-up', async () => {
		session.isOwner = true;
		const saved: unknown[] = [];
		const seen = { ...settings.data, untrusted_proxy_seen_at: '2026-12-05T09:30:00.000Z' };
		vi.stubGlobal(
			'fetch',
			vi.fn(async (_url: string, init?: RequestInit) => {
				if (init?.method === 'PATCH') {
					saved.push(JSON.parse(String(init.body)));
					return json({ success: true, data: { ...seen, base_url: 'https://phones.fernhill.example' } });
				}
				return json({ success: true, data: seen });
			})
		);
		render(ProvisioningSettingsForm, {});
		expect(await screen.findByText(en.phones.proxy_title)).toBeInTheDocument();
		await fireEvent.input(screen.getByRole('textbox', { name: /Address for phones/ }), {
			target: { value: 'https://phones.fernhill.example' }
		});
		await fireEvent.click(screen.getByRole('button', { name: en.phones.settings_save }));
		await waitFor(() => expect(saved).toHaveLength(1));
		expect(saved[0]).toMatchObject({ base_url: 'https://phones.fernhill.example', window_seconds: 86400 });
		expect(saved[0]).not.toHaveProperty('yealink_rps');
		expect(await screen.findByText(en.phones.settings_saved)).toBeInTheDocument();
	});

	test('a window the field can only round stays as it is when something else is saved', async () => {
		session.isOwner = true;
		const saved: unknown[] = [];
		vi.stubGlobal(
			'fetch',
			vi.fn(async (_url: string, init?: RequestInit) => {
				if (init?.method === 'PATCH') saved.push(JSON.parse(String(init.body)));
				return json({ success: true, data: { ...settings.data, window_seconds: 300 } });
			})
		);
		render(ProvisioningSettingsForm, {});
		await fireEvent.click(await screen.findByRole('button', { name: en.phones.settings_save }));
		await waitFor(() => expect(saved).toHaveLength(1));
		expect(saved[0]).toMatchObject({ window_seconds: 300 });
	});

	test('a window outside its range is refused before it is sent', async () => {
		session.isOwner = true;
		const saved: unknown[] = [];
		vi.stubGlobal(
			'fetch',
			vi.fn(async (_url: string, init?: RequestInit) => {
				if (init?.method === 'PATCH') saved.push(init.body);
				return json(settings);
			})
		);
		render(ProvisioningSettingsForm, {});
		await fireEvent.input(await screen.findByRole('textbox', { name: /Window \(hours\)/ }), {
			target: { value: '0.01' }
		});
		await fireEvent.click(screen.getByRole('button', { name: en.phones.settings_save }));
		expect(await screen.findByText(en.phones.window_invalid)).toBeInTheDocument();
		expect(saved).toHaveLength(0);
	});
});
