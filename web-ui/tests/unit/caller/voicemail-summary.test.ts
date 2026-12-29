import { cleanup, render, screen } from '@testing-library/svelte';
import { afterEach, expect, test, vi } from 'vitest';
import type { Message } from '../../../src/lib/api/voicemail.ts';
import type { SpeechResult } from '../../../src/lib/api/speech.ts';

vi.mock('$app/paths', () => ({ resolve: (p: string) => p || '/', asset: (p: string) => '/' + p }));
const getTranscript = vi.fn();
vi.mock('../../../src/lib/api/speech.ts', async (original) => ({
	...(await original<object>()),
	getTranscript
}));

const VoicemailMessage = (await import('../../../src/lib/caller/VoicemailMessage.svelte')).default;

afterEach(() => {
	cleanup();
	getTranscript.mockReset();
});

const message = (over: Partial<Message> = {}) =>
	({
		id: '7',
		caller_name: 'Tobias Reuter',
		caller_number: '+493023125018',
		received_at: '2026-12-21T10:00:00.000Z',
		duration_ms: 9000,
		heard: true,
		transcript: 'Nobody can sign in to the VPN.',
		transcript_status: 'done',
		...over
	}) as Message;

test('a message with a transcript shows its summary under it (#604)', async () => {
	getTranscript.mockResolvedValue({ summary_state: 'done', summary: 'The VPN is down.' } as SpeechResult);
	render(VoicemailMessage, { message: message(), ondeleted: () => undefined });
	expect(await screen.findByText('The VPN is down.')).toBeInTheDocument();
	expect(getTranscript).toHaveBeenCalledWith('voicemail', '7', expect.anything());
});

test('a message without a transcript asks for no summary', () => {
	render(VoicemailMessage, {
		message: message({ transcript: '', transcript_status: '' }),
		ondeleted: () => undefined
	});
	expect(getTranscript).not.toHaveBeenCalled();
});
