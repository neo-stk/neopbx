/**
 * The caller's pure parts: how numbers are written, the typed number's
 * size steps, the keyboard map, what the field finds and what Enter does,
 * call quality, initials and presence marks, the place of each address, the
 * layouts by width, calls in a row as one, and the call views.
 */
import { ltr } from '../../../src/lib/i18n/phone.ts';
import { beforeEach, describe, expect, test } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import type { ChatConversation } from '../../../src/lib/api/chat.ts';
import type { PhonebookEntry } from '../../../src/lib/api/phonebook.ts';
import type { PresenceEntry } from '../../../src/lib/api/presence.ts';
import { pickStep, stepByLength } from '../../../src/lib/caller/fit.ts';
import { HANGUP_CONFIRM_MS, keyAction, type KeyState } from '../../../src/lib/caller/keyboard.ts';
import { enterDoes, findHits, namedNumber, placeOfHit, t9, type Hit } from '../../../src/lib/caller/find.ts';
import { miniKind } from '../../../src/lib/caller/mini.ts';
import { initials, presenceOf, statusMark } from '../../../src/lib/caller/people.ts';
import { qualityLevel, weakReason } from '../../../src/lib/caller/quality.ts';
import { callParty, groupCalls, groupParty } from '../../../src/lib/caller/party.ts';
import { placeOf } from '../../../src/lib/caller/places.ts';
import { layoutFor } from '../../../src/lib/caller/viewport.svelte.ts';
import {
	callView,
	conferenceName,
	MOVE_MOBILE_ID,
	moveAway,
	moveDevices,
	moveStatus,
	ringingView,
	withFarParty,
	type ViewContext
} from '../../../src/lib/caller/views.ts';
import { dayWord } from '../../../src/lib/caller/when.ts';
import type { OwnCall } from '../../../src/lib/api/owndevices.ts';
import { formatClock, formatPhone } from '#lib/i18n/format.ts';
import { formatPrefs } from '#lib/i18n/prefs.svelte.ts';
import { t } from '#lib/i18n/i18n.svelte.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import type { CallMove, OwnDevice } from '../../../src/lib/api/owndevices.ts';
import type { CallSnapshot, Quality } from '../../../src/lib/softphone/types.ts';
import {
	callerChatPreview,
	callerChatTitle,
	formatIfPhone,
	prefillContact,
	samePhoneNumber
} from '../../../src/lib/caller/chat-peer.ts';
import type { HistoryRow } from '../../../src/lib/webcaller/history.ts';

type Strings = Parameters<typeof setStrings>[2];

beforeEach(() => setStrings('en', 'ltr', en as unknown as Strings));

function colleague(over: Partial<PresenceEntry>): PresenceEntry {
	return {
		extension_id: '1',
		number: '201',
		name: 'Jonas Weber',
		department_id: '1',
		numbers: [],
		status: 'available',
		status_message: '',
		line: 'idle',
		ringing: false,
		devices_online: 1,
		changed_at: '2026-12-07T09:00:00.000Z',
		...over
	} as PresenceEntry;
}

function entry(over: Partial<PhonebookEntry>): PhonebookEntry {
	return {
		id: '9',
		scope: 'company',
		first_name: '',
		last_name: '',
		display_name: 'Praxis Dr. Albrecht',
		company: '',
		email: '',
		numbers: [{ kind: 'work', number: '+493023125234' }],
		...over
	} as unknown as PhonebookEntry;
}

describe('phone numbers', () => {
	test('are written with one space between groups, German numbers with their area code', () => {
		expect(formatPhone('+493023125417')).toBe('+49 30 23125 417');
		expect(formatPhone('03023125417')).toBe('030 23125 417');
		expect(formatPhone('030 23125 234')).toBe('030 23125 234');
		expect(formatPhone('0049 30 23125417')).toBe('+49 30 23125 417');
		expect(formatPhone('+49 (0)30 23125 417')).toBe('+49 30 23125 417');
		expect(formatPhone('051210123456')).toBe('05121 0123 456');
		expect(formatPhone('+491713920045')).toBe('+49 171 3920 045');
	});

	test('extensions, short numbers and codes stay plain; other countries get groups of three', () => {
		expect(formatPhone('202')).toBe('202');
		expect(formatPhone('*20*202')).toBe('*20*202');
		expect(formatPhone('Lea')).toBe('Lea');
		expect(formatPhone('+33639981234')).toBe('+33 639 981 234');
		expect(formatPhone('+12025550123')).toBe('+1 202 555 0123');
	});

	test('lengths and timers have two-digit minutes in the caller', () => {
		expect(formatClock(198, { pad: true })).toBe('03:18');
		expect(formatClock(198)).toBe('3:18');
		expect(formatClock(3723, { pad: true })).toBe('1:02:03');
	});
});

