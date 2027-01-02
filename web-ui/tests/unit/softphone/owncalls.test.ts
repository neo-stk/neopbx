// @vitest-environment node
import { describe, expect, test } from 'vitest';
import type { CallMove, MoveTarget, OwnCall } from '#lib/api/owndevices.ts';
import { OwnCalls, sameNumber, type OwnCallsPhone } from '#lib/softphone/owncalls.ts';
import type { CallSnapshot, Snapshot } from '#lib/softphone/types.ts';

function ownCall(id: string, device: string, number: string, change: Partial<OwnCall> = {}): OwnCall {
	return {
		id,
		state: 'talking',
		direction: 'internal',
		device_id: device,
		device_name: device === 'desk' ? 'Desk phone' : 'Chrome on Windows',
		ringing_device_ids: [],
		remote: { extension_id: '9', extension: number, name: 'Ben Kohl', device_id: 'b1', number, trunk_id: '' },
		called: null,
		on_hold: false,
		emergency: false,
		help_line: false,
		movable: true,
		move: null,
		started_at: '2026-12-07T09:00:00.000Z',
		answered_at: '2026-12-07T09:00:02.000Z',
		...change
	};
}

function sipCall(id: string, number: string): CallSnapshot {
	return {
		id,
		direction: 'incoming',
		state: 'active',
		remote: { number, name: '' },
		answered_at: 1,
		ended_at: null,
		end: null,
		muted: false,
		emergency: false,
		remote_hold: false,
		transferring: false,
		quality: null,
		recovering_since: null,
		microphone_off: false,
		microphone_missing: false,
		camera: false,
		far_video: false
	};
}

function move(callId: string, change: Partial<CallMove> = {}): CallMove {
	return {
		call_id: callId,
		extension_id: '1',
		from_device_id: 'desk',
		to_device_id: 'web1',
		to_mobile: false,
		take: false,
		state: 'ringing',
		reason: '',
		started_at: '2026-12-07T09:01:00.000Z',
		ended_at: null,
		...change
	};
}

class FakePhone implements OwnCallsPhone {
	device: string | null = 'web1';
	calls: CallSnapshot[] = [];
	expected: string[] = [];
	cancelled: string[] = [];
	moving = new Map<string, boolean>();
	registration = 'registered';
	/** The engine's calls this page had */
	had: string[] = [];
	urgent: string[] = [];
	snapshot(): Snapshot {
		return {
			device_id: this.device,
			registration: this.registration,
			calls: this.calls
		} as unknown as Snapshot;
	}
	hadCall(c: { id: string }) {
		return this.had.includes(c.id);
	}
	/** Says that the page could not answer the take asked for last */
	fails: ((err: unknown) => void) | undefined;
	expectTake(id: string, _ms?: number, emergency = false, failed?: (err: unknown) => void) {
		this.expected.push(id);
		this.fails = failed;
		if (emergency) this.urgent.push(id);
	}
	cancelTake(id: string) {
		this.cancelled.push(id);
	}
	markMoving(id: string, on: boolean) {
		this.moving.set(id, on);
	}
}

function setup(list: OwnCall[]) {
	const phone = new FakePhone();
	const sent: { take?: [string, string]; back?: string; move?: [string, MoveTarget] }[] = [];
	let fail: Error | null = null;
	const own = new OwnCalls(
		{
			list: async () => list,
			take: async (id, device, back) => {
				sent.push(back ? { back: id } : { take: [id, device] });
				if (fail) throw fail;
				return move(id, { take: true, from_device_id: back ? device : 'desk', to_device_id: device });
			},
			move: async (id, target) => {
				sent.push({ move: [id, target] });
				if (fail) throw fail;
				return move(id, { from_device_id: 'web1', to_device_id: 'desk' });
			}
		},
		phone
	);
	return { phone, own, sent, failWith: (e: Error | null) => (fail = e) };
}

