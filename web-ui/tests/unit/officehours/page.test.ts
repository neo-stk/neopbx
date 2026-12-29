/** The page of one schedule: what is typed there, while the schedule changes elsewhere */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setCsrfToken } from '#lib/api/client.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import { session } from '#lib/state/session.svelte.ts';
import HoursPage from '../../../src/routes/(console)/admin/incoming-calls/office-hours/[id]/+page.svelte';
import { fail, fakeServer, ok } from '../public/fake-server.ts';

vi.mock('$app/state', () => ({
	page: { params: { id: '4' }, url: new URL('http://localhost/admin/incoming-calls/office-hours/4') }
}));
vi.mock('$app/navigation', () => ({ goto: vi.fn(), beforeNavigate: vi.fn(), afterNavigate: vi.fn() }));

const later = '2027-01-02T08:00:00.000Z';
const day = (date: string, name: string) => ({ name, date, end_date: '', yearly: false, prompt: '' });
const hours = {
	id: '4',
	department_id: '1',
	name: 'Shop hours',
	time_zone: 'Europe/Berlin',
	department_hours: false,
	code: '',
	hours: [{ day: 'monday', start: '08:00', end: '17:00' }],
	breaks: [],
	holidays: [day('2027-05-14', 'Bridge day'), day('2027-07-01', 'Company outing')],
	holiday_sets: [],
	open_days: [],
	override: null as null | object,
	created_at: '2027-01-01T08:00:00.000Z',
	updated_at: '2027-01-01T08:00:00.000Z',
	used_by: [],
	state: {
		state: 'open',
		reason: 'hours',
		until: null as string | null,
		next: '',
		holiday: '',
		open_day: '',
		time_zone: 'Europe/Berlin'
	}
};
let server: ReturnType<typeof fakeServer>;

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Parameters<typeof setStrings>[2]);
	setCsrfToken('t0k');
	session.isOwner = true;
	session.permissions = ['officehours.view', 'officehours.edit', 'officehours.override'];
	server = fakeServer();
});
afterEach(() => {
	vi.useRealTimers();
	vi.unstubAllGlobals();
	session.isOwner = false;
	session.permissions = [];
});

const patches = () => server.sent.filter((s) => s.method === 'PATCH');
const save = async () => fireEvent.click(await screen.findByRole('button', { name: en.officehours.save }));
/** Takes a holiday off the list on the page, without saving */
async function removeDay(name: string) {
	const row = (await screen.findByText(name)).closest('li')!;
	await fireEvent.click(within(row).getByRole('button'));
}

test('removing a holiday keeps the public holidays somebody else ticked', async () => {
	const theirs = { ...hours, code: '12', holiday_sets: ['de'], updated_at: later };
	server.reply('GET /api/schedules/4', ok(hours), ok(theirs));
	server.reply(
		'PATCH /api/schedules/4',
		fail(412, 'changed_meanwhile'),
		ok({ ...theirs, holidays: [hours.holidays[1]] })
	);
	render(HoursPage);
	await removeDay('Bridge day');
	await save();
	await waitFor(() => expect(patches()).toHaveLength(2));
	const body = { holidays: [hours.holidays[1]] };
	expect(patches().map((s) => [s.body, s.ifMatch])).toEqual([
		[body, `"${hours.updated_at}"`],
		[body, `"${later}"`]
	]);
});

test('the list of holidays both changed is asked about', async () => {
	const theirs = {
		...hours,
		holidays: [...hours.holidays, day('2027-12-24', 'Christmas Eve')],
		updated_at: later
	};
	server.reply('GET /api/schedules/4', ok(hours), ok(theirs));
	server.reply('PATCH /api/schedules/4', fail(412, 'changed_meanwhile'));
	render(HoursPage);
	await removeDay('Bridge day');
	await save();
	expect(await screen.findByText(en.errors.changed_meanwhile)).toBeInTheDocument();
	expect(patches()).toHaveLength(1);
	expect(screen.queryByText('Bridge day')).toBeNull();
});

