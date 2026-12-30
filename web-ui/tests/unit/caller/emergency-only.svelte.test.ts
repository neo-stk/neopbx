/**
 * An emergency call that outlives the person's session (#2598): the page
 * shows the call with Mute and Hang up, and nothing else.
 */
import { render, screen } from '@testing-library/svelte';
import { afterEach, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import EmergencyOnly from '../../../src/lib/caller/EmergencyOnly.svelte';
import { caller } from '../../../src/lib/webcaller/caller.svelte.ts';
import type { SoftphoneState } from '../../../src/lib/softphone/softphone.svelte.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';

afterEach(() => {
	caller.phone = null;
});

test('the call with Mute and Hang up is all that is left', () => {
	setStrings('en', 'ltr', en as unknown as Parameters<typeof setStrings>[2]);
	const call = {
		id: 'c1',
		state: 'active',
		direction: 'out',
		remote: { number: '112', name: '' },
		answered_at: Date.now() - 5000,
		quality: null
	};
	const hangup = vi.fn();
	const setMuted = vi.fn();
	caller.phone = {
		snapshot: { registration: 'registered', muted: false, calls: [call], emergency_notice: null },
		currentCall: call,
		phone: { hangup, setMuted }
	} as unknown as SoftphoneState;
	render(EmergencyOnly, {});
	expect(screen.getByRole('heading', { name: '112' })).toBeInTheDocument();
	expect(screen.getByText(en.mobile.sign_in.session_after_call)).toBeInTheDocument();
	const buttons = screen.getAllByRole('button');
	expect(buttons.map((b) => b.getAttribute('aria-label'))).toEqual([
		en.caller.call.mute,
		en.caller.call.hangup
	]);
	expect(screen.queryByRole('link')).toBeNull();
	buttons[0]!.click();
	expect(setMuted).toHaveBeenCalledWith(true, 'c1');
	buttons[1]!.click();
	expect(hangup).toHaveBeenCalledWith('c1');
});
