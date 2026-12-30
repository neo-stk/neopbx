import { beforeEach, describe, expect, test, vi } from 'vitest';
import { findDevice, forCalls, NO_CHOICE, readChoice } from '../../../src/lib/softphone/devices.ts';
import { Softphone } from '../../../src/lib/softphone/softphone.ts';
import { rig, type Rig } from './fakes.ts';

const BUILT_IN = { id: 'mic-own', label: 'Built-in microphone' };
const HEADSET = { id: 'mic-jabra', label: 'Jabra Evolve2 65' };
const SPEAKERS = { id: 'out-own', label: 'Built-in speakers' };
const HEADPHONES = { id: 'out-jabra', label: 'Jabra Evolve2 65' };

describe('which device a person means', () => {
	test('by its id, else by its name when only one has it', () => {
		const list = [BUILT_IN, HEADSET];
		expect(findDevice(list, { id: 'mic-jabra', label: 'an old name' })).toBe(HEADSET);
		expect(findDevice(list, { id: 'an old id', label: HEADSET.label })).toBe(HEADSET);
		expect(findDevice([...list, { ...HEADSET, id: 'a second one' }], { id: 'x', label: HEADSET.label })).toBe(
			null
		);
		expect(findDevice([{ id: 'a', label: '' }], { id: 'x', label: '' })).toBe(null);
		expect(findDevice(list, null)).toBe(null);
	});

	test('of a Bluetooth headset that Windows lists twice only the one for calls, under its own name', () => {
		const music = { id: 'music', label: 'Headphones (Jabra Evolve2 65 Stereo)' };
		const calls = { id: 'calls', label: 'Headset (Jabra Evolve2 65 Hands-Free AG Audio)' };
		const other = { id: 'usb', label: 'Speakers (USB Stereo Adapter)' };
		expect(forCalls([music, calls, other])).toEqual([{ id: 'calls', label: 'Jabra Evolve2 65' }, other]);
		// Only for music: it still plays the call
		expect(forCalls([music])).toEqual([{ id: 'music', label: 'Jabra Evolve2 65' }]);
	});

	test('a saved choice comes back; anything else is none', () => {
		const chosen = { ...NO_CHOICE, microphone: HEADSET };
		expect(readChoice(JSON.stringify(chosen))).toEqual(chosen);
		for (const text of [null, '', 'x', 'null', '7', '{"microphone":"a","speaker":{"id":7}}'])
			expect(readChoice(text)).toEqual(NO_CHOICE);
	});
});

