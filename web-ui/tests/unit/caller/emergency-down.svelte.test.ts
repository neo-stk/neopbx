/**
 * An emergency number on the dial pad while the connection is down (#1904):
 * no call can leave, so the dial pad says to use another phone at once, the
 * web caller connects again right away, and the dial pad says when calls go
 * out again.
 */
import { render, screen } from '@testing-library/svelte';
import { flushSync } from 'svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import DialPad from '../../../src/lib/caller/DialPad.svelte';
import { ui } from '../../../src/lib/caller/ui.svelte.ts';
import { caller } from '../../../src/lib/webcaller/caller.svelte.ts';
import type { SoftphoneState } from '../../../src/lib/softphone/softphone.svelte.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';

type Strings = Parameters<typeof setStrings>[2];

/** A phone whose registration the test sets. */
function fakePhone(registration: string) {
	const state = $state({ snapshot: { registration, calls: [] } as unknown as SoftphoneState['snapshot'] });
	const recoverConnection = vi.fn();
	const phone = {
		get snapshot() {
			return state.snapshot;
		},
		set snapshot(s) {
			state.snapshot = s;
		},
		currentCall: null,
		phone: {
			emergencyNumberOf: (n: string) => (['112', '110'].includes(n.replace(/#+$/, '')) ? '112' : null),
			recoverConnection
		}
	};
	return { phone: phone as unknown as SoftphoneState, recoverConnection, state };
}

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
	ui.number = '';
	ui.notice = '';
	ui.wasRegistered = false;
	ui.emergencyDownShown = false;
});
afterEach(() => {
	caller.phone = null;
	ui.number = '';
});

test('112 while the connection is down says to use another phone and connects again at once', () => {
	const f = fakePhone('registered');
	caller.phone = f.phone;
	render(DialPad, {});
	f.state.snapshot = { ...f.state.snapshot, registration: 'reconnecting' } as SoftphoneState['snapshot'];
	flushSync();
	ui.number = '202';
	flushSync();
	expect(screen.queryByRole('alert')).toBeNull();
	ui.number = '112';
	flushSync();
	expect(screen.getByRole('alert')).toHaveTextContent(en.softphone.error.emergency_unavailable);
	expect(f.recoverConnection).toHaveBeenCalledOnce();
	ui.number = '112#';
	flushSync();
	expect(f.recoverConnection).toHaveBeenCalledOnce();
	// Through the reconnect the line stays
	f.state.snapshot = { ...f.state.snapshot, registration: 'registering' } as SoftphoneState['snapshot'];
	flushSync();
	expect(screen.getByRole('alert')).toBeInTheDocument();
	expect(ui.notice).toBe('');
	// The connection is back: the line goes and the dial pad says so
	f.state.snapshot = { ...f.state.snapshot, registration: 'registered' } as SoftphoneState['snapshot'];
	flushSync();
	expect(screen.queryByRole('alert')).toBeNull();
	expect(ui.notice).toBe(en.caller.dial.emergency_back);
});

test('112 while the web caller still signs in for the first time says nothing yet', () => {
	caller.phone = fakePhone('registering').phone;
	render(DialPad, {});
	ui.number = '112';
	flushSync();
	expect(screen.queryByRole('alert')).toBeNull();
});

test('the dial pad mounted anew while the connection is down still says so, and says when calls go out again', () => {
	const f = fakePhone('registered');
	caller.phone = f.phone;
	const first = render(DialPad, {});
	f.state.snapshot = { ...f.state.snapshot, registration: 'reconnecting' } as SoftphoneState['snapshot'];
	ui.number = '112';
	flushSync();
	first.unmount();
	// Another layout: a new dial pad
	render(DialPad, {});
	flushSync();
	expect(screen.getByRole('alert')).toHaveTextContent(en.softphone.error.emergency_unavailable);
	expect(f.recoverConnection).toHaveBeenCalledOnce();
	f.state.snapshot = { ...f.state.snapshot, registration: 'registered' } as SoftphoneState['snapshot'];
	flushSync();
	expect(ui.notice).toBe(en.caller.dial.emergency_back);
});
