/**
 * Recording with one's own phone: an answer lost on the way does not end
 * the recording, and closing the dialog ends the call.
 */
import { render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { ApiError } from '#lib/api/client.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';

const api = vi.hoisted(() => ({
	startPhoneRecording: vi.fn(),
	phoneRecording: vi.fn(),
	cancelPhoneRecording: vi.fn(),
	phoneRecordingFile: vi.fn()
}));
vi.mock('#lib/api/prompts.ts', async (original) => ({ ...(await original<object>()), ...api }));
const { default: PhoneRecordDialog } = await import('../../../src/lib/media/PhoneRecordDialog.svelte');

beforeEach(() => {
	vi.useFakeTimers();
	setStrings('en', 'ltr', en as unknown as Parameters<typeof setStrings>[2]);
	api.startPhoneRecording.mockResolvedValue({ id: '1', call_id: 'c', state: 'ringing' });
	api.cancelPhoneRecording.mockResolvedValue({});
});
afterEach(() => {
	vi.useRealTimers();
	vi.resetAllMocks();
});

const open = () => render(PhoneRecordDialog, { title: 'Greeting', onsave: vi.fn(), onclose: vi.fn() });

test('goes on after a lost answer, and closing the dialog ends the call', async () => {
	api.phoneRecording
		.mockRejectedValueOnce(new ApiError('No connection', 0))
		.mockResolvedValue({ id: '1', call_id: 'c', state: 'recording' });
	const { unmount } = open();
	await vi.advanceTimersByTimeAsync(3500);
	expect(screen.getByText(en.media.phone_recording)).toBeInTheDocument();
	unmount();
	expect(api.cancelPhoneRecording).toHaveBeenCalledOnce();
});

test('ends the call when it gives up asking', async () => {
	api.phoneRecording.mockRejectedValue(new ApiError('Not allowed', 403));
	open();
	await vi.advanceTimersByTimeAsync(2000);
	expect(screen.getByText(en.media.phone_failed)).toBeInTheDocument();
	expect(api.cancelPhoneRecording).toHaveBeenCalledOnce();
});
