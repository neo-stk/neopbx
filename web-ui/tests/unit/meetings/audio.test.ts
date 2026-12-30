import { beforeEach, expect, test, vi } from 'vitest';
import { keepDevice, MeetingAudio } from '../../../src/lib/meetings/audio.svelte.ts';
import { DEVICES_PREF, readChoice } from '../../../src/lib/softphone/devices.ts';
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
	writePref(DEVICES_PREF, '');
	media = new FakeMedia();
	media.list = { microphones: [BUILT_IN, HEADSET], speakers: [HEADPHONES] };
	used = [];
	gone = [];
	refuse = new Set();
});

const settled = () => vi.waitFor(() => undefined).then(() => new Promise((r) => setTimeout(r, 0)));

async function meeting() {
	const audio = new MeetingAudio(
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
	keepDevice('microphone', HEADSET);
	const audio = await meeting();
	expect(used).toEqual(['microphone mic-jabra']);
	await audio.choose('speaker', 'out-jabra');
	await audio.choose('microphone', '');
	expect(used.slice(1)).toEqual(['speaker out-jabra', 'microphone ']);
	expect(readChoice(readPref(DEVICES_PREF))).toMatchObject({
		microphone: null,
		speaker: HEADPHONES
	});
	expect(gone).toEqual([]);
});

test('a chosen headset that goes leaves the default, says so once, and comes back by itself', async () => {
	keepDevice('microphone', HEADSET);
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
	keepDevice('microphone', HEADSET);
	refuse.add('mic-jabra');
	const audio = await meeting();
	media.plug({});
	await settled();
	expect(used).toEqual(['microphone mic-jabra', 'microphone ']);
	expect(audio.microphone).toBe('');
});
