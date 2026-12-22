/**
 * The logic of the conference pages without a DOM: the room sheet's form
 * and what it sends, the opening times between the form's local fields and
 * RFC 3339, and the words for a person in a room.
 */
import type {
	Announce,
	CallListEntry,
	Callee,
	ConferenceRoom,
	Participant,
	RoomInput
} from '#lib/api/conferences.ts';
import { wallClockInstant, wallClockText } from '#lib/i18n/format.ts';
import { pinProblem, type PinProblem } from './pins.ts';

export interface RoomForm {
	department_id: string;
	number: string;
	name: string;
	/** '' keeps the PIN the room has (or none for a new room) */
	participant_pin: string;
	moderator_pin: string;
	/** Remove the PIN the room has */
	clear_participant_pin: boolean;
	clear_moderator_pin: boolean;
	max_participants: number;
	wait_for_moderator: boolean;
	end_with_moderator: boolean;
	mute_on_join: boolean;
	announce: Announce;
	music_when_alone: boolean;
	dtmf_passthrough: boolean;
	/** Local date and time (YYYY-MM-DDTHH:MM) in the reader's zone, '' for none */
	opens_at: string;
	closes_at: string;
	moderators: string[];
	/** Who the room calls when it opens; sent only while opens_at is set */
	call_list: CallListEntry[];
}

/** The local field of an RFC 3339 time, in zone ('' is the browser's) */
export function toLocal(value: string | null, zone = ''): string {
	if (!value) return '';
	const at = Date.parse(value);
	return Number.isNaN(at) ? '' : wallClockText(at, zone);
}

/** RFC 3339 in UTC of a local field, '' for an empty or unreadable one */
export function fromLocal(local: string, zone = ''): string {
	if (!local) return '';
	const at = wallClockInstant(local, zone);
	return at === null ? '' : new Date(at).toISOString();
}

export function roomForm(room: ConferenceRoom | null, department: string, zone = ''): RoomForm {
	return {
		department_id: room?.department_id ?? department,
		number: room?.number ?? '',
		name: room?.name ?? '',
		participant_pin: '',
		moderator_pin: '',
		clear_participant_pin: false,
		clear_moderator_pin: false,
		max_participants: room?.max_participants ?? 50,
		wait_for_moderator: room?.wait_for_moderator ?? false,
		end_with_moderator: room?.end_with_moderator ?? false,
		mute_on_join: room?.mute_on_join ?? false,
		announce: room?.announce ?? 'tones',
		music_when_alone: room?.music_when_alone ?? true,
		dtmf_passthrough: room?.dtmf_passthrough ?? false,
		opens_at: toLocal(room?.opens_at ?? null, zone),
		closes_at: toLocal(room?.closes_at ?? null, zone),
		moderators: [...(room?.moderator_extension_ids ?? [])],
		call_list: (room?.call_list ?? []).map((e) => ({ ...e }))
	};
}

export type RoomProblem = 'name' | 'number' | 'size' | 'pins_equal' | 'schedule' | Exclude<PinProblem, null>;

export function roomProblems(f: RoomForm, zone = ''): Partial<Record<keyof RoomForm, RoomProblem>> {
	const out: Partial<Record<keyof RoomForm, RoomProblem>> = {};
	if (!f.name.trim()) out.name = 'name';
	if (!/^[1-9][0-9]{1,7}$/.test(f.number.trim())) out.number = 'number';
	if (!Number.isInteger(f.max_participants) || f.max_participants < 2 || f.max_participants > 200)
		out.max_participants = 'size';
	for (const key of ['participant_pin', 'moderator_pin'] as const) {
		const problem = f[key] ? pinProblem(f[key]) : null;
		if (problem) out[key] = problem;
	}
	if (!out.moderator_pin && f.participant_pin && f.participant_pin === f.moderator_pin)
		out.moderator_pin = 'pins_equal';
	const opens = fromLocal(f.opens_at, zone);
	const closes = fromLocal(f.closes_at, zone);
	if ((f.opens_at && !opens) || (f.closes_at && !closes) || (opens && closes && closes <= opens))
		out.closes_at = 'schedule';
	return out;
}

