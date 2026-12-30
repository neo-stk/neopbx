/**
 * Video meetings: /api/meetings (the console: meetings, the personal room,
 * participants, recordings, settings, status) and /api/meet/{link} (the
 * meeting page, by a participant's key). Shapes as in openapi.json
 * (Meeting, MeetingPage, MeetingParticipant, MeetingPublic, MeetingJoined,
 * MeetingConnection, MeetingMe, MeetingState, MeetingMessage,
 * MeetingRecording, MeetingStatus, MeetingSettings, MeetingInvited).
 * docs/meetings.md describes the model.
 */

import * as v from 'valibot';
import { api, wrapped } from './client.ts';
import { pageOf } from './users.ts';

export const KINDS = ['personal', 'scheduled', 'instant'] as const;
export const PROFILES = ['meeting', 'webinar'] as const;
export const ROLES = ['organiser', 'co_organiser', 'participant'] as const;
export const STATES = ['waiting', 'admitted', 'denied', 'removed', 'left'] as const;

export const Rights = v.object({
	audio: v.boolean(),
	video: v.boolean(),
	screen_share: v.boolean(),
	chat: v.boolean()
});
export type Rights = v.InferOutput<typeof Rights>;

export const Invitee = v.object({
	email: v.string(),
	name: v.string(),
	account_id: v.nullable(v.string()),
	role: v.picklist(['participant', 'co_organiser']),
	invited_at: v.nullable(v.string())
});
export type Invitee = v.InferOutput<typeof Invitee>;

export const Meeting = v.object({
	id: v.string(),
	department_id: v.string(),
	organiser: v.nullable(v.object({ id: v.string(), name: v.string() })),
	kind: v.picklist(KINDS),
	title: v.string(),
	description: v.string(),
	link: v.string(),
	url: v.string(),
	number: v.string(),
	has_passcode: v.boolean(),
	/** For the organiser and whoever may change the meeting */
	passcode: v.nullable(v.string()),
	profile: v.picklist(PROFILES),
	lobby: v.boolean(),
	locked: v.boolean(),
	wait_for_organiser: v.boolean(),
	allow_guests: v.boolean(),
	/** The participants do not see each other's names */
	hide_names: v.boolean(),
	rights: Rights,
	starts_at: v.nullable(v.string()),
	ends_at: v.nullable(v.string()),
	time_zone: v.string(),
	live_since: v.nullable(v.string()),
	ended_at: v.nullable(v.string()),
	invitees: v.array(Invitee),
	created_at: v.string(),
	updated_at: v.string()
});
export type Meeting = v.InferOutput<typeof Meeting>;
export const MeetingPage = pageOf(Meeting);
export type MeetingPage = v.InferOutput<typeof MeetingPage>;

export const Participant = v.object({
	id: v.string(),
	name: v.string(),
	role: v.picklist(ROLES),
	state: v.picklist(STATES),
	via: v.picklist(['browser', 'phone']),
	account_id: v.nullable(v.string()),
	phone_number: v.string(),
	hand_raised: v.boolean(),
	in_room: v.boolean(),
	/** A caller who stays muted, as they have not heard yet that the meeting is recorded */
	recording_unheard: v.boolean(),
	created_at: v.string(),
	admitted_at: v.nullable(v.string()),
	left_at: v.nullable(v.string())
});
export type Participant = v.InferOutput<typeof Participant>;
export const ParticipantPage = pageOf(Participant);

export const Public = v.object({
	title: v.string(),
	kind: v.picklist(KINDS),
	organiser: v.string(),
	profile: v.picklist(PROFILES),
	needs_passcode: v.boolean(),
	lobby: v.boolean(),
	locked: v.boolean(),
	allow_guests: v.boolean(),
	wait_for_organiser: v.boolean(),
	live: v.boolean(),
	closed: v.boolean(),
	starts_at: v.nullable(v.string()),
	ends_at: v.nullable(v.string()),
	role: v.picklist(ROLES),
	available: v.boolean(),
	/** Whoever joins now is recorded */
	recording: v.boolean(),
	viewer_name: v.string()
});
export type Public = v.InferOutput<typeof Public>;

