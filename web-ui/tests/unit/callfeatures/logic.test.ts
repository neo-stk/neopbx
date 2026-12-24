// @vitest-environment node
/**
 * The logic of the parking, conference room and hot desking pages: the
 * PIN and code rules (the server's, said before a save), what the sheets
 * send, and how the lists put calls and people in order.
 */
import { describe, expect, test } from 'vitest';
import type { ConferenceRoom, Participant } from '../../../src/lib/api/conferences.ts';
import type { DeviceChoice, HotDeskDevice } from '../../../src/lib/api/hotdesk.ts';
import type { ParkSlot } from '../../../src/lib/api/parking.ts';
import {
	fromLocal,
	participantState,
	roomForm,
	roomInput,
	roomProblems,
	sortParticipants,
	toLocal
} from '../../../src/lib/callfeatures/conferences.ts';
import { loggedInText, logoutTimeValid, shareable } from '../../../src/lib/callfeatures/hotdesk.ts';
import {
	codesProblem,
	partyText,
	slotForm,
	slotInput,
	slotProblems,
	waitingCalls
} from '../../../src/lib/callfeatures/parking.ts';
import { codeValid, pinProblem } from '../../../src/lib/callfeatures/pins.ts';

const slot = (over: Partial<ParkSlot> = {}): ParkSlot => ({
	id: '1',
	department_id: '1',
	number: '700',
	name: 'Front desk',
	timeout_seconds: 120,
	capacity: 1,
	music_class: '',
	return_destination: null,
	calls: [],
	created_at: '2026-12-06T08:00:00.000Z',
	updated_at: '2026-12-06T08:00:00.000Z',
	...over
});

const party = (name: string, extension: string, number = '') => ({
	extension_id: extension ? 'x' : '',
	extension,
	name,
	number
});

describe('PINs and dial codes', () => {
	test('a PIN is 4 to 12 digits, not one digit repeated and not a run', () => {
		expect(pinProblem('4711')).toBeNull();
		expect(pinProblem('582946')).toBeNull();
		expect(pinProblem('123')).toBe('digits');
		expect(pinProblem('12a4')).toBe('digits');
		expect(pinProblem('1234567890123')).toBe('digits');
		expect(pinProblem('1111')).toBe('simple');
		expect(pinProblem('3456')).toBe('simple');
		expect(pinProblem('8901')).toBe('simple');
		expect(pinProblem('6543')).toBe('simple');
		expect(pinProblem('2109')).toBe('simple');
	});

	test('a dial code starts with * or # and has 1 to 7 more digits, * or #', () => {
		expect(codeValid('*77*')).toBe(true);
		expect(codeValid('')).toBe(true);
		expect(codeValid('77')).toBe(false);
		expect(codeValid('*')).toBe(false);
		expect(codeValid('*12345678')).toBe(false);
		expect(codeValid('*7a')).toBe(false);
	});

	test('the park and retrieve codes may not start each other', () => {
		expect(codesProblem('*00*', '*10*')).toBeNull();
		expect(codesProblem('*1', '*10*')).toBe('overlap');
		expect(codesProblem('*10*', '*1')).toBe('overlap');
		expect(codesProblem('00', '*10*')).toBe('park');
		expect(codesProblem('*00*', 'x')).toBe('retrieve');
		expect(codesProblem('', '*10*')).toBeNull();
	});
});

