/**
 * What the call screen says about the microphone of a call (P84, P84a): the
 * note while the far end can't hear the person on an emergency call that
 * went out without the microphone, and the action that turns it on while
 * the microphone is not on the call. Every other call shows neither.
 */
import type { CallSnapshot } from '#lib/softphone/types.ts';

export function microphoneView(c: Pick<CallSnapshot, 'microphone_off' | 'microphone_missing'>): {
	off: boolean;
	missing: boolean;
} {
	return { off: c.microphone_off, missing: c.microphone_off && c.microphone_missing };
}
