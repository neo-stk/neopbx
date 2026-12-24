/**
 * The player of a recording, with the real English strings.
 */
import { render, screen } from '@testing-library/svelte';
import { beforeEach, describe, expect, test } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import CutText from '../../../src/lib/recordings/CutText.svelte';
import Player from '../../../src/lib/recordings/Player.svelte';
import { recording } from './fixtures.ts';

type Strings = Parameters<typeof setStrings>[2];

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
});

describe('CutText', () => {
	const from = '2026-12-23T09:30:01.000Z';
	const to = '2026-12-23T09:31:05.000Z';
	test.each([
		[
			'notice_missed',
			to,
			false,
			/^Cut from .*30:01.* to .*31:05.* Someone may not have heard the announcement\.$/
		],
		['notice_missed', null, false, /^Cut from .*30:01.* on Someone may not/],
		['halted', null, false, /^Ended at .*30:01.* The announcement was missed too often\.$/],
		[
			'halted',
			null,
			true,
			/missed too often\.\s+Someone who missed the announcement twice is not in this recording\.$/
		],
		['left_out', null, true, /^Someone who missed the announcement twice is not in this recording\.$/]
	] as const)(
		'says where and why a recording ends early: %s until %s, somebody left out %s',
		(reason, until, left_out, text) => {
			const { container } = render(CutText, { cut: { reason, from, to: until, left_out } });
			expect(container.textContent?.trim()).toMatch(text);
		}
	);
});

describe('Player', () => {
	test('streams from the audio route and names the call', () => {
		const { container } = render(Player, { recording: recording() });
		const audio = container.querySelector('audio');
		expect(audio?.getAttribute('src')).toBe('/api/recordings/5eed000000000001/audio');
		expect(
			screen.getByRole('group', {
				name: 'Recording of Caller from Berlin (+49 30 23125 992) to Mira Novak (+49 30 23125 003)'
			})
		).toBeTruthy();
		// Play, the position and the speed are the player's own keys
		expect(screen.getByRole('button', { name: 'Play recording' })).toBeTruthy();
		expect(screen.getByRole('slider', { name: 'Playback position' })).toBeTruthy();
		expect(screen.getByRole('button', { name: /Playback speed/ })).toBeTruthy();
	});

	test('says which side is on which channel of a stereo file', () => {
		render(Player, { recording: recording() });
		expect(
			screen.getByText(
				'Stereo: Caller from Berlin (+49 30 23125 992) on the left, Mira Novak (+49 30 23125 003) on the right.'
			)
		).toBeTruthy();
	});

	test('says which side is missing, and from when until when', () => {
		const text = (over: Parameters<typeof recording>[0]) => {
			const { container, unmount } = render(Player, { recording: recording(over) });
			const all = container.textContent;
			unmount();
			return all;
		};
		const mira = 'Mira Novak (+49 30 23125 003): not recorded';
		expect(text({})).not.toContain('not recorded');
		const at = (from_ms: number, to_ms: number | null) =>
			text({ missing_sides: [{ side: 'to', from_ms, to_ms }] });
		expect(at(0, 5000)).toContain(`${mira} until 0:05`);
		expect(at(4000, 9000)).toContain(`${mira} from 0:04 to 0:09`);
		expect(at(4000, null)).toContain(`${mira} from 0:04 on`);
		expect(at(0, null)).toMatch(/Mira Novak \(\+49 30 23125 003\): not recorded\s*$/);
	});

	test('lists the paused spans and says nothing of channels for a mixed file', () => {
		render(Player, {
			recording: recording({ stereo: false, channels: 1, pauses: [{ from_ms: 8000, to_ms: 14500 }] })
		});
		expect(screen.queryByText(/^Stereo:/)).toBeNull();
		const list = screen.getByRole('list', { name: 'Paused spans' });
		expect(list.textContent).toContain('Paused from 0:08 to 0:14: no audio');
	});
});
