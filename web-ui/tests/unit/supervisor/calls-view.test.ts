// @vitest-environment node
import fs from 'node:fs';
import path from 'node:path';
import { describe, expect, test } from 'vitest';
import { SEGMENT_KEY, word } from '#lib/calls/calllog.ts';
import { formatDuration } from '#lib/i18n/format.ts';
import type { Call, CallFilters } from '../../../src/lib/api/calls.ts';
import {
	EMPTY_SUPERVISOR_CALLS_VIEW,
	activeTranscriptIndex,
	buildCallPath,
	callBackNumber,
	callDurationSeconds,
	callHandlerLabel,
	callNameLookupFrom,
	callPrimaryParty,
	callRowSummaryParts,
	formatCodecName,
	hasAdvancedCallFilters,
	isMissedCall,
	isSupervisorCallsFiltered,
	primaryCallQuality,
	supervisorCallsQuery,
	supervisorCallsViewFromParams,
	supervisorCallsViewSearch
} from '../../../src/lib/supervisor/calls-view.ts';

const FILTERS: CallFilters = {
	departments: [{ id: '2', name: 'Support', number: '' }],
	extensions: [
		{ id: '10', name: 'Mira Novak', number: '300' },
		{ id: '11', name: 'Tobias Lang', number: '400' }
	],
	trunks: [{ id: '1', name: 'Main line', number: '' }],
	queues: [{ id: '5', name: 'Support line', number: '700' }]
};

const NAMES = callNameLookupFrom(FILTERS);

const T = (key: string, vars?: Record<string, string>) => {
	const map: Record<string, string> = {
		'api_errors.chat_contact_opted_out': 'The person asked for no more messages (STOP).',
		'calls.direction_internal': 'Internal',
		'calls.direction_outbound': 'Outbound',
		'calls.outcome_no_answer': 'No answer',
		'calls.outcome_voicemail': 'Voicemail',
		'calls.result_no_answer': 'not answered',
		'calls.result_vm_message': 'Left a message',
		'live_calls.state_on_hold': 'On hold',
		'audit.target_conference_room': 'Conference room',
		'officehours.state_open': 'Open',
		'queues.callback': 'Callback',
		'supervisor.calls_via_direct': `Direct ${vars?.number ?? ''}`,
		'supervisor.calls_tag_recording': 'Recording',
		'supervisor.calls_tag_transcript': 'Transcript',
		'supervisor.path_inbound_line': 'Main number',
		'supervisor.path_menu': 'Voice menu',
		'supervisor.path_pressed': `Pressed ${vars?.keys ?? ''}`,
		'supervisor.path_queue': 'Queue',
		'supervisor.path_waited': `Waited ${vars?.duration ?? ''}`,
		'supervisor.path_ring_group': 'Ring group',
		'supervisor.path_rang': `Rang ${vars?.duration ?? ''}`,
		'calls.segment_voicemail': 'Voicemail',
		'supervisor.path_ended': 'Call ended',
		'supervisor.path_tag': `Tagged: ${vars?.tag ?? ''}`,
		'supervisor.path_caller_hung_up': 'Caller hung up',
		'supervisor.path_fax_detect': 'Listened for a fax machine',
		'supervisor.path_fax_heard': 'fax machine heard',
		'supervisor.path_fax_answered': 'a person answered first',
		'supervisor.path_fax_hung_up': 'caller hung up',
		'supervisor.path_fax_none': 'no fax machine heard',
		'supervisor.path_callee_hung_up': 'Callee hung up',
		'supervisor.path_system_ended': 'Ended by system'
	};
	return map[key] ?? key;
};

function sampleCall(overrides: Partial<Call> = {}): Call {
	return {
		id: 'c1',
		department_id: '2',
		direction: 'inbound',
		from_number: '+493023125417',
		from_name: 'Nordlicht Bäckerei',
		from_extension_id: '',
		from_device_id: '',
		to_number: '+493023125100',
		to_name: 'Mira Novak',
		to_extension_id: '10',
		answered_extension_id: '10',
		answered_device_id: '50',
		answered_device_name: 'Desk phone',
		trunk_id: '1',
		trunk_name: 'Main line',
		did: '+493023125100',
		outbound_rule_id: '',
		inbound_rule_id: '',
		caller_id_received: '+493023125417',
		caller_id_presented: '',
		anonymous: false,
		emergency: false,
		help_line: false,
		missed_as_fax: false,
		started_at: '2026-12-07T11:14:02.000Z',
		answered_at: '2026-12-07T11:14:29.000Z',
		ended_at: '2026-12-07T11:19:42.000Z',
		ring_ms: 27000,
		talk_ms: 313000,
		outcome: 'answered',
		ended_by: 'caller',
		cause: 16,
		has_recording: true,
		has_transcript: true,
		queue_name: 'Support line',
		queue_number: '700',
		...overrides
	};
}

