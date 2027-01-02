/** A line two people edit: the second server saved here leaves the main one somebody else corrected */
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setCsrfToken } from '#lib/api/client.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import { session } from '#lib/state/session.svelte.ts';
import ProviderPage from '../../../src/routes/(console)/admin/lines/providers/[id]/+page.svelte';
import recorded from '../../fixtures/calling/trunk.json';
import status from '../../fixtures/calling/trunk-status.json';
import { fail, fakeServer, ok } from '../public/fake-server.ts';

vi.mock('$app/state', () => ({
	page: { params: { id: '1' }, url: new URL('http://localhost/admin/lines/providers/1') }
}));
vi.mock('$app/navigation', () => ({ goto: vi.fn(), beforeNavigate: vi.fn(), afterNavigate: vi.fn() }));

const settings = { ...recorded.data.settings, mode: 'address', host: 'old.example.net' };
const line = { ...recorded.data, template_id: 'generic', transport: 'udp', settings };
const second = {
	host: 'backup.example.net',
	port: 0,
	outbound_proxy: '',
	outbound_proxy_port: 0,
	register: ''
};
let server: ReturnType<typeof fakeServer>;

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Parameters<typeof setStrings>[2]);
	setCsrfToken('t0k');
	session.isOwner = true;
	session.permissions = ['trunk.view', 'trunk.edit'];
	server = fakeServer();
});
afterEach(() => {
	vi.unstubAllGlobals();
	session.isOwner = false;
	session.permissions = [];
});

test('a new second server keeps the main server somebody else corrected', async () => {
	const theirs = {
		...line,
		settings: { ...settings, host: 'sip.example.net' },
		updated_at: '2027-01-02T08:00:00.000Z'
	};
	server.reply('GET /api/trunks/1', ok(line), ok(theirs));
	server.reply(
		'PATCH /api/trunks/1',
		fail(412, 'changed_meanwhile'),
		ok({ ...theirs, settings: { ...theirs.settings, second_server: second } })
	);
	render(ProviderPage);
	await fireEvent.input(await screen.findByLabelText(new RegExp(`^${en.lines.second_server}`)), {
		target: { value: second.host }
	});
	await fireEvent.click(await screen.findByRole('button', { name: en.lines.save }));
	const patches = () => server.sent.filter((s) => s.method === 'PATCH');
	await waitFor(() => expect(patches()).toHaveLength(2));
	const hosts = patches().map((s) => {
		const sent = s.body!.settings as { host: string; second_server: { host: string } };
		return [sent.host, sent.second_server.host, s.ifMatch];
	});
	expect(hosts).toEqual([
		['old.example.net', second.host, `"${line.updated_at}"`],
		['sip.example.net', second.host, `"${theirs.updated_at}"`]
	]);
	expect(await screen.findByDisplayValue('sip.example.net')).toBeInTheDocument();
});

test('a line whose provider asks for a From user says what to enter, and the page has the field', async () => {
	const byHand = {
		...line,
		settings: { ...settings, mode: 'register', from_user: '', caller_id_mode: 'from' }
	};
	server.reply('GET /api/trunks/1', ok(byHand));
	server.reply(
		'GET /api/trunks/1/status',
		ok({
			...status.data,
			from_user_hint: { provider: 'easybell', value: 'K12345678', caller_id_mode: 'pai', portal: true }
		})
	);
	server.reply('PATCH /api/trunks/1', ok(byHand));
	render(ProviderPage);
	const hint = await screen.findByText(/easybell asks for a From user/);
	expect(hint).toHaveTextContent('Enter K12345678 there.');
	expect(hint).toHaveTextContent(`“Caller ID in” to ${en.trunks.cid_pai}`);
	expect(hint).toHaveTextContent('customer portal');
	await fireEvent.input(screen.getByLabelText(new RegExp(`^${en.trunks.from_user}`)), {
		target: { value: 'K12345678' }
	});
	await fireEvent.change(screen.getByLabelText(en.trunks.caller_id_mode), { target: { value: 'pai' } });
	await fireEvent.click(await screen.findByRole('button', { name: en.lines.save }));
	const patches = () => server.sent.filter((s) => s.method === 'PATCH');
	await waitFor(() => expect(patches()).toHaveLength(1));
	expect(patches()[0]!.body!.settings).toMatchObject({ from_user: 'K12345678', caller_id_mode: 'pai' });
});
