/**
 * One person's session on the meeting page (/meet/[link]): from the page
 * before joining, through the lobby, to the room and out again. The page
 * draws its fields; everything that talks to the server or the SFU goes
 * through the deps, so the unit tests run it with fakes.
 *
 * The participant's key lives in this object only. A reload joins again as
 * a new participant; the old one is marked as left when the page goes.
 */

import type {
	Connection,
	Joined,
	Me,
	MeetingAction,
	Message,
	NewPoll,
	Poll,
	Question,
	QuestionAction,
	Participant,
	ParticipantAction,
	Public,
	State
} from '#lib/api/meetings.ts';
import { ApiError } from '#lib/api/client.ts';
import { poll } from '#lib/state/live.ts';
import { writeMedia, type MediaPrefs } from './media.ts';
import type { Reading } from './stats.ts';
import type { BlurState, EndReason, Layout, Peer, RoomPort, Source } from './room.ts';
import { SharedView, type ShownDeps } from './shown.svelte.ts';
import { UPDATE_TOPIC, readUpdate, tileOrder } from './room.ts';

export interface SessionDeps {
	info(link: string): Promise<Public>;
	join(link: string, name: string, passcode: string): Promise<Joined>;
	me(link: string, key: string): Promise<Me>;
	token(link: string, key: string): Promise<Connection>;
	leave(link: string, key: string): Promise<void>;
	participants(link: string, key: string): Promise<Participant[]>;
	messages(link: string, key: string, after: string): Promise<Message[]>;
	post(link: string, key: string, body: string): Promise<Message>;
	act(link: string, key: string, pid: string, action: ParticipantAction): Promise<Participant>;
	meetingAct(link: string, key: string, action: MeetingAction): Promise<State>;
	hand(link: string, key: string, raised: boolean): Promise<Participant>;
	dialOut(link: string, key: string, number: string): Promise<Participant>;
	questions(link: string, key: string): Promise<Question[]>;
	ask(link: string, key: string, body: string): Promise<Question[]>;
	actOnQuestion(
		link: string,
		key: string,
		id: string,
		action: QuestionAction,
		answer?: string
	): Promise<Question[]>;
	polls(link: string, key: string): Promise<Poll[]>;
	startPoll(link: string, key: string, poll: NewPoll): Promise<Poll[]>;
	vote(link: string, key: string, id: string, options: number[]): Promise<Poll[]>;
	actOnPoll(link: string, key: string, id: string, action: 'close' | 'delete'): Promise<Poll[]>;
	sendFile(link: string, key: string, file: File): Promise<Message>;
	/** Saves a file of the chat on the person's device */
	saveFile(link: string, key: string, file: { id: string; name: string }): Promise<void>;
	/** What the meeting looks at together, for the participant whose key this is then */
	shown(link: string, key: () => string): ShownDeps;
	room(): Promise<RoomPort>;
	/** Waits between two looks at the lobby */
	wait(ms: number): Promise<void>;
	now(): number;
}

export type Phase =
	'loading' | 'unavailable' | 'prejoin' | 'joining' | 'waiting' | 'connecting' | 'live' | 'ended';

/** Why the page shows no meeting */
export type Unavailable = 'not_found' | 'closed' | 'off' | 'error';

/** Why the meeting ended for this person */
export type Ended = EndReason | 'denied';

export type Panel = 'none' | 'people' | 'chat';

/** What the chat's panel shows */
export type Talk = 'chat' | 'questions' | 'polls';

/** What to send when joining */
export interface MediaChoice {
	mic: boolean;
	camera: boolean;
}

/** A line of the captions; the speech part fills them (seam) */
export interface Caption {
	speaker: string;
	text: string;
	at: number;
}

const POLL_MS = 2000;
const ROSTER_MS = 15000;

