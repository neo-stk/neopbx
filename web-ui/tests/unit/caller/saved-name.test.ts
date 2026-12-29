/**
 * The name of a number after its contact was saved, changed or deleted. The
 * server says who a number belongs to only around a call, so the answer of
 * the save names it, and nothing is asked about an older call.
 */
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { ApiError } from '../../../src/lib/api/client.ts';
import * as calls from '../../../src/lib/api/calls.ts';
import * as phonebook from '../../../src/lib/api/phonebook.ts';
import { recent } from '../../../src/lib/caller/recent.svelte.ts';
import type { SoftphoneState } from '../../../src/lib/softphone/softphone.svelte.ts';
import { caller } from '../../../src/lib/webcaller/caller.svelte.ts';

const NUMBER = '+493023125329';
const entry = (over: Partial<phonebook.PhonebookEntry> = {}) =>
	({
		id: '7',
		scope: 'personal',
		display_name: 'Nordlicht Backhaus',
		company: 'Nordlicht Backhaus',
		numbers: [{ kind: 'work', number: NUMBER }],
		...over
	}) as phonebook.PhonebookEntry;
const found = (over: Partial<phonebook.PhonebookLookup>): phonebook.PhonebookLookup => ({
	number: NUMBER,
	source: '',
	name: '',
	company: '',
	kind: '',
	entry_id: null,
	extension_id: null,
	contact: null,
	...over
});

vi.mock('../../../src/lib/api/phonebook.ts', { spy: true });
vi.mock('../../../src/lib/api/calls.ts', { spy: true });
const lookup = vi.mocked(phonebook.lookupNumber);

beforeEach(() => {
	caller.names = {};
	lookup.mockRejectedValue(new ApiError('not found', 404, { code: 'call_not_found' }));
});
afterEach(() => {
	caller.phone = null;
	vi.clearAllMocks();
});

test('a saved contact names its number at once, however the call wrote it, and nothing is asked', () => {
	caller.names = { '03023125329': found({ number: '03023125329' }) };
	caller.contactSaved(entry());
	expect(caller.nameOf(NUMBER)).toBe('Nordlicht Backhaus');
	expect(caller.nameOf('03023125329')).toBe('Nordlicht Backhaus');
	caller.contactSaved(entry({ display_name: 'Backhaus Nord' }));
	expect(caller.nameOf(NUMBER)).toBe('Backhaus Nord');
	expect(lookup).not.toHaveBeenCalled();
});

test("the personal contact stays before the company's, and a colleague before both", () => {
	caller.contactSaved(entry());
	caller.contactSaved(entry({ id: '8', scope: 'company', display_name: 'Bakery' }));
	expect(caller.nameOf(NUMBER)).toBe('Nordlicht Backhaus');
	caller.names = { '202': found({ number: '202', source: 'extension', name: 'Lea Brandt' }) };
	caller.contactSaved(entry({ numbers: [{ kind: 'work', number: '202' }] }));
	expect(caller.nameOf('202')).toBe('Lea Brandt');
});

test('a number taken from the contact, or a deleted contact, loses the name; a running call asks again', () => {
	caller.contactSaved(entry());
	caller.contactSaved(entry({ numbers: [{ kind: 'work', number: '+493023125330' }] }));
	expect(caller.nameOf(NUMBER)).toBe('');
	expect(caller.nameOf('+493023125330')).toBe('Nordlicht Backhaus');
	expect(lookup).not.toHaveBeenCalled();
	caller.phone = {
		snapshot: { calls: [{ remote: { number: '+493023125330', name: '' } }] }
	} as unknown as SoftphoneState;
	caller.contactGone('7');
	expect(caller.nameOf('+493023125330')).toBe('');
	expect(lookup).toHaveBeenCalledExactlyOnceWith('+493023125330');
});

test('a slow lookup from before does not take the saved name away', async () => {
	let answer: (l: phonebook.PhonebookLookup) => void = () => undefined;
	lookup.mockReturnValueOnce(new Promise((resolve) => (answer = resolve)));
	const asked = caller.lookup(NUMBER);
	caller.contactSaved(entry());
	answer(found({}));
	await asked;
	expect(caller.nameOf(NUMBER)).toBe('Nordlicht Backhaus');
});

test('the lookup is asked only about calls of the extension one has now that ended within a day', async () => {
	const hours = (n: number) => new Date(Date.now() - n * 3_600_000).toISOString();
	const call = (ended: string | null, over = {}) => ({
		id: 'c',
		from_extension_id: '',
		from_number: NUMBER,
		from_name: '',
		to_extension_id: '4',
		started_at: hours(50),
		ended_at: ended,
		answered_at: null,
		talk_ms: 0,
		anonymous: false,
		...over
	});
	const list = vi.mocked(calls.listCalls);
	const asks = async (c: object) => {
		list.mockResolvedValue({ items: [c], total: 1 } as unknown as calls.CallPage);
		await recent.load('4');
		return recent.answersLookup(NUMBER);
	};
	expect(await asks(call(hours(23)))).toBe(true);
	expect(await asks(call(hours(24)))).toBe(false);
	expect(await asks(call(null))).toBe(false);
	expect(await asks(call(hours(1), { own_extension_id: '3' }))).toBe(false);
	expect(await asks(call(hours(1), { from_number: '+493023125331' }))).toBe(false);
});
