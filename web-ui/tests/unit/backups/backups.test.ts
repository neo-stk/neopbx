// @vitest-environment node
/**
 * Settings › Backups without DOM: the schedule's values and request, the
 * checks of the schedule, the passphrase and the target sheet, the body of
 * a target per kind, and what a target row and a running operation say.
 * The fixtures were recorded from a seeded server.
 */
import { describe, expect, test } from 'vitest';
import type { BackupOperation, BackupSchedule, BackupTarget } from '../../../src/lib/api/backups.ts';
import {
	operationFailed,
	operationLine,
	leftOut,
	passphraseProblem,
	scheduleBody,
	scheduleProblems,
	scheduleValues,
	targetBody,
	targetPlace,
	targetProblems,
	targetState,
	targetValues
} from '../../../src/lib/backups/backups.ts';
import schedule from '../../fixtures/backups/schedule.json';
import targets from '../../fixtures/backups/targets.json';
import operation from '../../fixtures/backups/operation.json';

const saved = schedule.data as BackupSchedule;
const nas = targets.data.items[0] as BackupTarget;
const op = operation.data as BackupOperation;

describe('the schedule', () => {
	test('reads the saved schedule and sends it back without a passphrase', () => {
		const v = scheduleValues(saved);
		expect(v).toMatchObject({
			enabled: true,
			frequency: 'daily',
			time: '02:30',
			keep_count: 7,
			keep_days: 30,
			passphrase: ''
		});
		expect(scheduleBody(v)).toEqual({
			enabled: true,
			frequency: 'daily',
			time: '02:30',
			weekday: 1,
			keep_count: 7,
			keep_days: 30,
			leave_out: [],
			target_ids: ['1']
		});
	});

	test('sends a new passphrase, and an empty one to remove it', () => {
		const v = scheduleValues(saved);
		expect(scheduleBody({ ...v, passphrase: 'correct horse battery' }).passphrase).toBe(
			'correct horse battery'
		);
		expect(scheduleBody({ ...v, remove_passphrase: true, passphrase: 'ignored' }).passphrase).toBe('');
		expect('passphrase' in scheduleBody(v)).toBe(false);
	});

	test('refuses a wrong time, keeping nothing and a short passphrase', () => {
		const v = scheduleValues(saved);
		expect(scheduleProblems(v, 12)).toEqual({});
		expect(scheduleProblems({ ...v, time: '24:00' }, 12)).toEqual({ time: 'backups.time_invalid' });
		expect(scheduleProblems({ ...v, keep_count: 0, keep_days: 0 }, 12)).toEqual({
			keep_count: 'backups.keep_none'
		});
		expect(scheduleProblems({ ...v, keep_days: 5000 }, 12)).toEqual({
			keep_days: 'backups.keep_days_invalid'
		});
		// Counted as the server counts: six emoji are six characters
		for (const passphrase of ['short', '😀'.repeat(6)])
			expect(scheduleProblems({ ...v, passphrase }, 12)).toEqual({
				passphrase: 'backups.passphrase_short'
			});
	});
});

describe('a new backup', () => {
	test('takes no passphrase, or one long enough that is typed twice the same', () => {
		expect(passphraseProblem('', '', 12)).toBeNull();
		expect(passphraseProblem('short', 'short', 12)).toEqual({
			field: 'passphrase',
			key: 'backups.passphrase_short'
		});
		expect(passphraseProblem('correct horse battery', 'correct horse batery', 12)).toEqual({
			field: 'repeat',
			key: 'backups.passphrase_mismatch'
		});
		expect(passphraseProblem('correct horse battery', 'correct horse battery', 12)).toBeNull();
	});
});