export const Connection = v.object({
	url: v.string(),
	token: v.string(),
	room: v.string(),
	identity: v.string(),
	expires_at: v.string()
});
export type Connection = v.InferOutput<typeof Connection>;

export const Joined = v.object({
	participant: Participant,
	key: v.string(),
	connection: v.nullable(Connection)
});
export type Joined = v.InferOutput<typeof Joined>;

export const State = v.object({
	title: v.string(),
	kind: v.picklist(KINDS),
	profile: v.picklist(PROFILES),
	lobby: v.boolean(),
	locked: v.boolean(),
	live: v.boolean(),
	rights: Rights,
	number: v.string(),
	url: v.string(),
	recording: v.boolean(),
	recording_problem: v.picklist(['', 'disk_full', 'not_writable', 'drive_away', 'callers_untold', 'unknown']),
	features: v.object({ dial_out: v.boolean(), recording: v.boolean() })
});
export type State = v.InferOutput<typeof State>;

export const Me = v.object({ participant: Participant, meeting: State });
export type Me = v.InferOutput<typeof Me>;

export const File = v.object({
	id: v.string(),
	name: v.string(),
	media_type: v.string(),
	size_bytes: v.number()
});
export type File = v.InferOutput<typeof File>;

export const Message = v.object({
	id: v.string(),
	participant_id: v.nullable(v.string()),
	name: v.string(),
	body: v.string(),
	file: v.nullable(File),
	created_at: v.string()
});
export type Message = v.InferOutput<typeof Message>;
export const MessagePage = pageOf(Message);

export const Recording = v.object({
	id: v.string(),
	meeting_id: v.string(),
	state: v.picklist(['starting', 'recording', 'done', 'failed']),
	size_bytes: v.number(),
	duration_ms: v.number(),
	started_by: v.string(),
	error: v.string(),
	started_at: v.string(),
	ended_at: v.nullable(v.string())
});
export type Recording = v.InferOutput<typeof Recording>;
export const RecordingPage = pageOf(Recording);

export const Status = v.object({
	on: v.boolean(),
	sfu: v.picklist(['off', 'ok', 'unreachable']),
	dial_in: v.boolean(),
	/** Whether dial-in works now; callers and dial-out are refused unless ok */
	dial_in_state: v.picklist(['off', 'ok', 'fence_down', 'sip_unreachable', 'bus_unreachable']),
	recording: v.boolean(),
	live_meetings: v.number()
});
export type Status = v.InferOutput<typeof Status>;

export const Settings = v.object({
	max_participants: v.number(),
	recording_retention_days: v.number(),
	dial_in_number: v.string()
});
export type Settings = v.InferOutput<typeof Settings>;

export const Invited = v.object({ sent: v.number() });
const Deleted = v.object({ deleted: v.literal(true) });

export interface MeetingFields {
	kind?: 'scheduled' | 'instant';
	title?: string;
	description?: string;
	profile?: (typeof PROFILES)[number];
	lobby?: boolean;
	locked?: boolean;
	wait_for_organiser?: boolean;
	allow_guests?: boolean;
	hide_names?: boolean;
	rights?: Rights;
	starts_at?: string | null;
	ends_at?: string | null;
	time_zone?: string;
	passcode?: string;
	invitees?: { email: string; name?: string; role?: 'participant' | 'co_organiser' }[];
}

export interface MeetingQuery {
	scope?: 'mine' | 'all';
	kind?: string;
	search?: string;
	upcoming?: boolean;
	limit?: number;
	offset?: number;
}

