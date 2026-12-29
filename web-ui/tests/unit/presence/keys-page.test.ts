/** The keys of a phone while its person changes them too */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setCsrfToken } from '#lib/api/client.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import DeviceKeysPage from '#lib/presence/DeviceKeysPage.svelte';
import recorded from '../../fixtures/presence/device-keys.json';
import { fail, fakeServer, ok } from '../public/fake-server.ts';

vi.mock('$app/state', () => ({
	page: { params: { id: '4' }, url: new URL('http://localhost/admin/devices/4/keys') }
}));

const path = '/api/devices/4/keys';
const dial = (label: string, value: string, position: number) => ({
	position,
	kind: 'speed_dial',
	label,
	extension_id: null,
	number: '',
	name: '',
	value,
	line: 1
});
type Key = ReturnType<typeof dial>;
const list = (revision: string, ...keys: Key[]) =>
	ok({ ...recorded.data, revision, keys: keys.map((k, i) => ({ ...k, position: i + 1 })) });
const bank = dial('Bank', '0301', 1);
const taxi = dial('Taxi', '0302', 2);
const home = dial('Home', '0303', 3);
let server: ReturnType<typeof fakeServer>;

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Parameters<typeof setStrings>[2]);
	setCsrfToken('t0k');
	server = fakeServer();
});
afterEach(() => vi.unstubAllGlobals());

const saves = () =>
	server.sent
		.filter((s) => s.method === 'PUT')
		.map((s) => [s.ifMatch, (s.body!.keys as Key[]).map((k) => k.label)]);

async function relabel(position: number, label: string) {
	await fireEvent.click(await screen.findByRole('button', { name: `Actions for key ${position}` }));
	await fireEvent.click(await screen.findByRole('menuitem', { name: en.presence.edit_key }));
	const sheet = within(await screen.findByRole('dialog'));
	await fireEvent.input(sheet.getByRole('textbox', { name: /Label/ }), { target: { value: label } });
	return sheet;
}

test('a new label goes on the list as somebody else left it', async () => {
	server.reply(`GET ${path}`, list('a', bank, taxi), list('b', home, bank, taxi));
	server.reply(`PUT ${path}`, fail(412, 'changed_meanwhile'), list('c', home, bank, dial('Cab', '0302', 3)));
	render(DeviceKeysPage);
	const sheet = await relabel(2, 'Cab');
	await fireEvent.click(sheet.getByRole('button', { name: en.presence.save_key }));
	await waitFor(() =>
		expect(saves()).toEqual([
			['"a"', ['Bank', 'Cab']],
			['"b"', ['Home', 'Bank', 'Cab']]
		])
	);
	expect(await screen.findByText('Cab')).toBeInTheDocument();
});

test('a key both changed is replaced only with a second save', async () => {
	server.reply(`GET ${path}`, list('a', bank, taxi), list('b', bank, dial('Taxi Meyer', '0309', 2)));
	server.reply(`PUT ${path}`, fail(412, 'changed_meanwhile'), list('c', bank, dial('Cab', '0302', 2)));
	render(DeviceKeysPage);
	const sheet = await relabel(2, 'Cab');
	await fireEvent.click(sheet.getByRole('button', { name: en.presence.save_key }));
	expect(await sheet.findByText(en.errors.changed_meanwhile)).toBeInTheDocument();
	expect(sheet.getByRole('textbox', { name: /Label/ })).toHaveValue('Cab');
	expect(saves()).toHaveLength(1);
	await fireEvent.click(sheet.getByRole('button', { name: en.presence.save_key }));
	await waitFor(() => expect(saves()[1]).toEqual(['"b"', ['Bank', 'Cab']]));
});
