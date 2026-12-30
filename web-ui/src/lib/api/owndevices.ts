/**
 * Your own devices and your live calls on them (docs/own-devices.md):
 * OwnDevice, OwnDevicePage, OwnCall, OwnCallPage and CallMove in
 * openapi.json.
 *
 *   GET    /api/me/devices             every device of your extension
 *   PATCH  /api/me/devices/{id}        rename a browser or app of yours
 *   DELETE /api/me/devices/{id}        remove it; its registration ends at once
 *   GET    /api/me/calls                   your live calls with the device each is on
 *   POST   /api/me/calls/{id}/move         move one to another device of yours, or your mobile
 *   POST   /api/me/calls/{id}/take         take one on the device that asks
 *   POST   /api/me/calls/{id}/answer       take one that rings for you on the device that asks
 *   POST   /api/me/calls/{id}/voicemail    send a ringing call straight to your voicemail
 *   POST   /api/me/calls/{id}/reply        send a short chat or SMS reply and decline
 *   GET    /api/me/caller-ids              the numbers your outside calls may show (MyCallerIDs)
 *   POST   /api/me/caller-ids/shown        which of them a call to a number would show
 *   POST   /api/calls                      a call from a device of yours: it rings, then dials
 */

import * as v from 'valibot';
import { api, Ok, wrapped } from './client.ts';
import { CallFax, LiveParty } from './calls.ts';
import { pageOf } from './users.ts';

export const CLIENT_KINDS = ['', 'web', 'desktop', 'mobile'] as const;

export const OwnDevice = v.object({
	id: v.string(),
	name: v.string(),
	kind: v.picklist(['desk_phone', 'web', 'app', 'adapter', 'sip']),
	client_kind: v.picklist(CLIENT_KINDS),
	/** A client of yours made it: you rename and remove it */
	own: v.boolean(),
	enabled: v.boolean(),
	/** null without a link to Asterisk */
	registered: v.nullable(v.boolean()),
	last_seen_at: v.nullable(v.string()),
	created_at: v.string()
});
export type OwnDevice = v.InferOutput<typeof OwnDevice>;
export const OwnDevicePage = pageOf(OwnDevice);
export type OwnDevicePage = v.InferOutput<typeof OwnDevicePage>;

export const MOVE_STATES = ['ringing', 'moved', 'failed'] as const;
export const MOVE_REASONS = [
	'',
	'no_answer',
	'busy',
	'declined',
	'unavailable',
	'call_ended',
	'not_confirmed',
	'failed'
] as const;

export const CallMove = v.object({
	call_id: v.string(),
	extension_id: v.string(),
	from_device_id: v.string(),
	to_device_id: v.string(),
	to_mobile: v.boolean(),
	take: v.boolean(),
	state: v.picklist(MOVE_STATES),
	reason: v.picklist(MOVE_REASONS),
	started_at: v.string(),
	ended_at: v.nullable(v.string())
});
export type CallMove = v.InferOutput<typeof CallMove>;

export const OwnCall = v.object({
	id: v.string(),
	state: v.picklist(['routing', 'ringing', 'talking']),
	direction: v.string(),
	/** Your device the call is on; '' while it rings at your devices */
	device_id: v.string(),
	device_name: v.string(),
	ringing_device_ids: v.array(v.string()),
	remote: LiveParty,
	/** The line, queue or ring group a call to you was dialled to; null for your own extension and calls you placed */
	called: v.nullable(LiveParty),
	/** The SIP Call-ID of the INVITE your device sent, for a call it made; empty for one the server rang it with */
	sip_call_id: v.optional(v.string()),
	on_hold: v.boolean(),
	emergency: v.boolean(),
	/** A call to a help line (decision P86): the server sends no number; show "Help line" */
	help_line: v.boolean(),
	/** The emergency service may be calling back: a transfer or an added person rings a colleague in do not disturb too */
	may_be_callback: v.optional(v.boolean()),
	/** The call goes on when the session ends: an emergency call, or the emergency service calling back this device */
	outlives_session: v.optional(v.boolean()),
	/** The number an outside call you placed shows, as its line sends it ('anonymous' for a hidden one); '' until a line took it */
	shown_number: v.optional(v.string()),
	/** The call may carry video now (#396); when it clears, the camera goes off and the call stays */
	video: v.optional(v.boolean()),
	movable: v.boolean(),
	move: v.nullable(CallMove),
	started_at: v.string(),
	answered_at: v.nullable(v.string()),
	kind: v.optional(v.picklist(['voice', 'fax'])),
	fax: v.optional(v.nullable(CallFax)),
	/** The door station on the call when you may open it, also while it rings (docs/doors.md) */
	door: v.optional(
		v.nullable(
			v.object({
				extension_id: v.string(),
				name: v.string(),
				can_open: v.boolean(),
				camera: v.boolean()
			})
		)
	)
});
export type OwnCall = v.InferOutput<typeof OwnCall>;
export const OwnCallPage = pageOf(OwnCall);
export type OwnCallPage = v.InferOutput<typeof OwnCallPage>;

