/**
 * Which microphone and speaker a person means. Pure: media.ts lists the
 * devices, softphone.ts opens them.
 */

import type { AudioDevice } from './types.ts';

/** A device the person chose, as kept over a reload; null for the system's default. */
export interface ChosenDevice {
	id: string;
	/** Its name: the browser gives a device another id once its site data is gone. */
	label: string;
}

/** What the person chose for each use. */
export interface ChosenDevices {
	microphone: ChosenDevice | null;
	speaker: ChosenDevice | null;
	ringer: ChosenDevice | null;
}

/** Where this browser keeps a person's choice, for calls and meetings alike: the next one to sign in has their own */
export function devicesPref(userId: string): string {
	return `neopbx_audio_devices:${userId}`;
}

export const NO_CHOICE: ChosenDevices = { microphone: null, speaker: null, ringer: null };

/** The chosen device among those there are now: by its id, else by its name when only one has it. */
export function findDevice(devices: readonly AudioDevice[], chosen: ChosenDevice | null): AudioDevice | null {
	if (!chosen) return null;
	const byId = devices.find((d) => d.id === chosen.id);
	if (byId || !chosen.label) return byId ?? null;
	const named = devices.filter((d) => d.label === chosen.label);
	return named.length === 1 ? (named[0] ?? null) : null;
}

/** "Headset (Jabra Evolve2 Hands-Free AG Audio)" and "Headphones (Jabra Evolve2 Stereo)" */
const TWIN = /^[^(]*\((.+?) (Stereo|Hands-Free(?: AG)?(?: Audio)?)\)/i;

/**
 * The devices for calls. Windows lists a Bluetooth headset twice: for music,
 * where its microphone is off, and for calls (Hands-Free). Only the one for
 * calls is left, under the headset's own name.
 */
export function forCalls(devices: readonly AudioDevice[]): AudioDevice[] {
	const twin = (d: AudioDevice) => {
		const m = TWIN.exec(d.label);
		return m ? { name: m[1] as string, calls: !/^stereo$/i.test(m[2] as string) } : null;
	};
	const withCalls = new Set(
		devices.flatMap((d) => {
			const t = twin(d);
			return t?.calls ? [t.name] : [];
		})
	);
	return devices.flatMap((d) => {
		const t = twin(d);
		if (!t) return [d];
		if (t.calls) return [{ ...d, label: t.name }];
		return withCalls.has(t.name) ? [] : [{ ...d, label: t.name }];
	});
}

/** The chosen devices as saved text, and back; anything else is no choice. */
export function readChoice(text: string | null): ChosenDevices {
	try {
		const v = JSON.parse(text ?? '') as Partial<Record<keyof ChosenDevices, unknown>> | null;
		const one = (x: unknown): ChosenDevice | null => {
			const d = x as Partial<ChosenDevice> | null | undefined;
			return typeof d?.id === 'string' && d.id
				? { id: d.id, label: typeof d.label === 'string' ? d.label : '' }
				: null;
		};
		return { microphone: one(v?.microphone), speaker: one(v?.speaker), ringer: one(v?.ringer) };
	} catch {
		return NO_CHOICE;
	}
}
