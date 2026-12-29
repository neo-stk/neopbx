/** The person page when it loads itself again while somebody types on it */
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setCsrfToken } from '#lib/api/client.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import { session } from '#lib/state/session.svelte.ts';
import PersonPage from '../../../src/routes/(console)/admin/people/users/[id]/+page.svelte';
import recorded from '../../fixtures/accounts/person.json';
import { fail, fakeServer, ok } from '../public/fake-server.ts';

vi.mock('$app/state', () => ({
	page: { params: { id: '2' }, url: new URL('http://localhost/admin/people/users/2') }
}));
vi.mock('$app/navigation', () => ({ goto: vi.fn(), beforeNavigate: vi.fn(), afterNavigate: vi.fn() }));
const events = vi.hoisted(() => new Set<(e: { type: string }) => void>());
vi.mock('#lib/shell/live-events.svelte.ts', () => ({
	onConsoleEvents: (fn: (e: { type: string }) => void) => {
		events.add(fn);
		return () => events.delete(fn);
	}
}));

const later = '2027-01-02T08:00:00.000Z';
const { user } = recorded.data;
const person = (over: Partial<typeof user>) => ok({ ...recorded.data, user: { ...user, ...over } });
let server: ReturnType<typeof fakeServer>;

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Parameters<typeof setStrings>[2]);
	setCsrfToken('t0k');
	session.isOwner = true;
	session.permissions = ['account.view', 'account.edit'];
	server = fakeServer();
	server.reply('GET /api/people/2', person({}));
});
afterEach(() => {
	vi.unstubAllGlobals();
	session.isOwner = false;
	session.permissions = [];
	events.clear();
});

const field = (key: 'last_name' | 'email') =>
	screen.getByRole('textbox', { name: new RegExp(`^${en.users[key]}`) });
const patches = () => server.sent.filter((s) => s.method === 'PATCH');
async function resync() {
	const before = server.posted('GET /api/people/2').length;
	for (const fn of events) fn({ type: 'resync' });
	await waitFor(() => expect(server.posted('GET /api/people/2').length).toBeGreaterThan(before));
}
async function save() {
	const button = screen
		.getAllByRole('button', { name: en.users.save })
		.find((b) => !b.hasAttribute('disabled'))!;
	await fireEvent.click(button);
}

test('a name somebody else saved too is not replaced unseen after the page loads again', async () => {
	server.reply(
		'GET /api/people/2',
		person({ last_name: 'Meyer', email: 'new@fernhill.example', updated_at: later }),
		person({ last_name: 'Meyer', email: 'new@fernhill.example', updated_at: later })
	);
	server.reply('PATCH /api/users/2', fail(412, 'changed_meanwhile'));
	render(PersonPage);
	await screen.findByDisplayValue(user.last_name);
	await fireEvent.input(field('last_name'), { target: { value: 'Hoffmann' } });
	await resync();
	await waitFor(() => expect(field('email')).toHaveValue('new@fernhill.example'));
	expect(field('last_name')).toHaveValue('Hoffmann');

	await save();
	await waitFor(() => expect(patches()).toHaveLength(1));
	expect(patches()[0]).toMatchObject({ body: { last_name: 'Hoffmann' }, ifMatch: `"${user.updated_at}"` });
	const said = en.people.changed_meanwhile.replace('{fields}', en.users.last_name);
	expect(await screen.findByText(said)).toBeInTheDocument();
});

test('a field only this page changed is saved on what the page loaded again', async () => {
	server.reply('GET /api/people/2', person({ email: 'new@fernhill.example', updated_at: later }));
	server.reply('PATCH /api/users/2', ok({ ...user, last_name: 'Hoffmann', updated_at: later }));
	render(PersonPage);
	await screen.findByDisplayValue(user.last_name);
	await fireEvent.input(field('last_name'), { target: { value: 'Hoffmann' } });
	await resync();
	await waitFor(() => expect(field('email')).toHaveValue('new@fernhill.example'));
	await save();
	await waitFor(() => expect(patches()).toHaveLength(1));
	expect(patches()[0]).toMatchObject({ body: { last_name: 'Hoffmann' }, ifMatch: `"${later}"` });
});
