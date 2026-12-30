import { beforeEach, expect, test, vi } from 'vitest';
import { MeetingAudio, MeetingChoice } from '../../../src/lib/meetings/audio.svelte.ts';
import { devicesPref, readChoice } from '../../../src/lib/softphone/devices.ts';
import { readPref, writePref } from '#lib/util/storage.ts';
import { FakeMedia } from '../softphone/fakes.ts';

const BUILT_IN = { id: 'mic-own', label: 'Built-in microphone' };
const HEADSET = { id: 'mic-jabra', label: 'Jabra Evolve2 65' };
const HEADPHONES = { id: 'out-jabra', label: 'Jabra Evolve2 65' };

let media: FakeMedia;
let used: string[];
let gone: string[];
let refuse: Set<string>;

beforeEach(() => {
	writePref(devicesPref('7'), '');
	media = new FakeMedia();
	media.list = { microphones: [BUILT_IN, HEADSET], speakers: [HEADPHONES] };
	used = [];
	gone = [];
	refuse = new Set();
});

const settled = () => vi.waitFor(() => undefined).then(() => new Promise((r) => setTimeout(r, 0)));

async function meeting(choice = new MeetingChoice('7')) {
	const audio = new MeetingAudio(
		choice,
		async (use, id) => {
			used.push(`${use} ${id}`);
			if (refuse.has(id)) throw new Error('does not open');
		},
		(name) => gone.push(name),
		media
	);
	audio.start();
	await settled();
	return audio;
}

test('a meeting takes the choice made for calls, and keeps one made in it for the next call', async () => {
	new MeetingChoice('7').keep('microphone', HEADSET);
	const audio = await meeting();
	expect(used).toEqual(['microphone mic-jabra']);
	await audio.choose('speaker', 'out-jabra');
	await audio.choose('microphone', '');
	expect(used.slice(1)).toEqual(['speaker out-jabra', 'microphone ']);
	expect(readChoice(readPref(devicesPref('7')))).toMatchObject({
		microphone: null,
		speaker: HEADPHONES
	});
	expect(gone).toEqual([]);
});

test('a chosen headset that goes leaves the default, says so once, and comes back by itself', async () => {
	new MeetingChoice('7').keep('microphone', HEADSET);
	const audio = await meeting();
	media.plug({ microphones: [BUILT_IN] });
	await settled();
	media.plug({});
	await settled();
	expect(audio.microphone).toBe('');
	expect(gone).toEqual(['Jabra Evolve2 65']);
	media.plug({ microphones: [BUILT_IN, HEADSET] });
	await settled();
	expect(used).toEqual(['microphone mic-jabra', 'microphone ', 'microphone mic-jabra']);
});

test('one that does not open is tried once', async () => {
	new MeetingChoice('7').keep('microphone', HEADSET);
	refuse.add('mic-jabra');
	const audio = await meeting();
	media.plug({});
	await settled();
	expect(used).toEqual(['microphone mic-jabra', 'microphone ']);
	expect(audio.microphone).toBe('');
});

test('the next person to sign in has their own choice, and a guest leaves none behind', async () => {
	new MeetingChoice('7').keep('microphone', HEADSET);
	expect(new MeetingChoice('8').chosen.microphone).toBe(null);
	const guest = new MeetingChoice();
	const audio = await meeting(guest);
	await audio.choose('microphone', 'mic-jabra');
	expect(guest.chosen.microphone).toEqual(HEADSET);
	const kept = Object.keys(localStorage).filter((key) => key !== devicesPref('7'));
	expect(kept.filter((key) => localStorage.getItem(key)?.includes('mic-jabra'))).toEqual([]);
	expect(new MeetingChoice().chosen.microphone).toBe(null);
});

test('one that hangs gives way to the default', async () => {
	vi.useFakeTimers();
	try {
		media.permissionState = 'granted';
		const audio = new MeetingAudio(
			new MeetingChoice('7'),
			(use, id) => {
				used.push(`${use} ${id}`);
				return id ? new Promise(() => undefined) : Promise.resolve();
			},
			(name) => gone.push(name),
			media
		);
		new MeetingChoice('7').keep('microphone', HEADSET);
		audio.start();
		await vi.advanceTimersByTimeAsync(5_100);
		expect(used).toEqual(['microphone mic-jabra', 'microphone ']);
	} finally {
		vi.useRealTimers();
	}
});
