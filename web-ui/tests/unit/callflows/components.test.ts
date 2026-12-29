/**
 * The parts of the editor that depend on what a person may do: the step
 * picker, the settings panel, the add and move sheets and the versions,
 * with the real English strings and the order line of a seeded server.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import * as v from 'valibot';
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import catalogueJSON from '../../fixtures/callflows/components.json';
import detailJSON from '../../fixtures/callflows/detail.json';
import { CallFlowDetail, Catalogue, type FlowDocument } from '../../../src/lib/api/callflows.ts';
import { Designer } from '../../../src/lib/callflows/designer.svelte.ts';
import StepPanel from '../../../src/lib/callflows/StepPanel.svelte';
import StepPicker from '../../../src/lib/callflows/StepPicker.svelte';
import TryPanel from '../../../src/lib/callflows/TryPanel.svelte';
import type { TryCall } from '../../../src/lib/callflows/try.svelte.ts';
import VersionsSheet from '../../../src/lib/callflows/VersionsSheet.svelte';
import * as flows from '../../../src/lib/api/callflows.ts';
import * as ivr from '../../../src/lib/api/ivr.ts';
import DetailsSheet from '../../../src/lib/callflows/DetailsSheet.svelte';
import FlowSheet from '../../../src/routes/(console)/admin/incoming-calls/call-flows/FlowSheet.svelte';
import { refusal } from '../../../src/lib/callflows/restricted.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import { session } from '../../../src/lib/state/session.svelte.ts';

type Strings = Parameters<typeof setStrings>[2];

const catalogue = v.parse(Catalogue, catalogueJSON);
const detail = v.parse(CallFlowDetail, detailJSON);

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
	vi.stubGlobal('matchMedia', () => ({ matches: false, addEventListener() {}, removeEventListener() {} }));
	// jsdom lays nothing out; requestAnimationFrame runs at once here
	vi.stubGlobal('requestAnimationFrame', (fn: FrameRequestCallback) => {
		fn(0);
		return 0;
	});
});

test('while a tried call waits for a key, digits typed into the caller number stay in the field', async () => {
	Element.prototype.scrollTo ??= () => {};
	const answer = vi.fn();
	const menu = detail.draft.nodes.find((n) => n.type === 'input')!;
	const call = {
		ask: { kind: 'menu', node: menu },
		events: [],
		given: [],
		run: null,
		live: false,
		busy: false,
		error: '',
		caller: { number: '', did: '', when: '', source: 'draft' },
		own: () => true,
		node: () => menu,
		answer
	} as unknown as TryCall;
	const d = { trace: [], at: '', names: {} } as unknown as Designer;
	const { container } = render(TryPanel, { d, call, published: false, onstart: vi.fn(), onclose: vi.fn() });
	const field = container.querySelector('input')!;
	expect(await fireEvent.keyDown(field, { key: '1' })).toBe(true);
	expect(answer).not.toHaveBeenCalled();
	await fireEvent.keyDown(container.querySelector('.key')!, { key: '1' });
	expect(answer).toHaveBeenCalledWith({ kind: 'keys', keys: '1' });
});

describe('SMS permission', () => {
	const departments = ['Sales', 'Support'].map((name, index) => ({
		id: String(index + 1),
		name,
		is_default: !index,
		language: 'en',
		time_zone: '',
		published: false,
		number_range_start: '',
		number_range_end: '',
		hide_number: false,
		video_calls: true,
		prompt_set_id: '',
		members: 0,
		created_at: '',
		updated_at: ''
	}));
	const sheetProps = { departments, onclose: vi.fn(), onsaved: vi.fn() };
	// A new flow goes only where the person may edit flows
	beforeEach(() => (session.grants = { everywhere: ['callflow.edit'], departments: [] }));
	afterEach(() => (session.grants = { everywhere: [], departments: [] }));

	test('a move waits for the saved and live text check in the target department', async () => {
		const check = vi
			.spyOn(flows, 'checkFlow')
			.mockResolvedValue({ findings: [], sms_permission_required_in: 'Support' });
		const save = vi.spyOn(flows, 'updateFlow').mockResolvedValue(detail);
		try {
			render(DetailsSheet, { ...sheetProps, flow: detail });
			const target = screen.getByRole('combobox', { name: 'Department' });
			const submit = screen.getByRole('button', { name: 'Save' });
			await fireEvent.change(target, { target: { value: '2' } });
			expect(await screen.findByText(/permission to send texts in Support/)).toBeTruthy();
			expect(check).toHaveBeenCalledWith(
				detail.draft,
				{ flowId: detail.id, departmentId: '2' },
				expect.any(AbortSignal)
			);
			expect(submit.hasAttribute('disabled')).toBe(true);
			await fireEvent.submit(target.closest('form')!);
			expect(save).not.toHaveBeenCalled();
			await fireEvent.change(target, { target: { value: '1' } });
			expect(submit.hasAttribute('disabled')).toBe(false);
		} finally {
			check.mockRestore();
			save.mockRestore();
		}
	});

	test('an imported text step needs permission before Add, including the default department', async () => {
		const check = vi
			.spyOn(flows, 'checkFlow')
			.mockResolvedValueOnce({ findings: [], sms_permission_required_in: 'Sales' })
			.mockResolvedValue({ findings: [] });
		const create = vi.spyOn(flows, 'createFlow').mockResolvedValue(detail);
		const templates = vi.spyOn(flows, 'listTemplates').mockResolvedValue([]);
		const numbers = vi.spyOn(ivr, 'freeNumbers').mockResolvedValue([]);
		try {
			render(FlowSheet, sheetProps);
			await fireEvent.input(screen.getByLabelText(/^Name/), { target: { value: 'Order line' } });
			await fireEvent.input(screen.getByLabelText(/^Number/), { target: { value: '870' } });
			await fireEvent.click(screen.getByRole('radio', { name: 'A file' }));
			const draft = {
				...detail.draft,
				nodes: [
					{ id: 'notice', type: 'send_sms', label: 'Pickup notice', x: 0, y: 0, config: { text: 'Ready' } }
				]
			};
			const file = new File([JSON.stringify(draft)], 'flow.json');
			Object.defineProperty(file, 'text', { value: async () => JSON.stringify(draft) });
			const picker = screen.getByLabelText('File');
			await fireEvent.change(picker, { target: { files: [file] } });
			const submit = screen.getByRole('button', { name: 'Add call flow' });
			expect(await screen.findByText(/permission to send texts in Sales/)).toBeTruthy();
			expect(submit.hasAttribute('disabled')).toBe(true);
			await fireEvent.submit(picker.closest('form')!);
			expect(create).not.toHaveBeenCalled();
			await fireEvent.change(screen.getByRole('combobox', { name: 'Department' }), {
				target: { value: '2' }
			});
			await waitFor(() => expect(submit.hasAttribute('disabled')).toBe(false));
			await fireEvent.click(submit);
			await waitFor(() =>
				expect(create).toHaveBeenCalledWith(expect.objectContaining({ department_id: '2', document: draft }))
			);
		} finally {
			check.mockRestore();
			create.mockRestore();
			templates.mockRestore();
			numbers.mockRestore();
		}
	});

	const reason =
		'Pickup notice: you need the permission to send texts in Sales to publish a flow with a text message step.';
	test('the reason names the action: publishing names the step, other actions only the department', () => {
		const step = { id: 'notice', type: 'send_sms', label: 'Pickup notice', x: 0, y: 0, config: {} };
		expect(refusal({ texts: 'Sales' }, step, true)).toBe(reason);
		expect(refusal({ texts: 'Sales' }, step)).toBe('You need permission to send texts in Sales.');
		expect(refusal({ recordings: 'Sales' }, step, true)).toBe('');
	});

	/** The editor's brain on a document, as the page sets it up */
	function designer(
		draft: Partial<FlowDocument>,
		own: Partial<CallFlowDetail> = {},
		cat = catalogue
	): Designer {
		const d = new Designer(false);
		d.flow = { ...detail, ...own };
		d.catalogue = cat;
		d.editor.load({ ...detail.draft, ...draft });
		return d;
	}
	const node = (id: string, type: string, config: Record<string, unknown>, label = '') => ({
		id,
		type,
		label,
		x: 0,
		y: 0,
		config
	});
	const settings = (d: Designer, id: string) => {
		d.select(id);
		return render(StepPanel, {
			d,
			node: d.doc.nodes.find((n) => n.id === id)!,
			onmenu: vi.fn(),
			onflow: vi.fn()
		});
	};

	test('the picker explains why only SMS is unavailable', async () => {
		const d = designer({}, { sms_permission_required_in: 'Sales' });
		render(StepPicker, { d, picking: { ways: [{ from: 'start', port: 'next' }], anchor: null } });
		const sms = screen.getByRole('option', { name: /^Send an SMS/ });
		expect(sms.getAttribute('aria-disabled')).toBe('true');
		expect(sms.textContent).toContain('You need permission to send texts in Sales.');
		await fireEvent.click(sms);
		expect(d.editor.dirty).toBe(false);
		await fireEvent.input(screen.getByRole('combobox'), { target: { value: 'say som' } });
		expect(screen.getAllByRole('option').map((o) => o.querySelector('.name')?.textContent)[0]).toBe(
			'Say something'
		);
	});

	test('SMS fields are read-only but the step can still be removed', async () => {
		const sms = node('notice', 'send_sms', { to: '{{caller.number}}', text: 'Ready' }, 'Pickup notice');
		const d = designer(
			{ nodes: [detail.draft.nodes[0]!, sms], edges: [] },
			{ sms_permission_required_in: 'Sales' }
		);
		settings(d, 'notice');
		expect(screen.getByDisplayValue('Ready').hasAttribute('disabled')).toBe(true);
		expect(screen.getByDisplayValue('{{caller.number}}').hasAttribute('disabled')).toBe(true);
		expect(screen.getByText('You need permission to send texts in Sales.')).toBeTruthy();
		await d.remove('notice');
		expect(d.doc.nodes.some((n) => n.id === 'notice')).toBe(false);
	});

	test('a mail attaches only what a record step keeps, and without the permission only that setting is locked', async () => {
		const mail = { to: 'office@fernhill.example', subject: 'Message', body: 'Hello', recording: '' };
		const field = {
			name: 'recording',
			kind: 'variable',
			required: false,
			min: null,
			max: null,
			default: null,
			options: null
		};
		const cat = {
			...catalogue,
			components: catalogue.components.map((c) =>
				c.type === 'email' && !c.fields?.some((f) => f.name === 'recording')
					? { ...c, fields: [...(c.fields ?? []), field] }
					: c
			)
		};
		const draft = {
			variables: ['message', 'order'].map((name) => ({ name, type: 'string' as const, default: '' })),
			nodes: [
				detail.draft.nodes[0]!,
				node('rec', 'record', { variable: 'message' }),
				node('mail', 'email', mail)
			],
			edges: []
		};
		const attach = () => screen.getByRole('combobox', { name: 'Attach the recording' }) as HTMLSelectElement;
		const body = () => screen.getByDisplayValue('Hello') as HTMLTextAreaElement;
		const free = designer(draft, {}, cat);
		const view = settings(free, 'mail');
		expect([...attach().options].map((o) => o.textContent?.trim())).toEqual(['No', 'message']);
		await fireEvent.change(attach(), { target: { value: 'message' } });
		expect(free.doc.nodes[2]?.config.recording).toBe('message');
		view.unmount();
		const locked = settings(designer(draft, { recording_permission_required_in: 'Sales' }, cat), 'mail');
		expect([attach().disabled, body().disabled]).toEqual([true, false]);
		locked.unmount();
		const sent = {
			...draft,
			nodes: [...draft.nodes.slice(0, 2), node('mail', 'email', { ...mail, recording: 'message' })]
		};
		settings(designer(sent, { recording_permission_required_in: 'Sales' }, cat), 'mail');
		// Taking the recording off stays possible
		expect([attach().disabled, body().disabled]).toEqual([false, true]);
	});

	test('someone who may only look changes nothing, not even where a call goes', async () => {
		const go = node('go', 'transfer', { target: 'destination', destination: null, number: '' });
		const d = new Designer(true);
		d.flow = detail;
		d.catalogue = catalogue;
		d.editor.load({ ...detail.draft, nodes: [detail.draft.nodes[0]!, go], edges: [] });
		settings(d, 'go');
		for (const el of document.querySelectorAll<HTMLInputElement>('.body :is(input, select, textarea)'))
			expect(el.disabled, el.outerHTML).toBe(true);
		d.add('play', [{ from: 'start', port: 'next' }]);
		await d.remove('go');
		d.duplicate('go');
		expect(d.editor.dirty).toBe(false);
	});

	test('a ready flow for someone who may not send recordings out comes without the attachment', () => {
		const d = designer({}, { recording_permission_required_in: 'Sales' });
		const mail = node('mail', 'email', { to: '', recording: 'message' });
		d.take({ ...detail.draft, nodes: [detail.draft.nodes[0]!, mail], edges: [] });
		expect(d.doc.nodes[1]?.config.recording).toBe('');
	});

	test('a Discord step offers the channels its department may use, and keeps the one it has', () => {
		const channel = (id: string) => ({
			kind: 'discord_channel',
			id,
			number: `85${id}`,
			name: `Room ${id}`,
			department_id: '1'
		});
		const d = designer({ nodes: [detail.draft.nodes[0]!, node('talk', 'discord', { channel_id: '7' })] });
		d.destinations = ['5', '6', '7'].map(channel);
		const offered = () => d.discordChannels.map((o) => o.value);
		expect(offered()).toEqual(['5', '6', '7']);
		d.usableChannels = new Set(['5']);
		expect(offered()).toEqual(['5', '7']);
	});

	test('music and the ringing sound of a Discord step go when nothing plays them any more', async () => {
		const choice = (name: string, options: string[]) => ({
			name,
			kind: 'choice',
			required: false,
			min: null,
			max: null,
			default: null,
			options
		});
		const cat = {
			...catalogue,
			components: [
				...catalogue.components.filter((c) => c.type !== 'discord'),
				{
					...catalogue.components.find((c) => c.type === 'record')!,
					type: 'discord',
					fields: [choice('enter', ['join', 'ring']), choice('waiting', ['', 'music', 'none'])]
				}
			]
		};
		const config = {
			channel_id: '5',
			enter: 'ring',
			sound_ring: 'announcement.3',
			waiting: 'music',
			music_class: 'jazz'
		};
		const d = designer({ nodes: [detail.draft.nodes[0]!, node('talk', 'discord', config)] }, {}, cat);
		const now = () => d.doc.nodes[1]!.config;
		const pick = async (from: string, to: string) => {
			const view = settings(d, 'talk');
			const box = screen
				.getAllByRole<HTMLSelectElement>('combobox', { hidden: true })
				.find((s) => s.value === from)!;
			await fireEvent.change(box, { target: { value: to } });
			view.unmount();
		};
		await pick('music', '');
		expect(now()).toEqual({ ...config, waiting: '', music_class: '' });
		d.undo();
		expect(now()).toEqual(config);
		await pick('ring', 'join');
		expect(now()).toEqual({ ...config, enter: 'join', sound_ring: '' });
	});

	test('a loop warning names steps by what they do, never by their ids', () => {
		const d = designer({});
		d.findings = [
			{
				severity: 'error',
				code: 'loop_without_exit',
				node_id: '',
				field: '',
				params: { nodes: 'wait, goodbye' },
				message: 'These lead only to each other: wait, goodbye.'
			}
		];
		const [told] = d.told;
		expect(told?.message).toContain('Looking it up');
		expect(told?.message).not.toContain('goodbye');
	});

	test('a way that leads nowhere is named by the words on its line, never by its id', () => {
		const check = node('check', 'condition', {
			branches: [{ id: 'branch_2', label: '', when: "state == 'shipped'" }]
		});
		const ask = node('digits', 'input', { variable: 'order' });
		const d = designer({ nodes: [detail.draft.nodes[0]!, check, ask], edges: [] });
		const open = (node_id: string, port: string, said: string) => ({
			severity: 'error' as const,
			code: 'port_unconnected',
			node_id,
			field: '',
			params: { port },
			message: `Nothing happens yet at: ${said}.`
		});
		d.findings = [open('check', 'branch_2', 'branch_2'), open('digits', 'invalid', 'Wrong key')];
		expect(d.told.map((f) => f.message)).toEqual([
			'Nothing happens yet at: State is shipped.',
			'Nothing happens yet at: Wrong entry.'
		]);
	});

	test('only versions with restricted text steps disable both actions', async () => {
		const version = { published_at: '2026-12-07T11:14:02.000Z', published_by: 'Sales', note: '' };
		const load = vi.spyOn(flows, 'listVersions').mockResolvedValue([
			{ ...version, version: 2 },
			{ ...version, version: 1, sms_unavailable: reason }
		]);
		try {
			render(VersionsSheet, {
				flowId: '1',
				current: 3,
				dirty: false,
				canEdit: true,
				onclose: vi.fn(),
				onrestored: vi.fn(),
				onpublished: vi.fn()
			});
			for (const name of ['Edit again', 'Publish again…']) {
				const buttons = await screen.findAllByRole('button', { name });
				expect(buttons.map((button) => button.hasAttribute('disabled'))).toEqual([false, true]);
			}
			expect(screen.getByText(reason)).toBeTruthy();
		} finally {
			load.mockRestore();
		}
	});
});
