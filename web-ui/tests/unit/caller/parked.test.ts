/**
 * Park and take back from the web caller (#932): the list is what the
 * server says one may take back, Take back rings one's own extension, and
 * Park says on which slot the call waits.
 */
import { beforeEach, describe, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';

const api = vi.hoisted(() => ({ listMyParked: vi.fn(), retrieveCall: vi.fn(), parkCall: vi.fn() }));
vi.mock('#lib/api/parking.ts', async (original) => ({ ...(await original<object>()), ...api }));

const callerMock = vi.hoisted(() => ({
	park: vi.fn(),
	nameOf: (_n: string, f: string) => f,
	ownCallOf: () => null,
	phone: null,
	profile: null
}));
vi.mock('#lib/webcaller/caller.svelte.ts', () => ({ caller: callerMock }));

const { Parked, changesParked, parked } = await import('../../../src/lib/caller/parked.svelte.ts');
const { ui } = await import('../../../src/lib/caller/ui.svelte.ts');

type Strings = Parameters<typeof setStrings>[2];

const party = (number: string, name: string) => ({ extension: '', name, number });
const waiting = {
	call_id: 'c7',
	slot_id: '1',
	slot_number: '701',
	slot_name: 'Front desk',
	party: party('+493023125417', 'Nordlicht Bäckerei'),
	parker: { ...party('', 'Lea Brandt'), extension: '202' },
	parked_at: '2026-12-16T10:00:00.000Z',
	returns_at: '2026-12-16T10:03:00.000Z'
};

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
	vi.resetAllMocks();
	api.listMyParked.mockResolvedValue([waiting]);
	api.retrieveCall.mockResolvedValue({ call_id: 'c7' });
	ui.notice = '';
});

describe('parked calls in the web caller', () => {
	test('the list is the server list; a failure shows none', async () => {
		const p = new Parked();
		await p.load();
		expect(p.items).toEqual([waiting]);
		expect(p.slotOf(waiting)).toBe('701 Front desk');
		api.listMyParked.mockRejectedValue(new Error('asterisk_off'));
		await p.load();
		expect(p.items).toEqual([]);
	});

	test('Take back rings one’s own extension with that call and reads the list again', async () => {
		const p = new Parked();
		await p.load();
		await p.take(waiting);
		expect(api.retrieveCall).toHaveBeenCalledWith('1', 'c7');
		expect(api.listMyParked).toHaveBeenCalledTimes(2);
		expect(p.taking).toBe('');
	});

	test('Park parks the call and says on which slot it waits', async () => {
		callerMock.park.mockResolvedValue({ ...waiting });
		const call = { id: 's1', remote: { number: '+493023125417', name: 'Nordlicht Bäckerei' } };
		await ui.park(call as never);
		expect(callerMock.park).toHaveBeenCalledWith(call);
		expect(parked.items).toEqual([waiting]);
		expect(ui.notice).toBe('Nordlicht Bäckerei parked on slot 701 Front desk.');
	});

	test('without the slot in the list the message names none (review of #932)', async () => {
		callerMock.park.mockResolvedValue({ ...waiting });
		api.listMyParked.mockResolvedValue([]);
		await ui.park({ id: 's1', remote: { number: '+493023125417', name: 'Nordlicht Bäckerei' } } as never);
		expect(ui.notice).toBe('Nordlicht Bäckerei is parked.');
	});

	test('the list reloads for slot changes and one’s own calls, not for colleagues’ calls', () => {
		const call = (from: string, to: string) => ({
			type: 'call.answered',
			call: { from: { extension_id: from }, to: { extension_id: to }, answered_by: null, parties: [] }
		});
		expect(changesParked({ type: 'parking.changed' }, '5')).toBe(true);
		expect(changesParked({ type: 'resync' }, '5')).toBe(true);
		expect(changesParked(call('5', '6'), '5')).toBe(true);
		expect(changesParked(call('6', '5'), '5')).toBe(true);
		// A manager sees the calls of the department: those of others go by
		expect(changesParked(call('6', '7'), '5')).toBe(false);
		expect(changesParked({ type: 'chat.message' }, '5')).toBe(false);
	});

	test('a refused park says why', async () => {
		callerMock.park.mockRejectedValue(new Error('nope'));
		await ui.park({ id: 's1', remote: { number: '201', name: '' } } as never);
		expect(ui.notice).toBe(en.supervisor.live_park_failed);
	});
});
