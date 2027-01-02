/**
 * What happens when someone calls each number (docs/incoming-paths.md):
 * GET /api/incoming-paths, GET /api/incoming-paths/{did_id} and
 * POST /api/incoming-paths/{did_id}/preview. Shapes as in openapi.json:
 * IncomingPath, IncomingStep, IncomingKey, IncomingSchedule and the page.
 */

import * as v from 'valibot';
import { api, wrapped } from './client.ts';
import type { IVROption } from './ivr.ts';
import type { Destination } from './schedules.ts';
import { pageOf } from './users.ts';

export const IncomingSchedule = v.object({
	id: v.string(),
	name: v.string(),
	state: v.string(),
	hidden: v.boolean()
});
export type IncomingSchedule = v.InferOutput<typeof IncomingSchedule>;

export interface IncomingStep {
	kind: string;
	id: string;
	number: string;
	name: string;
	hidden: boolean;
	offline: boolean;
	/** Office hours the path is not told for: calls take it only while they are open */
	during: IncomingSchedule | null;
	/** Some calls do not take this path, and it cannot tell which */
	elsewhere: boolean;
	when: string;
	after_seconds: number;
	reason: string;
	keys: IncomingKey[] | null;
}

export interface IncomingKey {
	key: string;
	step: IncomingStep;
}

export const IncomingStep: v.GenericSchema<IncomingStep> = v.object({
	kind: v.string(),
	id: v.string(),
	number: v.string(),
	name: v.string(),
	hidden: v.boolean(),
	offline: v.boolean(),
	during: v.nullable(IncomingSchedule),
	elsewhere: v.boolean(),
	when: v.string(),
	after_seconds: v.number(),
	reason: v.string(),
	keys: v.nullable(v.array(v.object({ key: v.string(), step: v.lazy(() => IncomingStep) })))
});

const Steps = v.array(IncomingStep);

export const IncomingPath = v.object({
	did_id: v.string(),
	number: v.string(),
	name: v.string(),
	department_id: v.string(),
	trunk_id: v.string(),
	schedule: v.nullable(IncomingSchedule),
	open: Steps,
	closed: v.nullable(Steps),
	break: v.nullable(Steps),
	holiday: v.nullable(Steps),
	caller_rules: v.number(),
	fax_detect: v.boolean()
});
export type IncomingPath = v.InferOutput<typeof IncomingPath>;

export const IncomingPathPage = pageOf(IncomingPath);
export type IncomingPathPage = v.InferOutput<typeof IncomingPathPage>;

export interface IncomingPathQuery {
	q?: string;
	department_id?: string;
	trunk_id?: string;
	limit: number;
	offset: number;
}

export function listIncomingPaths(query: IncomingPathQuery, signal?: AbortSignal): Promise<IncomingPathPage> {
	return api(wrapped(IncomingPathPage), '/api/incoming-paths', { query: { ...query }, signal });
}

export function getIncomingPath(didId: string, signal?: AbortSignal): Promise<IncomingPath> {
	return api(wrapped(IncomingPath), `/api/incoming-paths/${encodeURIComponent(didId)}`, { signal });
}

/** Settings a preview shows as if they were saved; a member left out keeps what is saved */
export interface IncomingPreview {
	destination?: Destination | null;
	schedule_id?: string;
	closed_destination?: Destination | null;
	break_destination?: Destination | null;
	holiday_destination?: Destination | null;
	menu?: {
		id: string;
		options?: IVROption[];
		timeout_seconds?: number;
		timeout_destination?: Destination | null;
	};
	ring_group?: { id: string; ring_seconds?: number; no_answer_destination?: Destination | null };
	queue?: { id: string; max_wait_seconds?: number; timeout_destination?: Destination | null };
}

export function previewIncomingPath(
	didId: string,
	body: IncomingPreview,
	signal?: AbortSignal
): Promise<IncomingPath> {
	return api(wrapped(IncomingPath), `/api/incoming-paths/${encodeURIComponent(didId)}/preview`, {
		method: 'POST',
		body,
		signal
	});
}
