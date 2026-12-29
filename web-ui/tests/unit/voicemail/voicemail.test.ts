// @vitest-environment node
/**
 * The logic of the voicemail pages: naming callers and boxes, which box a
 * page opens, what the box form and the server settings send, and which
 * values the settings form refuses before it sends them.
 */
import * as v from 'valibot';
import { describe, expect, test } from 'vitest';
import { Box, MyBox, type Settings } from '../../../src/lib/api/voicemail.ts';
import {
	boxChange,
	boxLabel,
	boxValues,
	callerText,
	pickBox,
	pinShapeOk,
	serverChange,
	serverProblem,
	serverValues
} from '../../../src/lib/voicemail/voicemail.ts';
import mine from '../../fixtures/voicemail/my-boxes.json';

const boxes = v.parse(v.array(MyBox), mine.data.items);

describe('callers and boxes', () => {
	test('a caller is named by name with the number below, by number alone, or not at all', () => {
		expect(callerText({ caller_name: 'Lena Brandt', caller_number: '+493023125017' })).toEqual({
			name: 'Lena Brandt',
			number: '+49 30 23125 017'
		});
		expect(callerText({ caller_name: '', caller_number: '202' })).toEqual({ name: '202', number: '' });
		expect(callerText({ caller_name: '', caller_number: '' })).toBeNull();
	});

	test('a box is its number and name', () => {
		expect(boxLabel({ number: '690', name: 'Support mailbox' })).toBe('690 Support mailbox');
	});

	test('the page opens the box the address names, else the own box, else the first', () => {
		const own = boxes.find((b) => b.own)!;
		const shared = boxes.find((b) => !b.own)!;
		expect(pickBox(boxes, shared.id)?.id).toBe(shared.id);
		expect(pickBox(boxes, 'nope')?.id).toBe(own.id);
		expect(pickBox(boxes, null)?.id).toBe(own.id);
		expect(pickBox([shared], null)?.id).toBe(shared.id);
		expect(pickBox([], null)).toBeNull();
	});

	test('a PIN is digits only, within its lengths', () => {
		expect(pinShapeOk('4826', 4)).toBe(true);
		expect(pinShapeOk('482', 4)).toBe(false);
		expect(pinShapeOk('48a6', 4)).toBe(false);
		expect(pinShapeOk('1234567890123', 4)).toBe(false);
		expect(pinShapeOk('48261', 6)).toBe(false);
	});
});

describe('the box form', () => {
	const own = v.parse(
		Box,
		boxes.find((b) => b.own)
	);
	const shared = v.parse(
		Box,
		boxes.find((b) => !b.own)
	);

	test('shows a temporary greeting as off once its time is over', () => {
		const at = (hours: number) => new Date(Date.now() + hours * 3_600_000).toISOString();
		const on = (temporary_until: string | null) =>
			boxValues({ ...own, temporary_greeting: true, temporary_until }).temporary_greeting;
		expect([on(null), on(at(1)), on(at(-1))]).toEqual([true, true, false]);
		expect(boxValues({ ...own, temporary_greeting: false, temporary_until: at(1) }).temporary_greeting).toBe(
			false
		);
	});

	test('sends only what changed, the mail address trimmed', () => {
		const values = {
			...boxValues(own),
			delivery: 'attach' as const,
			mail_address: ' clara@fernhill-it.example '
		};
		expect(boxChange(values, ['delivery', 'mail_address'], own.kind)).toEqual({
			delivery: 'attach',
			mail_address: 'clara@fernhill-it.example'
		});
	});

	test("an extension's box never sends a name or number", () => {
		const values = { ...boxValues(own), name: 'Other', number: '999' };
		expect(boxChange(values, ['name', 'number'], own.kind)).toEqual({});
		expect(boxChange({ ...boxValues(shared), name: ' Help ' }, ['name'], shared.kind)).toEqual({
			name: 'Help'
		});
	});
});

describe('the server settings', () => {
	const saved: Settings = {
		max_message_seconds: 180,
		min_message_seconds: 2,
		silence_seconds: 5,
		max_messages: 100,
		pin_min_length: 4,
		pin_max_failures: 5,
		pin_lockout_seconds: 900,
		retention_days: 365,
		quota_bytes: 512 << 20,
		warn_percent: 80,
		callback: true,
		callback_outside: false,
		attach_max_bytes: 10 << 20,
		default_delivery: 'notify',
		archive_target_id: '',
		archive_after_days: 0,
		archive_keep: false,
		archive: {
			last_run_at: null,
			failed: false,
			last_error: '',
			waiting: 0,
			without_copy: 0,
			copies_not_removed: 0,
			removal_error: ''
		}
	};

	test('calling back from elsewhere is off until it is switched on, and saves alone', () => {
		const values = serverValues(saved);
		expect(values.callback_outside).toBe(false);
		expect(serverValues(null).callback_outside).toBe(false);
		expect(serverChange({ ...values, callback_outside: true }, ['callback_outside'])).toEqual({
			callback_outside: true
		});
	});

	test('sizes are shown in MiB and sent back in bytes', () => {
		const values = serverValues(saved);
		expect(values.quota_mib).toBe(512);
		expect(values.attach_max_mib).toBe(10);
		expect(
			serverChange({ ...values, quota_mib: 1024, retention_days: 30 }, ['quota_mib', 'retention_days'])
		).toEqual({
			quota_bytes: 1024 << 20,
			retention_days: 30
		});
	});

	test('values out of range are refused with the server sentence', () => {
		const values = serverValues(saved);
		expect(serverProblem(values, 'max_message_seconds')).toBe('');
		expect(serverProblem({ ...values, max_message_seconds: 5 }, 'max_message_seconds')).toBe(
			'api_errors.voicemail_max_length_invalid'
		);
		expect(serverProblem({ ...values, min_message_seconds: 200 }, 'min_message_seconds')).toBe(
			'api_errors.voicemail_min_length_invalid'
		);
		expect(serverProblem({ ...values, pin_min_length: 3 }, 'pin_min_length')).toBe(
			'api_errors.voicemail_pin_rules_invalid'
		);
		expect(serverProblem({ ...values, attach_max_mib: 26 }, 'attach_max_mib')).toBe(
			'api_errors.voicemail_attach_size_invalid'
		);
		expect(serverProblem({ ...values, warn_percent: 0 }, 'quota_mib')).toBe(
			'api_errors.voicemail_quota_invalid'
		);
	});
});