describe('calls on my other devices', () => {
	test('lists answered calls on other devices, not this one, not ringing ones, not emergency calls', async () => {
		const { own } = setup([
			ownCall('c1', 'desk', '202'),
			ownCall('c2', 'web1', '203'),
			ownCall('c3', '', '204', { state: 'ringing', ringing_device_ids: ['desk', 'web1'] }),
			ownCall('c4', 'desk', '112', { emergency: true })
		]);
		await own.refresh();
		expect(own.snapshot().elsewhere.map((c) => c.id)).toEqual(['c1']);
	});

	test('take asks for the call on this device and expects it to ring here', async () => {
		const { own, phone, sent } = setup([ownCall('c1', 'desk', '202')]);
		await own.refresh();
		const m = await own.take('c1');
		expect(sent).toEqual([{ take: ['c1', 'web1'] }]);
		expect(phone.expected).toEqual(['c1']);
		expect(m.take).toBe(true);
		expect(own.snapshot().moves.c1?.state).toBe('ringing');
	});

	test('a refused take forgets the expectation', async () => {
		const { own, phone, failWith } = setup([ownCall('c1', 'desk', '202')]);
		await own.refresh();
		failWith(new Error('device_offline'));
		await expect(own.take('c1')).rejects.toThrow('device_offline');
		expect(phone.cancelled).toEqual(['c1']);
	});

	test('a take event that failed cancels the expectation', async () => {
		const { own, phone } = setup([ownCall('c1', 'desk', '202')]);
		await own.refresh();
		own.event({ type: 'call.move', move: move('c1', { take: true, state: 'failed', reason: 'no_answer' }) });
		expect(phone.cancelled).toEqual(['c1']);
		expect(own.snapshot().moves.c1?.reason).toBe('no_answer');
	});
});

describe('moving a call of this device', () => {
	test('finds the engine call by the other side and marks the softphone call while it moves', async () => {
		const { own, phone, sent } = setup([
			ownCall('c1', 'web1', '202'),
			ownCall('c2', 'web1', '+493023125017')
		]);
		phone.had.push('c1', 'c2');
		await own.refresh();
		await own.move(sipCall('s2', '03023125017'), { device_id: 'desk' });
		expect(sent).toEqual([{ move: ['c2', { device_id: 'desk' }] }]);
		expect(phone.moving.get('s2')).toBe(true);
	});

	test('a refused move unmarks the call', async () => {
		const { own, phone, failWith } = setup([ownCall('c1', 'web1', '202')]);
		await own.refresh();
		failWith(new Error('same_device'));
		await expect(own.move(sipCall('s1', '202'), { device_id: 'web1' })).rejects.toThrow('same_device');
		expect(phone.moving.get('s1')).toBe(false);
	});

	test('a call the phone system does not know yet is refused before anything is sent', async () => {
		const { own, sent } = setup([]);
		await own.refresh();
		await expect(own.move(sipCall('s1', '202'), { to: 'mobile' })).rejects.toMatchObject({
			code: 'call_not_found'
		});
		expect(sent).toEqual([]);
	});

	test("a take from another device marks this device's call, and its failure unmarks it", async () => {
		const { own, phone } = setup([ownCall('c1', 'web1', '202')]);
		phone.calls = [sipCall('s1', '202')];
		await own.refresh();
		own.event({
			type: 'call.move',
			move: move('c1', { from_device_id: 'web1', to_device_id: 'desk', take: true })
		});
		expect(phone.moving.get('s1')).toBe(true);
		own.event({
			type: 'call.move',
			move: move('c1', {
				from_device_id: 'web1',
				to_device_id: 'desk',
				take: true,
				state: 'failed',
				reason: 'busy'
			})
		});
		expect(phone.moving.get('s1')).toBe(false);
	});

	test('other events and malformed moves change nothing', async () => {
		const { own, phone } = setup([ownCall('c1', 'web1', '202')]);
		phone.had.push('c1');
		await own.refresh();
		own.event({ type: 'call.answered' });
		own.event({ type: 'call.move', move: 'nonsense' });
		expect(own.snapshot().moves).toEqual({});
		expect(phone.moving.size).toBe(0);
	});
});