/** GET /api/meetings */
export function listMeetings(q: MeetingQuery, signal?: AbortSignal): Promise<MeetingPage> {
	return api(wrapped(MeetingPage), '/api/meetings', {
		query: { ...q, upcoming: q.upcoming === undefined ? undefined : String(q.upcoming) },
		...(signal ? { signal } : {})
	});
}

/** POST /api/meetings */
export function createMeeting(body: MeetingFields): Promise<Meeting> {
	return api(wrapped(Meeting), '/api/meetings', { method: 'POST', body });
}

/** GET /api/meetings/{id} */
export function getMeeting(id: string): Promise<Meeting> {
	return api(wrapped(Meeting), `/api/meetings/${encodeURIComponent(id)}`);
}

/** PATCH /api/meetings/{id} */
export function updateMeeting(id: string, body: MeetingFields): Promise<Meeting> {
	return api(wrapped(Meeting), `/api/meetings/${encodeURIComponent(id)}`, { method: 'PATCH', body });
}

/** DELETE /api/meetings/{id} */
export async function deleteMeeting(id: string): Promise<void> {
	await api(wrapped(Deleted), `/api/meetings/${encodeURIComponent(id)}`, { method: 'DELETE' });
}

/** GET /api/meetings/personal: 404 meeting_not_found until it is set up */
export function getPersonalRoom(): Promise<Meeting> {
	return api(wrapped(Meeting), '/api/meetings/personal');
}

/** POST /api/meetings/personal */
export function setUpPersonalRoom(): Promise<Meeting> {
	return api(wrapped(Meeting), '/api/meetings/personal', { method: 'POST' });
}

export const Knock = v.object({
	meeting_id: v.string(),
	kind: v.picklist(KINDS),
	title: v.string(),
	link: v.string(),
	/** The first of those who wait; count is how many do */
	waiting: v.array(v.object({ id: v.string(), name: v.string(), via: v.picklist(['browser', 'phone']) })),
	count: v.number()
});
/** One of the person's meetings where people wait and nobody who runs it is there */
export type Knock = v.InferOutput<typeof Knock>;
export const KnockPage = pageOf(Knock);

/** GET /api/meetings/knocks */
export async function listKnocks(): Promise<Knock[]> {
	return (await api(wrapped(KnockPage), '/api/meetings/knocks')).items;
}

/** POST /api/meetings/{id}/participants/{pid}/actions */
export function answerKnock(id: string, pid: string, action: 'admit' | 'deny'): Promise<Participant> {
	return api(
		wrapped(Participant),
		`/api/meetings/${encodeURIComponent(id)}/participants/${encodeURIComponent(pid)}/actions`,
		{ method: 'POST', body: { action } }
	);
}

/** GET /api/meetings/status */
export function meetingsStatus(): Promise<Status> {
	return api(wrapped(Status), '/api/meetings/status');
}

/** GET /api/meetings/settings (server.config) */
export function meetingSettings(): Promise<Settings> {
	return api(wrapped(Settings), '/api/meetings/settings');
}

/** PUT /api/meetings/settings (server.config, step-up) */
export function saveMeetingSettings(body: Settings): Promise<Settings> {
	return api(wrapped(Settings), '/api/meetings/settings', { method: 'PUT', body });
}

/** POST /api/meetings/{id}/invitations */
export function sendInvitations(id: string): Promise<{ sent: number }> {
	return api(wrapped(Invited), `/api/meetings/${encodeURIComponent(id)}/invitations`, {
		method: 'POST',
		body: {}
	});
}

/** GET /api/meetings/{id}/recordings */
export function listRecordings(id: string): Promise<v.InferOutput<typeof RecordingPage>> {
	return api(wrapped(RecordingPage), `/api/meetings/${encodeURIComponent(id)}/recordings`);
}

/** DELETE /api/meetings/recordings/{id} */
export async function deleteRecording(id: string): Promise<void> {
	await api(wrapped(Deleted), `/api/meetings/recordings/${encodeURIComponent(id)}`, { method: 'DELETE' });
}

