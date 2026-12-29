// @vitest-environment node
/**
 * Turning on the microphone of an emergency call that went out without it
 * says why it failed (P84b (4)): the browser blocks it, there is no
 * microphone, or another program holds it.
 */
import { describe, expect, test } from 'vitest';
import { ui } from '../../../src/lib/caller/ui.svelte.ts';
import type { SoftphoneState } from '../../../src/lib/softphone/softphone.svelte.ts';
import { microphoneProblem } from '../../../src/lib/softphone/media.ts';
import { SoftphoneError } from '../../../src/lib/softphone/types.ts';
import { caller } from '../../../src/lib/webcaller/caller.svelte.ts';

const named = (name: string) => Object.assign(new Error(name), { name });

describe('a microphone that does not open', () => {
	test('the browser says why, and the softphone keeps it', () => {
		expect(microphoneProblem(named('NotFoundError'))).toBe('missing');
		expect(microphoneProblem(named('OverconstrainedError'))).toBe('missing');
		expect(microphoneProblem(named('NotReadableError'))).toBe('busy');
		expect(microphoneProblem(named('AbortError'))).toBe('busy');
		expect(microphoneProblem(named('TypeError'))).toBeNull();
	});

	test('the call screen names it: blocked, missing or in use', () => {
		const texts = [
			ui.errorText(new SoftphoneError('microphone_denied')),
			ui.errorText(new SoftphoneError('microphone_unavailable', undefined, 'missing')),
			ui.errorText(new SoftphoneError('microphone_unavailable', undefined, 'busy')),
			ui.errorText(new SoftphoneError('microphone_unavailable'))
		];
		expect(texts).toEqual([
			'softphone.error.microphone_denied',
			'softphone.error.microphone_missing',
			'softphone.error.microphone_busy',
			'softphone.error.microphone_unavailable'
		]);
	});

	test("Turn on microphone says the softphone's reason, and rests when it is through", async () => {
		let busy = false;
		const turnOnMicrophone = async () => {
			busy = ui.micBusy;
			throw new SoftphoneError('microphone_unavailable', undefined, 'busy');
		};
		caller.phone = { phone: { turnOnMicrophone } } as unknown as SoftphoneState;
		await ui.turnOnMicrophone('c1');
		expect(ui.notice).toBe('softphone.error.microphone_busy');
		expect([busy, ui.micBusy]).toEqual([true, false]);
		caller.phone = null;
	});
});
