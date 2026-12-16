/**
 * The softphone as Svelte state: one Softphone per page, its snapshot in
 * a $state field that pages read. Pages call the softphone's methods for
 * actions and read `phone.snapshot` for everything they show.
 *
 *   const phone = useSoftphone();       // the page's softphone, made once
 *   phone.start();
 *   {phone.snapshot.registration}
 */

import { keepPage } from '#lib/state/keep-page.ts';
import { Softphone, type SoftphoneDeps } from './softphone.ts';
import type { Snapshot } from './types.ts';

export const EMPTY_SNAPSHOT: Snapshot = {
	registration: 'off',
	reconnecting_since: null,
	error: null,
	microphone: 'unknown',
	muted: false,
	extension: null,
	display_name: null,
	device_id: null,
	device_name: null,
	calls: [],
	current: null,
	microphones: [],
	speakers: [],
	microphone_id: '',
	speaker_id: '',
	ringer_id: '',
	can_choose_speaker: false
};

export class SoftphoneState {
	snapshot = $state.raw<Snapshot>(EMPTY_SNAPSHOT);
	readonly phone: Softphone;
	private unsubscribe: (() => void) | null = null;
	/** Keeps the page from loading again by itself while a call is here */
	private release: (() => void) | null = null;

	constructor(deps: SoftphoneDeps) {
		this.phone = new Softphone(deps);
		this.unsubscribe = this.phone.subscribe((s) => {
			this.snapshot = s;
			if (s.calls.some((c) => c.state !== 'ended')) this.release ??= keepPage();
			else this.letGo();
		});
	}

	private letGo() {
		this.release?.();
		this.release = null;
	}

	/** The call the microphone and speaker belong to. */
	get currentCall() {
		const s = this.snapshot;
		return s.calls.find((c) => c.id === s.current) ?? null;
	}

	/** Calls that ring here and wait for an answer. */
	get ringing() {
		return this.snapshot.calls.filter((c) => c.state === 'ringing_in');
	}

	start() {
		this.phone.start();
	}

	/** Stops the softphone and its subscription. */
	destroy() {
		this.phone.stop();
		this.unsubscribe?.();
		this.unsubscribe = null;
		this.letGo();
	}
}
