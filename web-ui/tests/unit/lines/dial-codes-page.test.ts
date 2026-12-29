/**
 * Lines > Dial codes (#323) with the real English strings, against a fake
 * server that keeps what the page sent.
 *
 * - every code shows its feature's name and what it does, the own
 *   statuses with the names the admin gave them
 * - a code that calls the emergency services is marked as such
 * - someone who may change server settings changes a code in a sheet; the
 *   sheet refuses a malformed code itself and shows the server's refusal
 * - someone without server.config only reads
 */
import { render, screen, waitFor, within } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setCsrfToken } from '../../../src/lib/api/client.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import { session } from '../../../src/lib/state/session.svelte.ts';
import DialCodesPage from '../../../src/routes/(console)/admin/lines/dial-codes/+page.svelte';
import { fail, fakeServer, ok } from '../public/fake-server.ts';

type Strings = Parameters<typeof setStrings>[2];

let server: ReturnType<typeof fakeServer>;

const code = (
	id: string,
	feature: string,
	c: string,
	over: { enabled?: boolean; emergency_clash?: boolean; overlaps?: string } = {}
) => ({
	id,
	feature,
	code: c,
	enabled: over.enabled ?? true,
	emergency_clash: over.emergency_clash ?? false,
	overlaps: over.overlaps ?? '',
	updated_at: '2026-12-15T09:00:00Z'
});

const CODES = [
	code('1', 'status.away', '*31'),
	code('2', 'status.custom_1', '*35'),
	code('3', 'pickup', '*20'),
	code('4', 'monitor.barge', '*43', { enabled: false }),
	code('5', 'voicemail.leave', '*4', { emergency_clash: true }),
	code('6', 'park', '*00*'),
	code('7', 'hotdesk', '*77*'),
	code('8', 'intercom', '*9', { overlaps: 'voicemail.menu' }),
	code('9', 'voicemail.menu', '*97', { overlaps: 'intercom' }),
	code('10', 'officehours.open', '*51*')
];

const page = (items: unknown[]) => ok({ items, total: items.length, limit: 200, offset: 0 });

function serve(items: unknown[] = CODES) {
	server.reply('GET /api/feature-codes', page(items), page(items));
	server.reply('GET /api/status-settings', ok({ custom_1: 'At the front desk', custom_2: '' }));
}

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
	setCsrfToken('t0k');
	session.permissions = ['route.view', 'server.config'];
	server = fakeServer();
});

afterEach(() => {
	vi.unstubAllGlobals();
	session.permissions = [];
});

const rowOf = async (c: string) => (await screen.findByRole('button', { name: c })).closest('tr')!;