describe('the slot sheet', () => {
	test('a new slot sends everything, an edit only what changed', () => {
		const f = slotForm(null, '3');
		expect(f).toMatchObject({ department_id: '3', timeout_seconds: 180, capacity: 1, return_to: '' });
		f.number = ' 705 ';
		f.name = 'Spare';
		expect(slotInput(f, null)).toEqual({
			department_id: '3',
			number: '705',
			name: 'Spare',
			timeout_seconds: 180,
			capacity: 1,
			music_class: '',
			return_destination: null
		});
		const s = slot({ return_destination: { kind: 'extension', id: '9' } });
		const edit = slotForm(s, '1');
		expect(edit.return_to).toBe('9');
		expect(slotInput(edit, s)).toEqual({});
		edit.capacity = 3;
		edit.return_to = '';
		expect(slotInput(edit, s)).toEqual({ capacity: 3, return_destination: null });
	});

	test('the form says what is wrong before it sends', () => {
		const f = slotForm(null, '1');
		expect(Object.keys(slotProblems(f)).sort()).toEqual(['name', 'number']);
		Object.assign(f, {
			name: 'A',
			number: '0700',
			timeout_seconds: 5,
			capacity: 21,
			music_class: 'Has Space'
		});
		expect(slotProblems(f)).toEqual({
			number: 'number',
			timeout_seconds: 'timeout',
			capacity: 'capacity',
			music_class: 'music'
		});
		Object.assign(f, { number: '700', timeout_seconds: 10, capacity: 20, music_class: 'sales_music' });
		expect(slotProblems(f)).toEqual({});
	});

	test('the calls that wait come oldest first, with their slot', () => {
		const a = slot({
			id: '1',
			number: '700',
			calls: [
				{
					call_id: 'b',
					slot_id: '1',
					party: party('Ben', '301'),
					parker: party('Lea', '202'),
					parked_at: '2026-12-06T08:05:00.000Z',
					returns_at: '2026-12-06T08:07:00.000Z'
				}
			]
		});
		const b = slot({
			id: '2',
			number: '701',
			calls: [
				{
					call_id: 'a',
					slot_id: '2',
					party: party('', '', '+493023125992'),
					parker: party('Mira', '300'),
					parked_at: '2026-12-06T08:01:00.000Z',
					returns_at: '2026-12-06T08:04:00.000Z'
				}
			]
		});
		const w = waitingCalls([a, b]);
		expect(w.map((c) => [c.call_id, c.slot.number])).toEqual([
			['a', '701'],
			['b', '700']
		]);
		expect(partyText(w[0]!.party)).toBe('+493023125992');
		expect(partyText(w[1]!.party)).toBe('Ben (301)');
	});
});

