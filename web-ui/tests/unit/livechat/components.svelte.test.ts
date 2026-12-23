/**
 * The live chat page's parts with the real English strings: what an agent
 * sees of a visitor (text only, a link only to the widget's own sites),
 * the embed code, the block of an address, the block of a full widget's
 * waiting visitors and the checks of the widget sheet before it sends
 * anything.
 */
import { cleanup, fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import type { Visitor, Widget } from '../../../src/lib/api/livechat.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import VisitorFacts from '../../../src/lib/livechat/VisitorFacts.svelte';

type Strings = Parameters<typeof setStrings>[2];

const api = vi.hoisted(() => ({
	getEmbed: vi.fn(),
	blockVisitor: vi.fn(),
	blockWaitingVisitors: vi.fn(),
	listBusyWidgets: vi.fn(),
	createWidget: vi.fn(),
	updateWidget: vi.fn(),
	conversationContact: vi.fn()
}));
vi.mock('../../../src/lib/api/livechat.ts', async (orig) => ({
	...(await orig<typeof import('../../../src/lib/api/livechat.ts')>()),
	...api
}));
vi.mock('../../../src/lib/api/schedules.ts', async (orig) => ({
	...(await orig<typeof import('../../../src/lib/api/schedules.ts')>()),
	allSchedules: vi.fn(async () => [])
}));
vi.mock('../../../src/lib/api/trunks.ts', async (orig) => ({
	...(await orig<typeof import('../../../src/lib/api/trunks.ts')>()),
	listDestinations: vi.fn(async () => [])
}));

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
	for (const f of Object.values(api)) f.mockReset();
});
afterEach(() => cleanup());

const visitor: Visitor = {
	id: '7',
	widget_id: '4',
	address: '192.0.2.10',
	browser: 'Firefox, Linux',
	page_url: 'https://www.fernhill.example/pricing',
	page_title: 'Pricing',
	referrer: '',
	language: 'de',
	name: '<img src=x onerror=alert(1)>Pia',
	email: 'pia@fernhill.example',
	phone: '',
	conversation_id: '',
	rating: 'good',
	rating_comment: '<b>fast</b>',
	offline: false,
	created_at: '2026-12-06T10:00:00.000Z',
	last_seen_at: '2026-12-06T10:05:00.000Z',
	ended_at: null,
	ended_by: '',
	widget_name: 'Website',
	page_on_site: true,
	active: true
};

/** The value cell next to a fact's label */
function fact(label: string): HTMLElement {
	const term = screen.getAllByText(label).find((el) => el.tagName === 'DT');
	if (!term) throw new Error(`no fact ${label}`);
	return term.nextElementSibling as HTMLElement;
}

describe('VisitorFacts', () => {
	test('what the visitor typed shows as text, never as markup', () => {
		const { container } = render(VisitorFacts, { props: { visitor } });
		expect(container.querySelector('img')).toBeNull();
		expect(container.querySelector('b')).toBeNull();
		expect(fact('Name').textContent).toContain('<img src=x onerror=alert(1)>Pia');
		expect(fact('Rating').textContent).toContain('Good: <b>fast</b>');
		expect(fact('Browser').textContent).toContain('Firefox, Linux');
	});

	test('the contact of the address the visitor gave shows below, for a chat', async () => {
		api.conversationContact.mockResolvedValue({
			provider_id: '2',
			provider_name: 'CRM',
			id: '7',
			name: 'Pia Winter',
			company: 'Winter Bau',
			email: 'pia@fernhill.example',
			open_url: 'https://crm.example/contacts/7',
			numbers: [],
			fields: [],
			devices: []
		});
		render(VisitorFacts, { props: { visitor: { ...visitor, conversation_id: '40' } } });
		expect(await screen.findByRole('heading', { name: 'Pia Winter' })).toBeInTheDocument();
		expect(screen.getByRole('link', { name: /CRM/ })).toHaveAttribute(
			'href',
			'https://crm.example/contacts/7'
		);
		expect(api.conversationContact.mock.calls[0]?.[0]).toBe('40');
		cleanup();
		api.conversationContact.mockClear();
		render(VisitorFacts, { props: { visitor: { ...visitor, conversation_id: '40', email: '' } } });
		expect(api.conversationContact).not.toHaveBeenCalled();
	});

	test('the address shows only when the server sent it (#1032)', () => {
		render(VisitorFacts, { props: { visitor } });
		expect(fact('Address').textContent).toContain('192.0.2.10');
		cleanup();
		render(VisitorFacts, { props: { visitor: { ...visitor, address: '' } } });
		expect(screen.queryAllByText('Address').filter((el) => el.tagName === 'DT')).toHaveLength(0);
	});

	test('the page is a link only on one of the widget’s own sites', () => {
		render(VisitorFacts, { props: { visitor } });
		const link = within(fact('Page')).getByRole('link', { name: 'Pricing' });
		expect(link.getAttribute('href')).toBe('https://www.fernhill.example/pricing');
		expect(link.getAttribute('rel')).toContain('noopener');
		cleanup();
		render(VisitorFacts, {
			props: { visitor: { ...visitor, page_url: 'javascript:alert(1)', page_on_site: false } }
		});
		expect(within(fact('Page')).queryByRole('link')).toBeNull();
		expect(fact('Page').textContent).toContain('javascript:alert(1)');
	});
});

