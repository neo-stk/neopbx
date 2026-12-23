/**
 * The web caller's logic without a browser: numbers people type and
 * paste, search, history, lamps, favourites, call matching, the level
 * meter and the service worker's decisions.
 */
import { describe, expect, test } from 'vitest';
import type { Call, LiveCall, LiveParty } from '../../../src/lib/api/calls.ts';
import type { PhonebookEntry } from '../../../src/lib/api/phonebook.ts';
import type { Favourite, PresenceEntry } from '../../../src/lib/api/presence.ts';
import type { CallSnapshot } from '../../../src/lib/softphone/types.ts';
import { levelOf } from '../../../src/lib/webcaller/audio.ts';
import {
	callDeviceId,
	conferenceParties,
	engineCallFor,
	ringsFor
} from '../../../src/lib/webcaller/callmatch.ts';
import { firstNumber } from '../../../src/lib/webcaller/contacts.ts';
import {
	appendKey,
	cleanNumber,
	isNumberLike,
	matchDigits,
	pasted
} from '../../../src/lib/webcaller/dial.ts';
import { favouriteIds, toggleFavourite } from '../../../src/lib/webcaller/favourites.ts';
import { historyRow, historyRows } from '../../../src/lib/webcaller/history.ts';
import { lamp } from '../../../src/lib/webcaller/lamp.ts';
import { searchResults } from '../../../src/lib/webcaller/search.ts';
import {
	cacheable,
	ENGLISH_TEXTS,
	isAppPage,
	notificationFor,
	shownInPage,
	readPush
} from '../../../src/lib/webcaller/sw-logic.ts';

describe('numbers people type and paste', () => {
	test('a pasted number loses its formatting and the German (0)', () => {
		expect(cleanNumber('+49 (0)30 231 25-000')).toBe('+493023125000');
		expect(cleanNumber('tel:+49-30-23125000')).toBe('+493023125000');
		expect(cleanNumber(' 030 / 231 25 000 ')).toBe('03023125000');
		expect(cleanNumber('*20*201')).toBe('*20*201');
		expect(cleanNumber('Ada Lang')).toBeNull();
		expect(cleanNumber('')).toBeNull();
	});

	test('names are no numbers, numbers with letters neither', () => {
		expect(isNumberLike('201')).toBe(true);
		expect(isNumberLike('+49 30')).toBe(true);
		expect(isNumberLike('Ada')).toBe(false);
		expect(isNumberLike('0800 FLOWERS')).toBe(false);
	});

	test('keys of the pad and pasting into the field', () => {
		expect(appendKey('', '+')).toBe('+');
		expect(appendKey('2', '+')).toBe('2');
		expect(appendKey('2', '#')).toBe('2#');
		expect(pasted('', '+49 30 23125000')).toBe('+493023125000');
		expect(pasted('Ad', 'a')).toBe('Ada');
		expect(matchDigits('030 2312')).toBe('302312');
		expect(matchDigits('0049 30')).toBe('4930');
	});
});

const colleague = (over: Partial<PresenceEntry>): PresenceEntry => ({
	extension_id: '1',
	number: '201',
	name: 'Ada Lang',
	department_id: '1',
	department_name: '',
	numbers: [],
	status: 'available',
	status_message: '',
	line: 'idle',
	ringing: false,
	devices_online: 1,
	changed_at: '2026-12-05T09:00:00.000Z',
	...over
});

const entry = (over: Partial<PhonebookEntry>): PhonebookEntry => ({
	id: '7',
	scope: 'company',
	department_id: '1',
	first_name: '',
	last_name: '',
	company: 'Fernhill Supplies',
	email: '',
	numbers: [{ kind: 'work', number: '+493023125200' }],
	display_name: 'Fernhill Supplies',
	can_edit: false,
	created_at: '2026-12-05T09:00:00.000Z',
	updated_at: '2026-12-05T09:00:00.000Z',
	...over
});