describe('SupervisorCallsView URL state and API query', () => {
	test('round-trips filters and accepts legacy ?number= alias', () => {
		const fromLegacy = supervisorCallsViewFromParams(
			new URLSearchParams('number=23125991&missed=1&recorded=true&queue=5&direction=inbound&page=2')
		);
		expect(fromLegacy).toMatchObject({
			q: '23125991',
			missed: true,
			recorded: true,
			queue: '5',
			direction: 'inbound',
			page: 2
		});
		expect(hasAdvancedCallFilters(fromLegacy)).toBe(true);
		expect(isSupervisorCallsFiltered(fromLegacy)).toBe(true);
		expect(supervisorCallsViewSearch(fromLegacy)).toBe(
			'?q=23125991&missed=1&recorded=1&queue=5&direction=inbound&page=2'
		);
		expect(supervisorCallsQuery(fromLegacy)).toMatchObject({
			q: '23125991',
			missed: 'true',
			recorded: 'true',
			queue_id: '5',
			direction: 'inbound'
		});
	});

	test('drops unknown direction/outcome/source values cleanly', () => {
		const parsed = supervisorCallsViewFromParams(
			new URLSearchParams('direction=sideways&outcome=bogus&source=fax&from=nope&page=-3')
		);
		expect(parsed).toEqual(EMPTY_SUPERVISOR_CALLS_VIEW);
		expect(isSupervisorCallsFiltered(parsed)).toBe(false);
		expect(supervisorCallsViewSearch(parsed)).toBe('');
	});

	test('keeps source only when transcript mode is active', () => {
		const v = supervisorCallsViewFromParams(new URLSearchParams('transcript=1&source=recording&q=printer'));
		expect(v.transcript).toBe(true);
		expect(v.source).toBe('recording');
		expect(supervisorCallsViewSearch(v)).toBe('?q=printer&transcript=1&source=recording');
	});
});

describe('call presentation helpers', () => {
	test('summarises an inbound recorded, transcribed support call cleanly', () => {
		const c = sampleCall();
		expect(isMissedCall(c)).toBe(false);
		expect(callPrimaryParty(c, 'Anonymous')).toEqual({
			name: 'Nordlicht Bäckerei',
			number: '+49 30 23125 417'
		});
		expect(callHandlerLabel(c, NAMES)).toBe('Mira Novak 300');
		expect(callBackNumber(c)).toBe('+493023125417');
		expect(callDurationSeconds(c)).toBe(313);
		expect(callRowSummaryParts(c, NAMES, T)).toEqual([
			'Mira Novak 300',
			'Support line 700',
			'Recording',
			'Transcript'
		]);
	});

	test('a fax call says fax, never missed; a call that only sounded like a fax machine is a missed call', () => {
		const fax = sampleCall({
			kind: 'fax',
			fax_box_id: '3',
			outcome: 'no_answer',
			answered_at: null,
			has_recording: false,
			has_transcript: false
		});
		const parts = callRowSummaryParts(fax, NAMES, T);
		// The direction alone while the box is out of sight, its name when it is known
		expect(parts).toContain(T('fax.call_in'));
		expect(
			callRowSummaryParts(fax, { ...NAMES, faxBox: (id) => (id === '3' ? 'Office fax' : '') }, T)
		).toContain(T('fax.call_into', { box: 'Office fax' }));
		expect(parts).not.toContain(T('calls.outcome_no_answer'));
		const missed = sampleCall({
			missed_as_fax: true,
			outcome: 'no_answer',
			answered_at: null,
			has_recording: false,
			has_transcript: false
		});
		const missedParts = callRowSummaryParts(missed, NAMES, T);
		expect(missedParts).toContain(T('caller.recent.missed_fax'));
		expect(missedParts).not.toContain(T('calls.outcome_no_answer'));
	});

	test('shows called party as primary on outbound calls and omits callback for anonymous callers', () => {
		const out = sampleCall({
			direction: 'outbound',
			from_extension_id: '11',
			from_name: 'Tobias Lang',
			from_number: '400',
			to_name: 'Spreeblick GmbH',
			to_number: '+493023125993',
			queue_name: undefined,
			queue_number: undefined,
			has_transcript: false
		});
		expect(callPrimaryParty(out, 'Anonymous')).toEqual({
			name: 'Spreeblick GmbH',
			number: '+49 30 23125 993'
		});
		expect(callHandlerLabel(out, NAMES)).toBe('Tobias Lang 400');
		expect(callBackNumber(out)).toBe('+493023125993');

		// A second outside number someone added or merged into the call
		const both = { ...out, also_called: ['+493023125994'] };
		expect(callPrimaryParty(both, 'Anonymous').number).toBe('+49 30 23125 993, +49 30 23125 994');
		expect(callPrimaryParty({ ...both, to_name: '' }, 'Anonymous')).toEqual({
			name: '+49 30 23125 993',
			number: '+49 30 23125 994'
		});

		const anon = sampleCall({ anonymous: true, from_name: '', from_number: '' });
		expect(callPrimaryParty(anon, 'Anonymous')).toEqual({ name: 'Anonymous', number: '' });
		expect(callBackNumber(anon)).toBe('');
	});

	test('shows a call to a help line as one, with no number and no call back', () => {
		const help = sampleCall({
			direction: 'outbound',
			from_extension_id: '11',
			from_name: 'Tobias Lang',
			from_number: '400',
			to_name: '',
			to_number: '',
			help_line: true
		});
		expect(callPrimaryParty(help, 'Anonymous', 'Help line')).toEqual({ name: 'Help line', number: '' });
		expect(callBackNumber(help)).toBe('');
	});

	test('detects missed calls accurately', () => {
		expect(isMissedCall({ answered_at: null, outcome: 'no_answer' })).toBe(true);
		expect(isMissedCall({ answered_at: null, outcome: 'voicemail' })).toBe(true);
		expect(isMissedCall({ answered_at: '2026-12-07T11:14:29.000Z', outcome: 'answered' })).toBe(false);
	});
});