describe('the typed number', () => {
	test('steps down from 44 to 32 to 24 px, the first step that fits wins', () => {
		const width = { 6: 400, 5: 290, 4: 220 } as const;
		expect(pickStep((s) => width[s], 420)).toBe(6);
		expect(pickStep((s) => width[s], 300)).toBe(5);
		expect(pickStep((s) => width[s], 230)).toBe(4);
		// Nothing fits: the smallest step, never a wrap
		expect(pickStep((s) => width[s], 100)).toBe(4);
	});

	test('without layout it steps by length', () => {
		expect(stepByLength('030 23125')).toBe(6);
		expect(stepByLength('030 23125 417')).toBe(5);
		expect(stepByLength('+49 30 23125 417 99')).toBe(4);
	});
});

describe('the keyboard map', () => {
	const idle: KeyState = {
		desktop: true,
		layer: false,
		typing: false,
		onButton: false,
		ringing: false,
		inCall: false,
		dialing: true,
		hasNumber: false,
		escapeAt: 0,
		now: 10_000
	};
	const key = (k: string, s: Partial<KeyState> = {}, mods: Partial<{ ctrl: boolean; meta: boolean }> = {}) =>
		keyAction({ key: k, ctrl: !!mods.ctrl, meta: !!mods.meta, alt: false }, { ...idle, ...s });

	test('digits dial, Backspace deletes, Enter does what it does in the field once something is typed', () => {
		expect(key('5')).toEqual({ do: 'digit', key: '5' });
		expect(key('#')).toEqual({ do: 'digit', key: '#' });
		expect(key('Backspace')).toEqual({ do: 'erase' });
		expect(key('Enter')).toEqual({ do: 'none' });
		expect(key('Enter', { hasNumber: true })).toEqual({ do: 'enter' });
		expect(key('Enter', { hasNumber: true, onButton: true })).toEqual({ do: 'none' });
		expect(key(' ', { hasNumber: true })).toEqual({ do: 'letter', key: ' ' });
		expect(key(' ', { hasNumber: true, onButton: true })).toEqual({ do: 'none' });
	});

	test('letters search on the desktop only; nothing reaches the pad while a field has the focus', () => {
		expect(key('l')).toEqual({ do: 'letter', key: 'l' });
		expect(key('l', { desktop: false })).toEqual({ do: 'none' });
		expect(key('5', { typing: true })).toEqual({ do: 'none' });
		expect(key('5', { dialing: false })).toEqual({ do: 'none' });
	});

	test('Ctrl+K and Cmd+K open the search on the desktop', () => {
		expect(key('k', {}, { ctrl: true })).toEqual({ do: 'search' });
		expect(key('K', {}, { meta: true })).toEqual({ do: 'search' });
		expect(key('k', { desktop: false }, { ctrl: true })).toEqual({ do: 'none' });
	});

	test('in a call M mutes, H holds and digits send tones on the desktop', () => {
		const call = { inCall: true };
		expect(key('m', call)).toEqual({ do: 'mute' });
		expect(key('H', call)).toEqual({ do: 'hold' });
		expect(key('3', call)).toEqual({ do: 'tone', key: '3' });
		expect(key('3', { ...call, desktop: false })).toEqual({ do: 'none' });
		// A fax call: no key mutes, holds or sends a tone into it; Escape twice still hangs up
		const fax = { inCall: true, fax: true };
		expect(key('m', fax)).toEqual({ do: 'none' });
		expect(key('h', fax)).toEqual({ do: 'none' });
		expect(key('3', fax)).toEqual({ do: 'none' });
		expect(key('Escape', { ...fax, escapeAt: 9_000 })).toEqual({ do: 'hangup' });
	});

	test('Escape declines a ringing call, and hangs up only when pressed twice within two seconds', () => {
		expect(key('Escape', { ringing: true })).toEqual({ do: 'decline' });
		expect(key('Escape', { inCall: true })).toEqual({ do: 'arm_hangup' });
		expect(key('Escape', { inCall: true, escapeAt: 9_000 })).toEqual({ do: 'hangup' });
		expect(key('Escape', { inCall: true, escapeAt: 10_000 - HANGUP_CONFIRM_MS - 1 })).toEqual({
			do: 'arm_hangup'
		});
		expect(key('Escape', { inCall: true, typing: true })).toEqual({ do: 'none' });
		expect(key('Escape', { ringing: true, typing: true })).toEqual({ do: 'none' });
		expect(key('Escape')).toEqual({ do: 'none' });
	});

	test('Enter answers a ringing call; an open sheet takes every key itself', () => {
		expect(key('Enter', { ringing: true })).toEqual({ do: 'answer' });
		expect(key('Enter', { ringing: true, onButton: true })).toEqual({ do: 'none' });
		expect(key('Escape', { layer: true, inCall: true })).toEqual({ do: 'none' });
		expect(key('m', { layer: true, inCall: true })).toEqual({ do: 'none' });
	});

	test('the Escape that closed a sheet neither declines the call that rings nor counts for hanging up', () => {
		const e = { key: 'Escape', ctrl: false, meta: false, alt: false, handled: true };
		expect(keyAction(e, { ...idle, ringing: true })).toEqual({ do: 'none' });
		expect(keyAction(e, { ...idle, inCall: true, escapeAt: 9_000 })).toEqual({ do: 'none' });
	});
});