export class MeetingSession {
	phase = $state<Phase>('loading');
	unavailable = $state<Unavailable | null>(null);
	ended = $state<Ended | null>(null);
	info = $state.raw<Public | null>(null);
	/** A sentence for the last failure, near where it happened */
	error = $state<string | null>(null);
	me = $state.raw<Participant | null>(null);
	meeting = $state.raw<State | null>(null);
	peers = $state.raw<Peer[]>([]);
	roster = $state.raw<Participant[]>([]);
	messages = $state.raw<Message[]>([]);
	questions = $state.raw<Question[]>([]);
	polls = $state.raw<Poll[]>([]);
	talk = $state<Talk>('chat');
	/** What came since the person last looked, by part of the panel */
	news = $state<Record<Talk, number>>({ chat: 0, questions: 0, polls: 0 });
	layout = $state<Layout>('grid');
	panel = $state<Panel>('none');
	mic = $state(false);
	camera = $state(false);
	screen = $state(false);
	captions = $state.raw<Caption[]>([]);
	busy = $state(false);
	/** Who asks this person to turn their camera on; only they turn it on */
	askedBy = $state<string | null>(null);
	/** What to say about the blur of the own camera */
	blur = $state<BlurState>(null);

	readonly link: string;
	/** The document or whiteboard everybody looks at */
	readonly shared: SharedView;
	private deps: SessionDeps;
	private key = '';
	private room: RoomPort | null = null;
	private offs: (() => void)[] = [];
	// Read only through tiles, which the peers' changes recompute
	// eslint-disable-next-line svelte/prefer-svelte-reactivity
	private lastSpoke = new Map<string, number>();
	private stopRoster: (() => void) | null = null;
	private stopped = false;

	constructor(link: string, deps: SessionDeps) {
		this.link = link;
		this.deps = deps;
		this.shared = new SharedView(deps.shown(link, () => this.key));
	}

	/** The person left or the page went: whatever still waits must not go on */
	private get over(): boolean {
		return this.stopped || this.phase === 'ended';
	}

	/** Organisers and co-organisers run the meeting */
	get organises(): boolean {
		return this.me?.role === 'organiser' || this.me?.role === 'co_organiser';
	}

	/** Who waits in the lobby, for organisers */
	get lobby(): Participant[] {
		return this.roster.filter((p) => p.state === 'waiting');
	}

	/** Who is in the meeting, with somebody removed whom the room still holds */
	get present(): Participant[] {
		return this.roster.filter((p) => p.state === 'admitted' || (p.state === 'removed' && p.in_room));
	}

	/** The tiles in the order the layout shows them */
	get tiles(): Peer[] {
		return tileOrder(this.peers, this.layout, this.lastSpoke);
	}

	/** The one of the others to look at while there is room for one: a shared screen, or who spoke last */
	get speaker(): Peer | null {
		const order = tileOrder(this.peers, 'speaker', this.lastSpoke);
		return order.find((p) => !p.local) ?? order[0] ?? null;
	}

	/** Reads the meeting behind the link */
	async load(): Promise<void> {
		this.phase = 'loading';
		try {
			const info = await this.deps.info(this.link);
			this.info = info;
			if (info.closed) return this.unavailableAs('closed');
			if (!info.available) return this.unavailableAs('off');
			this.phase = 'prejoin';
		} catch (err) {
			this.unavailableAs(err instanceof ApiError && err.status === 404 ? 'not_found' : 'error');
			this.error = message(err);
		}
	}

	private unavailableAs(why: Unavailable) {
		this.unavailable = why;
		this.phase = 'unavailable';
	}

	/** Joins with a name, the passcode when needed, and the media to send */
	async join(name: string, passcode: string, media: MediaChoice): Promise<void> {
		if (this.phase !== 'prejoin') return;
		this.phase = 'joining';
		this.error = null;
		// The browser may bring back a page that had gone
		this.stopped = false;
		if (this.info && !this.info.recording) {
			// A recording that began since the page opened is said before joining
			const now = await this.deps.info(this.link).catch(() => null);
			if (now?.recording) {
				this.info = now;
				this.phase = 'prejoin';
				return;
			}
		}
		try {
			const j = await this.deps.join(this.link, name, passcode);
			if (this.over) {
				this.phase = 'prejoin';
				await this.deps.leave(this.link, j.key).catch(() => undefined);
				return;
			}
			this.key = j.key;
			this.me = j.participant;
			if (j.connection) {
				await this.enter(j.connection, media);
				return;
			}
			this.phase = 'waiting';
			void this.waitInLobby(media);
		} catch (err) {
			// Left while it still connected
			if (this.ended) return;
			this.error = message(err);
			this.phase = 'prejoin';
		}
	}

