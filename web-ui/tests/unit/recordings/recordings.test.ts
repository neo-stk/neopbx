// @vitest-environment node
/**
 * The logic of the recording pages: the list's view in the address, how
 * parties and rule targets read, what the rule sheet sends and refuses,
 * and the sizes and codes of the settings.
 */
import { describe, expect, test } from 'vitest';
import type { RecordingRule } from '../../../src/lib/api/recordings.ts';
import {
	codeOk,
	days,
	directionKey,
	fileName,
	filtered,
	fromMegabytes,
	megabytes,
	partyText,
	playable,
	quotaShare,
	announcementsFor,
	queueOptions,
	ruleBody,
	ruleChanges,
	ruleProblem,
	ruleValues,
	serverWide,
	stateTone,
	targetText,
	viewFromParams,
	viewSearch
} from '../../../src/lib/recordings/recordings.ts';
import { recording } from './fixtures.ts';

const rule = (over: Partial<RecordingRule> = {}): RecordingRule => ({
	id: '3',
	department_id: '2',
	name: 'Support hotline',
	position: 0,
	enabled: true,
	applies_to: 'department',
	target_id: '',
	direction: 'external',
	mode: 'always',
	announcement: 'notice_key',
	objection_key: '5',
	allow_control: false,
	protect: false,
	retention_days: 30,
	created_at: '2026-12-05T09:00:00.000Z',
	updated_at: '2026-12-05T09:00:00.000Z',
	...over
});

describe('the list view in the address', () => {
	test('reads known filters and pages, and drops what it does not know', () => {
		const v = viewFromParams(new URLSearchParams('number=%20%2B4930%20&direction=inbound&state=nope&page=3'));
		expect(v).toEqual({ number: '+4930', direction: 'inbound', state: '', page: 3 });
		expect(viewFromParams(new URLSearchParams('page=-2&direction=sideways')).page).toBe(1);
		expect(viewFromParams(new URLSearchParams('direction=sideways')).direction).toBe('');
	});

	test('writes only what differs from the defaults', () => {
		expect(viewSearch({ number: '', direction: '', state: '', page: 1 })).toBe('');
		expect(viewSearch({ number: '030 2312', direction: 'outbound', state: 'failed', page: 2 })).toBe(
			'?number=030+2312&direction=outbound&state=failed&page=2'
		);
		expect(filtered({ number: '', direction: '', state: 'ready', page: 1 })).toBe(true);
		expect(filtered({ number: '', direction: '', state: '', page: 4 })).toBe(false);
	});
});

describe('recordings', () => {
	test('read a party as name and number, or what there is', () => {
		expect(partyText({ number: '300', name: 'Mira Novak', extension_id: '7' })).toBe('Mira Novak (300)');
		expect(partyText({ number: '+493023125995', name: '', extension_id: '' })).toBe('+49 30 23125 995');
		expect(partyText({ number: '201', name: '201', extension_id: '' })).toBe('201');
	});

	test('play and download only when the file is ready', () => {
		expect(playable(recording())).toBe(true);
		expect(playable(recording({ state: 'failed', error: 'no_audio' }))).toBe(false);
		expect(playable(recording({ state: 'processing' }))).toBe(false);
	});

	test('give states their tone and directions their words', () => {
		expect(stateTone('ready')).toBe('good');
		expect(stateTone('failed')).toBe('danger');
		expect(stateTone('recording')).toBe('waiting');
		expect(directionKey('outbound')).toBe('recordings.direction_outbound');
		expect(directionKey('sideways')).toBe('recordings.direction_internal');
	});

	test('name a download by the day and the id', () => {
		expect(fileName(recording())).toBe('recording-20261205-5eed000000000001.wav');
	});
});

