/**
 * The call journal as the web caller's history shows it: each call seen
 * from one's own extension.
 */

import type { Call } from '#lib/api/calls.ts';

export type HistoryKind = 'incoming' | 'outgoing' | 'missed';

export interface HistoryRow {
	id: string;
	kind: HistoryKind;
	/** The other side's name, '' when the journal has none */
	name: string;
	/** The other side's number as the journal shows it */
	number: string;
	/** What a call back dials; '' for a hidden number */
	callback: string;
	at: string;
	talk_seconds: number;
	/** Someone else took it (a pickup, a group) */
	elsewhere: boolean;
	/** The line or queue an incoming call came through, '' for a direct call */
	line: string;
	/** Fax detection took it from the ringing phones and no page came: missed, it sounded like a fax machine */
	asFax: boolean;
	/** The other side's extension id when it is an internal extension, '' otherwise */
	extension_id: string;
}

/**
 * A journal entry from the point of view of extension `mine`, or of the
 * extension the person had then when the call names it: a call the
 * extension made is outgoing; one it was called on is incoming when
 * someone answered and missed when nobody did. A call to it that another
 * extension answered counts as incoming, marked elsewhere; one handed on to
 * it is just incoming. extNumber gives the
 * number of an extension the journal names without one.
 */
export function historyRow(
	call: Call,
	current: string,
	extNumber: (id: string) => string = () => '',
	helpLineLabel = ''
): HistoryRow {
	const mine = call.own_extension_id || current;
	const outgoing = mine !== '' && call.from_extension_id === mine;
	const extension_id = outgoing ? call.to_extension_id : call.from_extension_id;
	// A help line keeps no number on the server (decision P86): "Help line", no call back
	const helpLine = outgoing && call.help_line;
	const name = helpLine ? helpLineLabel : outgoing ? call.to_name : call.from_name;
	// An internal caller is journalled by its extension; its number comes from the directory
	const number = helpLine ? '' : (outgoing ? call.to_number : call.from_number) || extNumber(extension_id);
	// A call the fax took that brought no page was answered by the fax, but missed for the person
	const asFax = !outgoing && call.missed_as_fax;
	const answered = call.answered_at !== null && !asFax;
	const kind: HistoryKind = outgoing ? 'outgoing' : answered ? 'incoming' : 'missed';
	return {
		id: call.id,
		kind,
		name,
		number,
		callback: call.anonymous && !outgoing ? '' : number,
		at: call.started_at,
		talk_seconds: Math.round(call.talk_ms / 1000),
		elsewhere:
			!outgoing &&
			answered &&
			call.answered_extension_id !== '' &&
			call.answered_extension_id !== mine &&
			(mine === '' || call.to_extension_id === mine),
		line: !outgoing && call.to_extension_id === '' ? call.to_name : '',
		extension_id,
		asFax
	};
}

/** The rows of a page, with the missed ones only when asked. */
export function historyRows(
	calls: readonly Call[],
	mine: string,
	missedOnly = false,
	extNumber: (id: string) => string = () => '',
	helpLineLabel = ''
): HistoryRow[] {
	const rows = calls.map((c) => historyRow(c, mine, extNumber, helpLineLabel));
	return missedOnly ? rows.filter((r) => r.kind === 'missed') : rows;
}

/** The language key and status tone of a row's kind. */
export const KIND_LABEL: Record<HistoryKind, { key: string; icon: string; tone: 'neutral' | 'danger' }> = {
	incoming: { key: 'webcaller.history.incoming', icon: 'call_received', tone: 'neutral' },
	outgoing: { key: 'webcaller.history.outgoing', icon: 'call_made', tone: 'neutral' },
	missed: { key: 'webcaller.history.missed', icon: 'call_missed', tone: 'danger' }
};