describe('Dial codes page', () => {
	test("lists every code with its feature's name, what it does and its state", async () => {
		serve();
		render(DialCodesPage);
		const away = await rowOf('*31');
		expect(away).toHaveTextContent('Away');
		expect(away).toHaveTextContent("Sets the caller's status to Away.");
		expect(away).toHaveTextContent('On');
		// The feature column itself, not only the sentence beside it
		const featureCell = async (c: string) => (await rowOf(c)).querySelectorAll('td, th')[1];
		await waitFor(async () => expect(await featureCell('*35')).toHaveTextContent('At the front desk'));
		const pickup = await rowOf('*20');
		expect(pickup).toHaveTextContent('Call pickup');
		expect(pickup).toHaveTextContent('Followed by an extension, picks up the call ringing there');
		const barge = await rowOf('*43');
		expect(barge).toHaveTextContent('Barge in');
		expect(barge).toHaveTextContent('Off');
		const clash = await rowOf('*4');
		expect(clash).toHaveTextContent('Leave a message');
		expect(clash).toHaveTextContent('Calls the emergency services');
		expect(clash).not.toHaveTextContent(/\bOn\b/);
		// Parking and hot desking keep their rows in the table under their own settings
		const park = await rowOf('*00*');
		expect(park).toHaveTextContent('Park');
		expect(park).toHaveTextContent('Parks a call transferred to it');
		expect(park).not.toHaveTextContent(/\bpark\b/);
		const desk = await rowOf('*77*');
		expect(desk).toHaveTextContent('Hot desking');
		expect(desk).toHaveTextContent('At a shared phone, followed by an extension and then its PIN');
		// Intercom and office hours are rows too; a pair saved before the one
		// check shows its overlap on both rows (#395)
		const intercom = await rowOf('*9');
		expect(intercom).toHaveTextContent('Intercom');
		expect(intercom).toHaveTextContent('Overlaps Voicemail, change one of the two');
		expect(await rowOf('*97')).toHaveTextContent('Overlaps Intercom, change one of the two');
		expect(await rowOf('*51*')).toHaveTextContent('Office hours open');
	});

	test('changes a code in the sheet and loads the list again', async () => {
		serve();
		server.reply('PATCH /api/feature-codes/4', ok(code('4', 'monitor.barge', '*44', { enabled: true })));
		render(DialCodesPage);
		await userEvent.click(await screen.findByRole('button', { name: '*43' }));
		const sheet = await screen.findByRole('dialog', { name: /Change dial code/ });
		const input = within(sheet).getByRole('textbox', { name: /Code/ });
		await userEvent.clear(input);
		await userEvent.type(input, '*44');
		await userEvent.click(within(sheet).getByRole('checkbox', { name: /On/ }));
		await userEvent.click(within(sheet).getByRole('button', { name: 'Save' }));
		await waitFor(() =>
			expect(server.posted('PATCH /api/feature-codes/4')).toEqual([{ code: '*44', enabled: true }])
		);
		await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
		expect(
			server.sent.filter((s) => s.method === 'GET' && s.url.startsWith('/api/feature-codes'))
		).toHaveLength(2);
	});

	test('refuses a malformed code without asking the server', async () => {
		serve();
		render(DialCodesPage);
		await userEvent.click(await screen.findByRole('button', { name: '*20' }));
		const sheet = await screen.findByRole('dialog', { name: /Change dial code/ });
		const input = within(sheet).getByRole('textbox', { name: /Code/ });
		await userEvent.clear(input);
		await userEvent.type(input, '20');
		await userEvent.click(within(sheet).getByRole('button', { name: 'Save' }));
		expect(
			await within(sheet).findByText('Start with * or # and add one to seven digits, * or #.')
		).toBeInTheDocument();
		expect(server.posted('PATCH /api/feature-codes/3')).toEqual([]);
	});

	test("shows the server's refusal, the one neopbx dial-codes set gets", async () => {
		serve();
		server.reply(
			'PATCH /api/feature-codes/3',
			fail(409, 'feature_code_taken', en.api_errors.feature_code_taken)
		);
		render(DialCodesPage);
		await userEvent.click(await screen.findByRole('button', { name: '*20' }));
		const sheet = await screen.findByRole('dialog', { name: /Change dial code/ });
		const input = within(sheet).getByRole('textbox', { name: /Code/ });
		await userEvent.clear(input);
		await userEvent.type(input, '*31');
		await userEvent.click(within(sheet).getByRole('button', { name: 'Save' }));
		expect(
			await within(sheet).findByText('Another feature already uses this dial code.')
		).toBeInTheDocument();
		expect(screen.getByRole('dialog')).toBeInTheDocument();
	});

	test('without server.config the codes are only shown', async () => {
		session.permissions = ['route.view'];
		serve();
		render(DialCodesPage);
		expect(await screen.findByText('*31')).toBeInTheDocument();
		expect(screen.queryByRole('button', { name: '*31' })).toBeNull();
	});

	test('the sheet says when a code starts like another one', async () => {
		serve([
			code('1', 'forward.all', '*21*'),
			code('2', 'forward.all_off', '#21'),
			code('3', 'pickup', '*20')
		]);
		render(DialCodesPage);
		await userEvent.click(await screen.findByRole('button', { name: '#21' }));
		const input = await screen.findByRole('textbox');
		const says = en.dialcodes.starts_alike.replace('{code}', '*21*');
		expect(screen.queryByText(says)).toBeNull();
		await userEvent.clear(input);
		await userEvent.type(input, '*21');
		expect(await screen.findByText(says)).toBeVisible();
		await userEvent.type(input, '*');
		expect(screen.queryByText(says)).toBeNull();
	});
});