	/** Asks on in a hidden tab too: whoever waits in another tab is let in there (web-ui/README.md, "Live data") */
	private async waitInLobby(media: MediaChoice) {
		while (this.phase === 'waiting' && !this.stopped) {
			await this.deps.wait(POLL_MS);
			if (this.phase !== 'waiting' || this.stopped) return;
			try {
				const m = await this.deps.me(this.link, this.key);
				if (this.over) return;
				this.me = m.participant;
				this.meeting = m.meeting;
				if (m.participant.state === 'admitted') {
					const conn = await this.deps.token(this.link, this.key);
					if (!this.over) await this.enter(conn, media);
					return;
				}
				if (m.participant.state !== 'waiting') {
					this.finish(m.participant.state === 'denied' ? 'denied' : 'removed');
					return;
				}
			} catch (err) {
				if (err instanceof ApiError && err.code === 'meeting_key_invalid') {
					this.finish('ended');
					return;
				}
				// A lost connection: look again next time
			}
		}
	}

	private async enter(conn: Connection, media: MediaChoice) {
		this.phase = 'connecting';
		const room = await this.deps.room();
		if (this.over) return void room.disconnect().catch(() => undefined);
		this.room = room;
		this.offs.push(
			room.onChange(() => this.syncPeers()),
			room.onData((topic, payload) => this.onData(topic, payload)),
			room.onEnded((reason) => this.finish(reason)),
			room.onBlur((state) => (this.blur = state))
		);
		try {
			await room.connect(conn.url, conn.token);
		} catch (err) {
			if (this.over) return;
			this.error = message(err);
			this.finish('network');
			return;
		}
		// close() hung up already, but the room may have connected after that
		if (this.over) return void room.disconnect().catch(() => undefined);
		this.phase = 'live';
		await this.refresh();
		for (const [source, on] of [
			['microphone', media.mic],
			['camera', media.camera]
		] as const) {
			if (on && !this.over && this.mayUse(source)) await this.setSource(source, true);
		}
		if (this.over) return;
		this.syncPeers();
		// The room's messages bring every change; this catches one that got lost
		this.stopRoster = poll(() => this.refreshRoster(), {
			every: ROSTER_MS,
			immediate: false,
			essential: true
		});
	}

	/** Whether this participant may send a source */
	mayUse(source: Source): boolean {
		if (this.organises) return true;
		const r = this.meeting?.rights;
		if (!r) return true;
		return source === 'microphone' ? r.audio : source === 'camera' ? r.video : r.screen_share;
	}

	private syncPeers() {
		if (!this.room) return;
		const now = this.deps.now();
		const peers = this.room.peers();
		for (const p of peers) if (p.speaking) this.lastSpoke.set(p.identity, now);
		this.peers = peers;
		const local = peers.find((p) => p.local);
		if (local) {
			this.mic = local.micOn;
			this.camera = local.cameraOn;
			if (this.camera) this.askedBy = null;
			this.screen = local.screenOn;
		}
	}

	private onData(topic: string, payload: Uint8Array) {
		if (topic !== UPDATE_TOPIC) return;
		const u = readUpdate(payload);
		if (!u) return;
		if (u.kind === 'chat') {
			// Without the message where names are hidden: read as this person may
			if (u.message) this.addMessages([u.message]);
			else void this.refreshChat();
			return;
		}
		if (u.kind === 'questions') return void this.refreshQuestions();
		if (u.kind === 'polls') return void this.refreshPolls();
		if (u.kind === 'shown' || u.kind === 'stroke' || u.kind === 'erased') return this.shared.update(u);
		if (u.kind === 'ask_camera') {
			if (!this.camera && this.mayUse('camera')) this.askedBy = u.name ?? '';
			return;
		}
		if (u.kind === 'lobby' || u.kind === 'participants') void this.refreshRoster();
		if (u.kind === 'meeting' || u.kind === 'recording' || u.kind === 'participants') void this.refreshMe();
	}

	private addMessages(list: readonly Message[]) {
		// eslint-disable-next-line svelte/prefer-svelte-reactivity
		const seen = new Set(this.messages.map((m) => m.id));
		const fresh = list.filter((m) => !seen.has(m.id));
		if (!fresh.length) return;
		this.messages = [...this.messages, ...fresh];
		this.count('chat', fresh.filter((m) => m.participant_id !== this.me?.id).length);
	}