describe('search as you type', () => {
	const people = [colleague({}), colleague({ extension_id: '2', number: '202', name: 'Ben Kohl' })];
	const books = [
		entry({}),
		entry({
			id: '8',
			scope: 'personal',
			first_name: 'Lena',
			last_name: 'Vogt',
			company: '',
			display_name: 'Lena Vogt',
			numbers: [
				{ kind: 'mobile', number: '+493023125501' },
				{ kind: 'fax', number: '+493023125299' }
			]
		})
	];

	test('names match at the start before inside, colleagues before the books', () => {
		expect(searchResults('ko', people, books).map((r) => r.name)).toEqual(['Ben Kohl']);
		const r = searchResults('l', people, books);
		// Lena at the start of a name, Ada Lang at the start of a word, then inside; no fax
		expect(r.map((x) => x.key)).toEqual(['p8mobile', 'x1', 'x2', 'p7work']);
	});

	test('digits as people type them find phonebook numbers and extensions', () => {
		expect(searchResults('030 231252', people, books).map((r) => r.number)).toEqual(['+493023125200']);
		expect(searchResults('20', people, books).map((r) => r.number)).toEqual(['201', '202']);
		expect(searchResults('', people, books)).toEqual([]);
	});

	test('the digits of a name find no number', () => {
		expect(searchResults('a2b0c', people, books)).toEqual([]);
	});
});

const call = (over: Partial<Call>): Call => ({
	id: 'c1',
	department_id: '1',
	direction: 'internal',
	from_number: '202',
	from_name: 'Ben Kohl',
	from_extension_id: '2',
	from_device_id: '9',
	to_number: '201',
	to_name: 'Ada Lang',
	to_extension_id: '1',
	answered_extension_id: '',
	answered_device_id: '',
	trunk_id: '',
	did: '',
	outbound_rule_id: '',
	inbound_rule_id: '',
	caller_id_received: '',
	caller_id_presented: '',
	anonymous: false,
	emergency: false,
	help_line: false,
	missed_as_fax: false,
	started_at: '2026-12-05T09:00:00.000Z',
	answered_at: null,
	ended_at: '2026-12-05T09:00:20.000Z',
	ring_ms: 20000,
	talk_ms: 0,
	outcome: 'no_answer',
	ended_by: 'caller',
	cause: 16,
	...over
});

describe('history from one extension', () => {
	test('a call to a help line shows as one, with no number and no call back', () => {
		const row = historyRow(
			call({ from_extension_id: '1', to_extension_id: '', to_number: '', to_name: '', help_line: true }),
			'1',
			() => '',
			'Help line'
		);
		expect(row).toMatchObject({ kind: 'outgoing', name: 'Help line', number: '', callback: '' });
	});

	test('a call of an extension one had is seen from that one', () => {
		const earlier = call({ from_extension_id: '7', to_extension_id: '2', own_extension_id: '7' });
		expect(historyRow(earlier, '9')).toMatchObject({ kind: 'outgoing', extension_id: '2' });
	});

	test('incoming, outgoing and missed, with call back', () => {
		expect(historyRow(call({}), '1')).toMatchObject({
			kind: 'missed',
			name: 'Ben Kohl',
			callback: '202',
			extension_id: '2'
		});
		expect(
			historyRow(
				call({ answered_at: '2026-12-05T09:00:05.000Z', answered_extension_id: '1', talk_ms: 61400 }),
				'1'
			)
		).toMatchObject({
			kind: 'incoming',
			talk_seconds: 61,
			elsewhere: false
		});
		expect(historyRow(call({}), '2')).toMatchObject({
			kind: 'outgoing',
			name: 'Ada Lang',
			number: '201',
			extension_id: '1'
		});
	});

	test('a call someone else took is incoming and marked; a hidden number has no call back', () => {
		expect(
			historyRow(call({ answered_at: '2026-12-05T09:00:05.000Z', answered_extension_id: '3' }), '1').elsewhere
		).toBe(true);
		expect(historyRow(call({ anonymous: true, direction: 'inbound', from_number: '' }), '1').callback).toBe(
			''
		);
		expect(
			historyRows([call({}), call({ id: 'c2', from_extension_id: '1' })], '1', true).map((r) => r.id)
		).toEqual(['c1']);
		expect(
			historyRow(
				call({
					direction: 'inbound',
					from_extension_id: '',
					from_name: '',
					from_number: '+493023125329',
					to_extension_id: '',
					to_name: 'Support line',
					answered_at: '2026-12-05T09:00:05.000Z',
					answered_extension_id: '1'
				}),
				'1'
			)
		).toMatchObject({
			kind: 'incoming',
			name: '',
			number: '+493023125329',
			line: 'Support line',
			extension_id: ''
		});
		expect(historyRow(call({}), '1').line).toBe('');
	});

	test('a call the fax took from the ringing phones without a page is missed, and says so', () => {
		const faxed = call({ answered_at: '2026-12-05T09:00:05.000Z', missed_as_fax: true });
		expect(historyRow(faxed, '1')).toMatchObject({ kind: 'missed', asFax: true, elsewhere: false });
		expect(historyRow(call({ answered_at: '2026-12-05T09:00:05.000Z' }), '1')).toMatchObject({
			kind: 'incoming',
			asFax: false
		});
	});
});

