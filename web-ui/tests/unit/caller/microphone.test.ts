// @vitest-environment node
/**
 * What the call screen says about a call's microphone (P84a): only an
 * emergency call the far end can't hear shows the note, and only while the
 * microphone is not on the call does it offer to turn it on.
 */
import { expect, test } from 'vitest';
import { microphoneView } from '../../../src/lib/caller/microphone.ts';

test('an ordinary call shows neither the note nor the action', () => {
	expect(microphoneView({ microphone_off: false, microphone_missing: false })).toEqual({
		off: false,
		missing: false
	});
});

test('a silent emergency call shows both, a held one with the microphone only the note', () => {
	expect(microphoneView({ microphone_off: true, microphone_missing: true })).toEqual({
		off: true,
		missing: true
	});
	expect(microphoneView({ microphone_off: true, microphone_missing: false })).toEqual({
		off: true,
		missing: false
	});
});
