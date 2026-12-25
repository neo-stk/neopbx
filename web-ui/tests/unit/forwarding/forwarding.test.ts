// @vitest-environment node
/**
 * The logic of the status and forwarding pages: status words and marks,
 * target forms and back, profiles with "same for all callers", days and
 * hours, and which dial codes belong to statuses.
 */
import { describe, expect, test } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import type { StatusProfile } from '../../../src/lib/api/forwarding.ts';
import {
	daysText,
	firstIncomplete,
	hoursProblem,
	mayEditOthers,
	maySetStatusOfOthers,
	mayOpenOthers,
	profileForm,
	profileOf,
	statusCodes,
	statusLabel,
	statusMark,
	targetForm,
	targetIncomplete,
	targetOf,
	validClock
} from '../../../src/lib/forwarding/forwarding.ts';

const strings = en as unknown as Record<string, Record<string, string>>;
const t = (key: string) => {
	const [area, name] = key.split('.') as [string, string];
	return strings[area]?.[name] ?? key;
};

const profile = (over: Partial<StatusProfile> = {}): StatusProfile => ({
	status: 'available',
	no_answer_seconds: 0,
	ring_devices: true,
	ring_mobile: false,
	accept_multiple_calls: true,
	push: true,
	ignore_ring_group_calls: false,
	queues: 'keep',
	forward: {
		no_answer: { internal: null, external: null },
		busy: { internal: null, external: null },
		unregistered: { internal: null, external: null }
	},
	...over
});

describe('statuses', () => {
	test('a custom status shows its own name, else the default word', () => {
		expect(statusLabel('custom_1', { custom_1: 'Lunch break', custom_2: '' }, t)).toBe('Lunch break');
		expect(statusLabel('custom_2', { custom_1: 'Lunch break', custom_2: '' }, t)).toBe('Business trip');
		expect(statusLabel('dnd', null, t)).toBe('Do not disturb');
	});

	test('an extension on a call shows busy, whatever its status', () => {
		expect(statusMark({ status: 'available', on_call: true })).toEqual({ tone: 'warning', busy: true });
		expect(statusMark({ status: 'dnd', on_call: false })).toEqual({ tone: 'danger', busy: false });
		expect(statusMark({ status: 'available', on_call: false }).tone).toBe('good');
	});
});

describe('targets', () => {
	test('a target becomes a form and back unchanged', () => {
		for (const target of [
			{ kind: 'extension', id: '7' },
			{ kind: 'external_number', id: '+493023125001' },
			{ kind: 'voicemail', id: '12' },
			{ kind: 'queue', id: '3' },
			{ kind: 'ring_group', id: '4' },
			{ kind: 'ivr_menu', id: '5' },
			{ kind: 'fax', id: '6' },
			// A kind this page does not offer stays as it is
			{ kind: 'conference_room', id: '8' },
			{ kind: 'my_mobile', id: '' },
			{ kind: 'busy', id: '' }
		]) {
			expect(targetOf(targetForm(target))).toEqual(target);
		}
		expect(targetOf(targetForm(null))).toBeNull();
	});

	test('a form that misses its extension or number is incomplete and forwards nowhere', () => {
		const f = { kind: 'extension' as const, extension: '', number: '' };
		expect(targetIncomplete(f)).toBe(true);
		expect(targetOf(f)).toBeNull();
		expect(targetIncomplete({ kind: 'external_number', extension: '', number: '  ' })).toBe(true);
		expect(targetIncomplete({ kind: 'queue', extension: '', number: '', place: '' })).toBe(true);
		expect(targetIncomplete({ kind: 'my_mobile', extension: '', number: '' })).toBe(false);
	});

	test('a voicemail target needs its mailbox and keeps it through the form', () => {
		const empty = { kind: 'voicemail' as const, extension: '', number: '' };
		expect(targetIncomplete(empty)).toBe(true);
		expect(targetOf(empty)).toBeNull();
		const f = targetForm({ kind: 'voicemail', id: '12' });
		expect(f.box).toBe('12');
		expect(targetIncomplete(f)).toBe(false);
		const p = profile({
			forward: {
				no_answer: { internal: { kind: 'voicemail', id: '12' }, external: { kind: 'voicemail', id: '13' } },
				busy: { internal: null, external: null },
				unregistered: { internal: null, external: null }
			}
		});
		const form = profileForm(p);
		expect(form.same.no_answer).toBe(false);
		expect(profileOf(form).forward.no_answer).toEqual(p.forward.no_answer);
	});

	test('"same for all callers" copies the internal target to external callers', () => {
		const p = profile({
			forward: {
				no_answer: { internal: { kind: 'extension', id: '7' }, external: { kind: 'extension', id: '7' } },
				busy: { internal: { kind: 'busy', id: '' }, external: null },
				unregistered: { internal: null, external: null }
			}
		});
		const f = profileForm(p);
		expect(f.same.no_answer).toBe(true);
		expect(f.same.busy).toBe(false);
		f.rules.no_answer.internal = { kind: 'my_mobile', extension: '', number: '' };
		const back = profileOf(f);
		expect(back.forward.no_answer.external).toEqual({ kind: 'my_mobile', id: '' });
		expect(back.forward.busy).toEqual({ internal: { kind: 'busy', id: '' }, external: null });
		f.same.no_answer = false;
		f.rules.no_answer.external = { kind: 'external_number', extension: '', number: '' };
		expect(firstIncomplete(f)).toBe('no_answer.external');
	});
});

describe('days and hours', () => {
	const day = (iso: number) => ['', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'][iso]!;
	test('days read as every day, weekdays, the weekend or a list', () => {
		expect(daysText([], t, day)).toBe('Every day');
		expect(daysText([5, 4, 3, 2, 1], t, day)).toBe('Monday to Friday');
		expect(daysText([7, 6], t, day)).toBe('Weekend');
		expect(daysText([1, 3, 3], t, day)).toBe('Mon, Wed');
	});

	test('hours need both times or neither, valid and different', () => {
		expect(hoursProblem({ from: '', to: '' })).toBe('');
		expect(hoursProblem({ from: '22:00', to: '06:00' })).toBe('');
		expect(hoursProblem({ from: '09:00', to: '' })).not.toBe('');
		expect(hoursProblem({ from: '09:00', to: '09:00' })).not.toBe('');
		expect(validClock('24:00')).toBe(false);
		expect(validClock('7:00')).toBe(false);
	});
});

test('the dial codes of statuses are the ones that are on', () => {
	const codes = statusCodes([
		{ feature: 'status.dnd', code: '*32', enabled: true },
		{ feature: 'status.away', code: '*31', enabled: false },
		{ feature: 'pickup', code: '*8', enabled: true }
	]);
	expect([...codes]).toEqual([['dnd', '*32']]);
});

test('status.edit sets the status of others and forwarding.edit changes their rules', () => {
	expect(maySetStatusOfOthers((p) => p === 'status.edit')).toBe(true);
	expect(mayEditOthers((p) => p === 'status.edit')).toBe(false);
	expect(maySetStatusOfOthers((p) => p === 'forwarding.edit')).toBe(false);
	expect(mayEditOthers((p) => p === 'forwarding.edit')).toBe(true);
	expect(mayEditOthers((p) => p === 'presence.view')).toBe(false);
	expect(mayOpenOthers((p) => p === 'extension.view')).toBe(true);
	expect(mayOpenOthers((p) => p === 'presence.view')).toBe(false);
});