describe('BLF lamps', () => {
	test('a word and a tone for each state; a ringing extension can be picked up', () => {
		expect(lamp({ line: 'idle', status: 'available', ringing: false })).toEqual({
			key: 'webcaller.lamp.free',
			tone: 'good',
			pickup: false
		});
		expect(lamp({ line: 'in_call', status: 'available', ringing: true })).toMatchObject({
			key: 'webcaller.lamp.ringing',
			pickup: true
		});
		expect(lamp({ line: 'in_call', status: 'dnd', ringing: false }).key).toBe('webcaller.lamp.busy');
		expect(lamp({ line: 'idle', status: 'dnd', ringing: false }).key).toBe('webcaller.lamp.dnd');
		expect(lamp({ line: 'idle', status: 'custom_1', ringing: false }).key).toBe('webcaller.lamp.away');
		expect(lamp({ line: 'offline', status: 'available', ringing: false }).key).toBe('webcaller.lamp.offline');
		expect(lamp({ line: 'on_hold', status: 'available', ringing: false }).key).toBe('webcaller.lamp.held');
	});
});

const fav = (over: Partial<Favourite>): Favourite => ({
	position: 1,
	extension_id: '1',
	number: '201',
	name: 'Ada Lang',
	label: '',
	...over
});

describe("favourites are the account's own", () => {
	test('adding keeps the others with their labels and goes last; removing drops only that one', () => {
		const items = [fav({ label: 'Ada' }), fav({ position: 2, extension_id: '3', number: '203' })];
		expect(favouriteIds(items)).toEqual(['1', '3']);
		expect(toggleFavourite(items, '2', 'Ben Kohl', 36)).toEqual([
			{ extension_id: '1', label: 'Ada' },
			{ extension_id: '3', label: '' },
			{ extension_id: '2', label: 'Ben Kohl' }
		]);
		expect(toggleFavourite(items, '1', 'Ada', 36)).toEqual([{ extension_id: '3', label: '' }]);
		expect(toggleFavourite(items, '2', 'Ben', 2)).toHaveLength(2);
	});
});