test('a new name or opening by hand keeps the days that are not saved yet', async () => {
	const renamed = { ...hours, name: 'Front desk', updated_at: later };
	const opened = {
		...renamed,
		override: { state: 'open', until: null, set_by: 'owner', set_at: later },
		state: { ...hours.state, reason: 'override' },
		updated_at: '2027-01-02T09:00:00.000Z'
	};
	server.reply('GET /api/schedules/4', ok(hours), ok(opened));
	server.reply('PATCH /api/schedules/4', ok(renamed), fail(412, 'changed_meanwhile'), ok(opened));
	server.reply('PUT /api/schedules/4/override', ok(opened));
	render(HoursPage);
	await removeDay('Bridge day');

	await fireEvent.click(screen.getByRole('button', { name: en.officehours.edit_settings }));
	const sheet = within(await screen.findByRole('dialog'));
	await fireEvent.input(sheet.getByRole('textbox', { name: new RegExp(`^${en.officehours.name}`) }), {
		target: { value: 'Front desk' }
	});
	await fireEvent.click(sheet.getByRole('button', { name: en.officehours.save }));
	expect(await screen.findByRole('heading', { name: 'Front desk' })).toBeInTheDocument();
	expect(screen.queryByText('Bridge day')).toBeNull();

	await fireEvent.click(screen.getByRole('button', { name: en.officehours.open_now }));
	const ask = within(await screen.findByRole('dialog'));
	await fireEvent.click(ask.getByRole('button', { name: en.officehours.open_now_title }));
	expect(await screen.findByRole('button', { name: en.officehours.resume })).toBeInTheDocument();
	expect(screen.queryByText('Bridge day')).toBeNull();

	await save();
	await waitFor(() => expect(patches()).toHaveLength(3));
	expect(patches()[0]!.body).toEqual({ name: 'Front desk' });
	expect(patches()[2]).toMatchObject({
		body: { holidays: [hours.holidays[1]] },
		ifMatch: `"${opened.updated_at}"`
	});
});

test('open turns to closed on the page when the time comes, and keeps the days typed there', async () => {
	vi.useFakeTimers({ shouldAdvanceTime: true });
	const byHand = { state: 'closed', until: later, set_by: 'owner', set_at: later };
	const closed = { ...hours, override: byHand, state: { ...hours.state, state: 'closed', reason: 'closed' } };
	server.reply('GET /api/schedules/4', ok(hours), ok(closed));
	render(HoursPage);
	const status = (key: 'status_open' | 'status_closed') => en.officehours[key].replace('{name}', hours.name);
	expect(await screen.findByText(status('status_open'))).toBeInTheDocument();
	await removeDay('Bridge day');
	await vi.advanceTimersByTimeAsync(30_000);
	expect(await screen.findByText(status('status_closed'))).toBeInTheDocument();
	expect(screen.queryByText('Bridge day')).toBeNull();
	// An opening by hand that has ended leaves nothing to resume
	expect(screen.queryByRole('button', { name: en.officehours.resume })).toBeNull();
});

test("the calendar starts with the year at the schedule's place, and an older answer never replaces a newer one", async () => {
	// Still 2026 in New York, where the browser is, and 2027 in Berlin
	vi.useFakeTimers({ shouldAdvanceTime: true, now: new Date('2026-12-31T23:30:00.000Z') });
	server.reply('GET /api/schedules/4', ok(hours));
	const answers: Record<string, (r: Response) => void> = {};
	const others = globalThis.fetch;
	vi.stubGlobal('fetch', (url: string, init?: RequestInit) => {
		const year = /\/holidays\?.*year=(\d+)/.exec(url)?.[1];
		return year ? new Promise<Response>((done) => (answers[year] = done)) : others(url, init);
	});
	const holidays = (name: string) =>
		new Response(
			JSON.stringify({
				success: true,
				data: { items: [{ date: '2027-01-01', name, set: '' }], total: 1, limit: 500, offset: 0 }
			}),
			{ headers: { 'Content-Type': 'application/json' } }
		);
	render(HoursPage);
	await waitFor(() => expect(Object.keys(answers)).toEqual(['2027']));

	const years = screen.getByRole('combobox', { name: en.officehours.year });
	await fireEvent.change(years, { target: { value: '2028' } });
	await fireEvent.change(years, { target: { value: '2029' } });
	await waitFor(() => expect(Object.keys(answers)).toEqual(['2027', '2028', '2029']));
	answers['2029']!(holidays('New Year 2029'));
	expect(await screen.findByText('New Year 2029')).toBeInTheDocument();
	answers['2028']!(holidays('New Year 2028'));
	answers['2027']!(holidays('New Year 2027'));
	await vi.advanceTimersByTimeAsync(50);
	expect(screen.getByText('New Year 2029')).toBeInTheDocument();
	expect(screen.queryByText('New Year 2028')).toBeNull();
});
