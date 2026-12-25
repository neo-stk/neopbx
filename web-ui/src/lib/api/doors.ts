/**
 * Door stations (docs/doors.md): Door and DoorPage in openapi.json.
 *
 *   GET    /api/doors                       the door stations, or an extension's alone (extension.view)
 *   GET    /api/doors/{extension_id}        one
 *   PUT    /api/doors/{extension_id}        make an extension one, or change it (extension.edit, step-up)
 *   POST   /api/doors/{extension_id}/camera-certificate  the certificate its camera shows now (step-up)
 *   DELETE /api/doors/{extension_id}        make it an ordinary extension again
 *   POST   /api/calls/{id}/door/open        open the door on your call
 *   GET    /api/calls/{id}/door/picture     its camera's picture, one a second
 */

import * as v from 'valibot';
import { api, Ok, wrapped } from './client.ts';
import { pageOf } from './users.ts';

export const DOOR_KEYS = ['#', '*', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9'] as const;

export const Door = v.object({
	extension_id: v.string(),
	number: v.string(),
	name: v.string(),
	department_id: v.string(),
	/** The code itself is never answered */
	has_code: v.boolean(),
	/** The key a person presses in the call */
	open_key: v.string(),
	tones: v.picklist(['rfc4733', 'info']),
	/** The mobile or transfer target of a listed person may open it too */
	outside: v.boolean(),
	has_camera: v.boolean(),
	/** Empty for a reader who may not change the door */
	camera_url: v.string(),
	camera_user: v.string(),
	has_camera_password: v.boolean(),
	/** The SHA-256 of the only certificate the camera is asked with, '' for any */
	camera_certificate: v.string(),
	/** Since when it shows another one */
	camera_changed_at: v.nullable(v.string()),
	people: v.array(
		v.object({
			extension_id: v.string(),
			number: v.string(),
			name: v.string(),
			/** Whose extension it is now, empty for nobody's */
			holder: v.string(),
			/** Why it does not open the door now: off, or no longer whose it was when the door was saved */
			blocked: v.picklist(['', 'off', 'holder'])
		})
	),
	/** People on the list the reader may not see */
	other_people: v.number(),
	created_at: v.string(),
	updated_at: v.string()
});
export type Door = v.InferOutput<typeof Door>;
export const DoorPage = pageOf(Door);

/** What a save sends: a field left out keeps what the door has */
export interface DoorInput {
	code?: string;
	open_key?: string;
	tones?: Door['tones'];
	outside?: boolean;
	camera_url?: string;
	camera_user?: string;
	camera_password?: string;
	camera_certificate?: string;
	people?: string[];
}

const path = (id: string) => `/api/doors/${encodeURIComponent(id)}`;

/** The door of an extension, null when it is none */
export async function getDoor(extensionId: string, signal?: AbortSignal): Promise<Door | null> {
	const page = await api(wrapped(DoorPage), '/api/doors', { query: { extension_id: extensionId }, signal });
	return page.items[0] ?? null;
}

export function saveDoor(extensionId: string, body: DoorInput): Promise<Door> {
	return api(wrapped(Door), path(extensionId), { method: 'PUT', body });
}

/** The SHA-256 of the certificate the camera at an address shows now; no login goes there */
export function cameraCertificate(extensionId: string, url: string): Promise<string> {
	return api(
		wrapped(v.object({ camera_certificate: v.string() })),
		`${path(extensionId)}/camera-certificate`,
		{
			method: 'POST',
			body: { camera_url: url }
		}
	).then((d) => d.camera_certificate);
}

export function removeDoor(extensionId: string): Promise<unknown> {
	return api(Ok, path(extensionId), { method: 'DELETE' });
}

export function openDoor(callId: string): Promise<unknown> {
	return api(Ok, `/api/calls/${encodeURIComponent(callId)}/door/open`, { method: 'POST' });
}

export function doorPicture(callId: string): string {
	return `/api/calls/${encodeURIComponent(callId)}/door/picture`;
}
