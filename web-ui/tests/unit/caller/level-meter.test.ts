/** The microphone test: which microphone it opens, and that it lets go of the one before. */
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { tick } from 'svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import LevelMeter from '../../../src/lib/caller/LevelMeter.svelte';
import LevelMeterHost from './LevelMeterHost.svelte';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';

const getUserMedia = vi.fn();

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Parameters<typeof setStrings>[2]);
	getUserMedia.mockReset();
	vi.stubGlobal('navigator', { mediaDevices: { getUserMedia } });
	vi.stubGlobal(
		'AudioContext',
		class {
			createAnalyser = () => ({ fftSize: 0, getFloatTimeDomainData: () => undefined });
			createMediaStreamSource = () => ({ connect: () => undefined });
			close = () => Promise.resolve();
		}
	);
});
afterEach(() => vi.unstubAllGlobals());

function microphone() {
	const stop = vi.fn();
	return { stop, stream: { getTracks: () => [{ stop }] } };
}
const asked = () => getUserMedia.mock.calls.map(([c]) => c.audio.deviceId.exact);

test('another microphone chosen during the test takes it over', async () => {
	const a = microphone();
	const b = microphone();
	getUserMedia.mockResolvedValueOnce(a.stream).mockResolvedValueOnce(b.stream);
	const { rerender, unmount } = render(LevelMeter, { deviceId: 'a' });
	await fireEvent.click(screen.getByRole('button'));
	await screen.findByRole('button', { name: en.webcaller.settings.stop_test });
	await rerender({ deviceId: 'b' });
	await waitFor(() => expect(asked()).toEqual(['a', 'b']));
	expect(a.stop).toHaveBeenCalledOnce();
	await screen.findByRole('button', { name: en.webcaller.settings.stop_test });
	expect(b.stop).not.toHaveBeenCalled();
	unmount();
	expect(b.stop).toHaveBeenCalledOnce();
});

test('another microphone chosen while the first still opens is the one tested', async () => {
	const a = microphone();
	const b = microphone();
	let allow: (s: unknown) => void = () => undefined;
	getUserMedia.mockReturnValueOnce(new Promise((r) => (allow = r))).mockResolvedValueOnce(b.stream);
	const { rerender } = render(LevelMeter, { deviceId: 'a' });
	await fireEvent.click(screen.getByRole('button'));
	await rerender({ deviceId: 'b' });
	allow(a.stream);
	await waitFor(() => expect(asked()).toEqual(['a', 'b']));
	expect(a.stop).toHaveBeenCalledOnce();
	expect(b.stop).not.toHaveBeenCalled();
});

test('a new snapshot with the same microphone leaves the running test alone', async () => {
	const a = microphone();
	getUserMedia.mockResolvedValue(a.stream);
	const { component } = render(LevelMeterHost);
	await fireEvent.click(screen.getByRole('button'));
	await screen.findByRole('button', { name: en.webcaller.settings.stop_test });
	component.renew();
	await tick();
	expect(asked()).toEqual(['a']);
	expect(a.stop).not.toHaveBeenCalled();
});
