import { describe, expect, it } from 'vitest';
import {
	clickGate,
	deviceNameHint,
	readCallAction,
	readTurn,
	readDial,
	readIncomingAction,
	readState,
	readSystemEvent,
	readSystemId,
	readSystemsSnapshot,
	readUserStatus
} from '../../src/bridge.ts';

describe('the bridge’s checks', () => {
	it('take a minimal or extended state of the right shape and strip unknown fields', () => {
		const minimal = {
			registration: 'registered',
			in_call: false,
			ringing: [{ call_id: 'a1-b2', number: '+493023125000', name: 'Lena Vogt' }]
		};
		expect(readState(minimal)).toEqual(minimal);

		const extended = {
			...minimal,
			in_call: true,
			emergency_call: 'talking',
			active_calls: [{ call_id: 'c2', number: '202', name: 'Lea Brandt' }],
			user_status: 'away' as const,
			status_names: { custom_1: 'Lunch', custom_2: 'On the road' },
			missed_calls: 2,
			unread_voicemails: 1,
			unread_chats: 3,
			recent_numbers: [{ number: '+493023125417', name: 'Nordlicht' }],
			extraMaliciousField: 'ignored'
		};
		const parsed = readState(extended);
		expect(parsed).toEqual({
			registration: 'registered',
			in_call: true,
			emergency_call: 'talking',
			ringing: minimal.ringing,
			active_calls: extended.active_calls,
			user_status: 'away',
			status_names: { custom_1: 'Lunch', custom_2: 'On the road' },
			missed_calls: 2,
			unread_voicemails: 1,
			unread_chats: 3,
			recent_numbers: [{ number: '+493023125417', name: 'Nordlicht' }]
		});
		expect('extraMaliciousField' in (parsed as unknown as Record<string, unknown>)).toBe(false);
	});

	it('take the id of a call, or none for one the page dials', () => {
		for (const ok of [
			{ callId: '', emergency: true },
			{ callId: 'a1-b2', emergency: false }
		])
			expect(readTurn(ok)).toEqual(ok);
		for (const callId of [null, undefined, 7, 'a b', '../etc', 'x'.repeat(129)])
			expect(readTurn({ callId, emergency: false })).toBeNull();
		for (const bad of ['a1', { callId: 'a1' }, { callId: 'a1', emergency: 1 }])
			expect(readTurn(bad)).toBeNull();
	});

	it('refuse a state of another shape', () => {
		const ok = { call_id: 'a1', number: '202', name: 'Lea Brandt' };
		const base = { registration: 'registered', in_call: false, ringing: [] };
		for (const bad of [
			null,
			'registered',
			{ registration: 'hacked', in_call: false, ringing: [] },
			{ registration: 'registered', in_call: 'no', ringing: [] },
			{ registration: 'registered', in_call: false, ringing: [{ ...ok, call_id: 'a b' }] },
			{ registration: 'registered', in_call: false, ringing: [{ ...ok, name: 'x'.repeat(81) }] },
			{ registration: 'registered', in_call: false, ringing: [{ ...ok, name: 'Lea\nBrandt' }] },
			{ registration: 'registered', in_call: false, ringing: Array.from({ length: 11 }, () => ok) },
			{ ...base, active_calls: [{ ...ok, call_id: '../etc' }] },
			{ ...base, user_status: 'offline' },
			{ ...base, emergency_call: 'yes' },
			{ ...base, status_names: { custom_1: 'ok', custom_2: 'bad\u0007' } },
			{ ...base, missed_calls: -1 },
			{ ...base, unread_chats: 1.5 },
			{ ...base, unread_voicemails: 10_000 },
			{ ...base, recent_numbers: [{ number: 'not-a-number', name: 'X' }] },
			{
				...base,
				recent_numbers: [
					{ number: '201', name: 'A' },
					{ number: '202', name: 'B' },
					{ number: '203', name: 'C' },
					{ number: '204', name: 'D' }
				]
			}
		])
			expect(readState(bad)).toBeNull();
	});

	it('pass on only numbers to dial', () => {
		expect(readDial({ number: '+493023125000', call: true })).toEqual({
			number: '+493023125000',
			call: true
		});
		expect(readDial({ number: '030 23125000', call: true })).toBeNull();
		expect(readDial({ number: '202', call: 'yes' })).toBeNull();
		expect(readDial({ number: '1'.repeat(33), call: false })).toBeNull();
	});

	it('validate call actions and incoming window actions', () => {
		expect(readCallAction({ action: 'answer', call_id: 'c1' })).toEqual({ action: 'answer', call_id: 'c1' });
		expect(readCallAction({ action: 'hangup', call_id: '' })).toEqual({ action: 'hangup', call_id: '' });
		expect(readCallAction({ action: 'hold', call_id: 'c1' })).toEqual({ action: 'hold', call_id: 'c1' });
		expect(readCallAction({ action: 'decline', call_id: '' })).toBeNull();
		expect(readCallAction({ action: 'transfer', call_id: 'c1' })).toBeNull();

		expect(readIncomingAction({ action: 'answer', call_id: 'c1', system_id: 'sys_1' })).toEqual({
			action: 'answer',
			call_id: 'c1',
			system_id: 'sys_1'
		});
		expect(readIncomingAction({ action: 'hangup', call_id: 'c1', system_id: 'sys_1' })).toBeNull();
		expect(readIncomingAction({ action: 'answer', call_id: 'c1', system_id: 'BAD ID' })).toBeNull();
	});

	it('validate system ids, user statuses, lifecycle events and systems snapshots', () => {
		expect(readSystemId('sys_ab12')).toBe('sys_ab12');
		expect(readSystemId('../bad')).toBeNull();
		expect(readUserStatus('dnd')).toBe('dnd');
		expect(readUserStatus('busy')).toBeNull();

		expect(readSystemEvent({ type: 'resume' })).toEqual({ type: 'resume' });
		expect(readSystemEvent({ type: 'network', online: true })).toEqual({ type: 'network', online: true });
		expect(readSystemEvent({ type: 'dnd', quiet: false })).toEqual({ type: 'dnd', quiet: false });
		expect(readSystemEvent({ type: 'network', online: 'yes' })).toBeNull();
		expect(readSystemEvent({ type: 'exec' })).toBeNull();

		const snap = {
			activeId: 's1',
			systems: [
				{
					id: 's1',
					name: 'Fernhill IT',
					active: true,
					status: 'unread',
					in_call: false,
					ringing_count: 0,
					unread_count: 2,
					origin: 'https://secret.example.com'
				}
			]
		};
		const checked = readSystemsSnapshot(snap);
		expect(checked).toEqual({
			activeId: 's1',
			systems: [
				{
					id: 's1',
					name: 'Fernhill IT',
					active: true,
					status: 'unread',
					in_call: false,
					ringing_count: 0,
					unread_count: 2
				}
			]
		});
		expect(JSON.stringify(checked)).not.toContain('secret.example.com');
		expect(readSystemsSnapshot({ activeId: 'BAD!', systems: [] })).toBeNull();
		expect(
			readSystemsSnapshot({
				activeId: 's1',
				systems: [
					{
						id: 's1',
						name: 'Fernhill IT',
						active: true,
						status: 'ready',
						in_call: false,
						ringing_count: 0,
						unread_count: -1
					}
				]
			})
		).toBeNull();
	});
});