	/** Everything new in the chat's panel */
	get unread(): number {
		return this.news.chat + this.news.questions + this.news.polls;
	}

	private count(talk: Talk, more: number) {
		if (more > 0 && (this.panel !== 'chat' || this.talk !== talk)) this.news[talk] += more;
	}

	private setQuestions(list: Question[]) {
		const had = this.questions;
		this.questions = list;
		// To who runs the meeting a question is news, to the others an answer to theirs
		this.count(
			'questions',
			list.filter((q) => {
				const was = had.find((h) => h.id === q.id);
				return this.organises ? !was && !q.mine : q.mine && q.state === 'answered' && was?.state === 'open';
			}).length
		);
	}

	private setPolls(list: Poll[]) {
		const had = this.polls;
		this.polls = list;
		this.count(
			'polls',
			list.filter(
				(p) => had.find((h) => h.id === p.id)?.state !== p.state && !(this.organises && p.state === 'open')
			).length
		);
	}

	async refreshQuestions(): Promise<void> {
		if (!this.key) return;
		await this.deps.questions(this.link, this.key).then(
			(l) => this.setQuestions(l),
			() => undefined
		);
	}

	async refreshPolls(): Promise<void> {
		if (!this.key) return;
		await this.deps.polls(this.link, this.key).then(
			(l) => this.setPolls(l),
			() => undefined
		);
	}

	ask(body: string): Promise<boolean> {
		return this.run(async () => this.setQuestions(await this.deps.ask(this.link, this.key, body)));
	}

	actOnQuestion(id: string, action: QuestionAction, answer = ''): Promise<boolean> {
		return this.run(async () =>
			this.setQuestions(await this.deps.actOnQuestion(this.link, this.key, id, action, answer))
		);
	}

	startPoll(poll: NewPoll): Promise<boolean> {
		return this.run(async () => this.setPolls(await this.deps.startPoll(this.link, this.key, poll)));
	}

	vote(id: string, options: number[]): Promise<boolean> {
		return this.run(async () => this.setPolls(await this.deps.vote(this.link, this.key, id, options)));
	}

	actOnPoll(id: string, action: 'close' | 'delete'): Promise<boolean> {
		return this.run(async () => this.setPolls(await this.deps.actOnPoll(this.link, this.key, id, action)));
	}

	sendFile(file: File): Promise<boolean> {
		return this.run(async () => this.addMessages([await this.deps.sendFile(this.link, this.key, file)]));
	}

	saveFile(file: { id: string; name: string }): Promise<boolean> {
		return this.run(() => this.deps.saveFile(this.link, this.key, file));
	}

	/** Does something with what the meeting looks at */
	share(fn: (view: SharedView) => Promise<void>): Promise<boolean> {
		return this.run(() => fn(this.shared));
	}

	/** The name of a tile: the list has it where the room only has a place ("#3") */
	nameOf(peer: Peer): string {
		return this.roster.find((p) => p.id === peer.participantId)?.name ?? peer.name;
	}

	/** Reads the participant, the meeting, the roster and the chat again */
	async refresh(): Promise<void> {
		await Promise.all([
			this.refreshMe(),
			this.refreshRoster(),
			this.refreshChat(),
			this.refreshQuestions(),
			this.refreshPolls(),
			this.shared.refresh()
		]);
	}

	async refreshMe(): Promise<void> {
		if (!this.key) return;
		try {
			const m = await this.deps.me(this.link, this.key);
			this.me = m.participant;
			this.meeting = m.meeting;
			if (m.participant.state === 'removed') this.finish('removed');
		} catch (err) {
			if (err instanceof ApiError && err.code === 'meeting_key_invalid') this.finish('ended');
		}
	}

	async refreshRoster(): Promise<void> {
		if (!this.key || this.phase !== 'live') return;
		try {
			this.roster = await this.deps.participants(this.link, this.key);
		} catch {
			// The next update or the timer reads it again
		}
	}

	async refreshChat(): Promise<void> {
		if (!this.key) return;
		try {
			const last = this.messages.at(-1)?.id ?? '';
			this.addMessages(await this.deps.messages(this.link, this.key, last));
		} catch {
			// The next message brings it
		}
	}

	/** Turns a source on or off; a refusal of the browser is the error */
	async setSource(source: Source, on: boolean): Promise<void> {
		if (!this.room) return;
		this.error = null;
		try {
			await this.room.setSource(source, on);
		} catch (err) {
			if (!this.over) this.error = message(err);
		}
		this.syncPeers();
	}

