/**
 * Call from and Show number on the dial pad (#402): which of the person's
 * own devices places a call (this browser, or another device that rings
 * first and then dials) and which number an outside call shows. The last
 * choice stays as the default for the next call, per extension in this
 * browser. An emergency call ignores both: it goes out here at once and
 * shows what the emergency rules say.
 */

import type { MyCallerIDs, OwnDevice } from '#lib/api/owndevices.ts';

/** The pref key of an extension's choice */
export function choicePref(extensionId: string): string {
	return `neopbx_call_from:${extensionId}`;
}

/** What the person picked: '' is this browser, and the usual number */
export interface CallChoice {
	device: string;
	number: string;
}

export const NO_CHOICE: CallChoice = { device: '', number: '' };

/** A remembered choice as stored; anything unreadable is no choice */
export function parseChoice(raw: string | null): CallChoice {
	if (!raw) return NO_CHOICE;
	try {
		const v = JSON.parse(raw) as Partial<CallChoice>;
		return {
			device: typeof v.device === 'string' ? v.device : '',
			number: typeof v.number === 'string' ? v.number : ''
		};
	} catch {
		return NO_CHOICE;
	}
}

/** The devices a call can come from besides this browser: on and connected */
export function otherDevices(devices: readonly OwnDevice[], here: string | null): OwnDevice[] {
	return devices.filter((d) => d.id !== here && d.enabled && d.registered !== false);
}

/**
 * The choice that applies now: a device that is gone or a number the
 * server no longer lists falls back to this browser and the usual number.
 */
export function effectiveChoice(
	choice: CallChoice,
	devices: readonly OwnDevice[],
	here: string | null,
	ids: MyCallerIDs | null
): CallChoice {
	const device = otherDevices(devices, here).some((d) => d.id === choice.device) ? choice.device : '';
	const listed = ids?.items.some((i) => i.number === choice.number) ?? false;
	const number = listed && choice.number !== ids?.default ? choice.number : '';
	return { device, number };
}

/** Whether the dial pad offers a choice: another device, or a second number */
export function offersChoice(
	devices: readonly OwnDevice[],
	here: string | null,
	ids: MyCallerIDs | null
): boolean {
	return otherDevices(devices, here).length > 0 || (ids?.items.length ?? 0) > 1;
}
