/**
 * Bridges to other phone systems (docs/bridges.md). Shapes as in
 * openapi.json (Bridge, BridgePage, BridgeWithCode, BridgeStatus).
 *
 *   GET    /api/bridges                 the list
 *   POST   /api/bridges                 a bridge another server pairs with; answers its pairing code
 *   POST   /api/bridges/pair            the bridge that matches another server's code
 *   GET    /api/bridges/{id}, PATCH, DELETE
 *   POST   /api/bridges/{id}/code       its pairing code again (step-up in the browser)
 *   POST   /api/bridges/{id}/password   a new password and code (step-up in the browser)
 *   GET    /api/bridges/{id}/status     whether the link holds, calls on it
 */

import * as v from 'valibot';
import { Ok, api, wrapped } from './client.ts';
import { pageOf } from './users.ts';

export const BRIDGE_MODES = ['accept', 'register', 'address'] as const;
export type BridgeMode = (typeof BRIDGE_MODES)[number];
export const BRIDGE_CODECS = ['opus', 'g722', 'alaw', 'ulaw', 'gsm'] as const;

export const Bridge = v.object({
	id: v.string(),
	name: v.string(),
	mode: v.picklist(BRIDGE_MODES),
	prefix: v.string(),
	send_prepend: v.string(),
	exposed: v.string(),
	host: v.string(),
	port: v.number(),
	transport: v.picklist(['udp', 'tcp', 'tls']),
	username: v.string(),
	has_password: v.boolean(),
	peer_server_id: v.string(),
	peer_name: v.string(),
	codecs: v.array(v.string()),
	srtp: v.picklist(['off', 'optional', 'required']),
	call_limit: v.number(),
	max_hops: v.number(),
	department_id: v.nullable(v.string()),
	enabled: v.boolean(),
	inbound: v.boolean(),
	outbound: v.boolean(),
	/** Whether the other side may place outside calls over this server's trunks */
	outside_calls: v.boolean(),
	/** Their minutes a day and how many at once; 0 on a bridge from before the limits */
	outside_daily_minutes: v.number(),
	outside_call_limit: v.number(),
	share_presence: v.boolean(),
	created_at: v.string(),
	updated_at: v.string()
});
export type Bridge = v.InferOutput<typeof Bridge>;
export const BridgePage = pageOf(Bridge);

export const BridgeWithCode = v.object({ ...Bridge.entries, pairing_code: v.string() });
export type BridgeWithCode = v.InferOutput<typeof BridgeWithCode>;

export const BridgeStatus = v.object({
	bridge_id: v.string(),
	enabled: v.boolean(),
	asterisk: v.picklist(['connected', 'disconnected', 'off']),
	link: v.picklist(['up', 'down', 'unknown']),
	calls_up: v.number(),
	last_error: v.string(),
	last_error_at: v.nullable(v.string())
});
export type BridgeStatus = v.InferOutput<typeof BridgeStatus>;

/** What a create, a pairing or an update may send. */
export interface BridgeFields {
	name?: string;
	mode?: 'accept' | 'address';
	prefix?: string;
	send_prepend?: string;
	exposed?: string;
	host?: string;
	port?: number;
	transport?: 'udp' | 'tcp' | 'tls';
	codecs?: string[];
	srtp?: 'off' | 'optional' | 'required';
	call_limit?: number;
	max_hops?: number;
	department_id?: string;
	enabled?: boolean;
	inbound?: boolean;
	outbound?: boolean;
	outside_calls?: boolean;
	outside_daily_minutes?: number;
	outside_call_limit?: number;
	share_presence?: boolean;
}

export async function listBridges(signal?: AbortSignal): Promise<Bridge[]> {
	return (await api(wrapped(BridgePage), '/api/bridges', { query: { limit: 1000 }, signal })).items;
}

export function createBridge(fields: BridgeFields): Promise<BridgeWithCode> {
	return api(wrapped(BridgeWithCode), '/api/bridges', { method: 'POST', body: fields });
}

export function pairBridge(
	code: string,
	fields: Omit<BridgeFields, 'mode' | 'host' | 'port' | 'transport'>
): Promise<Bridge> {
	return api(wrapped(Bridge), '/api/bridges/pair', { method: 'POST', body: { ...fields, code } });
}

export function updateBridge(id: string, fields: BridgeFields): Promise<Bridge> {
	return api(wrapped(Bridge), `/api/bridges/${encodeURIComponent(id)}`, { method: 'PATCH', body: fields });
}

export async function deleteBridge(id: string): Promise<void> {
	await api(Ok, `/api/bridges/${encodeURIComponent(id)}`, { method: 'DELETE' });
}

export function showBridgeCode(id: string): Promise<BridgeWithCode> {
	return api(wrapped(BridgeWithCode), `/api/bridges/${encodeURIComponent(id)}/code`, { method: 'POST' });
}

export function newBridgePassword(id: string): Promise<BridgeWithCode> {
	return api(wrapped(BridgeWithCode), `/api/bridges/${encodeURIComponent(id)}/password`, { method: 'POST' });
}

export function getBridgeStatus(id: string, signal?: AbortSignal): Promise<BridgeStatus> {
	return api(wrapped(BridgeStatus), `/api/bridges/${encodeURIComponent(id)}/status`, { signal });
}