describe('buildCallPath', () => {
	test('shows the question and the decision independently of step names', () => {
		const call = sampleCall({
			segments: ['asked', 'yes', 'no', 'no_answer', 'failed'].map((result) => ({
				kind: 'call_flow_consent',
				extension_id: '',
				device_id: '',
				trunk_id: '',
				target_kind: 'call_flow',
				target_id: '4',
				started_at: '2026-12-07T11:14:02.000Z',
				ended_at: '2026-12-07T11:14:02.000Z',
				duration_ms: 0,
				result,
				detail: '',
				recording_id: ''
			}))
		});
		expect(
			buildCallPath(call, NAMES, (key) => key)
				.filter((step) => step.title === 'supervisor.path_flow_consent')
				.map((step) => step.detail)
		).toEqual([
			'supervisor.path_flow_consent_asked',
			'recordings.yes',
			'recordings.no',
			'callflows.test_no_answer',
			'supervisor.path_flow_consent_failed'
		]);
	});

	test('explains why chat refused a flow text', () => {
		const call = sampleCall({
			segments: [
				{
					kind: 'call_flow_message',
					extension_id: '',
					device_id: '',
					trunk_id: '',
					target_kind: 'call_flow',
					target_id: '4',
					started_at: '2026-12-07T11:14:02.000Z',
					ended_at: '2026-12-07T11:14:02.000Z',
					duration_ms: 0,
					result: 'refused',
					detail: 'sms:chat_contact_opted_out',
					recording_id: ''
				}
			]
		});
		expect(buildCallPath(call, NAMES, T).map((step) => step.detail)).toContain(
			'The person asked for no more messages (STOP).'
		);
		for (const [reason, key] of [
			['invalid_text', 'invalid_text'],
			['not_recognized', 'unknown'],
			['error', 'error']
		] as const) {
			const failure = {
				...call,
				segments: call.segments?.map((segment) => ({ ...segment, detail: `sms:${reason}` }))
			};
			expect(buildCallPath(failure, NAMES, (name) => name).map((step) => step.detail)).toContain(
				`supervisor.path_flow_message_why_${key}`
			);
		}
	});

	test('builds chronological journey steps folding redundant answered ring into talk', () => {
		const c = sampleCall({
			segments: [
				{
					kind: 'ivr',
					extension_id: '',
					device_id: '',
					trunk_id: '',
					target_kind: 'ivr_menu',
					target_id: '4',
					target_name: 'Main menu',
					started_at: '2026-12-07T11:14:06.000Z',
					ended_at: '2026-12-07T11:14:11.000Z',
					duration_ms: 5000,
					result: 'option',
					detail: '1',
					recording_id: ''
				},
				{
					kind: 'queue',
					extension_id: '',
					device_id: '',
					trunk_id: '',
					target_kind: 'queue',
					target_id: '5',
					target_name: 'Support line',
					target_number: '700',
					queue_name: 'Support line',
					started_at: '2026-12-07T11:14:11.000Z',
					ended_at: '2026-12-07T11:14:29.000Z',
					duration_ms: 18000,
					result: 'answered',
					detail: '',
					recording_id: ''
				},
				{
					kind: 'ring',
					extension_id: '10',
					device_id: '50',
					trunk_id: '',
					target_kind: '',
					target_id: '',
					started_at: '2026-12-07T11:14:24.000Z',
					ended_at: '2026-12-07T11:14:29.000Z',
					duration_ms: 5000,
					result: 'answered',
					detail: '',
					recording_id: ''
				},
				{
					kind: 'talk',
					extension_id: '10',
					device_id: '50',
					device_name: 'Desk phone',
					trunk_id: '',
					target_kind: '',
					target_id: '',
					started_at: '2026-12-07T11:14:29.000Z',
					ended_at: '2026-12-07T11:19:42.000Z',
					duration_ms: 313000,
					result: 'answered',
					detail: '',
					recording_id: ''
				},
				{
					kind: 'recording',
					extension_id: '',
					device_id: '',
					trunk_id: '',
					target_kind: '',
					target_id: '',
					started_at: '2026-12-07T11:14:29.000Z',
					ended_at: '2026-12-07T11:19:42.000Z',
					duration_ms: 313000,
					result: 'call_ended',
					detail: '',
					recording_id: 'rec1'
				}
			]
		});
		const steps = buildCallPath(c, NAMES, T);
		expect(steps.map((s) => s.title)).toEqual([
			'+49 30 23125 100',
			'Main menu',
			'Support line 700',
			'Mira Novak 300',
			'Call ended'
		]);
		expect(steps[1]?.detail).toBe('Pressed 1');
		expect(steps[3]?.detail).toBe('Desk phone, 05:13');
		expect(steps[4]).toMatchObject({ kind: 'end', detail: 'Caller hung up' });
	});

	test('names the listening for a fax machine and what it heard', () => {
		const seg = (result: string, ms: number) => ({
			kind: 'fax_detect',
			extension_id: '',
			device_id: '',
			trunk_id: '',
			target_kind: 'fax',
			target_id: '3',
			target_name: 'Office fax',
			started_at: '2026-12-07T11:14:06.000Z',
			ended_at: '2026-12-07T11:14:11.000Z',
			duration_ms: ms,
			result,
			detail: '',
			recording_id: ''
		});
		const step = (result: string, ms: number) =>
			buildCallPath(sampleCall({ segments: [seg(result, ms)] }), NAMES, T).find(
				(s) => s.title === 'Listened for a fax machine'
			);
		expect(step('none', 5000)?.detail).toBe(`${formatDuration(5)}, no fax machine heard`);
		expect(step('fax', 2000)?.detail).toBe(`${formatDuration(2)}, fax machine heard`);
		expect(step('hung_up', 1000)?.detail).toBe(`${formatDuration(1)}, caller hung up`);
		expect(step('answered', 3000)?.detail).toBe(`${formatDuration(3)}, a person answered first`);
	});

	test('keeps ring step on missed calls with no talk segment', () => {
		const missed = sampleCall({
			answered_at: null,
			talk_ms: 0,
			outcome: 'no_answer',
			ended_by: 'system',
			segments: [
				{
					kind: 'ring',
					extension_id: '10',
					device_id: '',
					trunk_id: '',
					target_kind: '',
					target_id: '',
					started_at: '2026-12-07T11:14:02.000Z',
					ended_at: '2026-12-07T11:14:32.000Z',
					duration_ms: 30000,
					result: 'no_answer',
					detail: '',
					recording_id: ''
				}
			]
		});
		const steps = buildCallPath(missed, NAMES, T);
		expect(steps.map((s) => s.title)).toEqual(['+49 30 23125 100', 'Mira Novak 300', 'Call ended']);
	});

	test("a call flow's tag is a step of its own, not a raw segment kind", () => {
		const tagged = sampleCall({
			answered_at: null,
			talk_ms: 0,
			outcome: 'no_answer',
			ended_by: 'system',
			segments: [
				{
					kind: 'tag',
					extension_id: '',
					device_id: '',
					trunk_id: '',
					target_kind: 'call_flow',
					target_id: '4',
					started_at: '2026-12-07T11:14:02.000Z',
					ended_at: '2026-12-07T11:14:02.000Z',
					duration_ms: 0,
					result: '',
					detail: 'order line',
					recording_id: ''
				}
			]
		});
		const steps = buildCallPath(tagged, NAMES, T);
		expect(steps.map((s) => s.title)).toContain('Tagged: order line');
	});

	test('represents queue offers, holds, transfers, conferences and ring-group fan-outs accurately', () => {
		const queueWithMissedOffer = sampleCall({
			segments: [
				{
					kind: 'queue',
					extension_id: '',
					device_id: '',
					trunk_id: '',
					target_kind: 'queue',
					target_id: '5',
					target_name: 'Support line',
					target_number: '700',
					started_at: '2026-12-07T11:14:00.000Z',
					ended_at: '2026-12-07T11:14:10.000Z',
					duration_ms: 10000,
					result: '',
					detail: '',
					recording_id: ''
				},
				{
					kind: 'queue_offer',
					extension_id: '11',
					device_id: '',
					trunk_id: '',
					target_kind: 'queue',
					target_id: '5',
					target_name: 'Support line',
					target_number: '700',
					started_at: '2026-12-07T11:14:10.000Z',
					ended_at: '2026-12-07T11:14:22.000Z',
					duration_ms: 12000,
					result: 'no_answer',
					detail: '',
					recording_id: ''
				},
				{
					kind: 'queue_offer',
					extension_id: '10',
					device_id: '',
					trunk_id: '',
					target_kind: 'queue',
					target_id: '5',
					target_name: 'Support line',
					target_number: '700',
					started_at: '2026-12-07T11:14:22.000Z',
					ended_at: '2026-12-07T11:14:30.000Z',
					duration_ms: 8000,
					result: 'answered',
					detail: '',
					recording_id: ''
				},
				{
					kind: 'talk',
					extension_id: '10',
					device_id: '50',
					device_name: 'Desk phone',
					trunk_id: '',
					target_kind: '',
					target_id: '',
					started_at: '2026-12-07T11:14:30.000Z',
					ended_at: '2026-12-07T11:15:30.000Z',
					duration_ms: 60000,
					result: 'held',
					detail: '',
					recording_id: ''
				},
				{
					kind: 'hold',
					extension_id: '10',
					device_id: '',
					trunk_id: '',
					target_kind: '',
					target_id: '',
					started_at: '2026-12-07T11:15:30.000Z',
					ended_at: '2026-12-07T11:16:00.000Z',
					duration_ms: 30000,
					result: 'merged',
					detail: '',
					recording_id: ''
				},
				{
					kind: 'conference',
					extension_id: '',
					device_id: '',
					trunk_id: '',
					target_kind: '',
					target_id: '',
					started_at: '2026-12-07T11:16:00.000Z',
					ended_at: '2026-12-07T11:18:00.000Z',
					duration_ms: 120000,
					result: 'left',
					detail: '',
					recording_id: ''
				}
			]
		});
		const steps = buildCallPath(queueWithMissedOffer, NAMES, T);
		expect(steps.map((s) => `${s.title} | ${s.detail}`)).toEqual([
			'+49 30 23125 100 | Main line',
			`Support line 700 | Waited ${formatDuration(30)}`,
			`Tobias Lang 400 | Rang ${formatDuration(12)}, not answered`,
			'Mira Novak 300 | Desk phone, 01:00',
			`Mira Novak 300 | On hold, ${formatDuration(30)}`,
			'Conference room | 02:00',
			'Call ended | Caller hung up'
		]);
	});
});

