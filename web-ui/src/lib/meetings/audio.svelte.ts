/**
 * The microphone and the speaker of a meeting: the same choice as for calls
 * (softphone/devices.ts), kept in this browser. A chosen device that goes
 * away leaves the meeting on the system's default and comes back by itself.
 */

import {
	devicesPref,
	findDevice,
	NO_CHOICE,
	readChoice,
	type ChosenDevices
} from '#lib/softphone/devices.ts';
import { browserMedia, type Media } from '#lib/softphone/media.ts';
import type { AudioDevice } from '#lib/softphone/types.ts';
import { readPref, writePref } from '#lib/util/storage.ts';

type Use = 'microphone' | 'speaker';

/** The choice of whoever is in the meeting: a guest's lasts as long as the page. */
export class MeetingChoice {
	private guest: ChosenDevices = NO_CHOICE;

	/** `userId`: the signed-in person, '' for a guest */
	constructor(private userId = '') {}

	get chosen(): ChosenDevices {
		return this.userId ? readChoice(readPref(devicesPref(this.userId))) : this.guest;
	}

	/** Keeps a device chosen for calls and meetings; null is the system's default */
	keep(use: Use, device: AudioDevice | null): void {
		this.guest = { ...this.chosen, [use]: device };
		if (this.userId) writePref(devicesPref(this.userId), JSON.stringify(this.guest));
	}
}

/** How long another device may take before the meeting goes back to the default */
const DEVICE_WAIT_MS = 5_000;

export class MeetingAudio {
	microphones = $state.raw<AudioDevice[]>([]);
	speakers = $state.raw<AudioDevice[]>([]);
	/** The ids in use, '' for the system's default */
	microphone = $state('');
	speaker = $state('');
	private chosen: ChosenDevices = NO_CHOICE;
	/** Ones that did not open: left alone until they were away or are chosen */
	// eslint-disable-next-line svelte/prefer-svelte-reactivity
	private broken = new Set<string>();

	constructor(
		private choice: MeetingChoice,
		private use: (use: Use, id: string) => Promise<void>,
		/** A chosen device went away: its name */
		private gone: (name: string) => void,
		private media: Pick<
			Media,
			'devices' | 'onDeviceChange' | 'canChooseSpeaker' | 'permission'
		> = browserMedia()
	) {}

	/** Takes the kept choice and follows the devices until the returned call. */
	start(): () => void {
		this.chosen = this.choice.chosen;
		void this.load();
		return this.media.onDeviceChange(() => void this.load());
	}

	private async load(): Promise<void> {
		const d = await this.media.devices().catch(() => null);
		if (!d) return;
		this.microphones = d.microphones;
		this.speakers = this.media.canChooseSpeaker() ? d.speakers : [];
		// eslint-disable-next-line svelte/prefer-svelte-reactivity
		const there = new Set([...d.microphones, ...d.speakers].map((x) => x.id));
		for (const id of this.broken) if (!there.has(id)) this.broken.delete(id);
		await Promise.all([this.follow('microphone'), this.follow('speaker')]);
	}

	private async follow(use: Use): Promise<void> {
		const list = use === 'microphone' ? this.microphones : this.speakers;
		// Without permission a browser names no device: nothing is known then
		if (!list.some((d) => d.label)) return;
		const chosen = this.chosen[use];
		const found = findDevice(list, chosen);
		const id = found && !this.broken.has(found.id) ? found.id : '';
		if (id === this[use]) return;
		this[use] = id;
		if (!id && chosen) this.gone(chosen.label);
		try {
			await this.inTime(this.use(use, id));
		} catch {
			if (!id) return;
			this.broken.add(id);
			await this.follow(use);
		}
	}

	/** A device that does not answer counts as one that does not open, unless the browser asks the person. */
	private async inTime(change: Promise<void>): Promise<void> {
		if ((await this.media.permission()) !== 'granted') return change;
		let timer: ReturnType<typeof setTimeout> | undefined;
		const late = new Promise<void>((_, reject) => {
			timer = setTimeout(() => reject(new Error('the device does not open')), DEVICE_WAIT_MS);
		});
		await Promise.race([change, late]).finally(() => clearTimeout(timer));
	}

	async choose(use: Use, id: string): Promise<void> {
		const list = use === 'microphone' ? this.microphones : this.speakers;
		const device = list.find((d) => d.id === id) ?? null;
		this.chosen = { ...this.chosen, [use]: device };
		this.broken.delete(id);
		this.choice.keep(use, device);
		await this.follow(use);
	}
}
