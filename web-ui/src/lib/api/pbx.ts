/**
 * /api/pbx: the server's link to Asterisk (docs/pbx-link.md). The status
 * (link, Asterisk's version and start, the applied configuration, files
 * changed by hand, a restart that is owed), an apply now, and a restart of
 * Asterisk once idle or at once. All need server.config; a restart at once
 * from the browser needs a step-up (decision P26). Shapes as in
 * openapi.json (PBXStatus, PBXApply, PBXRestart).
 */

import * as v from 'valibot';
import { api, wrapped } from './client.ts';

const TimeOrNull = v.nullable(v.string());

export const PBXStatus = v.object({
	/** False when the server runs without Asterisk; the rest is then null or 0 */
	enabled: v.boolean(),
	link: v.nullable(
		v.object({
			connected: v.boolean(),
			since: TimeOrNull,
			reconnects: v.number(),
			error: v.nullable(v.string())
		})
	),
	asterisk: v.nullable(
		v.object({
			version: v.string(),
			started_at: TimeOrNull,
			reloaded_at: TimeOrNull,
			uptime_seconds: v.number(),
			/** The build the server read at the connect; null until then */
			build: v.nullable(
				v.object({
					/** NeoPBX's level of the build, 0 for any other */
					level: v.number(),
					recipe: v.nullable(v.string()),
					/** The build user Asterisk names; null when it names none */
					user: v.nullable(v.string()),
					/** Whether it is the build this server expects */
					expected: v.boolean()
				})
			),
			expected_level: v.number()
		})
	),
	config: v.nullable(
		v.object({
			folder: v.string(),
			revision: v.nullable(v.string()),
			applied_at: TimeOrNull,
			matches_disk: v.nullable(v.boolean()),
			drift: v.array(v.object({ file: v.string(), kind: v.picklist(['changed', 'missing']) })),
			last_error: v.nullable(
				v.object({ code: v.string(), message: v.string(), detail: v.string(), at: TimeOrNull })
			),
			reload_pending: v.array(v.string()),
			login_changes_pending: v.optional(v.number()),
			nat_media_warning: v.nullable(v.string())
		})
	),
	restart: v.nullable(
		v.object({
			needed: v.boolean(),
			files: v.array(v.string()),
			since: TimeOrNull,
			scheduled: v.nullable(v.picklist(['idle', 'now'])),
			scheduled_at: TimeOrNull
		})
	),
	/** Internal numbers and dial codes that call the emergency services when dialled */
	emergency_clashes: v.object({
		numbers: v.array(
			v.object({ number: v.string(), kind: v.string(), department_id: v.string(), emergency: v.string() })
		),
		dial_codes: v.array(v.object({ feature: v.string(), code: v.string() }))
	}),
	registered_devices: v.number(),
	active_calls: v.number(),
	/** The failsafe's first emergency trunk, and whether it can send the emergency caller ID */
	emergency: v.nullable(v.object({ trunk_id: v.nullable(v.string()), carries_caller_id: v.boolean() }))
});
export type PBXStatus = v.InferOutput<typeof PBXStatus>;

export const PBXApply = v.object({
	revision: v.string(),
	changes: v.array(v.object({ file: v.string(), kind: v.picklist(['added', 'changed']) })),
	reloaded: v.array(v.string()),
	restart_needed: v.boolean(),
	restart_files: v.array(v.string())
});
export type PBXApply = v.InferOutput<typeof PBXApply>;

export const PBXRestart = v.object({ when: v.picklist(['idle', 'now']), requested_at: v.string() });

export function getPBXStatus(signal?: AbortSignal): Promise<PBXStatus> {
	return api(wrapped(PBXStatus), '/api/pbx/status', { signal });
}

export function applyPBX(): Promise<PBXApply> {
	return api(wrapped(PBXApply), '/api/pbx/apply', { method: 'POST' });
}

export function restartAsterisk(when: 'idle' | 'now'): Promise<unknown> {
	return api(wrapped(PBXRestart), '/api/pbx/restart', { method: 'POST', body: { when } });
}