describe('a target', () => {
	test('sends only the fields of its kind, and secrets only when typed', () => {
		const folder = targetValues(nas);
		expect(targetBody(folder)).toEqual({
			name: 'Fernhill NAS',
			kind: 'folder',
			enabled: true,
			path: '/mnt/nas/neopbx'
		});
		const sftp = {
			...folder,
			kind: 'sftp' as const,
			host: ' backup.fernhill-it.example ',
			user: 'pbx',
			port: '2222'
		};
		expect(targetBody(sftp)).toEqual({
			name: 'Fernhill NAS',
			kind: 'sftp',
			enabled: true,
			host: 'backup.fernhill-it.example',
			port: 2222,
			user: 'pbx',
			folder: '',
			host_key: '',
			allowed_networks: []
		});
		expect(targetBody({ ...sftp, password: 'pw' }).password).toBe('pw');
		const smb = { ...sftp, kind: 'smb' as const, port: '', share: ' Backups ', domain: 'FERNHILL' };
		expect(targetBody(smb)).toEqual({
			name: 'Fernhill NAS',
			kind: 'smb',
			enabled: true,
			host: 'backup.fernhill-it.example',
			port: 445,
			user: 'pbx',
			share: 'Backups',
			domain: 'FERNHILL',
			folder: '',
			allowed_networks: []
		});
		const ftp = { ...sftp, kind: 'ftp' as const, port: '' };
		expect(targetBody(ftp)).toMatchObject({ kind: 'ftp', port: 21, tls: 'explicit', host_key: '' });
		expect(targetBody({ ...ftp, tls: 'implicit' })).toMatchObject({ port: 990, tls: 'implicit' });
		const s3 = targetBody({
			...folder,
			kind: 's3',
			endpoint: 'https://s3.example',
			bucket: 'b',
			access_key_id: 'AK'
		});
		expect('secret_access_key' in s3).toBe(false);
		expect(s3.path).toBeUndefined();
	});

	test('says what is missing per kind, and keeps a stored secret', () => {
		expect(targetProblems({ ...targetValues(null), name: ' ', path: 'relative' }, null)).toEqual({
			name: 'backups.target_name_required',
			path: 'backups.path_absolute'
		});
		const sftp = { ...targetValues(null), name: 'SFTP', kind: 'sftp' as const, host: 'h', user: 'u' };
		expect(targetProblems(sftp, null)).toEqual({ password: 'backups.password_or_key' });
		const stored = { ...nas, kind: 'sftp' as const, host: 'h', port: 22, user: 'u', password_set: true };
		expect(targetProblems(sftp, stored)).toEqual({});
		expect(targetProblems({ ...sftp, folder: 'other' }, stored)).toEqual({});
		// The stored password goes to no other server
		expect(targetProblems({ ...sftp, host: 'elsewhere' }, stored)).toEqual({
			password: 'backups.password_or_key'
		});
		expect(targetProblems({ ...sftp, user: 'other' }, stored)).toEqual({
			password: 'backups.password_or_key'
		});
		expect(targetProblems({ ...sftp, port: '70000' }, stored)).toEqual({
			port: 'backups.port_invalid',
			password: 'backups.password_or_key'
		});
		const smb = { ...sftp, kind: 'smb' as const };
		expect(targetProblems(smb, null)).toEqual({
			password: 'backups.password_needed',
			share: 'backups.share_required'
		});
		const ftp = { ...sftp, kind: 'ftp' as const, tls: 'none' as const };
		expect(targetProblems(ftp, null)).toEqual({
			password: 'backups.password_needed',
			tls: 'backups.tls_needs_network'
		});
		// Nor to one that shows another key or certificate than the trusted one
		const trusting = { ...stored, host_key: 'ssh-ed25519 AAAA' };
		expect(targetProblems({ ...sftp, host_key: 'ssh-ed25519 AAAA' }, trusting)).toEqual({});
		expect(targetProblems({ ...sftp, host_key: 'ssh-ed25519 BBBB' }, trusting)).toEqual({
			password: 'backups.password_needed'
		});
		expect(targetProblems({ ...sftp, host_key: 'ssh-ed25519 BBBB' }, stored)).toEqual({});
		// The first trust of one that answered without, as with a public certificate, is no first one
		expect(targetProblems({ ...sftp, host_key: 'AA:BB' }, { ...stored, answered: true })).toEqual({
			password: 'backups.password_needed'
		});
		// Nor in the clear to where it went encrypted before
		const encrypted = { ...stored, kind: 'ftp' as const, port: 21, tls: 'explicit' as const };
		expect(targetProblems({ ...ftp, tls: 'explicit' }, encrypted)).toEqual({});
		expect(targetProblems({ ...ftp, allowed_networks: ['192.168.10.0/24'] }, encrypted)).toEqual({
			password: 'backups.password_needed'
		});
		const s3 = {
			...targetValues(null),
			name: 'S3',
			kind: 's3' as const,
			endpoint: 'ftp://x',
			bucket: 'B',
			access_key_id: ''
		};
		expect(targetProblems(s3, null)).toEqual({
			endpoint: 'backups.endpoint_invalid',
			bucket: 'backups.bucket_invalid',
			access_key_id: 'backups.access_key_required',
			secret_access_key: 'backups.secret_key_required'
		});
	});

	test('a row says where the copies go and how the last one went', () => {
		expect(targetPlace(nas)).toBe('/mnt/nas/neopbx');
		expect(targetPlace({ ...nas, kind: 'sftp', user: 'pbx', host: 'h', port: 2222, folder: '/neopbx' })).toBe(
			'pbx@h:2222/neopbx'
		);
		expect(targetPlace({ ...nas, kind: 's3', bucket: 'b', prefix: 'pbx' })).toBe('b/pbx');
		expect(targetPlace({ ...nas, kind: 'smb', host: 'nas', share: 'Backups', folder: 'pbx/old' })).toBe(
			'\\\\nas\\Backups\\pbx\\old'
		);
		const ftp = { ...nas, kind: 'ftp' as const, user: 'pbx', host: 'h', tls: 'implicit' as const };
		expect(targetPlace({ ...ftp, port: 990 })).toBe('pbx@h');
		// The usual port follows the encryption
		expect(targetValues({ ...ftp, port: 990 }).port).toBe('');
		expect(targetValues({ ...ftp, port: 9990 }).port).toBe('9990');
		expect(targetState(nas)).toEqual({ tone: 'waiting', key: 'backups.target_unused' });
		expect(targetState({ ...nas, last_upload_at: '2026-12-05T02:30:00.000Z' })).toEqual({
			tone: 'good',
			key: 'backups.target_ok'
		});
		expect(targetState({ ...nas, last_error: 'no space' }).key).toBe('backups.target_failing');
		expect(targetState({ ...nas, enabled: false, last_error: 'no space' }).key).toBe('backups.target_off');
	});
});

