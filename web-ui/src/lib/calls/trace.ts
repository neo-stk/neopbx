/**
 * The routing trace of a call in words, without a DOM: what each step
 * decided on, what it names and what came out of it (engine/trace.go,
 * GET /api/calls/{id}/trace).
 */

import type { CallTraceStep } from '#lib/api/calls.ts';
import { KIND_KEY, SKIPPED } from '#lib/callrules/callrules.ts';
import { DIRECTION_KEY, OUTCOME_KEY, RESULT_KEY } from './calllog.ts';

type Translate = (key: string, vars?: Record<string, string | number>) => string;

export interface TraceRow {
	/** Milliseconds from the call's start */
	at: number;
	/** What was decided on, such as "Outbound rule" */
	what: string;
	/** The rule, line or destination, '' for none */
	name: string;
	/** What came out of it, '' for a plain step */
	result: string;
}

const WHAT_KEY: Readonly<Record<string, string>> = {
	number: 'server.reports.col.to_number',
	incoming_line: 'calls.col_trunk',
	caller_block: 'calls.role_caller',
	inbound_rule: 'audit.target_inbound_rule',
	hours: 'supervisor.path_hours',
	destination: 'calls.trace_sent_to',
	dialled: 'server.reports.col.to_number',
	outbound_rule: 'audit.target_outbound_rule',
	line: 'calls.col_trunk',
	call_limit: 'calls.trace_limit',
	blocked_address: 'calls.trace_blocked_address',
	forward: 'calls.trace_forwarded_to',
	cut: 'calls.trace_cut'
};

const HOURS_KEY: Readonly<Record<string, string>> = {
	open: 'officehours.state_open',
	closed: 'officehours.state_closed',
	break: 'officehours.state_break',
	holiday: 'officehours.state_holiday'
};

const TRACE_KEY: Readonly<Record<string, string>> = {
	used: 'calls.trace_used',
	closed_next: 'calls.trace_closed_next',
	no_line: 'calls.trace_no_line',
	tried: 'calls.trace_tried',
	second_server: 'calls.trace_second_server',
	taken: 'calls.trace_taken',
	off: 'calls.trace_line_off',
	call_limit: 'calls.trace_full',
	department_call_limit: 'calls.trace_full_department',
	not_registered: 'calls.trace_not_registered',
	unknown: 'calls.trace_unknown_number',
	other_company: 'calls.trace_other_company',
	other_line: 'calls.trace_other_line',
	loop: 'calls.trace_loop',
	limit: 'calls.trace_forward_limit',
	refused: 'calls.trace_refused',
	dial_failed: 'calls.result_failed',
	own_number: 'calls.trace_own_number',
	country_blocked: 'calls.outcome_blocked'
};

const TARGET_KEY: Readonly<Record<string, string>> = {
	external_number: 'forwarding.target_external',
	number: 'forwarding.target_external',
	my_mobile: 'forwarding.target_my_mobile'
};

function resultKey(s: CallTraceStep): string {
	switch (s.kind) {
		case 'hours':
			return HOURS_KEY[s.result] ?? '';
		case 'dialled':
			return DIRECTION_KEY[s.result] ?? OUTCOME_KEY[s.result] ?? TRACE_KEY[s.result] ?? '';
		case 'line':
			return TRACE_KEY[s.result] ?? SKIPPED[s.result] ?? RESULT_KEY[s.result] ?? '';
	}
	return TRACE_KEY[s.result] ?? OUTCOME_KEY[s.result] ?? '';
}

/** The steps as rows; one that only says all is well, a number the line knows, is left out */
export function traceRows(steps: readonly CallTraceStep[], startedAt: string, t: Translate): TraceRow[] {
	const start = Date.parse(startedAt);
	return steps
		.filter((s) => !(s.kind === 'number' && s.result === 'known'))
		.map((s) => {
			const kind = KIND_KEY[s.target_kind];
			let name = s.hidden ? t('calls.trace_hidden') : s.target_name;
			if (!name && TARGET_KEY[s.target_kind]) name = t(TARGET_KEY[s.target_kind] ?? '');
			// A destination says its kind too: "Queue 600 Support"
			if (kind) name = name ? `${t(kind)} ${name}` : t(kind);
			const key = resultKey(s);
			return {
				at: Math.max(0, Date.parse(s.at) - start),
				what: WHAT_KEY[s.kind] ? t(WHAT_KEY[s.kind] ?? '') : s.kind,
				name,
				result: key ? t(key) : ''
			};
		});
}