/** The address of a recording's file */
export function recordingFileURL(id: string): string {
	return `/api/meetings/recordings/${encodeURIComponent(id)}/file`;
}

/** The address of a scheduled meeting's calendar file */
export function invitationFileURL(id: string): string {
	return `/api/meetings/${encodeURIComponent(id)}/invitation.ics`;
}

/* The meeting page: by link, with the participant's key */

const base = (link: string) => `/api/meet/${encodeURIComponent(link)}`;
const keyed = (key: string) => ({ 'X-Meeting-Key': key });

/** GET /api/meet/{link} */
export function meetingInfo(link: string): Promise<Public> {
	return api(wrapped(Public), base(link), { allowAnonymous: true });
}

/** POST /api/meet/{link}/join */
export function joinMeeting(link: string, name: string, passcode: string, guestKey: string): Promise<Joined> {
	return api(wrapped(Joined), `${base(link)}/join`, {
		method: 'POST',
		body: { name, passcode, guest_key: guestKey },
		allowAnonymous: true
	});
}

/** GET /api/meet/{link}/me */
export function meetingMe(link: string, key: string, signal?: AbortSignal): Promise<Me> {
	return api(wrapped(Me), `${base(link)}/me`, {
		headers: keyed(key),
		allowAnonymous: true,
		...(signal ? { signal } : {})
	});
}

/** POST /api/meet/{link}/token */
export function meetingToken(link: string, key: string): Promise<Connection> {
	return api(wrapped(Connection), `${base(link)}/token`, {
		method: 'POST',
		headers: keyed(key),
		allowAnonymous: true
	});
}

/** POST /api/meet/{link}/leave */
export async function leaveMeeting(link: string, key: string): Promise<void> {
	await api(wrapped(Participant), `${base(link)}/leave`, {
		method: 'POST',
		headers: keyed(key),
		allowAnonymous: true,
		keepalive: true
	});
}

export const Check = v.object({ send: Connection, receive: Connection });
/** The two connections of a self test: one sends, one receives */
export type Check = v.InferOutput<typeof Check>;

/** POST /api/meet/{link}/check */
export function startCheck(link: string): Promise<Check> {
	return api(wrapped(Check), `${base(link)}/check`, { method: 'POST', allowAnonymous: true });
}

/** GET /api/meet/{link}/participants */
export async function meetingParticipants(link: string, key: string): Promise<Participant[]> {
	const page = await api(wrapped(ParticipantPage), `${base(link)}/participants`, {
		headers: keyed(key),
		allowAnonymous: true
	});
	return page.items;
}

export type ParticipantAction =
	| 'admit'
	| 'deny'
	| 'remove'
	| 'mute_audio'
	| 'mute_video'
	| 'stop_screen_share'
	| 'make_co_organiser'
	| 'make_participant'
	| 'lower_hand'
	| 'ask_camera'
	| 'spotlight'
	| 'end_spotlight';

/** POST /api/meet/{link}/participants/{pid}/actions */
export function actOnParticipant(
	link: string,
	key: string,
	pid: string,
	action: ParticipantAction
): Promise<Participant> {
	return api(wrapped(Participant), `${base(link)}/participants/${encodeURIComponent(pid)}/actions`, {
		method: 'POST',
		headers: keyed(key),
		body: { action },
		allowAnonymous: true
	});
}

export type MeetingAction = 'admit_all' | 'lock' | 'unlock' | 'end' | 'start_recording' | 'stop_recording';

/** POST /api/meet/{link}/actions */
export function actOnMeeting(link: string, key: string, action: MeetingAction): Promise<State> {
	return api(wrapped(State), `${base(link)}/actions`, {
		method: 'POST',
		headers: keyed(key),
		body: { action },
		allowAnonymous: true
	});
}

