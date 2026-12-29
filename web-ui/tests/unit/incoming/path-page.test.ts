/** The call path of a number while somebody else changes the number too */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setCsrfToken } from '#lib/api/client.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import { session } from '#lib/state/session.svelte.ts';
import NumberPage from '../../../src/routes/(console)/admin/incoming-calls/numbers/[id]/+page.svelte';
import dids from '../../fixtures/calling/dids.json';
import trunks from '../../fixtures/calling/trunks.json';
import { fail, fakeServer, ok } from '../public/fake-server.ts';

vi.mock('$app/state', () => ({
	page: { params: { id: '1' }, url: new URL('http://localhost/admin/incoming-calls/numbers/1') }
}));
vi.mock('$app/navigation', () => ({ goto: vi.fn(), beforeNavigate: vi.fn(), afterNavigate: vi.fn() }));

const did = { ...dids.data.items[0]!, destination: null };
const later = '2027-01-02T08:00:00.000Z';
const incoming = {
	did_id: did.id,
	number: did.number,
	name: did.name,
	department_id: did.department_id,
	trunk_id: did.trunk_id,
	schedule: null,
	open: [],
	closed: null,
	break: null,
	holiday: null,
	caller_rules: 0,
	fax_detect: false
};
const hours = {
	id: '4',
	department_id: did.department_id,
	name: 'Shop hours',
	time_zone: 'Europe/Berlin',
	department_hours: false,
	code: '',
	hours: [],
	breaks: [],
	holidays: [],
	holiday_sets: [],
	open_days: [],
	override: null,
	created_at: later,
	updated_at: later,
	state: {
		state: 'open',
		reason: 'hours',
		until: null,
		holiday: '',
		open_day: '',
		next: '',
		time_zone: 'Europe/Berlin'
	}
};
const list = (items: unknown[]) => ok({ items, total: items.length, limit: 500, offset: 0 });
let server: ReturnType<typeof fakeServer>;

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Parameters<typeof setStrings>[2]);
	setCsrfToken('t0k');
	session.isOwner = true;
	session.permissions = ['number.view', 'number.edit', 'officehours.view', 'trunk.view'];
	server = fakeServer();
	server.reply('GET /api/dids/1', ok(did));
	server.reply('GET /api/incoming-paths/1', ok(incoming), ok(incoming), ok(incoming));
	server.reply('GET /api/schedules', list([hours]));
	server.reply('GET /api/trunks', ok(trunks.data));
});
afterEach(() => {
	vi.unstubAllGlobals();
	session.isOwner = false;
	session.permissions = [];
});

const schedule = () => screen.getByRole('combobox', { name: en.incoming.step1_schedule });
const patches = () => server.sent.filter((s) => s.method === 'PATCH');

test('office hours picked here go on top of a destination somebody else saved', async () => {
	const theirs = { ...did, destination: { kind: 'queue', id: '9' }, updated_at: later };
	server.reply('PATCH /api/dids/1', fail(412, 'changed_meanwhile'), ok({ ...theirs, schedule_id: '4' }));
	server.reply('GET /api/dids/1', ok(theirs), ok({ ...theirs, schedule_id: '4' }));
	render(NumberPage);
	await screen.findByRole('option', { name: 'Shop hours' });
	await fireEvent.change(schedule(), { target: { value: '4' } });
	await fireEvent.click(await screen.findByRole('button', { name: en.incoming.save }));
	await waitFor(() => expect(patches()).toHaveLength(2));
	expect(patches().map((s) => [s.body, s.ifMatch])).toEqual([
		[{ schedule_id: '4' }, `"${did.updated_at}"`],
		[{ schedule_id: '4' }, `"${later}"`]
	]);
});

test('saving the number settings keeps what is picked here and not saved', async () => {
	server.reply('PATCH /api/dids/1', ok({ ...did, name: 'Front desk', updated_at: later }));
	server.reply('GET /api/dids/1', ok({ ...did, name: 'Front desk', updated_at: later }));
	render(NumberPage);
	await screen.findByRole('option', { name: 'Shop hours' });
	await fireEvent.change(schedule(), { target: { value: '4' } });
	await fireEvent.click(screen.getByRole('button', { name: en.incoming.number_settings }));
	const sheet = within(await screen.findByRole('dialog'));
	await fireEvent.input(sheet.getByRole('textbox', { name: new RegExp(`^${en.numbers.name}`) }), {
		target: { value: 'Front desk' }
	});
	await fireEvent.click(sheet.getByRole('button', { name: en.numbers.save }));
	expect(await screen.findByText('Front desk')).toBeInTheDocument();
	expect(schedule()).toHaveValue('4');
	expect(patches().map((s) => s.body)).toEqual([{ name: 'Front desk' }]);
});
