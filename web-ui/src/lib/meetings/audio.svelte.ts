/**
 * The microphone and the speaker of a meeting: the same choice as for calls
 * (softphone/devices.ts), kept in this browser. A chosen device that goes
 * away leaves the meeting on the system's default and comes back by itself.
 */

import {
	DEVICES_PREF,
	findDevice,
	NO_CHOICE,
	readChoice,
	type ChosenDevices
} from '#lib/softphone/devices.ts';
import { browserMedia, type Media } from '#lib/softphone/media.ts';
import type { AudioDevice } from '#lib/softphone/types.ts';
import { readPref, writePref } from '#lib/util/storage.ts';

type Use = 'microphone' | 'speaker';

/** Keeps a device chosen for calls and meetings; null is the system's default */
export function keepDevice(use: Use, device: AudioDevice | null): void {
	writePref(DEVICES_PREF, JSON.stringify({ ...readChoice(readPref(DEVICES_PREF)), [use]: device }));
}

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
		private use: (use: Use, id: string) => Promise<void>,
		/** A chosen device went away: its name */
		private gone: (name: string) => void,
		private media: Pick<Media, 'devices' | 'onDeviceChange' | 'canChooseSpeaker'> = browserMedia()
	) {}

	/** Takes the kept choice and follows the devices until the returned call. */
	start(): () => void {
		this.chosen = readChoice(readPref(DEVICES_PREF));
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
			await this.use(use, id);
		} catch {
			if (!id) return;
			this.broken.add(id);
			await this.follow(use);
		}
	}

	async choose(use: Use, id: string): Promise<void> {
		const list = use === 'microphone' ? this.microphones : this.speakers;
		const device = list.find((d) => d.id === id) ?? null;
		this.chosen = { ...this.chosen, [use]: device };
		this.broken.delete(id);
		keepDevice(use, device);
		await this.follow(use);
	}
}