describe('the room sheet', () => {
	it('sends who the room calls only while it opens at a set time, without the empty rows', () => {
		const f = roomForm(null, '1', 'UTC');
		Object.assign(f, { number: '800', name: 'Weekly call' });
		f.call_list = [
			{ extension_id: '7', number: '030 1', name: 'left over', role: 'moderator' },
			{ extension_id: '', number: ' +493023125990 ', name: ' Dana ', role: 'participant' },
			{ extension_id: '', number: ' ', name: 'nobody', role: 'participant' }
		];
		expect(roomInput(f, null, 'UTC').call_list).toBeUndefined();
		f.opens_at = '2027-01-11T09:00';
		expect(roomInput(f, null, 'UTC').call_list).toEqual([
			{ extension_id: '7', number: '', name: '', role: 'moderator' },
			{ extension_id: '', number: '+493023125990', name: 'Dana', role: 'participant' }
		]);
	});

	const room = (over: Partial<ConferenceRoom> = {}): ConferenceRoom => ({
		id: '4',
		department_id: '1',
		number: '800',
		name: 'Weekly team call',
		has_participant_pin: true,
		has_moderator_pin: false,
		max_participants: 50,
		wait_for_moderator: false,
		end_with_moderator: false,
		mute_on_join: false,
		announce: 'tones',
		music_when_alone: true,
		dtmf_passthrough: false,
		opens_at: '2026-12-08T09:00:00.000Z',
		closes_at: '2026-12-08T10:00:00.000Z',
		moderator_extension_ids: ['7'],
		call_list: [],
		call_out_extension_id: '',
		call_out_problem: '',
		participants: 0,
		locked: false,
		created_at: '2026-12-06T08:00:00.000Z',
		updated_at: '2026-12-06T08:00:00.000Z',
		...over
	});

	test('the opening times go between the local fields and RFC 3339 in the zone', () => {
		expect(toLocal('2026-12-08T09:00:00.000Z', 'Europe/Berlin')).toBe('2026-12-08T10:00');
		expect(fromLocal('2026-12-08T10:00', 'Europe/Berlin')).toBe('2026-12-08T09:00:00.000Z');
		expect(fromLocal('', 'Europe/Berlin')).toBe('');
		expect(toLocal(null)).toBe('');
	});

	test('an edit sends what changed, and a PIN only when typed or removed', () => {
		const r = room();
		const f = roomForm(r, '1', 'Europe/Berlin');
		expect(roomInput(f, r, 'Europe/Berlin')).toEqual({});
		f.name = 'Monday call';
		f.moderators = ['7', '8'];
		f.clear_participant_pin = true;
		expect(roomInput(f, r, 'Europe/Berlin')).toEqual({
			name: 'Monday call',
			moderator_extension_ids: ['7', '8'],
			participant_pin: ''
		});
		f.clear_participant_pin = false;
		f.moderator_pin = '582946';
		f.closes_at = '';
		expect(roomInput(f, r, 'Europe/Berlin')).toEqual({
			name: 'Monday call',
			moderator_extension_ids: ['7', '8'],
			moderator_pin: '582946',
			closes_at: ''
		});
	});

	test('a new room leaves out times it has not got', () => {
		const f = roomForm(null, '2');
		Object.assign(f, { number: '805', name: 'Review', participant_pin: '582946' });
		const body = roomInput(f, null);
		expect(body).toMatchObject({
			number: '805',
			name: 'Review',
			department_id: '2',
			participant_pin: '582946',
			announce: 'tones'
		});
		expect('opens_at' in body || 'closes_at' in body).toBe(false);
	});

	test('the form refuses what the server would', () => {
		const f = roomForm(null, '1', 'Europe/Berlin');
		Object.assign(f, {
			name: 'R',
			number: '805',
			participant_pin: '1234',
			moderator_pin: '12',
			max_participants: 1,
			opens_at: '2026-12-08T10:00',
			closes_at: '2026-12-08T09:00'
		});
		expect(roomProblems(f, 'Europe/Berlin')).toEqual({
			participant_pin: 'simple',
			moderator_pin: 'digits',
			max_participants: 'size',
			closes_at: 'schedule'
		});
		Object.assign(f, {
			participant_pin: '582946',
			moderator_pin: '582946',
			max_participants: 10,
			closes_at: ''
		});
		expect(roomProblems(f, 'Europe/Berlin')).toEqual({ moderator_pin: 'pins_equal' });
	});

	test('people show as speaking, muted or listening, moderators first', () => {
		const p = (
			role: 'participant' | 'moderator',
			joined: string,
			over: Partial<Participant> = {}
		): Participant => ({
			call_id: joined,
			name: joined,
			number: '',
			extension_id: '',
			extension: '',
			role,
			muted: false,
			talking: false,
			joined_at: joined,
			...over
		});
		expect(participantState(p('participant', 'a', { talking: true })).key).toBe('conferences.state_talking');
		expect(participantState(p('participant', 'a', { talking: true, muted: true })).key).toBe(
			'conferences.state_muted'
		);
		expect(participantState(p('participant', 'a')).key).toBe('conferences.state_listening');
		const list = sortParticipants([
			p('participant', '2026-1'),
			p('moderator', '2026-3'),
			p('participant', '2026-0')
		]);
		expect(list.map((x) => x.call_id)).toEqual(['2026-3', '2026-0', '2026-1']);
	});
});

describe('hot desking', () => {
	const desk = (over: Partial<HotDeskDevice> = {}): HotDeskDevice => ({
		device_id: '12',
		name: 'Desk by the window',
		home_extension_id: '9',
		home_extension: '290',
		department_id: '1',
		logout_time: '18:00',
		idle_calls: 'emergency',
		extension_id: null,
		extension: '',
		extension_name: '',
		logged_in_at: null,
		created_at: '2026-12-06T08:00:00.000Z',
		updated_at: '2026-12-06T08:00:00.000Z',
		...over
	});

	test('only desk phones, adapters and SIP devices that are not shared yet can be shared', () => {
		const devices: DeviceChoice[] = [
			{ id: '12', name: 'Desk by the window', kind: 'desk_phone', extension_id: '9' },
			{ id: '13', name: 'Web caller', kind: 'web', extension_id: '2' },
			{ id: '14', name: 'Door adapter', kind: 'adapter', extension_id: '9' },
			{ id: '15', name: 'App', kind: 'app', extension_id: '2' }
		];
		expect(shareable(devices, [desk()]).map((d) => d.id)).toEqual(['14']);
	});

	test('the logout time and who is logged in', () => {
		expect(logoutTimeValid('18:00')).toBe(true);
		expect(logoutTimeValid('')).toBe(true);
		expect(logoutTimeValid('24:00')).toBe(false);
		expect(logoutTimeValid('8:00')).toBe(false);
		expect(loggedInText(desk())).toBe('');
		expect(loggedInText(desk({ extension_id: '5', extension: '300', extension_name: 'Mira Novak' }))).toBe(
			'Mira Novak (300)'
		);
	});
});
