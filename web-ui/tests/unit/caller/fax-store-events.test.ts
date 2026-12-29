/**
 * The fax store and the events socket: the socket tells a fax's change to
 * its box's readers and to whoever manages the box (fax.edit, fax.view),
 * but the Fax tab lists only the boxes a person reads (mine=true). A fax
 * of a colleague's box is neither loaded nor told there.
 */
import { beforeEach, describe, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import { ApiError } from '#lib/api/client.ts';

const api = vi.hoisted(() => ({
	listBoxes: vi.fn(),
	everyBox: vi.fn(),
	listFaxes: vi.fn(),
	getFax: vi.fn(),
	getLimits: vi.fn(),
	retryFax: vi.fn(),
	deleteFax: vi.fn(),
	deleteFaxes: vi.fn(),
	forwardFax: vi.fn()
}));

vi.mock('#lib/api/fax.ts', async (original) => ({ ...(await original<object>()), ...api }));

const { FaxStore } = await import('../../../src/lib/fax/store.svelte.ts');

type Strings = Parameters<typeof setStrings>[2];

const box = (id: string) => ({ id, kind: 'shared', extension_id: null, name: `Box ${id}`, unread: 0 });
const page = <T>(items: T[]) => ({ items, total: items.length, limit: 100, offset: 0 });

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
	vi.resetAllMocks();
	api.listBoxes.mockResolvedValue(page([box('2')]));
	// Every box of a query is the pages of listBoxes, as the server answers them
	api.everyBox.mockImplementation(
		async (q: object) => (await api.listBoxes({ ...q, limit: 500, offset: 0 })).items
	);
	api.listFaxes.mockResolvedValue(page([]));
	api.getLimits.mockResolvedValue({ pdf: true });
	api.getFax.mockImplementation((id: string) =>
		Promise.resolve({ id, box_id: '9', direction: 'in', pages: 1 })
	);
});

describe('the first load', () => {
	test('says that it failed when the boxes cannot be read, and loads on another try', async () => {
		const store = new FaxStore({ mine: true });
		api.listBoxes.mockRejectedValue(new ApiError('Something went wrong.', 500));
		await store.load();
		expect([store.state, store.error]).toEqual(['error', 'Something went wrong.']);
		api.listBoxes.mockResolvedValue(page([box('2')]));
		await store.load();
		expect(store.state).toBe('ready');
	});
});

describe('a fax.changed message', () => {
	test('of a box outside the scope is not loaded or told, even when the server would answer it', async () => {
		const arrived = vi.fn();
		const store = new FaxStore({ mine: true, onArrived: arrived });
		await store.load();
		const before = api.listFaxes.mock.calls.length;
		// A colleague's personal box the person reaches only by fax.edit: getFax answers it
		await store.changed({ id: '77', box_id: '9', event: 'received', direction: 'in', status: 'received' });
		expect(arrived).not.toHaveBeenCalled();
		expect(api.getFax).not.toHaveBeenCalled();
		expect(api.listFaxes.mock.calls.length).toBe(before);
		// Its pages going over load nothing at all
		const boxesBefore = api.listBoxes.mock.calls.length;
		await store.changed({ id: '78', box_id: '9', event: 'progress', stage: 'receiving', page: 1 });
		expect(api.listBoxes.mock.calls.length).toBe(boxesBefore);
	});

	test("of the scope's own box is loaded and told", async () => {
		const arrived = vi.fn();
		const store = new FaxStore({ mine: true, onArrived: arrived });
		await store.load();
		api.getFax.mockImplementation((id: string) =>
			Promise.resolve({ id, box_id: '2', direction: 'in', pages: 1 })
		);
		await store.changed({ id: '80', box_id: '2', event: 'received', direction: 'in', status: 'received' });
		expect(arrived).toHaveBeenCalledWith(expect.objectContaining({ id: '80' }));
	});

	test('of a box the person was just given is loaded with the boxes', async () => {
		const arrived = vi.fn();
		const store = new FaxStore({ mine: true, onArrived: arrived });
		await store.load();
		api.listBoxes.mockResolvedValue(page([box('2'), box('5')]));
		api.getFax.mockImplementation((id: string) =>
			Promise.resolve({ id, box_id: '5', direction: 'in', pages: 1 })
		);
		await store.changed({ id: '81', box_id: '5', event: 'received', direction: 'in', status: 'received' });
		expect(arrived).toHaveBeenCalledWith(expect.objectContaining({ id: '81' }));
	});

	test("in the console (mine=false), of a colleague's box the person only manages is loaded and told", async () => {
		// The boxes in reach: the server answers a colleague's own box to whoever has fax.edit
		api.listBoxes.mockImplementation((q: { mine?: boolean }) =>
			Promise.resolve(page(q.mine ? [box('2')] : [box('2'), { ...box('9'), kind: 'user' }]))
		);
		const arrived = vi.fn();
		const store = new FaxStore({ mine: false, onArrived: arrived });
		await store.load();
		expect(api.listBoxes).toHaveBeenCalledWith(expect.objectContaining({ mine: undefined }));
		await store.changed({ id: '90', box_id: '9', event: 'received', direction: 'in', status: 'received' });
		expect(arrived).toHaveBeenCalledWith(expect.objectContaining({ id: '90', box_id: '9' }));
	});

	test('in the console, of a box past the first page of boxes is loaded and told', async () => {
		// A server with a box for each of 600 people: the box of the fax is on the second page
		const many = Array.from({ length: 600 }, (_, i) => ({ ...box(String(100 + i)), kind: 'user' }));
		api.everyBox.mockResolvedValue(many);
		const arrived = vi.fn();
		const store = new FaxStore({ mine: false, onArrived: arrived });
		await store.load();
		api.getFax.mockImplementation((id: string) =>
			Promise.resolve({ id, box_id: '650', direction: 'in', pages: 1 })
		);
		await store.changed({ id: '91', box_id: '650', event: 'received', direction: 'in', status: 'received' });
		expect(arrived).toHaveBeenCalledWith(expect.objectContaining({ id: '91' }));
	});
});