/** What a save sends: everything for a new room, only what changed for an edit; PINs only when typed or removed */
export function roomInput(f: RoomForm, before: ConferenceRoom | null, zone = ''): RoomInput {
	const next: RoomInput = {
		department_id: f.department_id,
		number: f.number.trim(),
		name: f.name.trim(),
		max_participants: f.max_participants,
		wait_for_moderator: f.wait_for_moderator,
		end_with_moderator: f.end_with_moderator,
		mute_on_join: f.mute_on_join,
		announce: f.announce,
		music_when_alone: f.music_when_alone,
		dtmf_passthrough: f.dtmf_passthrough,
		opens_at: fromLocal(f.opens_at, zone),
		closes_at: fromLocal(f.closes_at, zone),
		moderator_extension_ids: [...f.moderators],
		call_list: f.opens_at ? callList(f.call_list) : []
	};
	const out: RoomInput = {};
	if (!before) {
		Object.assign(out, next);
		if (!out.opens_at) delete out.opens_at;
		if (!out.closes_at) delete out.closes_at;
		if (!out.call_list?.length) delete out.call_list;
	} else {
		const was: RoomInput = {
			department_id: before.department_id,
			number: before.number,
			name: before.name,
			max_participants: before.max_participants,
			wait_for_moderator: before.wait_for_moderator,
			end_with_moderator: before.end_with_moderator,
			mute_on_join: before.mute_on_join,
			announce: before.announce,
			music_when_alone: before.music_when_alone,
			dtmf_passthrough: before.dtmf_passthrough,
			opens_at: before.opens_at ?? '',
			closes_at: before.closes_at ?? '',
			moderator_extension_ids: before.moderator_extension_ids,
			call_list: before.call_list
		};
		for (const k of Object.keys(next) as (keyof RoomInput)[]) {
			const a = JSON.stringify(next[k]);
			const b = JSON.stringify(was[k]);
			if (k === 'opens_at' || k === 'closes_at') {
				// Compare instants, not the server's and the browser's spelling.
				const x = next[k] ? Date.parse(next[k] as string) : 0;
				const y = was[k] ? Date.parse(was[k] as string) : 0;
				if (x !== y) (out as Record<string, unknown>)[k] = next[k];
				continue;
			}
			if (a !== b) (out as Record<string, unknown>)[k] = next[k];
		}
	}
	if (f.participant_pin) out.participant_pin = f.participant_pin;
	else if (f.clear_participant_pin) out.participant_pin = '';
	if (f.moderator_pin) out.moderator_pin = f.moderator_pin;
	else if (f.clear_moderator_pin) out.moderator_pin = '';
	return out;
}

/** The filled rows of the call list: an extension, or a number with a name */
export function callList(rows: readonly CallListEntry[]): CallListEntry[] {
	return rows
		.map((e) =>
			e.extension_id
				? { extension_id: e.extension_id, number: '', name: '', role: e.role }
				: { extension_id: '', number: e.number.trim(), name: e.name.trim(), role: e.role }
		)
		.filter((e) => e.extension_id || e.number);
}

/** How a person called into the room shows while they are not in it */
export const CALLEE_STATE: Record<Callee['state'], { tone: 'warning' | 'neutral' | 'danger'; key: string }> =
	{
		ringing: { tone: 'warning', key: 'live_calls.state_ringing' },
		no_answer: { tone: 'neutral', key: 'callflows.test_no_answer' },
		busy: { tone: 'neutral', key: 'calls.outcome_busy' },
		declined: { tone: 'neutral', key: 'caller.incoming.declined' },
		unavailable: { tone: 'neutral', key: 'calls.outcome_unavailable' },
		left: { tone: 'neutral', key: 'conferences.state_left' },
		refused: { tone: 'danger', key: 'conferences.state_refused' },
		limited: { tone: 'danger', key: 'trunks.fact_call_limit' }
	};

/** Why a room did not call its list, or a part of it, when it opened */
export const CALL_OUT_PROBLEM: Record<Exclude<ConferenceRoom['call_out_problem'], ''>, string> = {
	too_late: 'conferences.call_out_too_late',
	account: 'conferences.call_out_rights',
	permission: 'conferences.call_out_rights',
	extension: 'conferences.call_out_extension',
	limit: 'conferences.call_out_limit'
};

/** How a person in a room shows: speaking, muted or listening */
export function participantState(p: Participant): { tone: 'good' | 'warning' | 'neutral'; key: string } {
	if (p.muted) return { tone: 'warning', key: 'conferences.state_muted' };
	if (p.talking) return { tone: 'good', key: 'conferences.state_talking' };
	return { tone: 'neutral', key: 'conferences.state_listening' };
}

/** Moderators first, then by when they joined */
export function sortParticipants(list: readonly Participant[]): Participant[] {
	return [...list].sort((a, b) =>
		a.role !== b.role ? (a.role === 'moderator' ? -1 : 1) : a.joined_at.localeCompare(b.joined_at)
	);
}