describe('quality and transcript helpers', () => {
	test('picks worst measured leg quality and computes signal bars', () => {
		const qGood = {
			device_id: '1',
			reported_at: '2026-12-07T11:20:00.000Z',
			duration_ms: 60000,
			samples: 30,
			codec: 'opus',
			mos: 4.38,
			level: 'good' as const,
			reason: null,
			average: {
				packets_lost_percent: 0.1,
				jitter_ms: 4,
				rtt_ms: 20,
				bitrate_kbps: 32,
				concealed_percent: 0
			},
			worst: {
				offset_ms: 0,
				duration_ms: 10000,
				mos: 4.3,
				reason: null,
				packets_lost_percent: 0.2,
				jitter_ms: 5,
				rtt_ms: 21
			},
			levels_percent: { good: 100, fair: 0, poor: 0 },
			recoveries: 0,
			relayed: false
		};
		const qFair = {
			...qGood,
			mos: 3.71,
			level: 'fair' as const,
			reason: 'packet_loss' as const,
			relayed: true
		};
		const c = sampleCall({
			legs: [
				{
					channel_id: 'l1',
					role: 'caller',
					extension_id: '10',
					device_id: '1',
					trunk_id: '',
					number: '300',
					started_at: '2026-12-07T11:14:02.000Z',
					ringing_at: null,
					answered_at: '2026-12-07T11:14:05.000Z',
					ended_at: '2026-12-07T11:15:05.000Z',
					result: 'answered',
					cause: 16,
					quality: qGood
				},
				{
					channel_id: 'l2',
					role: 'callee',
					extension_id: '11',
					device_id: '2',
					trunk_id: '',
					number: '400',
					started_at: '2026-12-07T11:14:02.000Z',
					ringing_at: null,
					answered_at: '2026-12-07T11:14:05.000Z',
					ended_at: '2026-12-07T11:15:05.000Z',
					result: 'answered',
					cause: 16,
					quality: qFair
				}
			]
		});
		const strip = primaryCallQuality(c);
		expect(strip?.quality.level).toBe('fair');
		expect(strip?.bars).toBe(3);
		expect(formatCodecName('opus', true, 'Relayed')).toBe('Opus, Relayed');
		expect(formatCodecName('pcma', false, 'Relayed')).toBe('PCMA');
	});

	test('finds the active transcript line for a playback timestamp', () => {
		const lines = [{ start_ms: 600 }, { start_ms: 3600 }, { start_ms: 10200 }];
		expect(activeTranscriptIndex(lines, 0)).toBe(-1);
		expect(activeTranscriptIndex(lines, 0.7)).toBe(0);
		expect(activeTranscriptIndex(lines, 5.0)).toBe(1);
		expect(activeTranscriptIndex(lines, 18.0)).toBe(2);
	});
});