describe('an action the server refuses', () => {
	const allowed = (retry: boolean) => ({
		read: true,
		send: true,
		retry,
		cancel: retry,
		delete: true,
		unread: true,
		forward: true,
		print: false,
		edit: false
	});
	const failed = {
		id: '7',
		box_id: '2',
		direction: 'out',
		status: 'failed',
		error: 'busy',
		sent_by: '5',
		pages: 1
	};

	test("reads the boxes and the fax again, so it is offered no more, and keeps the server's sentence (#1545)", async () => {
		api.listBoxes.mockResolvedValue(page([{ ...box('2'), allowed: allowed(true) }]));
		api.listFaxes.mockResolvedValue(page([failed]));
		const store = new FaxStore({ mine: false });
		store.canSend = true;
		await store.load();
		const f = store.items[0]!;
		expect(store.allows(f, 'retry')).toBe(true);
		// Meanwhile an admin took fax.send away
		api.listBoxes.mockResolvedValue(page([{ ...box('2'), allowed: allowed(false) }]));
		api.getFax.mockResolvedValue({ ...failed, retryable: false });
		api.retryFax.mockRejectedValue(
			new ApiError('Your permission does not reach this record.', 403, { code: 'permission_denied' })
		);
		await expect(store.retry(f)).rejects.toThrow('Your permission does not reach this record.');
		expect(store.allows(store.items[0]!, 'retry')).toBe(false);
		expect(api.getFax).toHaveBeenCalledWith('7');
	});

	test("reads the boxes' allowed again after a refused forward, so Forward is offered no more", async () => {
		const received = {
			...failed,
			id: '8',
			direction: 'in',
			status: 'received',
			error: '',
			sent_by: null,
			has_document: true
		};
		api.listBoxes.mockResolvedValue(page([{ ...box('2'), allowed: allowed(true) }]));
		api.listFaxes.mockResolvedValue(page([received]));
		const store = new FaxStore({ mine: false });
		await store.load();
		expect(store.allows(store.items[0]!, 'forward')).toBe(true);
		// Meanwhile an admin took fax.send away
		api.listBoxes.mockResolvedValue(page([{ ...box('2'), allowed: { ...allowed(true), forward: false } }]));
		api.getFax.mockResolvedValue(received);
		api.forwardFax.mockRejectedValue(
			new ApiError('Your permission does not reach this record.', 403, { code: 'permission_denied' })
		);
		await expect(store.forwardByMail(store.items[0]!, ['a@example.com'])).rejects.toThrow(
			'Your permission does not reach this record.'
		);
		expect(store.allows(store.items[0]!, 'forward')).toBe(false);
	});

	test('drops a fax the server no longer has', async () => {
		api.listFaxes.mockResolvedValue(page([failed]));
		const store = new FaxStore({ mine: false });
		await store.load();
		store.open(store.items[0]!, false);
		api.deleteFax.mockRejectedValue(new ApiError('This fax does not exist.', 404, { code: 'fax_not_found' }));
		api.getFax.mockRejectedValue(new ApiError('This fax does not exist.', 404, { code: 'fax_not_found' }));
		await expect(store.remove(store.items[0]!)).rejects.toThrow('This fax does not exist.');
		expect(store.items).toEqual([]);
		expect(store.openId).toBe(null);
	});

	test('reads the list once, not each fax, after a refused bulk delete', async () => {
		const many = Array.from({ length: 40 }, (_, i) => ({ ...failed, id: String(100 + i) }));
		api.listFaxes.mockResolvedValue(page(many));
		const store = new FaxStore({ mine: false });
		await store.load();
		api.getFax.mockClear();
		const lists = api.listFaxes.mock.calls.length;
		// One of them went meanwhile: the server refuses the whole delete and has 39 left
		api.deleteFaxes.mockRejectedValue(
			new ApiError('This fax does not exist.', 404, { code: 'fax_not_found' })
		);
		api.listFaxes.mockResolvedValue(page(many.slice(1)));
		await expect(store.removeMany(many.map((f) => f.id))).rejects.toThrow('This fax does not exist.');
		expect(api.getFax).not.toHaveBeenCalled();
		expect(api.listFaxes.mock.calls.length).toBe(lists + 1);
		expect(store.items.map((f) => f.id)).toEqual(many.slice(1).map((f) => f.id));
	});

	test('leaves the page as it is for a refusal that is no news (a busy line)', async () => {
		api.listFaxes.mockResolvedValue(page([failed]));
		const store = new FaxStore({ mine: false });
		await store.load();
		const before = api.listBoxes.mock.calls.length;
		api.retryFax.mockRejectedValue(new ApiError('Try again in a moment.', 503, { code: 'fax_busy' }));
		await expect(store.retry(store.items[0]!)).rejects.toThrow('Try again in a moment.');
		expect(api.listBoxes.mock.calls.length).toBe(before);
	});
});

