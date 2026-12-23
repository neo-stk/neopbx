/** The recording transcripts of a queue or an extension: who sees the choice "On" */
import { render, screen } from '@testing-library/svelte';
import { beforeEach, expect, test } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import RecordingTranscriptsField from '../../../src/lib/speech/RecordingTranscriptsField.svelte';
import { transcriptOptions } from '../../../src/lib/speech/transcripts.svelte.ts';

beforeEach(() => setStrings('en', 'ltr', en as unknown as Parameters<typeof setStrings>[2]));

const options = () => screen.getAllByRole('option').map((o) => o.textContent?.trim());

// Nobody is signed in here, so nobody has server.config
test('without server.config "On" is there only while it is set', async () => {
	const { rerender } = render(RecordingTranscriptsField, { value: 'server', saved: 'server' });
	expect(options()).toEqual(['As on the server', 'Off']);
	await rerender({ value: 'on', saved: 'on' });
	expect(options()).toEqual(['As on the server', 'On', 'Off']);
});

test('switching off says what happens to the transcripts made so far', async () => {
	const { rerender } = render(RecordingTranscriptsField, { value: 'off', saved: 'off' });
	expect(screen.queryByText(en.speech.transcripts_off_hint)).toBeNull();
	await rerender({ value: 'off', saved: 'server' });
	expect(screen.getByText(en.speech.transcripts_off_hint)).toBeTruthy();
});

test('the owner of a mailbox keeps what it has or turns it off', () => {
	const values = (saved: 'server' | 'on' | 'off') => transcriptOptions(saved, true).map((o) => o.value);
	expect(values('server')).toEqual(['server', 'off']);
	expect(values('on')).toEqual(['on', 'off']);
	expect(values('off')).toEqual(['off']);
});