export function listMyDevices(signal?: AbortSignal): Promise<OwnDevicePage> {
	return api(wrapped(OwnDevicePage), '/api/me/devices', { query: { limit: 500 }, signal });
}

export function renameMyDevice(id: string, name: string): Promise<OwnDevice> {
	return api(wrapped(OwnDevice), `/api/me/devices/${encodeURIComponent(id)}`, {
		method: 'PATCH',
		body: { name }
	});
}

export async function removeMyDevice(id: string): Promise<void> {
	await api(Ok, `/api/me/devices/${encodeURIComponent(id)}`, { method: 'DELETE' });
}

export function listMyCalls(signal?: AbortSignal): Promise<OwnCallPage> {
	return api(wrapped(OwnCallPage), '/api/me/calls', { query: { limit: 500 }, signal });
}

export const MyCallerIDs = v.object({
	/** Your own number first, then the lines your outside calls may use */
	items: v.array(v.object({ number: v.string(), line: v.string() })),
	/** The number shown without a choice; '' when there is none */
	default: v.string()
});
export type MyCallerIDs = v.InferOutput<typeof MyCallerIDs>;

export function getMyCallerIDs(signal?: AbortSignal): Promise<MyCallerIDs> {
	return api(wrapped(MyCallerIDs), '/api/me/caller-ids', { signal });
}

export const ShownCallerID = v.object({
	/** E.164; '' when nothing can be said (an internal or emergency number, a help line, a hidden call) */
	number: v.string(),
	/** The outbound rule of the number sets it, so the choice changes nothing */
	set_by_rule: v.boolean()
});
export type ShownCallerID = v.InferOutput<typeof ShownCallerID>;

/** Which number your call to a number would show; a POST keeps the number out of addresses */
export function getShownCallerID(
	number: string,
	callerId: string,
	signal?: AbortSignal
): Promise<ShownCallerID> {
	return api(wrapped(ShownCallerID), '/api/me/caller-ids/shown', {
		method: 'POST',
		body: { number, ...(callerId ? { caller_id: callerId } : {}) },
		signal
	});
}

/**
 * A call from one of your devices: it rings first and dials the number once
 * you pick it up. callerId, when set, is one of getMyCallerIDs.
 */
export function callFromDevice(number: string, deviceId: string, callerId = ''): Promise<{ id: string }> {
	return api(wrapped(v.object({ id: v.string() })), '/api/calls', {
		method: 'POST',
		body: { number, device_id: deviceId, ...(callerId ? { caller_id: callerId } : {}) }
	});
}

/** Where a call goes: a device of yours, or your mobile. */
export type MoveTarget = { device_id: string } | { to: 'mobile' };

export function moveMyCall(callId: string, target: MoveTarget): Promise<CallMove> {
	return api(wrapped(CallMove), `/api/me/calls/${encodeURIComponent(callId)}/move`, {
		method: 'POST',
		body: target
	});
}

/** `back`: this device has the call already, and the page that had it went */
export function takeMyCall(callId: string, deviceId: string, back = false): Promise<CallMove> {
	return api(wrapped(CallMove), `/api/me/calls/${encodeURIComponent(callId)}/take`, {
		method: 'POST',
		body: { device_id: deviceId, ...(back && { back }) }
	});
}

/** Rings this device for a call that rings or waits for the person now; it answers by itself (expectTake) */
export async function answerMyCall(callId: string, deviceId: string): Promise<void> {
	await api(Ok, `/api/me/calls/${encodeURIComponent(callId)}/answer`, {
		method: 'POST',
		body: { device_id: deviceId }
	});
}

export const CallReply = v.object({
	channel: v.picklist(['chat', 'sms']),
	conversation_id: v.string()
});
export type CallReply = v.InferOutput<typeof CallReply>;

export async function sendMyCallToVoicemail(callId: string): Promise<void> {
	await api(Ok, `/api/me/calls/${encodeURIComponent(callId)}/voicemail`, { method: 'POST' });
}

/** Takes one's own answered call as a fax into one's own fax box; one's side of the call ends (POST /api/calls/{id}/fax) */
export async function takeCallAsFax(callId: string): Promise<void> {
	await api(Ok, `/api/calls/${encodeURIComponent(callId)}/fax`, { method: 'POST' });
}

export function replyMyCall(callId: string, body: string): Promise<CallReply> {
	return api(wrapped(CallReply), `/api/me/calls/${encodeURIComponent(callId)}/reply`, {
		method: 'POST',
		body: { body }
	});
}
