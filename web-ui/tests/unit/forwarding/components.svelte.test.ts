/**
 * The parts of the status pages with the real English texts: the target
 * picker and the status section, which sends PUT .../status and says
 * near the button that it worked or why not.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setCsrfToken } from '../../../src/lib/api/client.ts';
import {
	STATUSES,
	forwardTargets,
	type ExtensionStatus,
	type Forwarding
} from '../../../src/lib/api/forwarding.ts';
import CallForwards from '../../../src/lib/forwarding/CallForwards.svelte';
import ForwardingForm from '../../../src/lib/forwarding/ForwardingForm.svelte';
import StatusSection from '../../../src/lib/forwarding/StatusSection.svelte';
import TargetPicker from '../../../src/lib/forwarding/TargetPicker.svelte';
import { placeKinds } from '../../../src/lib/forwarding/targets.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import { choose, offered, place, serveDestinations } from '../destination-list.ts';

type Strings = Parameters<typeof setStrings>[2];

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
	setCsrfToken('t0k');
});

afterEach(() => vi.unstubAllGlobals());

const json = (body: unknown, status = 200) =>
	new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });

const status: ExtensionStatus = {
	extension_id: '7',
	number: '201',
	name: 'Clara Fernhill',
	department_id: '1',
	status: 'available',
	message: '',
	until: null,
	revert_to: '',
	on_call: false,
	names: { custom_1: '', custom_2: 'At a customer' },
	changed_at: null
};

describe('TargetPicker', () => {
	test('offers the extensions but not the one being edited, and a number field for outside numbers', async () => {
		const asked = serveDestinations([
			place('extension', '7', '201', 'Clara Fernhill'),
			place('extension', '8', '202', 'Jonas Weber'),
			place('queue', '8', '700', 'Support')
		]);
		const value = $state({ kind: 'extension', extension: '', number: '' });
		render(TargetPicker, { label: 'When nobody answers', value, selfId: '7', source: forwardTargets('7') });
		const field = screen.getByRole('combobox', { name: 'Extension for When nobody answers' });
		expect(await offered(field)).toEqual(['202 Jonas Weber']);
		expect(asked[0]).toContain('/api/extensions/7/forwarding/targets?kind=extension');
		await fireEvent.click(screen.getByRole('option', { name: '202 Jonas Weber' }));
		expect(value.extension).toBe('8');
		await fireEvent.change(screen.getByRole('combobox', { name: 'Where calls go for When nobody answers' }), {
			target: { value: 'external_number' }
		});
		expect(await screen.findByRole('textbox', { name: 'Number for When nobody answers' })).toBeTruthy();
	});

	test('a voicemail target offers the mailboxes and keeps one the list lacks', async () => {
		serveDestinations([
			place('voicemail', '12', '201', 'Clara Fernhill'),
			place('voicemail', '13', '690', 'Support mailbox')
		]);
		const value = $state({ kind: 'voicemail', extension: '', number: '', box: '99' });
		render(TargetPicker, { label: 'When nobody answers', value, selfId: '7' });
		const box = screen.getByRole('combobox', { name: 'Mailbox for When nobody answers' });
		await waitFor(() => expect(box).toHaveValue('A mailbox you cannot see'));
		expect(value.box).toBe('99');
		await choose(box, '690 Support mailbox');
		expect(value.box).toBe('13');
	});

	test('offers the kinds of places there are any of', async () => {
		serveDestinations([place('queue', '3', '700', 'Support'), place('fax', '4', '800', 'Fax')]);
		expect(await placeKinds(forwardTargets('7'))).toEqual(['queue', 'fax']);
	});

	test('exceptions offer neither "nowhere" nor busy', () => {
		render(TargetPicker, {
			label: 'Send the calls to',
			value: { kind: 'extension', extension: '', number: '' },
			selfId: '7',
			ruleKinds: false
		});
		const kinds = [
			...screen
				.getByRole('combobox', { name: 'Where calls go for Send the calls to' })
				.querySelectorAll('option')
		].map((o) => o.getAttribute('value'));
		expect(kinds).toEqual(['extension', 'voicemail', 'my_mobile', 'external_number']);
	});
});

describe('StatusSection', () => {
	test('sets a temporary status with a message and says so', async () => {
		const fetchMock = vi.fn(async (_url: string, init?: RequestInit) => {
			const body = JSON.parse(String(init?.body)) as Record<string, unknown>;
			return json({
				success: true,
				data: {
					...status,
					status: body.status,
					message: body.message,
					until: '2026-12-07T11:00:00.000Z',
					revert_to: 'available'
				}
			});
		});
		vi.stubGlobal('fetch', fetchMock);
		const changed = vi.fn();
		render(StatusSection, {
			extensionId: '7',
			status,
			names: status.names,
			codes: new Map([['dnd', '*32']]),
			writable: true,
			onchanged: changed
		});
		expect(screen.getByText('Dial *32 on a phone')).toBeTruthy();
		await fireEvent.click(screen.getByRole('radio', { name: /Do not disturb/ }));
		await fireEvent.input(screen.getByRole('textbox', { name: 'Message' }), {
			target: { value: ' In a meeting ' }
		});
		await fireEvent.change(screen.getByRole('combobox', { name: 'For how long' }), {
			target: { value: '3600' }
		});
		await fireEvent.click(screen.getByRole('button', { name: 'Set status' }));
		await waitFor(() => expect(changed).toHaveBeenCalled());
		const [url, init] = fetchMock.mock.calls[0]!;
		expect(url).toBe('/api/extensions/7/status');
		expect(init?.method).toBe('PUT');
		expect(JSON.parse(String(init?.body))).toEqual({
			status: 'dnd',
			message: 'In a meeting',
			duration_seconds: 3600
		});
		expect(await screen.findByText('Status set to Do not disturb.')).toBeTruthy();
	});

	test('shows the server sentence when the change is refused', async () => {
		vi.stubGlobal(
			'fetch',
			vi.fn(async () =>
				json({ success: false, error: 'Choose one of the five statuses.', code: 'status_invalid' }, 400)
			)
		);
		render(StatusSection, {
			extensionId: '7',
			status,
			names: status.names,
			codes: new Map(),
			writable: true,
			onchanged: vi.fn()
		});
		await fireEvent.click(screen.getByRole('button', { name: 'Set status' }));
		expect(await screen.findByText('Choose one of the five statuses.')).toBeTruthy();
	});

	test('shows busy on a call, the own name of a custom status, and no form without the right to change', () => {
		render(StatusSection, {
			extensionId: '7',
			status: { ...status, status: 'custom_2', on_call: true },
			names: status.names,
			codes: new Map(),
			writable: false,
			onchanged: vi.fn()
		});
		expect(screen.getByText('Busy')).toBeTruthy();
		expect(screen.getByText('On a call now. The status is At a customer.')).toBeTruthy();
		expect(screen.queryByRole('button', { name: 'Set status' })).toBeNull();
	});

	test('offers the form without the status to somebody who may set it and not see it', () => {
		render(StatusSection, {
			extensionId: '7',
			status: null,
			names: status.names,
			codes: new Map(),
			writable: true,
			onchanged: vi.fn()
		});
		expect(screen.getByRole('button', { name: 'Set status' })).toBeTruthy();
		expect(document.querySelector('.now')).toBeNull();
	});
});

const rule = { internal: null, external: null };
const forwarding = (mobile: string, updated: string): Forwarding => ({
	extension_id: '7',
	mobile_number: mobile,
	mobile_confirm: false,
	custom_1_name: '',
	custom_2_name: '',
	profiles: STATUSES.map((s) => ({
		status: s,
		no_answer_seconds: 20,
		ring_devices: true,
		ring_mobile: false,
		accept_multiple_calls: true,
		push: true,
		ignore_ring_group_calls: false,
		queues: 'keep' as const,
		forward: { no_answer: rule, busy: rule, unregistered: rule }
	})),
	office_hours: { enabled: false, open: 'available', closed: 'dnd', break: 'away' },
	has_office_hours: false,
	forwarded_caller: 'server',
	forwards: {
		all: { enabled: false, number: '', kind: '' },
		no_answer: { enabled: true, number: '202', kind: 'extension' },
		busy: { enabled: false, number: '', kind: '' }
	},
	updated_at: updated
});

describe('ForwardingForm', () => {
	test('saves on the version it loaded; a change someone made meanwhile shows and is not overwritten (#2440)', async () => {
		const loaded = forwarding('+49 30 23125 001', '2026-12-18T09:00:00.000Z');
		const theirs = forwarding('+49 30 23125 002', '2026-12-18T09:05:00.000Z');
		const fetchMock = vi.fn(async (_url: string, init?: RequestInit) =>
			init?.method === 'PATCH'
				? json({ success: false, error: 'This changed after you loaded it.', code: 'changed_meanwhile' }, 412)
				: json({ success: true, data: theirs })
		);
		vi.stubGlobal('fetch', fetchMock);
		const saved = vi.fn();
		render(ForwardingForm, {
			forwarding: loaded,
			serverNames: { custom_1: 'Custom 1', custom_2: 'Custom 2' },
			source: forwardTargets('7'),
			writable: true,
			onsaved: saved
		});
		const mobile = screen.getByRole('textbox', { name: /Mobile number/ }) as HTMLInputElement;
		await fireEvent.input(mobile, { target: { value: '+49 30 23125 003' } });
		await fireEvent.click(screen.getByRole('button', { name: en.forwarding.save }));
		expect(await screen.findByText(en.forwarding.changed_meanwhile)).toBeTruthy();
		const [url, init] = fetchMock.mock.calls[0]!;
		expect(url).toBe('/api/extensions/7/forwarding');
		expect(new Headers(init?.headers).get('If-Match')).toBe('"2026-12-18T09:00:00.000Z"');
		// What holds now is on the page, and the next save goes on its version
		await waitFor(() => expect(mobile.value).toBe('+49 30 23125 002'));
		expect(saved).toHaveBeenCalledWith(theirs);
	});
});

describe('CallForwards', () => {
	test('switches a forward on with a number, one that is on off, and says why one was refused', async () => {
		const sent: unknown[] = [];
		const answers = [
			() =>
				json({
					success: true,
					data: {
						...forwarding('', 'x'),
						forwards: {
							...forwarding('', 'x').forwards,
							all: { enabled: true, number: '+4917139200001', kind: 'external_number' }
						}
					}
				}),
			() => json({ success: true, data: forwarding('', 'x') }),
			() =>
				json(
					{
						success: false,
						error: 'Calls are never forwarded to emergency numbers.',
						code: 'forward_target_emergency'
					},
					400
				)
		];
		vi.stubGlobal('fetch', (url: string, init: RequestInit) => {
			sent.push([init.method, String(url).replace(/^.*\/api/, '/api'), JSON.parse(init.body as string)]);
			return Promise.resolve((answers.shift() as () => Response)());
		});
		const onchanged = vi.fn();
		render(CallForwards, {
			forwarding: forwarding('', 'x'),
			codes: [
				{
					id: '1',
					feature: 'forward.all',
					code: '*21*',
					enabled: true,
					updated_at: '',
					overlaps: '',
					emergency_clash: false
				},
				{
					id: '2',
					feature: 'forward.all_off',
					code: '#21',
					enabled: true,
					updated_at: '',
					overlaps: '',
					emergency_clash: false
				}
			],
			writable: true,
			onchanged
		});
		expect(screen.getByText('Dial *21* and the number on a phone, #21 to switch it off.')).toBeTruthy();
		expect(screen.getByText('Unanswered calls go to 202')).toBeTruthy();
		const all = screen.getByRole('textbox', { name: 'All calls' });
		await fireEvent.input(all, { target: { value: '0171 39200001' } });
		await fireEvent.submit(all.closest('form') as HTMLFormElement);
		await waitFor(() => expect(onchanged).toHaveBeenCalledTimes(1));
		await fireEvent.click(screen.getByRole('button', { name: 'Switch off' }));
		await waitFor(() => expect(onchanged).toHaveBeenCalledTimes(2));
		await fireEvent.input(all, { target: { value: '112' } });
		await fireEvent.submit(all.closest('form') as HTMLFormElement);
		expect(await screen.findByText('Calls are never forwarded to emergency numbers.')).toBeTruthy();
		expect(sent).toEqual([
			['PUT', '/api/extensions/7/forwarding/calls/all', { enabled: true, number: '0171 39200001' }],
			['PUT', '/api/extensions/7/forwarding/calls/no_answer', { enabled: false }],
			['PUT', '/api/extensions/7/forwarding/calls/all', { enabled: true, number: '112' }]
		]);
	});

	test('has the switch for outside numbers from the phone only where nobody has the extension', async () => {
		const nobodys = {
			...forwarding('', 'v1'),
			phone_forwards_outside: 'server' as const,
			phones_forward_outside: false
		};
		const chosen = { ...nobodys, phone_forwards_outside: 'on' as const, updated_at: 'v2' };
		const fetchMock = vi.fn<typeof fetch>(() => Promise.resolve(json({ success: true, data: chosen })));
		vi.stubGlobal('fetch', fetchMock);
		const onchanged = vi.fn();
		const view = render(CallForwards, {
			forwarding: forwarding('', 'v1'),
			codes: [],
			writable: true,
			onchanged
		});
		expect(screen.queryByRole('combobox', { name: 'Forward outside by dial code' })).toBeNull();
		await view.rerender({ forwarding: nobodys });
		const select = screen.getByRole('combobox', { name: 'Forward outside by dial code' });
		expect(screen.getByRole('option', { name: 'As on the server: off' })).toBeTruthy();
		await fireEvent.change(select, { target: { value: 'on' } });
		await waitFor(() => expect(onchanged).toHaveBeenCalledWith(chosen));
		const init = fetchMock.mock.calls[0]?.[1];
		expect(JSON.parse(init?.body as string)).toEqual({ phone_forwards_outside: 'on' });
		expect(new Headers(init?.headers).get('If-Match')).toBe('"v1"');
		await view.rerender({ forwarding: { ...nobodys, phones_forward_outside: true } });
		expect(screen.getByRole('option', { name: 'As on the server: on' })).toBeTruthy();
	});

	test('names the lines that show our number when the caller’s is chosen, and saves on the version it has', async () => {
		const chosen = {
			...forwarding('', 'v2'),
			forwarded_caller: 'caller' as const,
			lines_with_own_number: [{ id: '1', name: 'Head office' }]
		};
		const fetchMock = vi.fn<typeof fetch>(() => Promise.resolve(json({ success: true, data: chosen })));
		vi.stubGlobal('fetch', fetchMock);
		const onchanged = vi.fn();
		const view = render(CallForwards, {
			forwarding: forwarding('', 'v1'),
			codes: [],
			writable: true,
			onchanged
		});
		await fireEvent.change(screen.getByRole('combobox', { name: 'What a forwarded call shows' }), {
			target: { value: 'caller' }
		});
		await waitFor(() => expect(onchanged).toHaveBeenCalledWith(chosen));
		const init = fetchMock.mock.calls[0]?.[1];
		expect(JSON.parse(init?.body as string)).toEqual({ forwarded_caller: 'caller' });
		expect(new Headers(init?.headers).get('If-Match')).toBe('"v1"');
		await view.rerender({ forwarding: chosen });
		expect(screen.getByText(/our number shows anyway.*Head office/)).toBeTruthy();
	});

	test('names those lines too while it follows a server that shows the caller', () => {
		render(CallForwards, {
			forwarding: { ...forwarding('', 'v1'), lines_with_own_number: [{ id: '1', name: 'Head office' }] },
			codes: [],
			writable: true,
			onchanged: vi.fn()
		});
		expect(screen.getByText(/our number shows anyway.*Head office/)).toBeTruthy();
	});
});
