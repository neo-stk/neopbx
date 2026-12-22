/**
 * The call engine's id of a call the softphone has. The softphone knows
 * its SIP calls; the engine's call control (merge into a call of three)
 * takes the journal's ids. A live call belongs to the web device when the
 * device placed it, took it or talks in it; the remote party's number
 * tells two of them apart.
 */

import type { LiveCall, LiveParty } from '#lib/api/calls.ts';
import type { CallSnapshot } from '#lib/softphone/types.ts';

function digits(s: string): string {
	return s.replace(/[^0-9]/g, '');
}

/** The digits without an international or national prefix: "0049 30..." and "030..." give "30...". */
function national(s: string): string {
	const d = digits(s);
	return d.startsWith('00') ? d.slice(2) : d.startsWith('0') ? d.slice(1) : d;
}

/**
 * Two ways of writing one number: the same digits, or for outside numbers
 * (six digits and more) one ending in the other once the prefixes are
 * gone, so "030 23125200" is "+493023125200".
 */
function sameNumber(a: string, b: string): boolean {
	const x = national(a);
	const y = national(b);
	if (!x || !y) return false;
	if (x === y) return true;
	if (x.length < 6 || y.length < 6) return false;
	return x.endsWith(y) || y.endsWith(x);
}

function partyNumber(p: LiveParty): string {
	return p.extension || p.number;
}

/** The parties of a live call other than the web device. */
function others(c: LiveCall, deviceId: string): LiveParty[] {
	const all = [c.from, c.to, ...(c.answered_by ? [c.answered_by] : []), ...c.parties];
	return all.filter((p) => p.device_id !== deviceId);
}

function involves(c: LiveCall, deviceId: string): boolean {
	return (
		c.from.device_id === deviceId ||
		c.answered_by?.device_id === deviceId ||
		c.parties.some((p) => p.device_id === deviceId)
	);
}

/**
 * The device a softphone call runs on, for matching it in the engine: the
 * device this browser registered as (every browser and app install is a
 * device of its own, docs/own-devices.md), and only before it registered
 * the profile's web device.
 */
export function callDeviceId(
	registered: string | null | undefined,
	profileDevice: string | null | undefined
): string | null {
	return registered || profileDevice || null;
}

/**
 * The others in an engine call of three or more, as the call screen names
 * them: everyone but this device, once each, by extension or number. A
 * call of two gives []: its one other party is the call's own name.
 */
export function conferenceParties(c: LiveCall, deviceId: string): { number: string; name: string }[] {
	if (c.state === 'ended') return [];
	const seen = new Set<string>();
	const out: { number: string; name: string }[] = [];
	for (const p of c.parties.filter((x) => x.device_id !== deviceId)) {
		const number = partyNumber(p);
		const key = number || p.name;
		if (!key || seen.has(key)) continue;
		seen.add(key);
		out.push({ number, name: p.name });
	}
	return out.length >= 2 ? out : [];
}

/** Whether a live call can still be taken by the person it was pushed to: it rings or waits, or they ring to join it */
export function ringsFor(c: LiveCall, extensionId: string): boolean {
	if (c.state === 'ringing' || c.state === 'routing') return true;
	return (
		c.state === 'talking' && c.adding?.state === 'ringing' && c.adding.party.extension_id === extensionId
	);
}

/** The engine's call for a softphone call, or null when none matches for sure. */
export function engineCallFor(
	call: CallSnapshot,
	live: readonly LiveCall[],
	deviceId: string
): string | null {
	const mine = live.filter((c) => c.state !== 'ended' && involves(c, deviceId));
	const hits = mine.filter((c) =>
		others(c, deviceId).some((p) => sameNumber(partyNumber(p), call.remote.number))
	);
	return hits.length === 1 ? (hits[0]?.id ?? null) : null;
}