const widget = {
	id: '4',
	name: 'Website',
	allowed_origins: [] as string[]
} as Widget;

describe('EmbedDialog', () => {
	test('shows the tag and warns while the widget answers no site', async () => {
		api.getEmbed.mockResolvedValue({
			script_url: 'https://pbx.fernhill.example/widget/v1/widget.js',
			snippet: '<script src="https://pbx.fernhill.example/widget/v1/widget.js" data-key="pk" async></script>',
			public_key: 'pk'
		});
		const EmbedDialog = (
			await import('../../../src/routes/(console)/admin/messaging/live-chat/EmbedDialog.svelte')
		).default;
		render(EmbedDialog, { props: { widget, onclose: () => {} } });
		expect(await screen.findByText(/data-key="pk"/)).toBeInTheDocument();
		expect(screen.getByText(en.live_chat.embed_no_sites)).toBeInTheDocument();
		cleanup();
		render(EmbedDialog, {
			props: { widget: { ...widget, allowed_origins: ['https://www.fernhill.example'] }, onclose: () => {} }
		});
		await screen.findByText(/data-key="pk"/);
		expect(screen.queryByText(en.live_chat.embed_no_sites)).toBeNull();
	});

	test('says so when the code cannot be loaded', async () => {
		api.getEmbed.mockRejectedValue(new Error('nope'));
		const EmbedDialog = (
			await import('../../../src/routes/(console)/admin/messaging/live-chat/EmbedDialog.svelte')
		).default;
		render(EmbedDialog, { props: { widget, onclose: () => {} } });
		expect(await screen.findByText(en.live_chat.embed_failed)).toBeInTheDocument();
	});
});

describe('BlockDialog', () => {
	test('sends the hours and the reason, explains the department scope, and says the server’s refusal next to the form', async () => {
		api.blockVisitor.mockResolvedValueOnce({
			id: '3',
			department_id: '1',
			address: '2001:db8:1:2::/64',
			reason: 'spam',
			created_by_id: '1',
			created_by_name: 'Clara Fernhill',
			created_at: '2026-12-06T10:00:00.000Z',
			expires_at: '2026-12-07T10:00:00.000Z'
		});
		const BlockDialog = (
			await import('../../../src/routes/(console)/admin/messaging/live-chat/BlockDialog.svelte')
		).default;
		const ondone = vi.fn();
		render(BlockDialog, { props: { visitor, onclose: () => {}, ondone } });
		expect(screen.getByText(en.live_chat.block_message)).toBeInTheDocument();
		expect(screen.getByText(en.live_chat.block_reason_hint)).toBeInTheDocument();
		await fireEvent.change(screen.getByLabelText(en.live_chat.block_for), { target: { value: '168' } });
		await fireEvent.input(screen.getByLabelText(en.live_chat.block_reason), { target: { value: ' spam ' } });
		await fireEvent.click(screen.getByRole('button', { name: en.live_chat.block_confirm }));
		await vi.waitFor(() => expect(ondone).toHaveBeenCalledWith(expect.any(String), '2001:db8:1:2::/64'));
		expect(api.blockVisitor).toHaveBeenCalledWith('7', { hours: 168, reason: 'spam' });

		api.blockVisitor.mockRejectedValueOnce(new Error('This address is blocked already.'));
		await fireEvent.click(screen.getByRole('button', { name: en.live_chat.block_confirm }));
		expect(await screen.findByText('This address is blocked already.')).toBeInTheDocument();
	});
});