describe('what the field finds', () => {
	const colleagues = [
		colleague({ extension_id: '1', name: 'Jonas Weber', number: '201' }),
		colleague({
			extension_id: '2',
			name: 'Lea Brandt',
			number: '202',
			numbers: [{ kind: 'mobile', number: '+491713920055' }]
		}),
		colleague({ extension_id: '3', name: 'Lukas Meyer', number: '203' })
	];
	const sources = { colleagues, favourites: [colleagues[1]!], entries: [entry({})], recents: [] };
	const names = (q: string, over = {}) => findHits(q, { ...sources, ...over }).map((h) => h.name);

	test('spells names on the keys', () => {
		expect(t9('Lea')).toBe('532');
		expect(t9('Müller')).toBe('685537');
		expect(names('532')).toEqual(['Lea Brandt']);
	});

	test('an exact extension comes first, then extensions that start with the digits', () => {
		expect(names('20')).toHaveLength(3);
		expect(names('202')[0]).toBe('Lea Brandt');
	});

	test('finds outside numbers whichever way they are written, a colleague by their mobile, and names by letters', () => {
		expect(names('030231252')[0]).toBe('Praxis Dr. Albrecht');
		expect(names('0171 392')).toEqual(['Lea Brandt']);
		expect(findHits('praxis', sources)[0]?.number).toBe('+493023125234');
		expect(names('weber')[0]).toBe('Jonas Weber');
		expect(names('zzz')).toEqual([]);
	});

	test('a contact is one hit, with the number that was typed, else the one a call dials first', () => {
		const entries = [
			entry({
				numbers: [
					{ kind: 'fax', number: '+493023125999' },
					{ kind: 'mobile', number: '+493023125701' },
					{ kind: 'work', number: '+493023125234' }
				]
			})
		];
		expect(findHits('praxis', { ...sources, entries }).map((h) => h.number)).toEqual(['+493023125234']);
		expect(findHits('0302312570', { ...sources, entries }).map((h) => h.number)).toEqual(['+493023125701']);
		// One with nothing to call still opens
		const mute = [entry({ numbers: [] })];
		expect(findHits('praxis', { ...sources, entries: mute })[0]).toMatchObject({
			number: '',
			name: 'Praxis Dr. Albrecht'
		});
	});

	test('a recent call lifts a hit, a number counts once, and one nobody has named is found by its digits', () => {
		const recents = [
			{ name: 'Lukas Meyer', number: '203' },
			{ name: '', number: '+493023125929' }
		];
		expect(names('20', { recents })[0]).toBe('Lukas Meyer');
		expect(names('20', { recents }).filter((n) => n === 'Lukas Meyer')).toHaveLength(1);
		expect(findHits('030 23125 9', { ...sources, recents })[0]).toMatchObject({
			name: '',
			number: '+493023125929'
		});
	});

	test('with nothing typed: the favourites, then the last numbers, each once', () => {
		const recents = [
			{ name: 'Lea Brandt', number: '202' },
			{ name: '', number: '+493023125929' },
			{ name: '', number: '030 23125 929' }
		];
		expect(findHits('', { ...sources, recents }).map((h) => h.number)).toEqual(['202', '+493023125929']);
	});

	test('the lookup providers’ contacts come last, without those that are found already', () => {
		const contact = (id: string, numbers: string[]) =>
			({
				provider_id: '1',
				provider_name: 'NeoDesk',
				id,
				name: 'Praxis ' + id,
				company: '',
				numbers,
				open_url: ''
			}) as never;
		const hits = findHits('praxis', {
			...sources,
			contacts: [contact('a', ['+493023125234']), contact('b', ['+493023125777']), contact('c', [])]
		});
		expect(hits.map((h) => h.name)).toEqual(['Praxis Dr. Albrecht', 'Praxis b']);
	});

	test('a chosen hit is found again by its entry, else by its number under the same name', () => {
		const hit = (key: string, name: string, number = '+493023125701') => ({ key, name, number }) as Hit;
		const chosen = hit('p7', 'Haas');
		expect(placeOfHit(chosen, [hit('p8', 'Haas'), hit('p7', 'Haas')])).toBe(1);
		// The phonebook names a recent call, or finds the same person
		expect(placeOfHit(hit('r1', ''), [hit('p7', 'Haas')])).toBe(0);
		expect(placeOfHit(hit('r1', 'haas'), [hit('p7', 'Haas', '+49 30 23125701')])).toBe(0);
		// Two people behind one number are two people
		expect(placeOfHit(chosen, [hit('p8', 'Mira Novak')])).toBe(-1);
		expect(placeOfHit(chosen, [hit('p9', 'Haas', '+493023125702')])).toBe(-1);
	});

	test('Enter calls a number, or the Call that was chosen; on a name it opens the person', () => {
		const hits = findHits('lea', sources);
		expect(enterDoes('lea', '', hits, null)).toMatchObject({ do: 'open', hit: { name: 'Lea Brandt' } });
		expect(enterDoes('lea', '', hits, { index: 0, call: false })).toMatchObject({ do: 'open' });
		expect(enterDoes('lea', '', hits, { index: 0, call: true })).toEqual({ do: 'call', number: '202' });
		// A typed number is called as it is, also when somebody is found for it
		const digits = findHits('202', sources);
		expect(enterDoes('202', '202', digits, null)).toEqual({ do: 'call', number: '202' });
		expect(enterDoes('202', '202', digits, { index: 0, call: false })).toMatchObject({ do: 'open' });
		expect(enterDoes('zzz', '', [], null)).toEqual({ do: 'none' });
		// Nothing typed: Enter must not open the first suggestion
		expect(enterDoes('', '', findHits('', sources), null)).toEqual({ do: 'none' });
	});

	test('a typed number is named only when it is exactly theirs', () => {
		expect(namedNumber('202', findHits('202', sources))?.name).toBe('Lea Brandt');
		expect(namedNumber('20', findHits('20', sources))).toBeNull();
	});
});