const party = (over: Partial<LiveParty>): LiveParty => ({
	extension_id: '',
	extension: '',
	name: '',
	device_id: '',
	number: '',
	trunk_id: '',
	...over
});
const live = (over: Partial<LiveCall>): LiveCall => ({
	id: 'e1',
	state: 'talking',
	direction: 'internal',
	department_id: '1',
	trunk_id: '',
	trunk_name: '',
	emergency: false,
	help_line: false,
	from: party({ extension: '201', device_id: 'web1' }),
	to: party({ extension: '202', number: '202' }),
	answered_by: party({ extension: '202', device_id: 'b1' }),
	ringing_device_ids: [],
	started_at: '2026-12-05T09:00:00.000Z',
	answered_at: '2026-12-05T09:00:02.000Z',
	ended_at: null,
	outcome: '',
	ended_by: '',
	parties: [],
	on_hold: false,
	held_by: null,
	...over
});
const sip = (number: string): CallSnapshot => ({
	id: 's1',
	direction: 'outgoing',
	state: 'active',
	remote: { number, name: '' },
	answered_at: 1,
	ended_at: null,
	end: null,
	remote_hold: false,
	transferring: false,
	quality: null,
	recovering_since: null,
	microphone_off: false,
	microphone_missing: false,
	camera: false,
	far_video: false
});

describe('the engine id of a softphone call', () => {
	test('the live call of the web device with the same far end', () => {
		const calls = [
			live({}),
			live({
				id: 'e2',
				from: party({ number: '+493023125200', trunk_id: '1' }),
				to: party({ extension: '201' }),
				answered_by: party({ extension: '201', device_id: 'web1' })
			}),
			live({
				id: 'e3',
				from: party({ extension: '203', device_id: 'c1' }),
				answered_by: party({ extension: '202', device_id: 'b1' })
			})
		];
		expect(engineCallFor(sip('202'), calls, 'web1')).toBe('e1');
		expect(engineCallFor(sip('03023125200'), calls, 'web1')).toBe('e2');
		expect(engineCallFor(sip('203'), calls, 'web1')).toBeNull();
		expect(engineCallFor(sip('202'), [...calls, live({ id: 'e4' })], 'web1')).toBeNull();
	});

	test("is found by the device this browser registered as, not the profile's first web device", () => {
		// The person's seeded web device is "2"; this browser registered as "25"
		// and the engine names "25" in its call. Matching by "2" found nothing,
		// so Join, the attended transfer and Record failed in every other browser.
		const calls = [live({ from: party({ extension: '200', device_id: '25' }) })];
		const device = callDeviceId('25', '2');
		expect(device).toBe('25');
		expect(engineCallFor(sip('202'), calls, device!)).toBe('e1');
		expect(engineCallFor(sip('202'), calls, '2')).toBeNull();
		// Before the first registration only the profile knows a device
		expect(callDeviceId(null, '2')).toBe('2');
		expect(callDeviceId('', null)).toBeNull();
	});
});

describe('the others of a call of three (#975)', () => {
	test('a call of three names the two others, once each, not this device', () => {
		const c = live({
			parties: [
				party({ extension: '201', device_id: 'web1' }),
				party({ extension: '202', name: 'Lea Brandt', device_id: 'b1' }),
				party({ extension: '203', name: 'Lukas Meyer', device_id: 'c1' }),
				party({ extension: '203', name: 'Lukas Meyer', device_id: 'c2' })
			]
		});
		expect(conferenceParties(c, 'web1')).toEqual([
			{ number: '202', name: 'Lea Brandt' },
			{ number: '203', name: 'Lukas Meyer' }
		]);
	});

	test('a call of two, or one that ended, has no list: its name is the other party', () => {
		const two = live({
			parties: [party({ extension: '201', device_id: 'web1' }), party({ extension: '202' })]
		});
		expect(conferenceParties(two, 'web1')).toEqual([]);
		const ended = live({
			state: 'ended',
			parties: [party({ extension: '202' }), party({ extension: '203' })]
		});
		expect(conferenceParties(ended, 'web1')).toEqual([]);
	});

	test('a pushed call can be taken while it rings, waits in a queue, or rings the person to join it', () => {
		const adding = (extension_id: string, state: 'ringing' | 'failed') =>
			live({ state: 'talking', adding: { party: party({ extension_id }), state, reason: '' } });
		expect(ringsFor(live({ state: 'ringing' }), '7')).toBe(true);
		expect(ringsFor(live({ state: 'routing' }), '7')).toBe(true);
		expect(ringsFor(adding('7', 'ringing'), '7')).toBe(true);
		expect(ringsFor(adding('8', 'ringing'), '7')).toBe(false);
		expect(ringsFor(adding('7', 'failed'), '7')).toBe(false);
		expect(ringsFor(live({ state: 'talking' }), '7')).toBe(false);
	});
});

