/**
 * The call components' plain shapes (types.ts) from the softphone's
 * snapshot. Pure, so the tests and the kit get the same words as the app.
 */

import type { CallMove, OwnCall, OwnDevice } from '#lib/api/owndevices.ts';
import { formatPhone, formatWords } from '#lib/i18n/format.ts';
import { sameNumber } from '#lib/softphone/owncalls.ts';
import { i18n, t } from '#lib/i18n/i18n.svelte.ts';
import { CALL_LABEL } from '#lib/softphone/labels.ts';
import type { CallSnapshot } from '#lib/softphone/types.ts';
import { kindKey } from '#lib/webcaller/owndevices.ts';
import type { MoveDevice } from './MoveCallSheet.svelte';
import { qualityLevel, weakReason } from './quality.ts';
import type { CallView, FaxCallView, ParkedView, RingingView } from './types.ts';
import type { CallFax } from '#lib/api/calls.ts';

/** Special choice id in MoveCallSheet for moving a call to the person's mobile number */
export const MOVE_MOBILE_ID = '__mobile__';

export interface ViewContext {
	now: number;
	/** The name the phonebook or the directory knows, '' for none */
	nameOf: (call: CallSnapshot) => string;
	muted: boolean;
	heldSince: Record<string, number>;
	recoveringSince: Record<string, number>;
	recordingSince: Record<string, number>;
}

const secondsSince = (now: number, at: number | undefined) =>
	at === undefined ? null : Math.max(0, Math.floor((now - at) / 1000));

/**
 * A number inside a sentence of a right-to-left language keeps its own
 * order ("+49 30 23125 417", not "417 23125 30 49+"): it is wrapped in a
 * left-to-right isolate. Left-to-right languages get it as it is.
 */
export function inSentence(number: string): string {
	return i18n.dir === 'rtl' && number ? `\u2066${number}\u2069` : number;
}

/** The number as people read it, or the hidden-number word */
export function shownNumber(number: string): string {
	return number ? formatPhone(number) : t('webcaller.history.hidden_number');
}

export function callView(c: CallSnapshot, x: ViewContext): CallView {
	const name = x.nameOf(c);
	const number = shownNumber(c.remote.number);
	const held = c.state === 'held';
	const talking = ['active', 'held', 'remote_held', 'recovering'].includes(c.state);
	// The number under the name; nothing when the name is the number
	const meta = name && c.remote.number ? number : '';
	const reason = weakReason(c.quality);
	return {
		id: c.id,
		name: name || number,
		meta,
		number: c.remote.number,
		seconds: c.answered_at ? Math.max(0, Math.floor((x.now - c.answered_at) / 1000)) : null,
		stateWord: talking ? '' : t(CALL_LABEL[c.state].key),
		held,
		heldSeconds: held ? (secondsSince(x.now, x.heldSince[c.id]) ?? 0) : null,
		muted: x.muted,
		reconnectingSeconds:
			c.state === 'recovering'
				? (secondsSince(x.now, c.recovering_since ?? x.recoveringSince[c.id]) ?? 0)
				: null,
		quality: qualityLevel(c.quality),
		weakText: reason ? t(reason === 'loss' ? 'caller.call.weak_loss' : 'caller.call.weak_delay') : '',
		recordingSeconds: secondsSince(x.now, x.recordingSince[c.id]),
		talking,
		movedTo: null
	};
}

export function parkedView(c: CallSnapshot, x: ViewContext): ParkedView {
	return {
		id: c.id,
		name: x.nameOf(c) || shownNumber(c.remote.number),
		heldSeconds: secondsSince(x.now, x.heldSince[c.id]) ?? 0
	};
}

/**
 * A ringing call. called is the line, queue or ring group it was dialled
 * to, from the server's own calls ("Incoming on the Support line"); a call
 * straight to one's extension has none and shows no line.
 */
export function ringingView(
	c: CallSnapshot,
	nameOf: (call: CallSnapshot) => string,
	called: { number: string; name: string } | null = null
): RingingView {
	const name = nameOf(c);
	const calledName = called ? called.name || (called.number ? formatPhone(called.number) : '') : '';
	return {
		id: c.id,
		name: name || shownNumber(c.remote.number),
		detail: name && c.remote.number ? formatPhone(c.remote.number) : '',
		line: calledName ? t('caller.recent.line_incoming_on', { line: calledName }) : '',
		number: c.remote.number
	};
}

const MOVE_FAILED: Record<string, string> = {
	no_answer: 'webcaller.move.failed_no_answer',
	busy: 'webcaller.move.failed_busy',
	declined: 'webcaller.move.failed_declined',
	unavailable: 'webcaller.move.failed_unavailable',
	not_confirmed: 'webcaller.move.failed_not_confirmed'
};