function quality(over: Partial<Quality> = {}): Quality {
	return {
		rtt_ms: 40,
		jitter_ms: 5,
		packets_lost_percent: 0.5,
		concealed_percent: 0,
		bitrate_kbps: 32,
		codec: 'opus',
		relayed: false,
		mos: 4.3,
		level: 'good',
		reason: null,
		...over
	};
}

describe('call quality', () => {
	test('is unknown without a reading, weak when fair or poor, good otherwise', () => {
		expect(qualityLevel(null)).toBe('unknown');
		expect(qualityLevel(quality())).toBe('good');
		expect(weakReason(quality())).toBeNull();
		const loss = quality({ packets_lost_percent: 8, mos: 3.1, level: 'poor', reason: 'packet_loss' });
		expect(qualityLevel(loss)).toBe('weak');
		expect(weakReason(loss)).toBe('loss');
		const silent = quality({ mos: 1, level: 'poor', reason: 'no_audio' });
		expect(weakReason(silent)).toBe('loss');
		const late = quality({ rtt_ms: 700, mos: 3.7, level: 'fair', reason: 'latency' });
		expect(qualityLevel(late)).toBe('weak');
		expect(weakReason(late)).toBe('delay');
		const jitter = quality({ jitter_ms: 90, mos: 3.7, level: 'fair', reason: 'jitter' });
		expect(weakReason(jitter)).toBe('delay');
	});
});

describe('people', () => {
	test('initials leave out titles and numbers', () => {
		expect(initials('Lea Brandt')).toBe('LB');
		expect(initials('Praxis Dr. Albrecht')).toBe('PA');
		expect(initials('Nordlicht Bäckerei')).toBe('NB');
		expect(initials('+49 30 23125 417')).toBe('');
		expect(initials('ölaf')).toBe('Ö');
	});

	test('presence marks: lime only for available, shapes for the rest', () => {
		expect(presenceOf(colleague({})).mark).toBe('available');
		expect(presenceOf(colleague({ line: 'in_call' })).mark).toBe('busy');
		expect(presenceOf(colleague({ status: 'dnd' })).mark).toBe('dnd');
		expect(presenceOf(colleague({ status: 'away' })).mark).toBe('away');
		expect(presenceOf(colleague({ line: 'offline' })).mark).toBe('offline');
		expect(statusMark('custom_1')).toBe('away');
	});
});