describe('small helpers', () => {
	test('the level of silence, a quiet and a full signal', () => {
		expect(levelOf(new Float32Array(128))).toBe(0);
		expect(levelOf(new Float32Array(128).fill(1))).toBe(100);
		expect(levelOf(new Float32Array(128).fill(0.01))).toBe(33);
	});

	test('the first number of an entry is never the fax', () => {
		expect(
			firstNumber({
				numbers: [
					{ kind: 'fax', number: '+1' },
					{ kind: 'mobile', number: '+2' }
				]
			})
		).toBe('+2');
		expect(firstNumber({ numbers: [{ kind: 'fax', number: '+1' }] })).toBe('');
	});
});

describe('the service worker', () => {
	const origin = 'https://pbx.example.com';
	const assets = new Set([
		'/_ui/immutable/app.js',
		'/fonts/IBMPlexSans-latin.woff2',
		'/manifest.webmanifest'
	]);

	test('answers only the shell from its cache, never the API or the boot script', () => {
		expect(cacheable(new URL(origin + '/_ui/immutable/app.js'), origin, assets, 'GET')).toBe(true);
		expect(cacheable(new URL(origin + '/manifest.webmanifest'), origin, assets, 'GET')).toBe(true);
		expect(cacheable(new URL(origin + '/api/phonebook'), origin, new Set(['/api/phonebook']), 'GET')).toBe(
			false
		);
		expect(
			cacheable(new URL(origin + '/console-boot.js'), origin, new Set(['/console-boot.js']), 'GET')
		).toBe(false);
		expect(cacheable(new URL(origin + '/_ui/immutable/app.js'), origin, assets, 'POST')).toBe(false);
		expect(cacheable(new URL('https://elsewhere.example/_ui/immutable/app.js'), origin, assets, 'GET')).toBe(
			false
		);
		expect(isAppPage(new URL(origin + '/phone/history'), origin, '/')).toBe(true);
		expect(isAppPage(new URL(origin + '/users'), origin, '/')).toBe(false);
	});

	test('a call push names no caller unless the server sent one, and opens the call', () => {
		const m = readPush({ type: 'call', call_id: 'c1', at: '2026-12-05T09:00:00.000Z' });
		expect(m).not.toBeNull();
		const n = notificationFor(m!, ENGLISH_TEXTS, '/', '/img/brand/app-icon-192.png');
		expect(n.title).toBe('Incoming call');
		expect(n.options.body).toBe('Open NeoPBX to answer.');
		expect(n.options.tag).toBe('push-call-c1');
		expect((n.options.data as { url: string }).url).toBe('/phone?answer=c1');
		const withCaller = notificationFor(
			{ type: 'call', call_id: 'c1', from_name: 'Ben Kohl', from_number: '202' },
			ENGLISH_TEXTS,
			'/',
			'/i.png'
		);
		expect(withCaller.options.body).toBe('Ben Kohl 202');
		const missed = notificationFor({ type: 'missed', call_id: 'c1' }, ENGLISH_TEXTS, '/', '/i.png');
		expect(missed.title).toBe('Missed call');
		// A call the fax took that brought no page sounded like a fax machine
		const asFax = notificationFor(
			readPush({ type: 'missed', call_id: 'c2', as_fax: true })!,
			ENGLISH_TEXTS,
			'/',
			'/i.png'
		);
		expect(asFax.title).toBe('Missed call, sounded like a fax machine');
		expect(readPush({ type: 'missed', call_id: 'c2', as_fax: 'yes' })!.as_fax).toBeUndefined();
		expect(missed.options.tag).toBe('push-call-c1');
		// A fax that arrived: no sender, and the Fax tab with that fax
		const fax = notificationFor(
			readPush({ type: 'fax', fax_id: '41', at: '2026-12-05T09:00:00.000Z' })!,
			ENGLISH_TEXTS,
			'/',
			'/i.png'
		);
		expect(fax.title).toBe('New fax');
		expect(fax.options.body).toBe('Open NeoPBX to read it.');
		// The tag of the page's own notice of it (caller/fax.svelte.ts): one replaces the other
		expect(fax.options.tag).toBe('neopbx-fax-41');
		expect((fax.options.data as { url: string }).url).toBe('/phone/fax?fax=41');
		// A new voicemail message (#1531): no caller, and the Voicemail tab
		const voicemail = notificationFor(
			readPush({ type: 'voicemail', message_id: '77', at: '2026-12-05T09:00:00.000Z' })!,
			ENGLISH_TEXTS,
			'/',
			'/i.png'
		);
		expect(voicemail.title).toBe('New voicemail');
		expect(voicemail.options.body).toBe('Open NeoPBX to listen to it.');
		expect(voicemail.options.tag).toBe('neopbx-voicemail-77');
		expect((voicemail.options.data as { url: string }).url).toBe('/phone/voicemail');
		expect(readPush({ type: 'other' })).toBeNull();
		expect(readPush('nonsense')).toBeNull();
	});

	test('a chat or fax push goes again at once while a web caller tab shows it in the page (#1564)', () => {
		const at = '2026-12-05T09:00:00.000Z';
		const fax = readPush({ type: 'fax', fax_id: '41', at })!;
		const chat = readPush({ type: 'chat', conversation_id: '5', at })!;
		const call = readPush({ type: 'call', call_id: 'c1', at })!;
		const visibleCaller = [{ url: 'https://pbx.example/phone/fax', visibilityState: 'visible' }];
		const hiddenCaller = [{ url: 'https://pbx.example/phone', visibilityState: 'hidden' }];
		const visibleConsole = [{ url: 'https://pbx.example/admin/people', visibilityState: 'visible' }];
		expect(shownInPage(fax, visibleCaller, '/')).toBe(true);
		expect(shownInPage(chat, visibleCaller, '/')).toBe(true);
		// A ringing call keeps its notification; a hidden tab or a console tab says nothing in the page
		expect(shownInPage(call, visibleCaller, '/')).toBe(false);
		expect(shownInPage(fax, hiddenCaller, '/')).toBe(false);
		expect(shownInPage(fax, visibleConsole, '/')).toBe(false);
		expect(shownInPage(fax, [], '/')).toBe(false);
		// Under a path prefix
		expect(
			shownInPage(fax, [{ url: 'https://pbx.example/pbx/phone', visibilityState: 'visible' }], '/pbx/')
		).toBe(true);
	});
});

describe('a chat push', () => {
	test('names no sender, opens the conversation in the phone and keeps one notification per conversation', () => {
		const m = readPush({
			type: 'chat',
			conversation_id: '42',
			at: '2026-12-06T09:00:00.000Z',
			from_name: 'never shown'
		});
		expect(m?.type).toBe('chat');
		const spec = notificationFor(m!, ENGLISH_TEXTS, '/', '/icon.png');
		expect(spec.title).toBe('New chat message');
		expect(spec.options.body).toBe('Open NeoPBX to read it.');
		expect(spec.options.tag).toBe('push-chat-42');
		expect((spec.options.data as { url: string }).url).toBe('/phone/chat?c=42');
	});
});