test('sameNumber compares the forms of one number', () => {
	expect(sameNumber('03023125017', '+493023125017')).toBe(true);
	expect(sameNumber('202', '202')).toBe(true);
	expect(sameNumber('202', '203')).toBe(false);
	expect(sameNumber('', '202')).toBe(false);
});

describe('calls of the page before this one', () => {
	test('goes back by itself, once, and offers it again after that', async () => {
		const { own, phone, sent, failWith } = setup([ownCall('c1', 'web1', '202')]);
		phone.registration = 'connecting';
		await own.refresh();
		expect(own.snapshot().lost).toEqual([]);
		phone.registration = 'registered';
		failWith(new Error('not now'));
		await own.refresh();
		await own.refresh();
		expect(sent).toEqual([{ back: 'c1' }]);
		expect(phone.cancelled).toEqual(['c1']);
		expect(own.snapshot().lost.map((c) => c.id)).toEqual(['c1']);
		failWith(null);
		await own.back('c1');
		expect(sent).toHaveLength(2);
		expect(phone.expected).toEqual(['c1', 'c1']);
		expect(own.snapshot().moves.c1?.state).toBe('ringing');
		phone.fails?.('blocked');
		expect(own.snapshot().moves.c1?.state).toBe('failed');
		expect(own.snapshot().why).toEqual({ c1: 'blocked' });
		const seen: number[] = [];
		own.subscribe((s) => seen.push(s.lost.length));
		phone.had.push('c1');
		own.phoneChanged();
		own.phoneChanged();
		expect(seen).toEqual([1, 0]);
	});

	test('offers the call again also when the page failed before the server answered', async () => {
		const { own, phone, sent } = setup([ownCall('c1', 'web1', '202')]);
		await own.refresh();
		const again = own.back('c1');
		phone.fails?.('blocked');
		await again;
		expect(sent).toHaveLength(2);
		expect(own.snapshot().moves.c1?.state).toBe('failed');
	});

	test('leaves alone what this page had, what rings, a fax and other devices', async () => {
		const { own, phone, sent } = setup([
			ownCall('mine', 'web1', '202'),
			ownCall('rings', 'web1', '203', { state: 'ringing' }),
			ownCall('fax', 'web1', '204', { kind: 'fax' }),
			ownCall('desk', 'desk', '205')
		]);
		phone.had.push('mine');
		await own.refresh();
		expect(own.snapshot().lost).toEqual([]);
		expect(sent).toEqual([]);
	});

	test('the emergency service first, then the call the person talked in, and no other while in one', async () => {
		const list = [
			ownCall('held', 'web1', '202', { on_hold: true, started_at: '2026-12-07T09:05:00.000Z' }),
			ownCall('talked', 'web1', '203'),
			ownCall('service', 'web1', '04066969123', { may_be_callback: true, on_hold: true }),
			ownCall('112', 'web1', '112', { emergency: true })
		];
		const { own, phone, sent } = setup(list);
		await own.refresh();
		expect(own.snapshot().lost.map((c) => c.id)).toEqual(['112', 'service', 'talked', 'held']);
		expect(sent).toEqual([{ back: '112' }]);
		expect(phone.urgent).toEqual(['112']);
		phone.had.push('112');
		phone.calls = [sipCall('s1', '112')];
		await own.refresh();
		expect(sent).toHaveLength(1);
		phone.calls = [];
		await own.refresh();
		expect(sent).toEqual([{ back: '112' }, { back: 'service' }]);
		expect(phone.urgent).toEqual(['112']);
	});

	test('an emergency call comes back beside another one', async () => {
		const { own, phone, sent } = setup([ownCall('112', 'web1', '112', { emergency: true })]);
		phone.calls = [sipCall('s1', '202')];
		await own.refresh();
		expect(sent).toEqual([{ back: '112' }]);
	});
});
