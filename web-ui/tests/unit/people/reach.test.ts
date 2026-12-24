// @vitest-environment node
/**
 * The People page without DOM (src/lib/people/reach.ts, add-person.ts):
 * the view in the address, the reach rule the server uses, the counts after
 * a change, how a console event changes a person, the state at the end of a
 * row, and the username the Add a person sheet suggests. The person comes
 * from the recorded fixture, so a change of the answer's shape breaks these
 * tests too.
 */

import fs from 'node:fs';
import path from 'node:path';
import * as v from 'valibot';
import { describe, expect, test } from 'vitest';
import { PersonPage, type Person } from '../../../src/lib/api/people.ts';
import { suggestUsername } from '../../../src/lib/people/add-person.ts';
import {
	applyEvent,
	applyListEvent,
	deviceWords,
	markOf,
	peopleViewFromParams,
	peopleViewSearch,
	personState,
	reachOf,
	recount
} from '../../../src/lib/people/reach.ts';

const page = v.parse(
	v.object({ data: PersonPage }),
	JSON.parse(fs.readFileSync(path.resolve(__dirname, '../../fixtures/accounts/people.json'), 'utf8'))
).data;
const ben: Person = page.items.find((p) => p.user.username === 'jonas')!;

/** Ben with his devices registered or not, as a connected engine reports them */
function withStates(...states: ('online' | 'offline')[]): Person {
	const devices = (ben.devices ?? []).map((d, i) => ({ ...d, state: states[i] ?? 'offline' }));
	return { ...ben, devices, reach: reachOf({ ...ben, devices }, 'connected') };
}

describe('the view in the address', () => {
	test('reads the filters and drops what does not read', () => {
		expect(
			peopleViewFromParams(new URLSearchParams('q=%20ben%20&department=3&reach=no_device&page=2'))
		).toEqual({
			q: 'ben',
			department: '3',
			reach: 'no_device',
			flag: '',
			sort: '',
			page: 2
		});
		expect(
			peopleViewFromParams(new URLSearchParams('department=x&reach=offline&flag=nonsense&page=-1'))
		).toEqual({
			q: '',
			department: '',
			reach: '',
			flag: '',
			sort: '',
			page: 1
		});
	});

	test('keeps a flag the Admin home links to', () => {
		for (const flag of [
			'email_unconfirmed',
			'email_duplicate',
			'directory_entry_gone',
			'directory_unchecked'
		] as const) {
			const view = peopleViewFromParams(new URLSearchParams(`flag=${flag}`));
			expect(view.flag).toBe(flag);
			expect(peopleViewSearch(view)).toBe(`?flag=${flag}`);
		}
	});

	test('writes only what is not the default, and reads back the same view', () => {
		const view = {
			q: '301',
			department: '',
			reach: 'unreachable' as const,
			flag: 'email_unconfirmed' as const,
			sort: '-last_sign_in' as const,
			page: 3
		};
		expect(peopleViewSearch(view)).toBe(
			'?q=301&reach=unreachable&flag=email_unconfirmed&sort=-last_sign_in&page=3'
		);
		expect(peopleViewFromParams(new URLSearchParams(peopleViewSearch(view)))).toEqual(view);
		expect(peopleViewSearch({ q: '', department: '', reach: '', flag: '', sort: '', page: 1 })).toBe('');
	});
});

