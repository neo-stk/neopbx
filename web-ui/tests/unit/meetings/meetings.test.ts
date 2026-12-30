// @vitest-environment node
/**
 * The meetings page's logic (lib/meetings/meetings.ts), the room helpers
 * (room.ts) and a meeting session on fakes of the API and the SFU
 * (session.svelte.ts): joining, the lobby, the room's updates, the chat
 * and how a meeting ends.
 */
import { describe, expect, test, vi } from 'vitest';
import type {
	Joined,
	Me,
	Meeting,
	Message,
	Participant,
	Public,
	Question,
	State
} from '../../../src/lib/api/meetings.ts';
import { ApiError } from '../../../src/lib/api/client.ts';
import {
	checkForm,
	formValues,
	meetingTitle,
	parseInvitees,
	toFields
} from '../../../src/lib/meetings/meetings.ts';
import type { BlurState, EndReason, Peer, RoomPort } from '../../../src/lib/meetings/room.ts';
import {
	UPDATE_TOPIC,
	participantIdOf,
	pictureAccountOf,
	readUpdate,
	tileOrder
} from '../../../src/lib/meetings/room.ts';
import type { MediaPrefs } from '../../../src/lib/meetings/media.ts';
import { MeetingSession, type SessionDeps } from '../../../src/lib/meetings/session.svelte.ts';

const t = (key: string, vars?: Record<string, string | number>) =>
	`${key}${vars ? JSON.stringify(vars) : ''}`;

describe('the meetings page', () => {
	test('names a personal room after its owner and every other meeting by its title', () => {
		expect(
			meetingTitle({ kind: 'personal', title: 'personal', organiser: { id: '1', name: 'Anna Berger' } }, t)
		).toBe('meetings.personal_title{"name":"Anna Berger"}');
		expect(meetingTitle({ kind: 'scheduled', title: 'Review', organiser: null }, t)).toBe('Review');
	});

	test('reads invitees as addresses or names with addresses, and refuses what is no address', () => {
		expect(parseInvitees('Kai Lang <Kai@Example.org>\nlea@example.org, "Ben" <ben@example.org>')).toEqual([
			{ email: 'kai@example.org', name: 'Kai Lang' },
			{ email: 'lea@example.org' },
			{ email: 'ben@example.org', name: 'Ben' }
		]);
		expect(parseInvitees('')).toEqual([]);
		expect(parseInvitees('kai at example')).toBeNull();
	});

	test('reads the names it wrote into the form again, also with separators and quotes in them', () => {
		const invitees = ['Lang, Kai', 'Sales; Berlin', 'Kai "K" Lang', 'a\\b, "c"', 'Kai Lang', ''].map(
			(name, i) => ({
				email: `kai${i}@example.org`,
				name
			})
		);
		const text = formValues({ rights: {}, invitees } as unknown as Meeting, 0, 'UTC').invitees;
		expect(parseInvitees(text)?.map((i) => i.name ?? '')).toEqual(invitees.map((i) => i.name));
		expect(parseInvitees('"Lang, Kai" <kai@example.org>, lea@example.org')).toEqual([
			{ email: 'kai@example.org', name: 'Lang, Kai' },
			{ email: 'lea@example.org' }
		]);
	});

	test('refuses a scheduled meeting whose end is not after its start, and a passcode with letters', () => {
		const v = formValues(null, Date.UTC(2026, 11, 6, 9, 30), 'UTC');
		expect(v.starts).toBe('2026-12-06T10:00');
		expect(v.ends).toBe('2026-12-06T11:00');
		expect(checkForm({ ...v, title: 'Review' }, false)).toEqual({});
		expect(checkForm({ ...v, title: 'Review', ends: v.starts }, false).times).toBe(
			'api_errors.meeting_times_invalid'
		);
		expect(checkForm({ ...v, title: '' }, false).title).toBe('api_errors.meeting_title_missing');
		expect(checkForm({ ...v, title: 'x', passcode: '12a4' }, false).passcode).toBe(
			'api_errors.meeting_passcode_invalid'
		);
		// A personal room has no title and no times
		expect(checkForm({ ...v, title: '', ends: v.starts }, true)).toEqual({});
	});

	test('sends times in UTC, the kind only on creation and no title for a personal room', () => {
		const v = { ...formValues(null, Date.UTC(2026, 11, 6, 9, 30), 'Europe/Berlin'), title: ' Review ' };
		const f = toFields(v, false, true, 'Europe/Berlin');
		expect(f).toMatchObject({
			kind: 'scheduled',
			title: 'Review',
			starts_at: '2026-12-06T10:00:00.000Z',
			profile: 'meeting'
		});
		const p = toFields({ ...v, webinar: true }, true, false, 'Europe/Berlin');
		expect(p.title).toBeUndefined();
		expect(p.kind).toBeUndefined();
		expect(p.starts_at).toBeUndefined();
		expect(p.profile).toBe('webinar');
	});
});