/** POST /api/meet/{link}/hand */
export function raiseHand(link: string, key: string, raised: boolean): Promise<Participant> {
	return api(wrapped(Participant), `${base(link)}/hand`, {
		method: 'POST',
		headers: keyed(key),
		body: { raised },
		allowAnonymous: true
	});
}

/** GET /api/meet/{link}/messages */
export async function meetingMessages(link: string, key: string, after = ''): Promise<Message[]> {
	const page = await api(wrapped(MessagePage), `${base(link)}/messages`, {
		headers: keyed(key),
		query: after ? { after } : {},
		allowAnonymous: true
	});
	return page.items;
}

/** POST /api/meet/{link}/messages */
export function postMessage(link: string, key: string, body: string): Promise<Message> {
	return api(wrapped(Message), `${base(link)}/messages`, {
		method: 'POST',
		headers: keyed(key),
		body: { body },
		allowAnonymous: true
	});
}

/** POST /api/meet/{link}/dial-out */
export function dialOut(link: string, key: string, number: string): Promise<Participant> {
	return api(wrapped(Participant), `${base(link)}/dial-out`, {
		method: 'POST',
		headers: keyed(key),
		body: { number },
		allowAnonymous: true
	});
}

export const Question = v.object({
	id: v.string(),
	name: v.string(),
	mine: v.boolean(),
	body: v.string(),
	state: v.picklist(['open', 'answered', 'dismissed']),
	answer: v.string(),
	votes: v.number(),
	voted: v.boolean(),
	created_at: v.string()
});
export type Question = v.InferOutput<typeof Question>;
export const QuestionPage = pageOf(Question);
export type QuestionAction = 'vote' | 'unvote' | 'answer' | 'dismiss' | 'reopen' | 'delete';

export const Poll = v.object({
	id: v.string(),
	question: v.string(),
	several: v.boolean(),
	state: v.picklist(['open', 'closed']),
	/** votes is null while the poll is open, and when only one person voted */
	options: v.array(v.object({ text: v.string(), votes: v.nullable(v.number()) })),
	voters: v.number(),
	voted: v.boolean(),
	/** So few people are there, or voted, that the result can say who chose what */
	few: v.boolean(),
	created_at: v.string()
});
export type Poll = v.InferOutput<typeof Poll>;
export const PollPage = pageOf(Poll);

/** GET and POST /api/meet/{link}/questions..., each answers the list as it is then */
async function questionsAt(link: string, key: string, path = '', body?: unknown): Promise<Question[]> {
	const page = await api(wrapped(QuestionPage), `${base(link)}/questions${path}`, {
		...(body === undefined ? {} : { method: 'POST', body }),
		headers: keyed(key),
		allowAnonymous: true
	});
	return page.items;
}
export const meetingQuestions = (link: string, key: string) => questionsAt(link, key);
export const askQuestion = (link: string, key: string, body: string) => questionsAt(link, key, '', { body });
export const actOnQuestion = (link: string, key: string, id: string, action: QuestionAction, answer = '') =>
	questionsAt(link, key, `/${encodeURIComponent(id)}/actions`, answer ? { action, answer } : { action });

/** GET and POST /api/meet/{link}/polls..., each answers the list as it is then */
async function pollsAt(link: string, key: string, path = '', body?: unknown): Promise<Poll[]> {
	const page = await api(wrapped(PollPage), `${base(link)}/polls${path}`, {
		...(body === undefined ? {} : { method: 'POST', body }),
		headers: keyed(key),
		allowAnonymous: true
	});
	return page.items;
}
export interface NewPoll {
	question: string;
	options: string[];
	several: boolean;
}
export const meetingPolls = (link: string, key: string) => pollsAt(link, key);
export const startPoll = (link: string, key: string, poll: NewPoll) => pollsAt(link, key, '', poll);
export const votePoll = (link: string, key: string, id: string, options: number[]) =>
	pollsAt(link, key, `/${encodeURIComponent(id)}/votes`, { options });