describe('Block waiting visitors', () => {
	const busy = { widget_id: '4', widget_name: 'Website', waiting: 20, waiting_chats: 20 };

	test('the busy line offers it only to who may block, and the dialog sends the hours and the reason', async () => {
		api.listBusyWidgets.mockResolvedValue({
			items: [
				{ ...busy, can_block: true },
				{ ...busy, widget_id: '5', widget_name: 'Shop', can_block: false }
			],
			total: 2,
			limit: 50,
			offset: 0
		});
		api.blockWaitingVisitors.mockResolvedValueOnce({ blocked: 18, skipped: 2 });
		const BusyWidgets = (await import('../../../src/lib/livechat/BusyWidgets.svelte')).default;
		const onblocked = vi.fn();
		render(BusyWidgets, { props: { stepUpHost: false, onblocked } });
		const lines = await screen.findAllByRole('status');
		expect(lines).toHaveLength(2);
		expect(
			within(lines[0]!).getByRole('button', { name: en.live_chat.block_waiting_menu })
		).toBeInTheDocument();
		expect(within(lines[1]!).queryByRole('button')).toBeNull();
		await fireEvent.click(within(lines[0]!).getByRole('button', { name: en.live_chat.block_waiting_menu }));
		expect(
			screen.getByText(en.live_chat.block_waiting_message_other.replace('{count}', '20'))
		).toBeInTheDocument();
		await fireEvent.change(screen.getByLabelText(en.live_chat.block_for), { target: { value: '720' } });
		await fireEvent.input(screen.getByLabelText(en.live_chat.block_reason), { target: { value: ' flood ' } });
		await fireEvent.click(screen.getByRole('button', { name: en.live_chat.block_waiting_confirm }));
		await vi.waitFor(() => expect(onblocked).toHaveBeenCalled());
		expect(api.blockWaitingVisitors).toHaveBeenCalledWith('4', { hours: 720, reason: 'flood' });
	});

	test('the dialog says the server’s refusal next to the form', async () => {
		api.blockWaitingVisitors.mockRejectedValueOnce(new Error('Choose 1 to 720 hours.'));
		const BlockWaitingDialog = (await import('../../../src/lib/livechat/BlockWaitingDialog.svelte')).default;
		const ondone = vi.fn();
		render(BlockWaitingDialog, {
			props: { widget: { ...busy, can_block: true }, onclose: () => {}, ondone }
		});
		expect(
			screen.getByText(en.live_chat.block_waiting_title.replace('{widget}', 'Website'))
		).toBeInTheDocument();
		await fireEvent.click(screen.getByRole('button', { name: en.live_chat.block_waiting_confirm }));
		expect(await screen.findByText('Choose 1 to 720 hours.')).toBeInTheDocument();
		expect(api.blockWaitingVisitors).toHaveBeenCalledWith('4', { hours: 24, reason: '' });
		expect(ondone).not.toHaveBeenCalled();
	});
});

describe('WidgetSheet', () => {
	test('names a wrong site and a call button without destination, and sends nothing', async () => {
		const WidgetSheet = (
			await import('../../../src/routes/(console)/admin/messaging/live-chat/WidgetSheet.svelte')
		).default;
		render(WidgetSheet, { props: { widget: null, departments: [], onclose: () => {}, onsaved: () => {} } });
		await fireEvent.input(document.querySelector('input.w-name') as HTMLInputElement, {
			target: { value: 'Shop' }
		});
		await fireEvent.input(screen.getByLabelText(en.live_chat.field_sites), {
			target: { value: 'http://shop.fernhill.example' }
		});
		await fireEvent.click(screen.getByLabelText(en.live_chat.field_calls));
		await fireEvent.click(screen.getByRole('button', { name: en.live_chat.add }));
		expect(
			await screen.findByText(en.live_chat.origin_bad.replace('{origin}', 'http://shop.fernhill.example'))
		).toBeInTheDocument();
		expect(screen.getByText(en.live_chat.call_destination_required)).toBeInTheDocument();
		expect(api.createWidget).not.toHaveBeenCalled();
	});

	test('adds a widget with what the form holds', async () => {
		api.createWidget.mockImplementation(async (body: { name: string }) => ({ ...widget, name: body.name }));
		const onsaved = vi.fn();
		const WidgetSheet = (
			await import('../../../src/routes/(console)/admin/messaging/live-chat/WidgetSheet.svelte')
		).default;
		render(WidgetSheet, { props: { widget: null, departments: [], onclose: () => {}, onsaved } });
		await fireEvent.input(document.querySelector('input.w-name') as HTMLInputElement, {
			target: { value: ' Shop ' }
		});
		await fireEvent.input(screen.getByLabelText(en.live_chat.field_sites), {
			target: { value: 'https://shop.fernhill.example/' }
		});
		await fireEvent.click(screen.getByRole('button', { name: en.live_chat.add }));
		await vi.waitFor(() => expect(onsaved).toHaveBeenCalled());
		const body = api.createWidget.mock.calls[0]![0];
		expect(body.name).toBe('Shop');
		expect(body.allowed_origins).toEqual(['https://shop.fernhill.example']);
		expect(body).not.toHaveProperty('department_id');
	});
});
