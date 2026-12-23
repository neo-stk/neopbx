/**
 * The canvas and the properties panel with the real English
 * strings and the order line recorded from a seeded server: nodes named
 * for screen readers, the keyboard's way between them, moving a node,
 * delete and open by key and connecting in the panel.
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import * as v from 'valibot';
import { beforeEach, describe, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import catalogueJSON from '../../fixtures/callflows/components.json';
import detailJSON from '../../fixtures/callflows/detail.json';
import { CallFlowDetail, Catalogue, type Finding } from '../../../src/lib/api/callflows.ts';
import Canvas from '../../../src/lib/callflows/Canvas.svelte';
import { FlowEditor } from '../../../src/lib/callflows/editor.svelte.ts';
import NodePanel from '../../../src/lib/callflows/NodePanel.svelte';
import AddStep from '../../../src/lib/callflows/story/AddStep.svelte';
import VersionsSheet from '../../../src/lib/callflows/VersionsSheet.svelte';
import * as flows from '../../../src/lib/api/callflows.ts';
import * as ivr from '../../../src/lib/api/ivr.ts';
import DetailsSheet from '../../../src/lib/callflows/DetailsSheet.svelte';
import FlowSheet from '../../../src/routes/(console)/admin/incoming-calls/call-flows/FlowSheet.svelte';
import { refusal } from '../../../src/lib/callflows/restricted.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';

type Strings = Parameters<typeof setStrings>[2];

const catalogue = v.parse(Catalogue, catalogueJSON);
const detail = v.parse(CallFlowDetail, detailJSON);

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
	// jsdom lays nothing out; requestAnimationFrame runs at once here
	vi.stubGlobal('requestAnimationFrame', (fn: FrameRequestCallback) => {
		fn(0);
		return 0;
	});
});

function editor(): FlowEditor {
	const e = new FlowEditor();
	e.load(detail.draft);
	return e;
}

const canvas = () => screen.getByRole('group', { name: 'Canvas' });
const nodeButton = (name: string) => within(canvas()).getByRole('button', { name });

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

	test('the add list explains why only SMS is unavailable', () => {
		render(AddStep, {
			catalogue,
			targets: [],
			canPaste: false,
			restricted: { texts: 'Sales' },
			onpick: vi.fn(),
			onclose: vi.fn()
		});
		expect(screen.getByRole('button', { name: /^Send an SMS/ }).hasAttribute('disabled')).toBe(true);
		expect(screen.getByText('You need permission to send texts in Sales.')).toBeTruthy();
		expect(screen.getByRole('button', { name: /^Say something/ }).hasAttribute('disabled')).toBe(false);
	});

	test('SMS fields are read-only but the editor can still remove the step', () => {
		const draft = editor();
		draft.load({
			...detail.draft,
			nodes: [
				{
					id: 'notice',
					label: 'Pickup notice',
					type: 'send_sms',
					x: 0,
					y: 0,
					config: { to: '{{caller.number}}', text: 'Ready' }
				}
			]
		});
		draft.selected = 'notice';
		render(NodePanel, {
			editor: draft,
			catalogue,
			findings: [],
			extensions: [],
			schedules: [],
			departmentId: '1',
			reason,
			ondelete: vi.fn()
		});
		expect(screen.getByDisplayValue('Ready').hasAttribute('disabled')).toBe(true);
		expect(screen.getByDisplayValue('{{caller.number}}').hasAttribute('disabled')).toBe(true);
		expect(screen.getByText(reason)).toBeTruthy();
		expect(screen.getByRole('button', { name: 'Delete component…' }).hasAttribute('disabled')).toBe(false);
	});

	test('a mail attaches only what a record step keeps, and without the permission only that setting is locked', async () => {
		const node = (id: string, type: string, config: Record<string, unknown>) => ({
			id,
			type,
			label: '',
			x: 0,
			y: 0,
			config
		});
		const mail = { to: 'office@fernhill.example', subject: 'Message', body: 'Hello', recording: '' };
		const draft = editor();
		draft.load({
			...detail.draft,
			variables: [
				{ name: 'message', type: 'string', default: '' },
				{ name: 'order', type: 'string', default: '' }
			],
			nodes: [node('rec', 'record', { variable: 'message' }), node('mail', 'email', mail)]
		});
		draft.selected = 'mail';
		const props = {
			editor: draft,
			catalogue: {
				...catalogue,
				components: catalogue.components.map((c) =>
					c.type === 'email' && !c.fields?.some((f) => f.name === 'recording')
						? {
								...c,
								fields: [
									...(c.fields ?? []),
									{
										name: 'recording',
										kind: 'variable',
										required: false,
										min: null,
										max: null,
										default: null,
										options: null
									}
								]
							}
						: c
				)
			},
			findings: [],
			extensions: [],
			schedules: [],
			departmentId: '1',
			ondelete: vi.fn()
		};
		const view = render(NodePanel, props);
		const attach = () => screen.getByRole('combobox', { name: 'Attach the recording' }) as HTMLSelectElement;
		expect([...attach().options].map((o) => o.textContent?.trim())).toEqual(['No', 'message']);
		await fireEvent.change(attach(), { target: { value: 'message' } });
		expect(draft.doc.nodes[1]?.config.recording).toBe('message');
		draft.undo();
		await view.rerender({ ...props, reason: 'To attach the recording, you need permission.' });
		expect(attach().disabled).toBe(true);
		expect((screen.getByDisplayValue('Hello') as HTMLTextAreaElement).disabled).toBe(false);
		draft.apply({
			...draft.doc,
			nodes: [draft.doc.nodes[0]!, node('mail', 'email', { ...mail, recording: 'message' })]
		});
		await waitFor(() => expect(attach().disabled).toBe(false));
		expect((screen.getByDisplayValue('Hello') as HTMLTextAreaElement).disabled).toBe(true);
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

describe('Canvas', () => {
	test('names every node, describes its outputs and problems, and gives one tab stop', () => {
		const e = editor();
		const findings: Finding[] = [
			{
				severity: 'error',
				code: 'port_unconnected',
				node_id: 'ask',
				field: '',
				params: { port: 'timeout' },
				message: 'x'
			}
		];
		render(Canvas, { editor: e, catalogue, findings });
		const ask = nodeButton('Input');
		expect(ask.getAttribute('aria-describedby')).toBeTruthy();
		const desc = document.getElementById(ask.getAttribute('aria-describedby') ?? '');
		expect(desc?.textContent).toContain('3 outputs');
		expect(desc?.textContent).toContain('1 errors');
		const stops = within(canvas())
			.getAllByRole('button')
			.filter((b) => b.getAttribute('tabindex') === '0');
		expect(stops).toEqual([nodeButton('Start')]);
	});

	test('the arrow keys move the selection, Shift with an arrow moves the node, Ctrl+Z undoes it', async () => {
		const e = editor();
		render(Canvas, { editor: e, catalogue, findings: [] });
		nodeButton('Start').focus();
		await fireEvent.keyDown(nodeButton('Start'), { key: 'ArrowDown' });
		expect(e.selected).toBe('ask');
		expect(document.activeElement).toBe(nodeButton('Input'));
		const before = e.doc.nodes.find((n) => n.id === 'ask')?.x ?? 0;
		await fireEvent.keyDown(nodeButton('Input'), { key: 'ArrowRight', shiftKey: true });
		await fireEvent.keyDown(nodeButton('Input'), { key: 'ArrowRight', shiftKey: true });
		expect(e.doc.nodes.find((n) => n.id === 'ask')?.x).toBe(before + 32);
		expect(e.dirty).toBe(true);
		await fireEvent.keyDown(nodeButton('Input'), { key: 'z', ctrlKey: true });
		expect(e.doc.nodes.find((n) => n.id === 'ask')?.x).toBe(before);
		expect(e.dirty).toBe(false);
		await fireEvent.keyDown(nodeButton('Input'), { key: 'Home' });
		expect(e.selected).toBe('start');
	});

	test('Enter opens a node and Delete asks to delete it, but never the start', async () => {
		const onopen = vi.fn();
		const ondelete = vi.fn();
		render(Canvas, { editor: editor(), catalogue, findings: [], onopen, ondelete });
		await fireEvent.keyDown(nodeButton('Input'), { key: 'Enter' });
		expect(onopen).toHaveBeenCalledWith('ask');
		await fireEvent.keyDown(nodeButton('Input'), { key: 'Delete' });
		expect(ondelete).toHaveBeenCalledWith('ask');
		await fireEvent.keyDown(nodeButton('Start'), { key: 'Delete' });
		expect(ondelete).toHaveBeenCalledTimes(1);
	});

	test('a read-only canvas moves nothing', async () => {
		const e = editor();
		render(Canvas, { editor: e, catalogue, findings: [], readonly: true });
		await fireEvent.keyDown(nodeButton('Input'), { key: 'ArrowRight', shiftKey: true });
		expect(e.dirty).toBe(false);
	});
});

describe('NodePanel', () => {
	test('asks how to choose a node while none is selected', () => {
		render(NodePanel, {
			editor: editor(),
			catalogue,
			findings: [],
			extensions: [],
			schedules: [],
			departmentId: '1',
			ondelete: () => {}
		});
		expect(screen.getByText(/Select a component on the map/)).toBeTruthy();
	});

	test('connects an output with its select and renames the node', async () => {
		const e = editor();
		e.selected = 'ask';
		render(NodePanel, {
			editor: e,
			catalogue,
			findings: [],
			extensions: [],
			schedules: [],
			departmentId: '1',
			ondelete: () => {}
		});
		const select = screen.getByRole('combobox', { name: 'Where No key leads' }) as HTMLSelectElement;
		await fireEvent.change(select, { target: { value: 'agent' } });
		expect(e.doc.edges.find((x) => x.from === 'ask' && x.port === 'timeout')?.to).toBe('agent');
		await fireEvent.input(screen.getByRole('textbox', { name: 'Label' }), {
			target: { value: 'Order number' }
		});
		expect(e.doc.nodes.find((n) => n.id === 'ask')?.label).toBe('Order number');
		expect(screen.getByRole('heading', { level: 2, name: 'Order number' })).toBeTruthy();
	});
});