describe('rules', () => {
	const lookups = {
		extension: (id: string) => (id === '9' ? { number: '500', name: 'Nora Wagner' } : undefined),
		trunk: (id: string) => (id === '1' ? { name: 'Main line' } : undefined),
		department: (id: string) => (id === '2' ? 'Support' : undefined),
		queue: (id: string) => (id === '7' ? { number: '700', name: 'Support queue' } : undefined)
	};

	test('read their target by kind', () => {
		expect(targetText(rule(), lookups)).toBe('Support');
		expect(targetText(rule({ applies_to: 'extension', target_id: '9' }), lookups)).toBe('500 Nora Wagner');
		expect(targetText(rule({ applies_to: 'trunk', target_id: '1', department_id: '' }), lookups)).toBe(
			'Main line'
		);
		expect(targetText(rule({ applies_to: 'extension', target_id: '77' }), lookups)).toBe('77');
		expect(targetText(rule({ applies_to: 'server', department_id: '' }), lookups)).toBe('');
		expect(targetText(rule({ applies_to: 'queue', target_id: '7' }), lookups)).toBe('700 Support queue');
		expect(targetText(rule({ applies_to: 'queue', target_id: '8' }), lookups)).toBe('8');
	});

	test("offer the queues of the rule's department only, a prompt first (#419)", () => {
		const queues = [
			{ id: '7', number: '700', name: 'Support queue', department_id: '2' },
			{ id: '8', number: '800', name: 'Sales queue', department_id: '3' },
			{ id: '9', number: '701', name: 'Callbacks', department_id: '2' }
		];
		expect(queueOptions(queues, '2', 'Pick a queue')).toEqual([
			{ value: '', label: 'Pick a queue' },
			{ value: '7', label: '700 Support queue' },
			{ value: '9', label: '701 Callbacks' }
		]);
		expect(queueOptions(queues, '4', 'Pick a queue')).toEqual([{ value: '', label: 'Pick a queue' }]);
	});

	test('of the whole server are the server and trunk rules', () => {
		expect(serverWide('server')).toBe(true);
		expect(serverWide('trunk')).toBe(true);
		expect(serverWide('extension')).toBe(false);
	});

	test('send only the fields their kind has', () => {
		const v = {
			...ruleValues(null, '4'),
			name: ' Works council ',
			applies_to: 'extension' as const,
			target_id: '9',
			protect: true
		};
		const body = ruleBody(v);
		expect(body).toMatchObject({
			name: 'Works council',
			applies_to: 'extension',
			target_id: '9',
			protect: true
		});
		expect(body).not.toHaveProperty('department_id');
		const server = ruleBody({ ...v, applies_to: 'server', protect: true, mode: 'never' });
		expect(server).not.toHaveProperty('target_id');
		expect(server.protect).toBe(false);
		expect(server.announcement).toBe('none');
		expect(ruleBody({ ...v, applies_to: 'department' })).toMatchObject({ department_id: '4' });
		expect(ruleBody({ ...v, announcement: 'notice_key', objection_key: '9' }).objection_key).toBe('9');
		expect(ruleBody({ ...v, announcement: 'notice' })).not.toHaveProperty('objection_key');
	});

	test('send only what changed', () => {
		const r = rule();
		expect(ruleChanges(r, ruleValues(r, ''))).toEqual({});
		expect(ruleChanges(r, { ...ruleValues(r, ''), retention_days: '14', enabled: false })).toEqual({
			retention_days: 14,
			enabled: false
		});
	});

	test('refuse a sheet without a name, target, department, days or key', () => {
		const ok = ruleValues(rule(), '2');
		expect(ruleProblem(ok)).toBe('');
		expect(ruleProblem({ ...ok, name: '  ' })).toBe('recording_rules.name_required');
		expect(ruleProblem({ ...ok, applies_to: 'extension', target_id: '' })).toBe(
			'recording_rules.target_required'
		);
		expect(ruleProblem({ ...ok, department_id: '' })).toBe('recording_rules.department_required');
		expect(ruleProblem({ ...ok, retention_days: '-1' })).toBe('recording_rules.retention_invalid');
		expect(ruleProblem({ ...ok, objection_key: '55' })).toBe('recording_rules.key_invalid');
		// A rule that never records has no announcement and no key
		expect(ruleProblem({ ...ok, objection_key: '', mode: 'never' })).toBe('');
	});
});

describe('settings', () => {
	test('turn megabytes and bytes into each other', () => {
		expect(megabytes(500 * 1024 * 1024)).toBe('500');
		expect(fromMegabytes('2048')).toBe(2048 * 1024 * 1024);
		expect(fromMegabytes('1.5')).toBeNull();
		expect(fromMegabytes('')).toBeNull();
	});

	test('check days and dial codes', () => {
		expect(days('90')).toBe(90);
		expect(days('36501')).toBeNull();
		expect(days('x')).toBeNull();
		expect(codeOk('*1')).toBe(true);
		expect(codeOk('#77')).toBe(true);
		expect(codeOk('1')).toBe(false);
		expect(codeOk('*1234567')).toBe(false);
	});

	test('give the share of the quota, or none without one', () => {
		expect(quotaShare(50, 200)).toBe(0.25);
		expect(quotaShare(300, 200)).toBe(1);
		expect(quotaShare(10, 0)).toBeNull();
	});
});

describe('asking a queue caller to agree (#416)', () => {
	test('only a queue rule offers it, and it sends the key the caller agrees with', () => {
		expect(announcementsFor('queue')).toContain('notice_optin');
		for (const applies of ['server', 'trunk', 'department', 'extension'] as const)
			expect(announcementsFor(applies)).not.toContain('notice_optin');
		const v = { ...ruleValues(null, '4'), applies_to: 'queue' as const, target_id: 'q1', department_id: '4' };
		expect(ruleBody({ ...v, announcement: 'notice_optin', objection_key: '1' })).toMatchObject({
			announcement: 'notice_optin',
			objection_key: '1'
		});
		expect(ruleProblem({ ...v, name: 'Support', announcement: 'notice_optin', objection_key: 'x' })).toBe(
			'recording_rules.key_invalid'
		);
	});
});