describe('places and layouts', () => {
	test('the address says the place; /phone is the keypad only on the phone', () => {
		expect(placeOf('/phone', 'phone')).toBe('dial');
		expect(placeOf('/phone', 'wide')).toBe('calls');
		expect(placeOf('/console/phone/team', 'wide')).toBe('people');
		expect(placeOf('/phone/contacts', 'phone')).toBe('people');
		expect(placeOf('/phone/history', 'phone')).toBe('calls');
		expect(placeOf('/phone/settings/sound/', 'narrow')).toBe('settings');
		expect(placeOf('/phone/fax', 'wide')).toBe('fax');
	});

	test('widths pick the layout', () => {
		expect(layoutFor(320)).toBe('phone');
		expect(layoutFor(719)).toBe('phone');
		expect(layoutFor(720)).toBe('narrow');
		expect(layoutFor(1099)).toBe('narrow');
		expect(layoutFor(1100)).toBe('wide');
		expect(layoutFor(2560)).toBe('wide');
	});

	test('the mini window is Picture-in-Picture in a browser that has it, the app window in the desktop app', () => {
		expect(miniKind({})).toBeNull();
		expect(miniKind({ documentPictureInPicture: { requestWindow: () => Promise.resolve() } })).toBe('pip');
		expect(miniKind({}, true)).toBe('desktop');
		// Without Picture-in-Picture a desktop browser opens a pop-up; a phone's browser has none (#402)
		const open = () => null;
		expect(miniKind({ open }, false, true)).toBe('popup');
		expect(miniKind({ open }, false, false)).toBeNull();
		expect(
			miniKind({ open, documentPictureInPicture: { requestWindow: () => Promise.resolve() } }, false, true)
		).toBe('pip');
	});
});

describe('calls in a row', () => {
	const row = (over: Partial<HistoryRow>): HistoryRow => ({
		id: 'c1',
		kind: 'missed',
		name: 'Praxis Dr. Albrecht',
		number: '+493023125234',
		callback: '+493023125234',
		at: '2026-12-07T09:18:00.000Z',
		talk_seconds: 0,
		elsewhere: false,
		line: '',
		extension_id: '',
		asFax: false,
		...over
	});
	const day = (at: string) => at.slice(0, 10);
	const kohl = '+493023125418';

	test('with the same party are one row, however the number was written', () => {
		const rows = [
			row({ id: 'a', number: kohl, callback: kohl }),
			row({ id: 'b', number: '030 23125 418', callback: '030 23125 418' }),
			row({ id: 'c' }),
			row({ id: 'd', number: kohl, callback: kohl })
		];
		expect(groupCalls(rows, day).map((g) => g.rows.map((r) => r.id))).toEqual([['a', 'b'], ['c'], ['d']]);
	});

	test('a missed call does not hide among answered ones, a day ends a row, and hidden numbers stay apart', () => {
		const rows = [
			row({ id: 'a' }),
			row({ id: 'b', kind: 'incoming' }),
			row({ id: 'c', kind: 'outgoing' }),
			row({ id: 'd', kind: 'outgoing', at: '2026-12-06T09:18:00.000Z' }),
			row({ id: 'e', name: '', number: '', callback: '' }),
			row({ id: 'f', name: '', number: '', callback: '' })
		];
		expect(groupCalls(rows, day).map((g) => g.rows.map((r) => r.id).join(''))).toEqual([
			'a',
			'bc',
			'd',
			'e',
			'f'
		]);
	});

	test('a colleague is the same party by extension, whatever number shows', () => {
		expect(callParty(row({ extension_id: '7', callback: '202' }))).toBe(
			callParty(row({ extension_id: '7', callback: '+493023125202' }))
		);
		const [g] = groupCalls([row({ id: 'z', name: '', number: '', callback: '' })], day);
		expect(groupParty(g!)).toMatchObject({ key: 'cz', number: '', calls: [{ id: 'z' }] });
	});
});