function peer(over: Partial<Peer>): Peer {
	return {
		identity: 'participant-1',
		participantId: '1',
		name: 'Anna',
		role: 'participant',
		hand: false,
		local: false,
		speaking: false,
		audioLevel: 0,
		micOn: true,
		cameraOn: true,
		screenOn: false,
		phone: false,
		spotlight: false,
		...over
	};
}

describe('the room helpers', () => {
	test('put a shared screen first, then oneself in the grid, then the others by name', () => {
		const list = [
			peer({ identity: 'c', name: 'Cleo' }),
			peer({ identity: 'me', name: 'Zoe', local: true }),
			peer({ identity: 'b', name: 'Ben', screenOn: true }),
			peer({ identity: 'a', name: 'Ada' })
		];
		expect(tileOrder(list, 'grid', new Map()).map((p) => p.identity)).toEqual(['b', 'me', 'a', 'c']);
	});

	test('put whom an organiser shows large before a shared screen', () => {
		const list = [peer({ name: 'Ben', screenOn: true }), peer({ name: 'Lea', spotlight: true })];
		expect(tileOrder(list, 'grid', new Map()).map((p) => p.name)).toEqual(['Lea', 'Ben']);
	});

	test('show who spoke last large in the speaker layout', () => {
		const list = [peer({ identity: 'a', name: 'Ada' }), peer({ identity: 'c', name: 'Cleo' })];
		const lastSpoke = new Map([
			['c', 20],
			['a', 10]
		]);
		expect(tileOrder(list, 'speaker', lastSpoke)[0]?.identity).toBe('c');
	});

	test('find the participant behind a browser identity or a caller attribute', () => {
		expect(participantIdOf('participant-17', {})).toBe('17');
		expect(participantIdOf('sip_+493023125017', { 'neopbx.participant': '18' })).toBe('18');
		expect(participantIdOf('other', {})).toBe('');
	});

	test('read the server updates and ignore anything else', () => {
		const enc = (v: unknown) => new TextEncoder().encode(JSON.stringify(v));
		expect(readUpdate(enc({ kind: 'lobby' }))?.kind).toBe('lobby');
		expect(readUpdate(new TextEncoder().encode('not json'))).toBeNull();
	});
});

/* A meeting session on fakes */

const now = '2026-12-06T09:00:00.000Z';
const rights = { audio: true, video: true, screen_share: true, chat: true };

function participant(over: Partial<Participant> = {}): Participant {
	return {
		id: '7',
		name: 'Kai',
		role: 'participant',
		state: 'admitted',
		via: 'browser',
		account_id: null,
		phone_number: '',
		hand_raised: false,
		in_room: false,
		recording_unheard: false,
		created_at: now,
		admitted_at: now,
		left_at: null,
		...over
	};
}

const info: Public = {
	title: 'Stand-up',
	kind: 'instant',
	organiser: 'Anna Berger',
	profile: 'meeting',
	needs_passcode: false,
	lobby: true,
	locked: false,
	allow_guests: true,
	wait_for_organiser: false,
	live: true,
	closed: false,
	starts_at: null,
	ends_at: null,
	role: 'participant',
	available: true,
	recording: false,
	viewer_name: ''
};

