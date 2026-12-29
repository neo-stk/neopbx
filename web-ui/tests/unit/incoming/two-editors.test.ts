/** A number that two people edit: what the other one saved stays, and nobody's typing is lost */
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setCsrfToken } from '#lib/api/client.ts';
import type { DID, Trunk } from '#lib/api/trunks.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import DIDSheet from '../../../src/routes/(console)/admin/incoming-calls/DIDSheet.svelte';
import dids from '../../fixtures/calling/dids.json';
import trunks from '../../fixtures/calling/trunks.json';
import { fail, fakeServer, ok } from '../public/fake-server.ts';

const did = dids.data.items[0] as unknown as DID;
const path = `/api/dids/${did.id}`;
const changed = () => fail(412, 'changed_meanwhile');
let server: ReturnType<typeof fakeServer>;

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Parameters<typeof setStrings>[2]);
	setCsrfToken('t0k');
	server = fakeServer();
});
afterEach(() => vi.unstubAllGlobals());

const name = () => screen.getByRole('textbox', { name: new RegExp(`^${en.numbers.name}`) });
const save = () => fireEvent.click(screen.getByRole('button', { name: en.numbers.save }));
const patches = () => server.sent.filter((s) => s.method === 'PATCH');

function open() {
	const onsaved = vi.fn();
	render(DIDSheet, {
		did,
		trunks: trunks.data.items as unknown as Trunk[],
		departments: [],
		onclose: () => {},
		onsaved
	});
	return onsaved;
}

test('a new name goes on top of the destination somebody else saved', async () => {
	const fresh = { ...did, destination: { kind: 'queue', id: '9' }, updated_at: '2027-01-02T08:00:00.000Z' };
	server.reply(`PATCH ${path}`, changed(), ok({ ...fresh, name: 'Front desk' }));
	server.reply(`GET ${path}`, ok(fresh));
	const onsaved = open();
	await fireEvent.input(name(), { target: { value: 'Front desk' } });
	await save();
	await waitFor(() => expect(onsaved).toHaveBeenCalled());
	expect(patches().map((s) => [s.body, s.ifMatch])).toEqual([
		[{ name: 'Front desk' }, `"${did.updated_at}"`],
		[{ name: 'Front desk' }, `"${fresh.updated_at}"`]
	]);
});

test('a name both changed is asked about and replaces the other one only with a second save', async () => {
	const fresh = { ...did, name: 'Office', updated_at: '2027-01-02T08:00:00.000Z' };
	server.reply(`PATCH ${path}`, changed(), ok({ ...fresh, name: 'Front desk' }));
	server.reply(`GET ${path}`, ok(fresh));
	const onsaved = open();
	await fireEvent.input(name(), { target: { value: 'Front desk' } });
	await save();
	expect(await screen.findByText(en.errors.changed_meanwhile)).toBeInTheDocument();
	expect(name()).toHaveValue('Front desk');
	expect(patches()).toHaveLength(1);
	expect(onsaved).not.toHaveBeenCalled();

	await save();
	await waitFor(() => expect(onsaved).toHaveBeenCalled());
	expect(patches()[1]).toMatchObject({ body: { name: 'Front desk' }, ifMatch: `"${fresh.updated_at}"` });
});
