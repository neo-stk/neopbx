/**
 * The caller's keyboard map as one pure function: what a key does in the
 * state the caller is in. The layout calls it on every keydown and carries
 * out the answer (docs/caller-design.md has the table).
 *
 *   digits, * and #   type into the field, or send tones (in a call on the desktop)
 *   + and letters     type into the field (letters on the desktop)
 *   Backspace         delete the last character
 *   Enter             what Enter in the field does (call a number, open a person); answer a ringing call
 *   M, H              mute, hold (in a call)
 *   Escape            close a sheet (the sheet does it), decline a ringing call (not while typing),
 *                     ask, then hang up on a second Escape within 2 seconds
 *   Ctrl+K, Cmd+K     go to the field (desktop)
 */

export interface KeyState {
	/** Not a phone: the field stands above every page, letters and tones come from the keyboard */
	desktop: boolean;
	/** A sheet or dialog is open: it handles the keys itself */
	layer: boolean;
	/** Focus is in a field, a select or a text area */
	typing: boolean;
	/** Focus is on a button that is not a dial key */
	onButton: boolean;
	ringing: boolean;
	inCall: boolean;
	/** The call is a fax: the machines talk, so no key mutes, holds or sends tones; Escape twice still hangs up */
	fax?: boolean;
	/** The field, or on a phone the keypad, is there to take keys */
	dialing: boolean;
	hasNumber: boolean;
	/** When Escape was pressed in a call before, ms; 0 for never */
	escapeAt: number;
	now: number;
}

export type KeyAction =
	| { do: 'none' }
	| { do: 'search' }
	| { do: 'digit'; key: string }
	| { do: 'letter'; key: string }
	| { do: 'tone'; key: string }
	| { do: 'erase' }
	| { do: 'enter' }
	| { do: 'answer' }
	| { do: 'decline' }
	| { do: 'mute' }
	| { do: 'hold' }
	| { do: 'arm_hangup' }
	| { do: 'hangup' };

/** How long a first Escape in a call waits for the second */
export const HANGUP_CONFIRM_MS = 2000;

export interface KeyInput {
	key: string;
	ctrl: boolean;
	meta: boolean;
	alt: boolean;
	/** Something took the key already, such as a sheet that closed on Escape */
	handled?: boolean;
}

export function keyAction(e: KeyInput, s: KeyState): KeyAction {
	if (e.handled) return { do: 'none' };
	if ((e.ctrl || e.meta) && !e.alt && e.key.toLowerCase() === 'k')
		return s.desktop ? { do: 'search' } : { do: 'none' };
	if (e.ctrl || e.meta || e.alt || s.layer) return { do: 'none' };
	if (e.key === 'Escape') {
		// Somebody who types means their text, not the call
		if (s.typing) return { do: 'none' };
		if (s.ringing) return { do: 'decline' };
		if (s.inCall) return s.now - s.escapeAt <= HANGUP_CONFIRM_MS ? { do: 'hangup' } : { do: 'arm_hangup' };
		return { do: 'none' };
	}
	if (s.typing) return { do: 'none' };
	if (s.ringing && !s.inCall) return e.key === 'Enter' && !s.onButton ? { do: 'answer' } : { do: 'none' };
	if (s.inCall) {
		if (s.fax) return { do: 'none' };
		const k = e.key.toLowerCase();
		if (k === 'm') return { do: 'mute' };
		if (k === 'h') return { do: 'hold' };
		if (s.desktop && /^[0-9*#]$/.test(e.key)) return { do: 'tone', key: e.key };
		return { do: 'none' };
	}
	if (!s.dialing) return { do: 'none' };
	if (/^[0-9+*#]$/.test(e.key)) return { do: 'digit', key: e.key };
	if (s.desktop && /^\p{L}$/u.test(e.key)) return { do: 'letter', key: e.key };
	if (s.desktop && e.key === ' ' && s.hasNumber && !s.onButton) return { do: 'letter', key: ' ' };
	if (e.key === 'Backspace') return { do: 'erase' };
	if (e.key === 'Enter' && s.hasNumber && !s.onButton) return { do: 'enter' };
	return { do: 'none' };
}