describe('call views', () => {
	const call = (over: Partial<CallSnapshot>): CallSnapshot => ({
		id: 'a',
		direction: 'incoming',
		state: 'active',
		remote: { number: '+493023125417', name: '' },
		answered_at: 1_000,
		ended_at: null,
		end: null,
		muted: false,
		emergency: false,
		remote_hold: false,
		transferring: false,
		quality: null,
		recovering_since: null,
		microphone_off: false,
		microphone_missing: false,
		camera: false,
		far_video: false,
		...over
	});
	const ctx = (over: Partial<ViewContext> = {}): ViewContext => ({
		now: 98_000,
		nameOf: () => 'Nordlicht Bäckerei',
		heldSince: {},
		recoveringSince: {},
		recordingSince: {},
		...over
	});

	test('names the caller with the number under the name, written one way, whichever way the call came', () => {
		const v = callView(call({}), ctx());
		expect(v.name).toBe('Nordlicht Bäckerei');
		expect(v.meta).toBe('+49 30 23125 417');
		expect(v.seconds).toBe(97);
		expect(v.talking).toBe(true);
		expect(callView(call({ direction: 'outgoing' }), ctx()).meta).toBe('+49 30 23125 417');
		expect([callView(call({ muted: true }), ctx()).muted, v.muted]).toEqual([true, false]);
	});

	test('without a name the number is the name; before the answer a word says where the call is', () => {
		const v = callView(
			call({ state: 'ringing_out', answered_at: null, direction: 'outgoing' }),
			ctx({ nameOf: () => '' })
		);
		expect(v.name).toBe('+49 30 23125 417');
		// The number is the name: no line under it repeats it or says "Outgoing call"
		expect(v.meta).toBe('');
		expect(v.stateWord).toBe('Ringing');
		expect(v.seconds).toBeNull();
	});

	test('on hold, reconnecting and recording count from when they began', () => {
		const held = callView(call({ state: 'held' }), ctx({ heldSince: { a: 56_000 } }));
		expect(held.held).toBe(true);
		expect(held.heldSeconds).toBe(42);
		const rec = callView(
			call({ state: 'recovering', recovering_since: 94_000 }),
			ctx({ recordingSince: { a: 86_000 } })
		);
		expect(rec.reconnectingSeconds).toBe(4);
		expect(rec.recordingSeconds).toBe(12);
	});

	test('a weak call says why', () => {
		const v = callView(
			call({
				quality: quality({
					rtt_ms: 50,
					jitter_ms: 4,
					packets_lost_percent: 9,
					level: 'poor',
					reason: 'packet_loss'
				})
			}),
			ctx()
		);
		expect(v.quality).toBe('weak');
		expect(v.weakText).toBe('Weak connection: your network is losing audio');
	});

	test('moveDevices lists other connected devices, mobile and the current device last', () => {
		const list: OwnDevice[] = [
			{
				id: '1',
				name: 'Chrome on Linux',
				kind: 'web',
				client_kind: 'web',
				own: true,
				enabled: true,
				registered: true,
				last_seen_at: null,
				created_at: '2026-12-07T09:00:00.000Z'
			},
			{
				id: '2',
				name: 'Desk phone',
				kind: 'desk_phone',
				client_kind: '',
				own: false,
				enabled: true,
				registered: true,
				last_seen_at: null,
				created_at: '2026-12-07T09:00:00.000Z'
			},
			{
				id: '3',
				name: 'Offline phone',
				kind: 'app',
				client_kind: 'mobile',
				own: true,
				enabled: true,
				registered: false,
				last_seen_at: null,
				created_at: '2026-12-07T09:00:00.000Z'
			}
		];
		expect(moveDevices(list, '1', true)).toEqual([
			{ id: '2', name: 'Desk phone', kind: 'desk', detail: 'Desk phone', current: false },
			{ id: MOVE_MOBILE_ID, name: 'My mobile', kind: 'mobile', detail: '', current: false },
			{ id: '1', name: 'Chrome on Linux', kind: 'web', detail: '', current: true }
		]);
	});

	test('moveStatus says how a move goes', () => {
		const baseMove: CallMove = {
			call_id: 'c1',
			extension_id: '1',
			from_device_id: '1',
			to_device_id: '2',
			to_mobile: false,
			take: false,
			state: 'ringing',
			reason: '',
			started_at: '2026-12-07T09:00:00.000Z',
			ended_at: null
		};
		expect(moveStatus(baseMove, () => 'Desk phone')).toEqual({
			message: 'Ringing on Desk phone…',
			error: false
		});
		expect(moveStatus({ ...baseMove, state: 'failed', reason: 'busy' }, () => 'Desk phone')).toEqual({
			message: 'Desk phone is busy. The call stays here.',
			error: true
		});
		expect(
			moveStatus({ ...baseMove, state: 'failed', reason: 'unavailable', to_mobile: true }, () => 'Desk phone')
		).toEqual({
			message: 'My mobile cannot be reached. The call stays here.',
			error: true
		});
		expect(moveStatus({ ...baseMove, take: true }, () => 'Desk phone')).toBeNull();
	});

	test('a call moved here from another browser of the person is not shown as moved away', () => {
		// Firefox (26) moved the call to Chrome (23): Chrome took it and has the controls
		const move: CallMove = {
			call_id: 'c1',
			extension_id: '1',
			from_device_id: '26',
			to_device_id: '23',
			to_mobile: false,
			take: false,
			state: 'moved',
			reason: '',
			started_at: '2026-12-07T09:00:00.000Z',
			ended_at: null
		};
		expect(moveAway(move, '23')).toBeNull();
		expect(moveAway(move, '26')).toBe(move);
		expect(moveAway(move, null)).toBeNull();
		expect(moveAway(null, '26')).toBeNull();
	});

	test('a ringing call shows the name and the number apart', () => {
		const r = ringingView(call({ state: 'ringing_in', answered_at: null }), () => 'Praxis Dr. Albrecht');
		expect(r).toMatchObject({
			name: 'Praxis Dr. Albrecht',
			detail: '+49 30 23125 417',
			// A call straight to one's extension names no line
			line: ''
		});
		expect(ringingView(call({ remote: { number: '', name: '' } }), () => '').name).toBe('Hidden number');
	});

	test('a ringing call says which line or queue was called (#931)', () => {
		const ringing = call({ state: 'ringing_in', answered_at: null });
		expect(ringingView(ringing, () => '', { number: '710', name: 'Support line' }).line).toBe(
			'Incoming on Support line'
		);
		// A line without a name shows its number
		expect(ringingView(ringing, () => '', { number: '+493023125200', name: '' }).line).toBe(
			'Incoming on +49 30 23125 200'
		);
	});
});

