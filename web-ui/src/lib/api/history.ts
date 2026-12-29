/**
 * What happened between the signed-in person and somebody else
 * (GET /api/me/history): their own calls, voicemail messages, faxes and
 * chat messages with a number or a colleague, newest first. Shapes as in
 * openapi.json (HistoryEvent and its page).
 */

import * as v from 'valibot';
import { api, wrapped } from './client.ts';
import { pageOf } from './users.ts';

export const HISTORY_KINDS = ['call', 'voicemail', 'fax', 'message'] as const;

export const HistoryEvent = v.object({
	/** The id of the call, voicemail message, fax or chat message */
	id: v.string(),
	kind: v.picklist(HISTORY_KINDS),
	at: v.string(),
	/** in: from them; out: from the person */
	direction: v.picklist(['in', 'out']),
	/** A call nobody answered; a fax that could not be sent */
	failed: v.boolean(),
	/** Talking time of a call, length of a voicemail message */
	seconds: v.number(),
	/** Pages of a fax */
	pages: v.number(),
	/** A chat message, or a voicemail message's transcript */
	text: v.string(),
	/** The line, queue or ring group a call came in on; '' for a call straight to the person */
	line: v.string(),
	/** A call with a recording the person may hear */
	recorded: v.boolean(),
	/** The chat a message is in; '' for the rest */
	conversation_id: v.string()
});
export type HistoryEvent = v.InferOutput<typeof HistoryEvent>;
export const HistoryEventPage = pageOf(HistoryEvent);
export type HistoryEventPage = v.InferOutput<typeof HistoryEventPage>;

export interface HistoryQuery {
	/** Numbers of the other side; the server takes ten, so the first ten are asked for */
	number?: readonly string[];
	/** A colleague by their extension */
	extension_id?: string;
	limit?: number;
	offset?: number;
}

const MAX_NUMBERS = 10;

export function listHistory(query: HistoryQuery, signal?: AbortSignal): Promise<HistoryEventPage> {
	const { number, ...rest } = query;
	return api(wrapped(HistoryEventPage), '/api/me/history', {
		query: { ...rest, number: number?.length ? number.slice(0, MAX_NUMBERS).join(',') : undefined },
		signal
	});
}
