/**
 * The meeting page's port to the SFU: what the page needs from a room,
 * independent of the library behind it (livekit.ts is the real one; the
 * unit tests use a fake). Framework-free; session.svelte.ts holds the
 * state the page draws.
 */

import type { File, Stroke } from '#lib/api/meetings.ts';
import type { MediaPrefs } from './media.ts';
import type { Reading } from './stats.ts';

/** A source a participant sends */
export type Source = 'camera' | 'microphone' | 'screen_share';

/** One participant as the room sees it */
export interface Peer {
	/** The SFU identity: participant-<id> for browsers, LiveKit SIP's for callers */
	identity: string;
	/** The meeting participant's id (the server's), '' when unknown */
	participantId: string;
	name: string;
	role: 'organiser' | 'co_organiser' | 'participant';
	hand: boolean;
	local: boolean;
	speaking: boolean;
	audioLevel: number;
	micOn: boolean;
	cameraOn: boolean;
	screenOn: boolean;
	phone: boolean;
	/** An organiser shows them large to everybody */
	spotlight: boolean;
}

/** How a room ended for this browser */
export type EndReason = 'left' | 'removed' | 'ended' | 'network' | 'other';

export interface DeviceChoice {
	deviceId: string;
	label: string;
}

/** starting: the camera waits for it; failed, slow: the camera is off for it; null: nothing to say */
export type BlurState = 'starting' | 'failed' | 'slow' | null;

export interface RoomPort {
	connect(url: string, token: string): Promise<void>;
	disconnect(): Promise<void>;
	setSource(source: Source, on: boolean): Promise<void>;
	/** Takes devices, quality and sound from now on, also for what is on already */
	setMedia(prefs: MediaPrefs): Promise<void>;
	/** The counters of what this browser sends and receives */
	stats(): Promise<Reading>;
	peers(): Peer[];
	/** Called after any change of who is there and what they send */
	onChange(fn: () => void): () => void;
	/** Data the server sends into the room, by topic */
	onData(fn: (topic: string, payload: Uint8Array) => void): () => void;
	onEnded(fn: (reason: EndReason) => void): () => void;
	/** How the blur of the own camera is; no picture is sent unless it is null */
	onBlur(fn: (state: BlurState) => void): () => void;
	/** Shows a peer's camera or screen in a video element; returns the undo */
	attach(identity: string, source: 'camera' | 'screen_share', el: HTMLVideoElement): () => void;
	/** A peer's media track of a source, for tests and level meters */
	track(identity: string, source: Source): MediaStreamTrack | null;
}

/** The attribute and identity rules of docs/meetings.md */
export const IDENTITY_PREFIX = 'participant-';
export const ATTR_PARTICIPANT = 'neopbx.participant';
export const ATTR_ROLE = 'neopbx.role';
export const ATTR_HAND = 'neopbx.hand';
export const ATTR_SPOTLIGHT = 'neopbx.spotlight';
export const UPDATE_TOPIC = 'neopbx.update';

/**
 * The account whose profile picture a tile shows for a participant (#1102):
 * theirs when they joined with an account and the viewer did too. A guest's
 * browser has no session to load pictures with, and a guest has no picture.
 */
export function pictureAccountOf(
	me: { account_id: string | null } | null,
	roster: readonly { id: string; account_id: string | null }[],
	participantId: string
): string | null {
	if (!me?.account_id || !participantId) return null;
	return roster.find((p) => p.id === participantId)?.account_id ?? null;
}

/** The server's participant id of an SFU participant */
export function participantIdOf(identity: string, attributes: Record<string, string>): string {
	const attr = attributes[ATTR_PARTICIPANT];
	if (attr) return attr;
	return identity.startsWith(IDENTITY_PREFIX) ? identity.slice(IDENTITY_PREFIX.length) : '';
}

export function roleOf(attributes: Record<string, string>): Peer['role'] {
	const r = attributes[ATTR_ROLE];
	return r === 'organiser' || r === 'co_organiser' ? r : 'participant';
}

export type Layout = 'grid' | 'speaker';

/**
 * The order of the tiles: whom an organiser shows large, then a shared
 * screen, then the local
 * participant in grid view (in speaker view the one speaking leads), then
 * the others by who spoke last and name.
 */
export function tileOrder(
	peers: readonly Peer[],
	layout: Layout,
	lastSpoke: ReadonlyMap<string, number>
): Peer[] {
	const score = (p: Peer) => lastSpoke.get(p.identity) ?? 0;
	return [...peers].sort((a, b) => {
		if (a.spotlight !== b.spotlight) return a.spotlight ? -1 : 1;
		if (a.screenOn !== b.screenOn) return a.screenOn ? -1 : 1;
		if (layout === 'speaker') {
			const d = score(b) - score(a);
			if (d !== 0) return d;
		} else if (a.local !== b.local) return a.local ? -1 : 1;
		return a.name.localeCompare(b.name);
	});
}

/** What a server update in the room asks the page to read again */
export interface Update {
	kind:
		| 'lobby'
		| 'participants'
		| 'chat'
		| 'meeting'
		| 'recording'
		| 'ask_camera'
		| 'questions'
		| 'polls'
		| 'shown'
		| 'stroke'
		| 'erased';
	/** What a line drawn or taken off is on */
	shown?: string;
	page?: number;
	stroke?: Stroke;
	erased?: string;
	/** Who asks, for ask_camera */
	name?: string;
	message?: {
		id: string;
		participant_id: string | null;
		name: string;
		body: string;
		file: File | null;
		created_at: string;
	};
}

export function readUpdate(payload: Uint8Array): Update | null {
	try {
		const u = JSON.parse(new TextDecoder().decode(payload)) as Update;
		if (!u || typeof u.kind !== 'string') return null;
		return u;
	} catch {
		return null;
	}
}