describe('numbers in right-to-left sentences', () => {
	test('keep their order inside an isolate, and stay plain in left-to-right languages', () => {
		expect(ltr('+49 30 23125 417')).toBe('+49 30 23125 417');
		setStrings('ar', 'rtl', en as unknown as Strings);
		expect(ltr('+49 30 23125 417')).toBe('⁦+49 30 23125 417⁩');
		expect(ltr('')).toBe('');
	});
});

describe('recent call contact helpers', () => {
	test('matches equivalent national and international numbers', () => {
		expect(samePhoneNumber('+49 30 23125 329', '+493023125329')).toBe(true);
		expect(samePhoneNumber('030 23125 329', '+493023125329')).toBe(true);
		expect(samePhoneNumber('+493023125329', '+493023125330')).toBe(false);
		expect(samePhoneNumber('', '+493023125329')).toBe(false);
	});

	test('prefills person names into first and last, companies into company, and always sets the work number', () => {
		expect(prefillContact('Lea Brandt', '+493023125329')).toEqual({
			first_name: 'Lea',
			last_name: 'Brandt',
			company: '',
			email: '',
			numbers: { work: '+493023125329' }
		});
		expect(prefillContact('Kanzlei Voss & Partner', '+493023125682')).toEqual({
			first_name: '',
			last_name: '',
			company: 'Kanzlei Voss & Partner',
			email: '',
			numbers: { work: '+493023125682' }
		});
		expect(prefillContact('', '+493023125329')).toEqual({
			first_name: '',
			last_name: '',
			company: '',
			email: '',
			numbers: { work: '+493023125329' }
		});
		// Nobody knows the caller: the number is no name and no company
		for (const [name, number] of [
			['+493023125329', '+493023125329'],
			['030 23125329', '+493023125329'],
			['4711', '4711']
		] as const)
			expect(prefillContact(name, number)).toEqual({
				first_name: '',
				last_name: '',
				company: '',
				email: '',
				numbers: { work: number }
			});
	});

	test('formats external chat numbers and never repeats the customer number on the preview line', () => {
		expect(formatIfPhone('+493023125821')).toBe('+49 30 23125 821');
		expect(formatIfPhone('Project Elbe')).toBe('Project Elbe');
		expect(formatIfPhone('2026-12-07')).toBe('2026-12-07');

		const lastMsg = {
			id: '9',
			author_name: '+493023125821',
			text: 'Hello, is my laptop repair ready? Order 4711.',
			system: null,
			files: 0,
			deleted: false,
			created_at: '2026-12-07T16:27:00.000Z'
		};
		const extConv = {
			id: '11',
			kind: 'external',
			title: '+493023125821',
			contact: {
				id: '1',
				department_id: '1',
				channel: 'sms',
				address: '+493023125821',
				name: '',
				opted_out: false,
				opted_out_at: null,
				created_at: '2026-12-07T09:00:00.000Z',
				updated_at: '2026-12-07T09:00:00.000Z'
			},
			last_message: lastMsg
		} as unknown as ChatConversation;

		expect(callerChatTitle(extConv)).toBe('+49 30 23125 821');
		expect(callerChatTitle(extConv, () => 'Nordlicht Bäckerei')).toBe('Nordlicht Bäckerei');
		expect(callerChatPreview(extConv, t)).toBe('Hello, is my laptop repair ready? Order 4711.');

		const agentReply = {
			...extConv,
			last_message: {
				...lastMsg,
				author_name: 'Ben Schulz',
				text: 'Ready for pickup today.'
			}
		} as unknown as ChatConversation;
		expect(callerChatPreview(agentReply, t)).toBe('Ben Schulz: Ready for pickup today.');

		// A website visitor: their name, else the widget's; never the session's address.
		const web = {
			...extConv,
			channel: 'web',
			title: 'Website',
			contact: { ...extConv.contact, channel: 'web', address: 'session-12', name: 'Pia' },
			last_message: { ...lastMsg, author_name: 'Pia', text: 'Is my backup running?' }
		} as unknown as ChatConversation;
		expect(callerChatTitle(web, () => 'Somebody')).toBe('Pia');
		expect(callerChatPreview(web, t)).toBe('Is my backup running?');
		const anonymous = { ...web, contact: { ...web.contact, name: '' } } as unknown as ChatConversation;
		expect(callerChatTitle(anonymous, () => '')).toBe('Website');
		expect(
			callerChatPreview(
				{
					...anonymous,
					last_message: { ...lastMsg, system: { code: 'visitor_left', vars: {} } }
				} as unknown as ChatConversation,
				t
			)
		).toBe('The visitor left the chat.');
	});
});