const state: State = {
	title: 'Stand-up',
	kind: 'instant',
	profile: 'meeting',
	lobby: true,
	locked: false,
	live: true,
	rights,
	number: '123456789',
	url: 'https://pbx.example.com/meet/abc',
	recording: false,
	recording_problem: '',
	features: { dial_out: false, recording: false }
};

class FakeRoom implements RoomPort {
	connected = '';
	sources: string[] = [];
	media: MediaPrefs | null = null;
	private change = new Set<() => void>();
	private data = new Set<(topic: string, p: Uint8Array) => void>();
	private end = new Set<(r: EndReason) => void>();
	list: Peer[] = [
		peer({
			identity: 'participant-7',
			participantId: '7',
			name: 'Kai',
			local: true,
			micOn: false,
			cameraOn: false
		})
	];
	async connect(url: string, token: string) {
		this.connected = `${url} ${token}`;
	}
	async disconnect() {
		this.connected = '';
	}
	async setSource(source: string, on: boolean) {
		this.sources.push(`${source}:${on}`);
		const me = this.list[0]!;
		if (source === 'microphone') me.micOn = on;
		if (source === 'camera') me.cameraOn = on;
	}
	peers() {
		return this.list.map((p) => ({ ...p }));
	}
	onChange(fn: () => void) {
		this.change.add(fn);
		return () => this.change.delete(fn);
	}
	onData(fn: (topic: string, p: Uint8Array) => void) {
		this.data.add(fn);
		return () => this.data.delete(fn);
	}
	onEnded(fn: (r: EndReason) => void) {
		this.end.add(fn);
		return () => this.end.delete(fn);
	}
	async setMedia(prefs: MediaPrefs) {
		this.media = prefs;
	}
	blur: (state: BlurState) => void = () => undefined;
	onBlur(fn: (state: BlurState) => void) {
		this.blur = fn;
		return () => undefined;
	}
	async stats() {
		return { sent_audio: null, sent_video: null, received_audio: null, received_video: null };
	}
	attach() {
		return () => undefined;
	}
	track() {
		return null;
	}
	send(update: unknown) {
		const p = new TextEncoder().encode(JSON.stringify(update));
		this.data.forEach((fn) => fn(UPDATE_TOPIC, p));
	}
	drop(r: EndReason) {
		this.end.forEach((fn) => fn(r));
	}
}

function deps(over: Partial<SessionDeps> = {}) {
	const room = new FakeRoom();
	let meState: Me = { participant: participant({ state: 'waiting', admitted_at: null }), meeting: state };
	let ticks: (() => void)[] = [];
	const calls: string[] = [];
	const d: SessionDeps = {
		info: async () => info,
		join: async (_l, name): Promise<Joined> => {
			calls.push(`join ${name}`);
			return { participant: meState.participant, key: 'k'.repeat(64), connection: null };
		},
		me: async () => meState,
		token: async () => ({
			url: 'wss://pbx.example.com/sfu',
			token: 'tok',
			room: 'r',
			identity: 'participant-7',
			expires_at: now
		}),
		leave: async () => void calls.push('leave'),
		participants: async () => [meState.participant],
		messages: async () => [],
		post: async (_l, _k, body): Promise<Message> => ({
			id: '1',
			participant_id: '7',
			name: 'Kai',
			body,
			file: null,
			created_at: now
		}),
		act: async () => participant(),
		meetingAct: async () => state,
		hand: async (_l, _k, raised) => participant({ hand_raised: raised }),
		dialOut: async () => participant(),
		questions: async () => [],
		ask: async () => [],
		actOnQuestion: async () => [],
		polls: async () => [],
		shown: () => {
			const none = async () => ({ shown: null, pdf: false });
			return {
				read: none,
				board: none,
				file: none,
				end: none,
				turn: none,
				erase: none,
				draw: async () => Promise.reject(new Error('nothing is shown')),
				picture: async () => new Blob()
			};
		},
		startPoll: async () => [],
		vote: async () => [],
		actOnPoll: async () => [],
		sendFile: async (_l, _k, file) => ({
			id: '9',
			participant_id: '7',
			name: 'Kai',
			body: '',
			file: { id: '1', name: file.name, media_type: 'text/plain', size_bytes: file.size },
			created_at: now
		}),
		saveFile: async () => undefined,
		room: async () => room,
		wait: () => new Promise((resolve) => ticks.push(resolve)),
		now: () => 1000,
		...over
	};
	return {
		d,
		room,
		calls,
		admit: () => (meState = { ...meState, participant: participant() }),
		deny: () => (meState = { ...meState, participant: participant({ state: 'denied' }) }),
		tick: async () => {
			const t2 = ticks;
			ticks = [];
			t2.forEach((r) => r());
			await new Promise((r) => setTimeout(r, 0));
			await new Promise((r) => setTimeout(r, 0));
		}
	};
}