describe('step names shared with the call sheet', () => {
	const en = JSON.parse(
		fs.readFileSync(
			path.resolve(__dirname, '../../../../neopbx-server/console/static/files/lang/en.json'),
			'utf8'
		)
	) as Record<string, Record<string, string>>;
	const real = (key: string) => {
		const [a = '', b = ''] = key.split('.');
		return en[a]?.[b] ?? key;
	};

	// A step that has no name of its own (no menu, queue, slot or person)
	// is called the same on the call detail page as on the call sheet
	test.each([
		'hours',
		'ivr',
		'queue',
		'ring_group',
		'voicemail',
		'hold',
		'conference',
		'fax_detect',
		'park',
		'move'
	])('%s', (kind) => {
		const call = sampleCall({
			answered_extension_id: '',
			answered_device_id: '',
			segments: [
				{
					kind,
					extension_id: '',
					device_id: '',
					trunk_id: '',
					target_kind: '',
					target_id: '',
					target_name: '',
					started_at: '2026-12-07T11:14:06.000Z',
					ended_at: '2026-12-07T11:14:11.000Z',
					duration_ms: 5000,
					result: '',
					detail: '',
					recording_id: ''
				}
			]
		});
		const step = buildCallPath(call, NAMES, real).find((s) => s.at === '2026-12-07T11:14:06.000Z');
		expect(step?.title).toBe(word(SEGMENT_KEY, kind, real));
	});
});

test('a call into a Discord channel shows the stretch once, with its result', () => {
	const call = sampleCall({
		direction: 'internal',
		to_name: 'Support voice chat',
		segments: [
			{
				kind: 'discord_channel',
				extension_id: '10',
				device_id: '',
				trunk_id: '',
				target_kind: '',
				target_id: '',
				target_name: '',
				started_at: '2026-12-07T11:14:06.000Z',
				ended_at: '2026-12-07T11:14:47.000Z',
				duration_ms: 41_000,
				result: 'time_up',
				detail: '',
				recording_id: ''
			}
		]
	});
	const steps = buildCallPath(call, NAMES, T).filter((s) => s.kind === 'step');
	expect(steps).toHaveLength(1);
	expect(steps[0]?.title).toBe('Support voice chat');
	expect(steps[0]?.detail).toBe('audit.target_discord_channel, calls.result_dc_time_up, 00:41');
});