/** Where a call move goes, as the person named it */
export function moveTargetName(m: CallMove, deviceName: (id: string) => string): string {
	return m.to_mobile ? t('webcaller.move.mobile') : deviceName(m.to_device_id) || m.to_device_id;
}

/**
 * The move of a call away from this device, or null. A move that brought
 * the call here from another device of the person is not one: on the
 * device that took it, the call is an ordinary call with its controls.
 */
export function moveAway(m: CallMove | null, here: string | null): CallMove | null {
	return m && here && m.from_device_id === here ? m : null;
}

/** One line about a move of this device's call, null while none is under way */
export function moveStatus(
	m: CallMove | null,
	deviceName: (id: string) => string
): { message: string; error: boolean } | null {
	if (!m || m.take) return null;
	const device = moveTargetName(m, deviceName);
	if (m.state === 'ringing') return { message: t('webcaller.move.ringing', { device }), error: false };
	if (m.state === 'moved') return { message: t('webcaller.move.done', { device }), error: false };
	const key = MOVE_FAILED[m.reason];
	return { message: key ? t(key, { device }) : t('webcaller.move.failed'), error: true };
}

function moveDeviceKind(d: Pick<OwnDevice, 'kind' | 'client_kind'>): MoveDevice['kind'] {
	if (d.client_kind === 'desktop') return 'desktop';
	if (d.client_kind === 'mobile' || d.kind === 'app') return 'mobile';
	if (d.client_kind === 'web' || d.kind === 'web') return 'web';
	return 'desk';
}

/** The choices for MoveCallSheet: other connected devices, the mobile when set, and this device greyed out */
export function moveDevices(
	devices: readonly OwnDevice[],
	currentId: string | null,
	hasMobile: boolean
): MoveDevice[] {
	const out: MoveDevice[] = devices
		.filter((d) => d.id !== currentId && d.enabled && d.registered !== false)
		.map((d) => ({
			id: d.id,
			name: d.name,
			kind: moveDeviceKind(d),
			detail: t(kindKey(d)),
			current: false
		}));
	if (hasMobile) {
		out.push({
			id: MOVE_MOBILE_ID,
			name: t('webcaller.move.mobile'),
			kind: 'mobile',
			detail: '',
			current: false
		});
	}
	const here = currentId ? devices.find((d) => d.id === currentId) : null;
	if (here) {
		out.push({
			id: here.id,
			name: here.name,
			kind: moveDeviceKind(here),
			detail: '',
			current: true
		});
	}
	return out;
}

/**
 * A call that came to this device by a move from another of the person's
 * devices rings from the person's own extension, so its remote party is the
 * person. The far party is the one of the person's engine call that moves
 * or moved to this device (ringing here or answered), or else the one
 * talking call here.
 * Returns the call as it should be named, unchanged when nothing is known.
 */
export function withFarParty(
	call: CallSnapshot,
	own: readonly OwnCall[],
	deviceId: string | null,
	ownNumber: string | null
): CallSnapshot {
	if (!deviceId || !ownNumber || !sameNumber(call.remote.number, ownNumber)) return call;
	const here = own.filter((o) => o.device_id === deviceId && o.state === 'talking');
	const far = (o: OwnCall) => o.remote.extension || o.remote.number;
	const moved = own.filter((o) => o.move && o.move.to_device_id === deviceId && o.move.state !== 'failed');
	const pick = (moved.length === 1 ? moved : here.length === 1 ? here : [])[0];
	if (!pick || !far(pick) || sameNumber(far(pick), ownNumber)) return call;
	return { ...call, remote: { ...call.remote, number: far(pick), name: pick.remote.name } };
}

/** The others of a call of three or more as its name: "Jonas Weber and Lukas Meyer" */
export function conferenceName(
	parties: readonly { number: string; name: string }[],
	nameOf: (number: string, name: string) => string
): string {
	return formatWords(parties.map((p) => nameOf(p.number, p.name) || shownNumber(p.number)));
}

/**
 * A call the phone system knows as a fax (kind fax, its fax member) as the
 * call screen draws it: the direction, the box by the name the person
 * reads it by, the page now and a sent fax's page count; null for a voice
 * call.
 */
export function faxCallView(
	call: { kind?: 'voice' | 'fax'; fax?: CallFax | null } | null,
	boxName: (boxId: string) => string
): FaxCallView | null {
	const fx = call?.kind === 'fax' ? call.fax : null;
	if (!fx) return null;
	return {
		direction: fx.direction,
		box: boxName(fx.box_id),
		page: fx.page > 0 ? fx.page : null,
		pages: fx.page_count
	};
}