describe('printing a fax', () => {
	const allowed = (print: boolean) => ({
		read: true,
		send: true,
		retry: true,
		cancel: true,
		delete: true,
		unread: true,
		forward: true,
		print,
		edit: false
	});
	const fax = (state?: string) => ({
		id: '5',
		box_id: '2',
		direction: 'in',
		status: 'received',
		stage: 'done',
		pages: 1,
		has_document: true,
		print: state ? { state, reason: '', reason_text: '', printer_name: 'Office' } : null
	});

	test.each([
		[true, undefined, true],
		[true, 'unsure', true],
		[true, 'printed', true],
		[true, 'waiting', false],
		[true, 'printing', false],
		[false, undefined, false]
	])('box prints %s, last print %s: offered %s', async (print, state, want) => {
		api.listBoxes.mockResolvedValue(page([{ ...box('2'), allowed: allowed(print) }]));
		api.listFaxes.mockResolvedValue(page([fax(state)]));
		const store = new FaxStore({ mine: true });
		await store.load();
		expect(store.allows(store.items[0]!, 'print')).toBe(want);
	});

	// #3049: whoever reads the fax, where the box may use more than one printer
	test.each([
		[true, true, undefined, false, true],
		[true, true, 'printed', false, true],
		[true, true, 'waiting', false, true],
		[true, true, 'printing', false, false],
		[true, false, undefined, false, false],
		[false, true, undefined, false, false],
		// Its computer never came back: the server says so on the fax
		[true, true, 'printing', true, true]
	])(
		'box prints %s, picks a printer %s, last print %s, its computer gone %s: another printer %s',
		async (print, pick, state, gone, want) => {
			api.listBoxes.mockResolvedValue(
				page([{ ...box('2'), allowed: { ...allowed(print), pick_printer: pick } }])
			);
			const f = fax(state);
			api.listFaxes.mockResolvedValue(
				page([{ ...f, print: f.print && { ...f.print, ...(gone ? { elsewhere: true } : {}) } }])
			);
			const store = new FaxStore({ mine: true });
			await store.load();
			expect(store.allows(store.items[0]!, 'print_elsewhere')).toBe(want);
		}
	);
});