describe('a restore that left lines out', () => {
	test('names them by kind', () => {
		expect(leftOut({})).toBe('');
		expect(leftOut({ CREATE: 12, COMMENT: 3, table_rows: 1250 })).toBe(
			'COMMENT 3, CREATE 12, table_rows 1,250'
		);
	});
});

describe('an operation', () => {
	test('names what runs and whether it went wrong', () => {
		expect(operationLine(op)).toEqual({ title: 'backups.backup_running', step: null, vars: {} });
		expect(operationLine({ ...op, step: 'database' }).step).toBe('backups.step_database');
		expect(operationLine({ ...op, kind: 'restore', state: 'restarting', step: 'prepare' })).toEqual({
			title: 'backups.restore_restarting',
			step: 'backups.step_prepare',
			vars: {}
		});
		// A backup that waits for the conversion of recording transcripts says how far it got
		expect(operationLine({ ...op, step: 'speech', speech: { done: 250, total: 1000 } })).toEqual({
			title: 'backups.backup_running',
			step: 'backups.step_speech',
			vars: { done: '250', total: '1,000' }
		});
		expect(operationFailed({ ...op, state: 'succeeded' })).toBe(false);
		expect(operationFailed({ ...op, state: 'failed' })).toBe(true);
		expect(
			operationFailed({
				...op,
				state: 'succeeded',
				uploads: [{ target_id: '1', target_name: 'NAS', ok: false, error: 'x' }]
			})
		).toBe(true);
	});
});