describe('the reach', () => {
	test('a registered device that is on makes a person reachable', () => {
		expect(withStates('offline', 'online').reach).toBe('reachable');
		expect(withStates('offline', 'offline', 'offline').reach).toBe('unreachable');
	});

	test('a device that is off does not count, and no device that is on is no device', () => {
		const devices = (ben.devices ?? []).map(
			(d, i) => ({ ...d, enabled: i !== 0, state: i === 0 ? 'online' : 'offline' }) as const
		);
		expect(reachOf({ ...ben, devices }, 'connected')).toBe('unreachable');
		expect(reachOf({ ...ben, devices: devices.map((d) => ({ ...d, enabled: false })) }, 'connected')).toBe(
			'no_device'
		);
	});

	test('without the engine nobody is known, and what the caller may not see stays unknown', () => {
		expect(reachOf(withStates('online'), 'off')).toBe('unknown');
		expect(reachOf(withStates('online'), 'disconnected')).toBe('unknown');
		expect(reachOf({ ...ben, devices: null }, 'connected')).toBe('unknown');
		expect(reachOf({ ...ben, extension: null, reach: 'no_extension' }, 'connected')).toBe('no_extension');
	});

	test('a switched off extension and a disabled account win over the devices', () => {
		const x = withStates('online');
		expect(reachOf({ ...x, extension: { ...x.extension!, enabled: false } }, 'connected')).toBe(
			'extension_off'
		);
		expect(reachOf({ ...x, user: { ...x.user, status: 'disabled' } }, 'connected')).toBe('disabled');
	});

	test('the counts follow a change of one person', () => {
		const counts = { everyone: 3, reachable: 1, unreachable: 1, no_device: 1 };
		expect(recount(counts, 'reachable', 'unreachable')).toEqual({
			everyone: 3,
			reachable: 0,
			unreachable: 2,
			no_device: 1
		});
		expect(recount(counts, 'unknown', 'reachable')).toEqual({
			everyone: 3,
			reachable: 2,
			unreachable: 1,
			no_device: 1
		});
		expect(recount(counts, 'reachable', 'reachable')).toBe(counts);
	});
});

describe('console events', () => {
	const desk = withStates('offline', 'offline', 'offline');
	const deviceId = desk.devices![0]!.id;
	const extensionId = desk.extension!.id;

	test('a device that registers makes the person reachable, and dropping again unreachable', () => {
		const on = applyEvent(
			desk,
			{ type: 'device.registration', device: { id: deviceId, extension_id: extensionId, registered: true } },
			'connected'
		);
		expect(on?.reach).toBe('reachable');
		expect(on?.devices?.[0]?.state).toBe('online');
		const off = applyEvent(
			on!,
			{ type: 'device.registration', device: { id: deviceId, extension_id: extensionId, registered: false } },
			'connected'
		);
		expect(off?.reach).toBe('unreachable');
	});

	test('an event about another extension or nothing new changes nothing', () => {
		expect(
			applyEvent(
				desk,
				{ type: 'device.registration', device: { id: deviceId, extension_id: '999', registered: true } },
				'connected'
			)
		).toBeNull();
		expect(
			applyEvent(
				desk,
				{
					type: 'device.registration',
					device: { id: deviceId, extension_id: extensionId, registered: false }
				},
				'connected'
			)
		).toBeNull();
		expect(applyEvent(desk, { type: 'chat.message' }, 'connected')).toBeNull();
	});

	test('the line and the status of the extension follow their events', () => {
		const onCall = applyEvent(
			desk,
			{ type: 'extension.presence', extension: { id: extensionId, state: 'ringing' } },
			'connected'
		);
		expect(onCall?.presence?.line).toBe('ringing');
		const away = applyEvent(
			desk,
			{ type: 'extension.status', status: { extension_id: extensionId, status: 'away', message: 'Lunch' } },
			'connected'
		);
		expect(away?.presence).toMatchObject({ status: 'away', status_message: 'Lunch' });
	});
});

describe('the state at the end of a row', () => {
	test('a call wins, then a status other than available, then the reach', () => {
		const reachable = withStates('online');
		// The API's words and the event's
		for (const line of ['in_call', 'calling', 'on_hold', 'on_call'])
			expect(
				personState({ ...reachable, presence: { status: 'available', status_message: '', line } }).key
			).toBe('people.state_on_call');
		expect(
			personState({ ...reachable, presence: { status: 'away', status_message: '', line: 'idle' } }).key
		).toBe('forwarding.status_away');
		expect(
			personState({ ...reachable, presence: { status: 'available', status_message: '', line: 'idle' } })
		).toEqual({
			key: 'people.reach_reachable',
			tone: 'good'
		});
		expect(personState(withStates('offline'))).toEqual({ key: 'people.reach_unreachable', tone: 'warning' });
	});

	test('the devices are named once each, without the ones that are off', () => {
		expect(deviceWords(ben.devices!)).toEqual(['own_devices.kind_desk_phone', 'own_devices.kind_app']);
		expect(deviceWords(ben.devices!.map((d) => ({ ...d, enabled: false })))).toEqual([]);
	});
});