describe('the device name hint', () => {
	it('takes the first label of the computer name and drops what a name may not hold', () => {
		expect(deviceNameHint('clara-laptop.fernhill.example')).toBe('clara-laptop');
		expect(deviceNameHint('CLARA_PC')).toBe('CLARA_PC');
		expect(deviceNameHint('a<b>"c";d e')).toBe('abcde');
		expect(deviceNameHint('x'.repeat(60))).toHaveLength(40);
		expect(deviceNameHint('')).toBe('');
	});
});

describe('the click a printout call needs (#1550)', () => {
	function page() {
		const listeners: { type: string; fn: (e: { isTrusted: boolean }) => void; capture: boolean }[] = [];
		const state = { active: false };
		const clicked = clickGate(
			{ addEventListener: (type, fn, capture) => listeners.push({ type, fn, capture }) },
			() => state.active
		);
		const click = (isTrusted: boolean) => {
			state.active ||= isTrusted;
			for (const l of listeners) if (l.type === 'click') l.fn({ isTrusted });
		};
		return { clicked, click, state, listeners };
	}

	it('one click of the person allows one call, however often a script asks within it', () => {
		const p = page();
		expect(p.listeners).toEqual([expect.objectContaining({ type: 'click', capture: true })]);
		expect(p.clicked()).toBe(false);
		p.click(true);
		expect([p.clicked(), p.clicked(), p.clicked()]).toEqual([true, false, false]);
		p.click(true);
		expect(p.clicked()).toBe(true);
	});

	it("a script's click counts for nothing, and a click whose activation ran out neither", () => {
		const p = page();
		p.state.active = true;
		p.click(false);
		expect(p.clicked()).toBe(false);
		p.click(true);
		p.state.active = false;
		expect(p.clicked()).toBe(false);
	});
});