describe('who a call is with', () => {
	const sip = (number: string, name = ''): CallSnapshot =>
		({
			id: 's1',
			direction: 'incoming',
			state: 'active',
			remote: { number, name }
		}) as unknown as CallSnapshot;
	const own = (over: Partial<OwnCall>): OwnCall =>
		({
			id: 'e1',
			state: 'talking',
			direction: 'outgoing',
			device_id: 'web2',
			device_name: 'Chrome',
			ringing_device_ids: [],
			remote: {
				extension_id: '2',
				extension: '201',
				name: 'Jonas Weber',
				device_id: '',
				number: '201',
				trunk_id: ''
			},
			on_hold: false,
			emergency: false,
			movable: true,
			move: null,
			started_at: '2026-12-09T09:00:00.000Z',
			answered_at: '2026-12-09T09:00:02.000Z',
			...over
		}) as OwnCall;

	test('a call moved here from another browser is named by its far party, not by the person (#970)', () => {
		// The move rings this browser from the person's own extension, 200
		const c = withFarParty(sip('200', 'Clara Fernhill'), [own({})], 'web2', '200');
		expect(c.remote).toMatchObject({ number: '201', name: 'Jonas Weber' });
	});

	test('a call picked up from a colleague is named by who called, not by the code that took it', () => {
		const c = withFarParty(sip('*20*300'), [own({})], 'web2', '200');
		expect(c.remote).toMatchObject({ number: '201', name: 'Jonas Weber' });
	});

	test('a move that rings here is named by the far party too, before it is answered', () => {
		const ringing = own({
			device_id: 'web1',
			move: {
				call_id: 'e1',
				extension_id: '1',
				from_device_id: 'web1',
				to_device_id: 'web2',
				to_mobile: false,
				take: false,
				state: 'ringing',
				reason: '',
				started_at: '2026-12-09T09:01:00.000Z',
				ended_at: null
			} as unknown as OwnCall['move']
		});
		expect(withFarParty(sip('200', 'Clara Fernhill'), [ringing], 'web2', '200').remote.name).toBe(
			'Jonas Weber'
		);
	});

	test('a call from someone else, or one this device cannot tell apart, keeps its name', () => {
		expect(withFarParty(sip('202', 'Lea Brandt'), [own({})], 'web2', '200').remote.number).toBe('202');
		const two = [
			own({ id: 'e1' }),
			own({ id: 'e2', remote: { ...own({}).remote, extension: '203', number: '203' } })
		];
		expect(withFarParty(sip('200'), two, 'web2', '200').remote.number).toBe('200');
		expect(withFarParty(sip('200'), [own({ device_id: 'desk1' })], 'web2', '200').remote.number).toBe('200');
	});

	test('a call of three is named by the others in it', () => {
		const name = conferenceName(
			[
				{ number: '201', name: 'Jonas Weber' },
				{ number: '+493023125417', name: '' }
			],
			(_n, f) => f
		);
		expect(name).toBe('Jonas Weber and +49 30 23125 417');
	});
});

test('Yesterday is the calendar day before, also when the clocks change', () => {
	const zone = formatPrefs.timeZone;
	formatPrefs.timeZone = 'Europe/Berlin';
	try {
		setStrings('en', 'ltr', en as unknown as Parameters<typeof setStrings>[2]);
		// Monday 00:30 after the Sunday of 23 hours
		const spring = new Date('2026-03-29T22:30:00Z');
		expect(dayWord('2026-03-29T10:00:00Z', spring)).toBe('Yesterday');
		expect(dayWord('2026-03-28T10:00:00Z', spring)).not.toBe('Yesterday');
		// 23:30 on the Sunday of 25 hours
		expect(dayWord('2026-10-24T10:00:00Z', new Date('2026-10-25T22:30:00Z'))).toBe('Yesterday');
	} finally {
		formatPrefs.timeZone = zone;
	}
});