describe('the mark on the initials', () => {
	test('follows the call, the status and the reach, as the row says it', () => {
		const reachable = withStates('online');
		expect(
			markOf({ ...reachable, presence: { status: 'available', status_message: '', line: 'on_call' } })
		).toBe('live');
		expect(markOf({ ...reachable, presence: { status: 'away', status_message: '', line: 'idle' } })).toBe(
			'away'
		);
		expect(
			markOf({ ...reachable, presence: { status: 'available', status_message: '', line: 'idle' } })
		).toBe('good');
		expect(markOf(withStates('offline'))).toBe('warn');
		expect(markOf({ ...ben, reach: 'no_device' })).toBe('warn-ring');
		expect(markOf({ ...ben, reach: 'disabled' })).toBe('off');
	});
});

describe('the suggested username', () => {
	test('the part of the address before @, else first.last in plain letters', () => {
		expect(suggestUsername('hannah.richter@fernhill.example', 'Hannah', 'Richter')).toBe('hannah.richter');
		expect(suggestUsername('', 'Jürgen', 'Weiß')).toBe('jurgen.weiss');
		expect(suggestUsername('not an address', 'Lea', '')).toBe('lea');
		expect(suggestUsername('', '', '')).toBe('');
	});
});

describe('the counts of the list follow the events (#814)', () => {
	const desk = withStates('offline', 'offline', 'offline');
	const deviceId = desk.devices![0]!.id;
	const extensionId = desk.extension!.id;
	const registers = (ext: string) => ({
		type: 'device.registration',
		device: { id: deviceId, extension_id: ext, registered: true }
	});
	const alone = { everyone: 1, reachable: 0, unreachable: 1, no_device: 0 };

	test('a page that holds everyone the counts count follows a registration on its own', () => {
		const u = applyListEvent([desk], alone, registers(extensionId), 'connected', '');
		expect(u.changed).toBe(true);
		expect(u.rows[0]?.reach).toBe('reachable');
		expect(u.counts).toEqual({ everyone: 1, reachable: 1, unreachable: 0, no_device: 0 });
		expect(u.reload).toBe(false);
	});

	test('a registration of someone not on the page asks the server again when the counts hold more people', () => {
		const more = { everyone: 60, reachable: 20, unreachable: 30, no_device: 10 };
		const u = applyListEvent([desk], more, registers('999'), 'connected', '');
		expect(u.changed).toBe(false);
		expect(u.counts).toBe(more);
		expect(u.reload).toBe(true);
		// On page 1 of everyone, nobody else is counted: nothing to ask
		expect(applyListEvent([desk], alone, registers('999'), 'connected', '').reload).toBe(false);
	});

	test('under a reach filter every registration asks again: the counts hold people the filter hides', () => {
		const filtered = { everyone: 1, reachable: 0, unreachable: 1, no_device: 0 };
		const u = applyListEvent([desk], filtered, registers(extensionId), 'connected', 'unreachable');
		expect(u.rows[0]?.reach).toBe('reachable');
		expect(u.reload).toBe(true);
		expect(applyListEvent([desk], filtered, registers('999'), 'connected', 'unreachable').reload).toBe(true);
	});

	test('a line or a status changes no reach and asks nothing', () => {
		const more = { everyone: 60, reachable: 20, unreachable: 30, no_device: 10 };
		const u = applyListEvent(
			[desk],
			more,
			{ type: 'extension.presence', extension: { id: '999', state: 'ringing' } },
			'connected',
			''
		);
		expect(u.reload).toBe(false);
		expect(u.changed).toBe(false);
	});
});
