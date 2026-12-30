/**
 * The softphone as Svelte state: one Softphone per page, its snapshot in
 * a $state field that pages read. Pages call the softphone's methods for
 * actions and read `phone.snapshot` for everything they show.
 *
 *   const phone = useSoftphone();       // the page's softphone, made once
 *   phone.start();
 *   {phone.snapshot.registration}
 */

import { keepForEmergency, keepPage } from '#lib/state/keep-page.ts';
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
	microphone_opening: null,
	speaker_id: '',
	ringer_id: '',
	device_gone: '',
	ring_volume: 1,
	noise_suppression: true,
	can_choose_speaker: false,
	notice: null,
	emergency_notice: null,
	hangups_waiting: 0
};

export class SoftphoneState {
	snapshot = $state.raw<Snapshot>(EMPTY_SNAPSHOT);
	readonly phone: Softphone;
	private unsubscribe: (() => void) | null = null;
	/** Keeps the page from loading again by itself while a call is here */
	private release: (() => void) | null = null;
	/** Keeps the page over the end of the session while an emergency call is here */
	private releaseEmergency: (() => void) | null = null;

	constructor(deps: SoftphoneDeps) {
		this.phone = new Softphone(deps);
		this.unsubscribe = this.phone.subscribe((s) => {
			this.snapshot = s;
			if (s.calls.some((c) => c.state !== 'ended')) this.release ??= keepPage();
			else this.letGo();
			const emergency = this.phone.emergencyCallUp();
			this.guardUnload(s.hangups_waiting > 0 || emergency);
			// Last: the page may leave right then
			if (emergency) this.releaseEmergency ??= keepForEmergency();
			else this.letEmergencyGo();
		});
	}

	/** Set while hang-ups wait for the socket. */
	private unguard: (() => void) | null = null;

	/**
	 * While a hang-up waits for the server (#2356), closing or reloading
	 * the tab would drop it and leave the other side connected: the
	 * browser asks the person first. So it does while an emergency call is
	 * up here, which ends with the page.
	 */
	private guardUnload(on: boolean) {
		if (on === (this.unguard !== null) || typeof window === 'undefined') return;
		if (!on) {
			this.unguard?.();
			this.unguard = null;
			return;
		}
		const ask = (e: BeforeUnloadEvent) => e.preventDefault();
		window.addEventListener('beforeunload', ask);
		this.unguard = () => window.removeEventListener('beforeunload', ask);
	}

	private letGo() {
		this.release?.();
		this.release = null;
	}

	private letEmergencyGo() {
		this.releaseEmergency?.();
		this.releaseEmergency = null;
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
		this.guardUnload(false);
		this.letGo();
		this.letEmergencyGo();
	}
}
