// @vitest-environment node
/**
 * Turning on the microphone of an emergency call that went out without it
 * says why it failed (P84b (4)): the browser blocks it, there is no
 * microphone, or another program holds it.
 */
import fs from 'node:fs';
import path from 'node:path';
import { describe, expect, test } from 'vitest';
import { ui } from '../../../src/lib/caller/ui.svelte.ts';
import { microphoneProblem } from '../../../src/lib/softphone/media.ts';
import { SoftphoneError } from '../../../src/lib/softphone/types.ts';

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

	test("Turn on microphone says the softphone's reason", () => {
		const src = fs.readFileSync(path.resolve(__dirname, '../../../src/lib/caller/CallArea.svelte'), 'utf8');
		const fn = src.slice(
			src.indexOf('async function turnOnMicrophone'),
			src.indexOf('\n\t}\n', src.indexOf('async function turnOnMicrophone'))
		);
		expect(fn).toMatch(/ui\.say\(ui\.errorText\(err\)\)/);
		expect(fn).not.toMatch(/microphone_denied/);
	});
});
