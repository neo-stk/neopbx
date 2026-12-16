/**
 * Call parking: /api/park-slots (the shared slots with the calls parked on
 * them now), /api/park-slots/{id}/retrieve, /api/calls/{id}/park and
 * /api/parking/settings. Shapes as in openapi.json (ParkSlot, ParkedCall,
 * ParkedParty, ParkSlotPage, ParkingSettings); docs/parking.md describes
 * the feature.
 */

import * as v from 'valibot';
import { api, wrapped } from './client.ts';
import { pageOf } from './users.ts';

export const Destination = v.object({ kind: v.string(), id: v.string() });
export type Destination = v.InferOutput<typeof Destination>;

export const ParkedParty = v.object({
	extension_id: v.string(),
	extension: v.string(),
	name: v.string(),
	number: v.string()
});
export type ParkedParty = v.InferOutput<typeof ParkedParty>;

export const ParkedCall = v.object({
	call_id: v.string(),
	slot_id: v.string(),
	party: ParkedParty,
	parker: ParkedParty,
	parked_at: v.string(),
	returns_at: v.string()
});
export type ParkedCall = v.InferOutput<typeof ParkedCall>;

export const ParkSlot = v.object({
	id: v.string(),
	department_id: v.string(),
	number: v.string(),
	name: v.string(),
	timeout_seconds: v.number(),
	capacity: v.number(),
	music_class: v.string(),
	return_destination: v.nullable(Destination),
	calls: v.array(ParkedCall),
	created_at: v.string(),
	updated_at: v.string()
});
export type ParkSlot = v.InferOutput<typeof ParkSlot>;
export const ParkSlotPage = pageOf(ParkSlot);
export type ParkSlotPage = v.InferOutput<typeof ParkSlotPage>;

export const ParkingSettings = v.object({
	park_code: v.string(),
	retrieve_code: v.string(),
	max_parked_calls: v.number()
});
export type ParkingSettings = v.InferOutput<typeof ParkingSettings>;

/** What a create or update sends; missing members keep their value */
export interface SlotInput {
	department_id?: string;
	number?: string;
	name?: string;
	timeout_seconds?: number;
	capacity?: number;
	music_class?: string;
	return_destination?: Destination | null;
}

export function listSlots(
	query: { limit?: number; offset?: number } = {},
	signal?: AbortSignal
): Promise<ParkSlotPage> {
	return api(wrapped(ParkSlotPage), '/api/park-slots', { query: { ...query }, signal });
}

export function createSlot(body: SlotInput): Promise<ParkSlot> {
	return api(wrapped(ParkSlot), '/api/park-slots', { method: 'POST', body });
}

export function updateSlot(id: string, body: SlotInput): Promise<ParkSlot> {
	return api(wrapped(ParkSlot), `/api/park-slots/${encodeURIComponent(id)}`, { method: 'PATCH', body });
}

export function deleteSlot(id: string): Promise<unknown> {
	return api(v.unknown(), `/api/park-slots/${encodeURIComponent(id)}`, { method: 'DELETE' });
}

/** A parked call the signed-in person may take back, with its slot (GET /api/me/parked) */
const MyParkedParty = v.object({ extension: v.string(), name: v.string(), number: v.string() });

export const MyParkedCall = v.object({
	call_id: v.string(),
	slot_id: v.string(),
	slot_number: v.string(),
	slot_name: v.string(),
	/** Who waits; name and number are empty for a caller who hid their number */
	party: MyParkedParty,
	parker: MyParkedParty,
	parked_at: v.string(),
	returns_at: v.string()
});
export type MyParkedCall = v.InferOutput<typeof MyParkedCall>;
export const MyParkedCallPage = pageOf(MyParkedCall);

/** The calls parked now that one's extension may take back, oldest first */
export function listMyParked(signal?: AbortSignal): Promise<MyParkedCall[]> {
	return api(wrapped(MyParkedCallPage), '/api/me/parked', { query: { limit: 500 }, signal }).then(
		(p) => p.items
	);
}

/** Rings the person's own extension with a call parked on the slot */
export function retrieveCall(slotId: string, callId: string): Promise<{ call_id: string }> {
	return api(
		wrapped(v.object({ call_id: v.string() })),
		`/api/park-slots/${encodeURIComponent(slotId)}/retrieve`,
		{
			method: 'POST',
			body: { call_id: callId }
		}
	);
}

/** Parks a live call on a slot (or the first free slot when slotId is empty) */
export function parkCall(callId: string, extensionId = '', slotId = ''): Promise<ParkedCall> {
	const body: Record<string, string> = {};
	if (extensionId) body.extension_id = extensionId;
	if (slotId) body.slot_id = slotId;
	return api(wrapped(ParkedCall), `/api/calls/${encodeURIComponent(callId)}/park`, {
		method: 'POST',
		body
	});
}

export function getParkingSettings(signal?: AbortSignal): Promise<ParkingSettings> {
	return api(wrapped(ParkingSettings), '/api/parking/settings', { signal });
}

export function updateParkingSettings(body: Partial<ParkingSettings>): Promise<ParkingSettings> {
	return api(wrapped(ParkingSettings), '/api/parking/settings', { method: 'PATCH', body });
}
