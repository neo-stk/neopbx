/**
 * The plain shapes the call components take. A container (CallHost in the
 * layout, the kit, a test) fills them from the softphone; the components
 * draw them and call back. docs/caller-design.md lists which part fills
 * which member.
 */

import type { CallFax } from '#lib/api/calls.ts';
import type { QualityLevel } from './quality.ts';

/** One call as the call screen draws it */
export interface CallView {
	/** With the emergency service: the person stays on the call: it is not handed on and nobody is added */
	emergency?: boolean;
	id: string;
	/** The name, or the number when no name is known */
	name: string;
	/** The number under the name when a name is known, '' when the name is the number */
	meta: string;
	/** The other side's number as dialled, '' when hidden: it finds a colleague's picture */
	number?: string;
	/** Talking time in seconds, null before the answer */
	seconds: number | null;
	/** A word for a call that is not talking yet ("Calling", "Ringing"), '' once it talks */
	stateWord: string;
	held: boolean;
	/** Seconds on hold, null when not held */
	heldSeconds: number | null;
	muted: boolean;
	/** Seconds since the connection broke, null while it is fine */
	reconnectingSeconds: number | null;
	quality: QualityLevel;
	/** The sentence of a weak call, '' when it is not weak */
	weakText: string;
	/** Seconds since recording started, null when not recording */
	recordingSeconds: number | null;
	/** The controls only work once the call talks */
	talking: boolean;
	/** The call went to another of your devices: its name; null while here (several devices part) */
	movedTo: string | null;
	/** The call is a fax: the box, the direction and the pages so far; null for a voice call (#1451) */
	fax?: FaxCallView | null;
	/** The number your outside call really shows, when you can show more than one; '' otherwise (#402) */
	shown?: string;
}

/** A fax call on the call screen */
export interface FaxCallView {
	direction: 'in' | 'out';
	/** The box's name */
	box: string;
	/** The page being sent or received, null before the first */
	page: number | null;
	/** A sent fax's page count, 0 for a received one */
	pages: number;
	/** The server's own words for it: how far that page is (lib/fax/FaxCallPace.svelte) */
	fax?: CallFax;
}

/** The call waiting on hold while another one is up */
export interface ParkedView {
	id: string;
	name: string;
	heldSeconds: number;
}

/** A call that rings */
export interface RingingView {
	id: string;
	name: string;
	/** The number and what the phonebook knows, '' for a hidden number */
	detail: string;
	/** Which line or number was called ("Incoming on the Support line"), '' when not known */
	line: string;
	/** The caller's number as it came, '' when hidden: it finds a colleague's picture */
	number?: string;
}

/** What the call screen offers, from what the server can do */
export interface CallFeatures {
	record: boolean;
	join: boolean;
	/** Move this call to another device: false hides the row (several devices part) */
	move: boolean;
	/** The mini window can open */
	mini: boolean;
	/** The Keypad control: where the dial pad is not on the screen (the phone layout) */
	keypad: boolean;
	/** Tooltips with the keys (the desktop) */
	tips: boolean;
	/** Take as fax: an answered call from outside, for a person with a fax box of their own */
	takeFax?: boolean;
}

/** The door station on a call, for a person who may open it (docs/doors.md) */
export interface DoorView {
	/** The server's id of the call, for the camera */
	call: string;
	name: string;
	/** The call is answered and the door has a code */
	canOpen: boolean;
	camera: boolean;
	/** The door's code is on its way, or went out a moment ago */
	state: 'shut' | 'opening' | 'opened';
}

/**
 * The pictures of a call between two web devices that may carry video
 * (#396): the camera toggle next to Mute, the far picture large and the
 * own small in a corner.
 */
export interface VideoView {
	/** The person's camera is on */
	on: boolean;
	/** The camera is being turned on or off */
	busy: boolean;
	own: MediaStream | null;
	far: MediaStream | null;
}