describe('devices during a call', () => {
	let r: Rig;
	let phone: Softphone;

	async function settle() {
		for (let i = 0; i < 40; i++) await Promise.resolve();
	}
	const sent = () => r.media.opened.at(-1)?.deviceId;

	beforeEach(() => {
		r = rig();
		r.media.list = { microphones: [BUILT_IN, HEADSET], speakers: [SPEAKERS, HEADPHONES], defaults: 'a' };
	});

	async function registered(chosen = NO_CHOICE) {
		phone = new Softphone(r.deps);
		phone.setChosenDevices(chosen);
		void phone.start();
		await settle();
		r.ua().up();
		await settle();
	}
	async function inCall() {
		const id = await phone.call('202');
		r.ua().sessions[0]!.emit('confirmed');
		await settle();
		return id;
	}

	test('the choice of an earlier visit is used, also under another id', async () => {
		await registered({
			microphone: { id: 'old', label: HEADSET.label },
			speaker: HEADPHONES,
			ringer: SPEAKERS
		});
		await inCall();
		expect(sent()).toBe('mic-jabra');
		expect(phone.snapshot()).toMatchObject({
			microphone_id: 'mic-jabra',
			speaker_id: 'out-jabra',
			ringer_id: 'out-own',
			device_gone: ''
		});
	});

	test('a chosen headset that goes leaves the call on the default and says so, and comes back by itself', async () => {
		await registered({ microphone: HEADSET, speaker: HEADPHONES, ringer: null });
		await inCall();
		const s = r.ua().sessions[0]!;
		r.media.plug({ microphones: [BUILT_IN], speakers: [SPEAKERS] });
		await settle();
		expect(phone.snapshot()).toMatchObject({
			microphone_id: '',
			speaker_id: '',
			device_gone: 'Jabra Evolve2 65'
		});
		expect(sent()).toBe('');
		expect(r.media.outputs[0]!.sinks.at(-1)).toBe('');
		expect(s.did).not.toContain('hold');
		r.media.plug({ microphones: [BUILT_IN, HEADSET], speakers: [SPEAKERS, HEADPHONES] });
		await settle();
		expect(phone.snapshot()).toMatchObject({
			microphone_id: 'mic-jabra',
			speaker_id: 'out-jabra',
			device_gone: ''
		});
		expect(sent()).toBe('mic-jabra');
		expect(s.did).not.toContain('hold');
		expect(phone.snapshot().calls[0]!.state).toBe('active');
	});

	test('a headset plugged in is listed and takes nothing by itself', async () => {
		r.media.list = { microphones: [BUILT_IN], speakers: [SPEAKERS] };
		await registered();
		await inCall();
		const opened = r.media.opened.length;
		r.media.plug({ microphones: [BUILT_IN, HEADSET], speakers: [SPEAKERS, HEADPHONES] });
		await settle();
		expect(phone.snapshot().microphones).toEqual([BUILT_IN, HEADSET]);
		expect(phone.snapshot().microphone_id).toBe('');
		expect(r.media.opened).toHaveLength(opened);
	});

	test('the default is opened again when the system has another one, a chosen microphone is not', async () => {
		await registered();
		await inCall();
		const opened = r.media.opened.length;
		r.media.plug({ defaults: 'b' });
		await settle();
		expect(r.media.opened).toHaveLength(opened + 1);
		await phone.selectMicrophone('mic-jabra');
		await settle();
		const chosen = r.media.opened.length;
		r.media.plug({ defaults: 'c' });
		await settle();
		expect(r.media.opened).toHaveLength(chosen);
	});

	test('a chosen microphone that is listed and does not open is tried once a call', async () => {
		r.media.broken.add('mic-jabra');
		await registered({ microphone: HEADSET, speaker: null, ringer: null });
		const id = await inCall();
		expect(sent()).toBe('');
		expect(phone.snapshot()).toMatchObject({ microphone_id: '', device_gone: 'Jabra Evolve2 65' });
		const opened = r.media.opened.length;
		r.media.plug({});
		await settle();
		expect(r.media.opened).toHaveLength(opened);
		phone.hangup(id);
		r.ua().sessions[0]!.emit('ended', { by: 'local', status: 0, cause: 'terminated' });
		// It works again: the next call has it
		r.media.broken.clear();
		await phone.call('203');
		await settle();
		expect(sent()).toBe('mic-jabra');
	});

	test('without the chosen and the default one any other microphone does', async () => {
		r.media.broken.add('mic-jabra').add('');
		await registered({ microphone: HEADSET, speaker: null, ringer: null });
		await inCall();
		expect(sent()).toBe('mic-own');
		await settle();
		expect(phone.snapshot().microphone_id).toBe('mic-own');
	});

	test('an emergency call has another microphone before it would go out silent when the chosen one hangs', async () => {
		vi.useFakeTimers();
		try {
			r.media.hanging.add('mic-jabra');
			await registered({ microphone: HEADSET, speaker: null, ringer: null });
			phone.setEmergencyList({ country: 'DE', numbers: ['112'], forms: { '112': '112' } });
			const calling = phone.call('112');
			await vi.advanceTimersByTimeAsync(900);
			await calling;
			expect(sent()).toBe('');
			expect(r.media.silences).toHaveLength(0);
		} finally {
			vi.useRealTimers();
		}
	});

	test('it rings as loud as chosen, and a chosen ringing device that goes rings on the default', async () => {
		await registered({ microphone: null, speaker: null, ringer: HEADPHONES });
		phone.setRingVolume(0.4);
		r.ua().ring('202', 'Ben Kohl');
		expect(r.media.tones.at(-1)).toMatchObject({ kind: 'ring', deviceId: 'out-jabra', volume: 0.4 });
		r.media.plug({ speakers: [SPEAKERS] });
		await settle();
		expect(r.media.tones.at(-1)).toMatchObject({ deviceId: '', stopped: false });
	});
});