export const actOnPoll = (link: string, key: string, id: string, action: 'close' | 'delete') =>
	pollsAt(link, key, `/${encodeURIComponent(id)}/actions`, { action });

/** The largest file the chat of a meeting takes */
export const MAX_FILE = 32 * 1024 * 1024;

/** POST /api/meet/{link}/files */
export function sendMeetingFile(link: string, key: string, file: Blob, name: string): Promise<Message> {
	const body = new FormData();
	body.append('file', file, name);
	return api(wrapped(Message), `${base(link)}/files`, {
		method: 'POST',
		headers: keyed(key),
		body,
		allowAnonymous: true
	});
}

/** The address of GET /api/meet/{link}/files/{file}, which takes the key as a header */
export const meetingFileRequest = (link: string, key: string, id: string) => ({
	path: `${base(link)}/files/${encodeURIComponent(id)}`,
	headers: keyed(key)
});

/** A line: its colour and width by number, its points as x and y in turn, in ten-thousandths of the page's width */
const shape = { color: v.number(), width: v.number(), points: v.array(v.number()) };
export interface Shape {
	color: number;
	width: number;
	points: number[];
}
export const Stroke = v.object({ id: v.string(), mine: v.boolean(), ...shape });
export type Stroke = v.InferOutput<typeof Stroke>;
export const Shown = v.object({
	id: v.string(),
	kind: v.picklist(['board', 'document']),
	name: v.string(),
	pages: v.number(),
	page: v.number(),
	may_turn: v.boolean(),
	may_draw: v.boolean(),
	strokes: v.array(Stroke)
});
export type Shown = v.InferOutput<typeof Shown>;
export const ShownAnswer = v.object({ shown: v.nullable(Shown), pdf: v.boolean() });
export type ShownAnswer = v.InferOutput<typeof ShownAnswer>;

/** /api/meet/{link}/shown...: what the meeting looks at together; each answers it as it is then */
function shownAt(
	link: string,
	key: string,
	path = '',
	method: 'GET' | 'POST' | 'DELETE' = 'GET',
	body?: unknown
): Promise<ShownAnswer> {
	return api(wrapped(ShownAnswer), `${base(link)}/shown${path}`, {
		method,
		...(body === undefined ? {} : { body }),
		headers: keyed(key),
		allowAnonymous: true
	});
}
const onShown = (id: string) => `/${encodeURIComponent(id)}`;
export const meetingShown = (link: string, key: string) => shownAt(link, key);
export const showBoard = (link: string, key: string) => shownAt(link, key, '/board', 'POST');
export function showMeetingFile(link: string, key: string, file: Blob, name: string): Promise<ShownAnswer> {
	const body = new FormData();
	body.append('file', file, name);
	return shownAt(link, key, '/files', 'POST', body);
}
export const endShown = (link: string, key: string, id: string) => shownAt(link, key, onShown(id), 'DELETE');
export const turnShown = (link: string, key: string, id: string, page: number) =>
	shownAt(link, key, `${onShown(id)}/page`, 'POST', { page });
export const eraseShown = (link: string, key: string, id: string, stroke?: string) =>
	shownAt(link, key, `${onShown(id)}/strokes${stroke ? onShown(stroke) : ''}`, 'DELETE');
export function drawShown(
	link: string,
	key: string,
	id: string,
	page: number,
	shape: Shape
): Promise<Stroke> {
	return api(wrapped(Stroke), `${base(link)}/shown${onShown(id)}/strokes`, {
		method: 'POST',
		headers: keyed(key),
		body: { page, ...shape },
		allowAnonymous: true
	});
}
/** The address of GET /api/meet/{link}/shown/{shown}/pages/{page}, which takes the key as a header */
export const meetingPageRequest = (link: string, key: string, id: string, page: number) => ({
	path: `${base(link)}/shown${onShown(id)}/pages/${page}`,
	headers: keyed(key)
});