	/** Devices, quality and sound from now on; kept for the next meeting */
	async setMedia(prefs: MediaPrefs): Promise<void> {
		writeMedia(prefs);
		this.error = null;
		try {
			await this.room?.setMedia(prefs);
		} catch (err) {
			if (!this.over) this.error = message(err);
		}
		this.syncPeers();
	}

	/** The counters of what this browser sends and receives; null out of a meeting */
	async stats(): Promise<Reading | null> {
		return (await this.room?.stats()) ?? null;
	}

	/** The answer to an organiser who asks for the camera */
	async answerCamera(on: boolean): Promise<void> {
		this.askedBy = null;
		if (on && !this.camera) await this.setSource('camera', true);
	}

	toggle(source: Source): Promise<void> {
		const on =
			source === 'microphone'
				? this.mic
				: source === 'camera'
					? this.camera || this.blur === 'starting'
					: this.screen;
		return this.setSource(source, !on);
	}

	openPanel(panel: Panel) {
		this.panel = this.panel === panel ? 'none' : panel;
		if (this.panel === 'chat') this.news[this.talk] = 0;
	}

	openTalk(talk: Talk) {
		this.talk = talk;
		this.news[talk] = 0;
	}

	/** An organiser's action on a participant; the server says what failed */
	async act(pid: string, action: ParticipantAction): Promise<boolean> {
		return this.run(async () => {
			await this.deps.act(this.link, this.key, pid, action);
			await this.refreshRoster();
		});
	}

	async meetingAct(action: MeetingAction): Promise<boolean> {
		return this.run(async () => {
			this.meeting = await this.deps.meetingAct(this.link, this.key, action);
			if (action === 'end') this.finish('ended');
			else await this.refreshRoster();
		});
	}

	async raiseHand(raised: boolean): Promise<boolean> {
		return this.run(async () => {
			this.me = await this.deps.hand(this.link, this.key, raised);
		});
	}

	async send(text: string): Promise<boolean> {
		const body = text.trim();
		if (!body) return false;
		return this.run(async () => {
			this.addMessages([await this.deps.post(this.link, this.key, body)]);
		});
	}

	async dialOut(number: string): Promise<boolean> {
		return this.run(async () => {
			await this.deps.dialOut(this.link, this.key, number);
			await this.refreshRoster();
		});
	}

	private async run(fn: () => Promise<void>): Promise<boolean> {
		this.busy = true;
		this.error = null;
		try {
			await fn();
			return true;
		} catch (err) {
			this.error = message(err);
			return false;
		} finally {
			this.busy = false;
		}
	}

	/** Leaves the meeting */
	async leave(): Promise<void> {
		const key = this.key;
		this.finish('left');
		if (key) await this.deps.leave(this.link, key).catch(() => undefined);
	}

	/** Adds a caption line; the speech part's seam */
	pushCaption(c: Caption) {
		this.captions = [...this.captions.slice(-4), c];
	}

	/** The media track of a peer, for level meters and tests */
	track(identity: string, source: Source): MediaStreamTrack | null {
		return this.room?.track(identity, source) ?? null;
	}

	attach(identity: string, source: 'camera' | 'screen_share', el: HTMLVideoElement): () => void {
		return this.room?.attach(identity, source, el) ?? (() => undefined);
	}

	private finish(reason: Ended) {
		if (this.phase === 'ended') return;
		this.ended = reason;
		this.phase = 'ended';
		this.close();
	}

	/** Stops everything; the page calls it when it goes */
	close() {
		this.stopped = this.phase === 'ended' || this.stopped;
		this.stopRoster?.();
		this.stopRoster = null;
		for (const off of this.offs) off();
		this.offs = [];
		this.blur = null;
		this.shared.close();
		const room = this.room;
		this.room = null;
		if (room) void room.disconnect().catch(() => undefined);
	}

	/** Leaves for good when the page goes away */
	dispose() {
		this.stopped = true;
		if (this.key && this.phase !== 'ended') void this.deps.leave(this.link, this.key).catch(() => undefined);
		this.close();
	}
}

function message(err: unknown): string {
	return err instanceof Error && err.message ? err.message : String(err);
}