describe('a meeting session', () => {
	test('waits in the lobby and enters the room once admitted, with the media chosen', async () => {
		const f = deps();
		const s = new MeetingSession('abc', f.d);
		await s.load();
		expect(s.phase).toBe('prejoin');
		await s.join('Kai', '', { mic: true, camera: false });
		expect(s.phase).toBe('waiting');
		expect(f.room.connected).toBe('');
		await f.tick();
		expect(s.phase).toBe('waiting');
		f.admit();
		await f.tick();
		await new Promise((r) => setTimeout(r, 0));
		expect(s.phase).toBe('live');
		expect(f.room.connected).toBe('wss://pbx.example.com/sfu tok');
		expect(f.room.sources).toEqual(['microphone:true']);
		expect(s.mic).toBe(true);
		s.close();
	});

	test('reads the chat again where a message comes without its text, and counts what is new by part', async () => {
		const said: Message = {
			id: '4',
			participant_id: '9',
			name: '#2',
			body: 'Hello',
			file: null,
			created_at: now
		};
		const q = (over: Partial<Question>): Question => ({
			id: '1',
			name: '#1',
			mine: true,
			body: 'When?',
			state: 'open',
			answer: '',
			votes: 0,
			voted: false,
			created_at: now,
			...over
		});
		let list = [q({})];
		let chat: Message[] = [];
		const f = deps({
			join: async () => ({
				participant: participant(),
				key: 'k',
				connection: { url: '', token: '', room: 'r', identity: 'i', expires_at: now }
			}),
			messages: async () => chat,
			questions: async () => list
		});
		f.admit();
		const s = new MeetingSession('abc', f.d);
		await s.load();
		await s.join('Kai', '', { mic: false, camera: false });
		expect(s.unread).toBe(0);
		chat = [said];
		f.room.send({ kind: 'chat' });
		list = [q({ state: 'answered', answer: 'In May' }), q({ id: '2', mine: false })];
		f.room.send({ kind: 'questions' });
		await vi.waitFor(() => expect(s.news).toEqual({ chat: 1, questions: 1, polls: 0 }));
		s.openPanel('chat');
		expect(s.messages[0]?.body).toBe('Hello');
		expect(s.unread).toBe(1);
		s.openTalk('questions');
		expect(s.unread).toBe(0);
	});

	test('ends as turned away when the organiser denies', async () => {
		const f = deps();
		const s = new MeetingSession('abc', f.d);
		await s.load();
		await s.join('Kai', '', { mic: false, camera: false });
		f.deny();
		await f.tick();
		expect(s.phase).toBe('ended');
		expect(s.ended).toBe('denied');
	});

	test('takes a chat message from the room once and counts it as unread while the chat is closed', async () => {
		const f = deps({
			join: async () => ({
				participant: participant(),
				key: 'k'.repeat(64),
				connection: { url: 'u', token: 't', room: 'r', identity: 'i', expires_at: now }
			})
		});
		const s = new MeetingSession('abc', f.d);
		await s.load();
		await s.join('Kai', '', { mic: false, camera: false });
		const message = { id: '9', participant_id: '3', name: 'Anna', body: 'Hello', created_at: now };
		f.room.send({ kind: 'chat', message });
		f.room.send({ kind: 'chat', message });
		expect(s.messages.map((m) => m.body)).toEqual(['Hello']);
		expect(s.unread).toBe(1);
		s.openPanel('chat');
		expect(s.unread).toBe(0);
		s.close();
	});

	test('lists somebody removed as long as the room still holds them', () => {
		const s = new MeetingSession('abc', deps().d);
		s.roster = [
			participant({ id: '1' }),
			participant({ id: '2', state: 'removed', in_room: true }),
			participant({ id: '3', state: 'removed', in_room: false })
		];
		expect(s.present.map((p) => p.id)).toEqual(['1', '2']);
	});

	test('says why the room ended: removed by an organiser, or the network', async () => {
		const f = deps({
			join: async () => ({
				participant: participant(),
				key: 'k'.repeat(64),
				connection: { url: 'u', token: 't', room: 'r', identity: 'i', expires_at: now }
			})
		});
		const s = new MeetingSession('abc', f.d);
		await s.load();
		await s.join('Kai', '', { mic: false, camera: false });
		f.room.drop('removed');
		expect(s.phase).toBe('ended');
		expect(s.ended).toBe('removed');
		expect(f.room.connected).toBe('');
	});

	test('keeps a webinar participant from the sources the meeting does not allow', async () => {
		const f = deps({
			join: async () => ({
				participant: participant(),
				key: 'k'.repeat(64),
				connection: { url: 'u', token: 't', room: 'r', identity: 'i', expires_at: now }
			}),
			me: async () => ({
				participant: participant(),
				meeting: { ...state, rights: { audio: false, video: false, screen_share: false, chat: true } }
			})
		});
		const s = new MeetingSession('abc', f.d);
		await s.load();
		await s.join('Kai', '', { mic: true, camera: true });
		expect(s.mayUse('microphone')).toBe(false);
		expect(f.room.sources).toEqual([]);
		s.close();
	});

	const connection = { url: 'u', token: 't', room: 'r', identity: 'i', expires_at: now };
	const both = { mic: true, camera: true };
	/** Lets a promise be answered later */
	function later<T>() {
		let resolve!: (v: T) => void;
		const promise = new Promise<T>((done) => (resolve = done));
		return { promise, resolve };
	}

	test('says how the blur of the camera is, and pressing the button again meanwhile cancels it', async () => {
		const f = deps();
		const s = new MeetingSession('abc', f.d);
		await s.load();
		await s.join('Kai', '', { mic: false, camera: false });
		f.admit();
		await f.tick();
		await new Promise((r) => setTimeout(r, 0));
		f.room.blur('starting');
		expect(s.blur).toBe('starting');
		await s.toggle('camera');
		f.room.blur('failed');
		await s.toggle('camera');
		expect(f.room.sources).toEqual(['camera:false', 'camera:true']);
		s.close();
		expect(s.blur).toBeNull();
	});

	test('asks before it turns the camera on for an organiser, and not where it is on or not allowed', async () => {
		const f = deps({
			join: async () => ({
				participant: participant(),
				key: 'k',
				connection: { url: '', token: '', room: 'r', identity: 'i', expires_at: now }
			})
		});
		f.admit();
		const s = new MeetingSession('abc', f.d);
		await s.load();
		await s.join('Kai', '', { mic: false, camera: false });
		f.room.send({ kind: 'ask_camera', name: 'Anna' });
		expect(s.askedBy).toBe('Anna');
		expect(f.room.sources).toEqual([]);
		await s.answerCamera(false);
		expect(s.askedBy).toBeNull();
		expect(f.room.sources).toEqual([]);
		f.room.send({ kind: 'ask_camera', name: 'Anna' });
		await s.answerCamera(true);
		expect(f.room.sources).toEqual(['camera:true']);
		f.room.send({ kind: 'ask_camera', name: 'Anna' });
		expect(s.askedBy).toBeNull();
	});

	test('leaves again when the page went while the server let the person in', async () => {
		const answer = later<Joined>();
		const f = deps({ join: () => answer.promise });
		const s = new MeetingSession('abc', f.d);
		await s.load();
		const joining = s.join('Kai', '', both);
		s.dispose();
		answer.resolve({ participant: participant(), key: 'k'.repeat(64), connection });
		await joining;
		expect(f.calls).toEqual(['leave']);
		expect(f.room.connected).toBe('');
		expect(f.room.sources).toEqual([]);
	});

	test('stays out when the page went while the room loaded or connected', async () => {
		for (const wait of ['room', 'connect'] as const) {
			const step = later<undefined>();
			const f = deps({ join: async () => ({ participant: participant(), key: 'k'.repeat(64), connection }) });
			if (wait === 'room') f.d.room = () => step.promise.then(() => f.room);
			else {
				const connect = f.room.connect.bind(f.room);
				f.room.connect = (url, token) => step.promise.then(() => connect(url, token));
			}
			const s = new MeetingSession('abc', f.d);
			await s.load();
			const joining = s.join('Kai', '', both);
			await new Promise((r) => setTimeout(r, 0));
			expect(s.phase).toBe('connecting');
			s.dispose();
			step.resolve(undefined);
			await joining;
			expect(f.room.connected).toBe('');
			expect(f.room.sources).toEqual([]);
			expect(s.phase).not.toBe('live');
			expect(f.calls).toEqual(['leave']);
		}
	});

	test('says that a recording began since the page opened before anybody joins', async () => {
		let recording = false;
		const { d, calls } = deps({ info: async () => ({ ...info, recording }) });
		const s = new MeetingSession('abc', d);
		await s.load();
		recording = true;
		await s.join('Kai', '', { mic: true, camera: true });
		expect(calls).toEqual([]);
		expect(s.phase).toBe('prejoin');
		expect(s.info?.recording).toBe(true);
		// They know now
		await s.join('Kai', '', { mic: true, camera: true });
		expect(calls).toEqual(['join Kai']);
		s.dispose();
	});

	test('does not enter after Leave in the lobby', async () => {
		const answer = later<Me>();
		const f = deps({ me: () => answer.promise });
		const s = new MeetingSession('abc', f.d);
		await s.load();
		await s.join('Kai', '', both);
		await f.tick();
		await s.leave();
		answer.resolve({ participant: participant(), meeting: state });
		await f.tick();
		expect(s.phase).toBe('ended');
		expect(f.room.connected).toBe('');
	});

	test('can join on a page the browser brought back', async () => {
		const f = deps({ join: async () => ({ participant: participant(), key: 'k'.repeat(64), connection }) });
		const s = new MeetingSession('abc', f.d);
		await s.load();
		s.dispose();
		await s.join('Kai', '', both);
		expect(f.room.sources).toEqual(['microphone:true', 'camera:true']);
		s.close();
	});

	test('shows a missing meeting as not found and a refused join next to the form', async () => {
		const gone = new MeetingSession(
			'nope',
			deps({ info: async () => Promise.reject(new ApiError('none', 404, { code: 'meeting_not_found' })) }).d
		);
		await gone.load();
		expect(gone.phase).toBe('unavailable');
		expect(gone.unavailable).toBe('not_found');
		const f = deps({
			join: async () =>
				Promise.reject(new ApiError('The passcode is not right.', 403, { code: 'meeting_passcode_wrong' }))
		});
		const s = new MeetingSession('abc', f.d);
		await s.load();
		await s.join('Kai', '0000', { mic: false, camera: false });
		expect(s.phase).toBe('prejoin');
		expect(s.error).toBe('The passcode is not right.');
	});
});

describe('pictureAccountOf (#1102)', () => {
	const roster = [
		{ id: '11', account_id: '7' },
		{ id: '12', account_id: null }
	];
	test("a colleague's tile shows their picture to a viewer who joined with an account", () => {
		expect(pictureAccountOf({ account_id: '3' }, roster, '11')).toBe('7');
	});
	test('a guest participant has none; a guest viewer asks for none', () => {
		expect(pictureAccountOf({ account_id: '3' }, roster, '12')).toBeNull();
		expect(pictureAccountOf({ account_id: null }, roster, '11')).toBeNull();
		expect(pictureAccountOf(null, roster, '11')).toBeNull();
		expect(pictureAccountOf({ account_id: '3' }, roster, '')).toBeNull();
		expect(pictureAccountOf({ account_id: '3' }, roster, '99')).toBeNull();
	});
});
