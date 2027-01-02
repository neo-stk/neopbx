/**
 * The Voicemail tab refreshes on live voicemail.* / resync events, and an open
 * voicemail message stays in sync when voicemail.load() or voicemail.replace()
 * updates it (such as marking it heard or receiving its finished transcript).
 */
import { cleanup, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import type { Message, MyBox } from '#lib/api/voicemail.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import { dispatch } from '#lib/shell/live-events.svelte.ts';
import { ui } from '../../../src/lib/caller/ui.svelte.ts';
import { viewport } from '../../../src/lib/caller/viewport.svelte.ts';
import VoicemailList from '../../../src/lib/caller/VoicemailList.svelte';
import { voicemail } from '../../../src/lib/caller/voicemail.svelte.ts';
import VoicemailPage from '../../../src/routes/(caller)/phone/voicemail/+page.svelte';

vi.mock('#lib/state/session.svelte.ts', () => ({
	can: () => false,
	session: { raw: null, nav: [], impersonation: null }
}));

const vmApi = vi.hoisted(() => ({
	listMyBoxes: vi.fn(),
	listMessages: vi.fn(),
	markMessage: vi.fn(),
	deleteMessage: vi.fn(),
	messageAudioURL: (id: string) => `/api/voicemail/messages/${id}/audio`
}));
vi.mock('#lib/api/voicemail.ts', () => vmApi);

vi.mock('#lib/api/speech.ts', async (importOriginal) => ({
	...(await importOriginal<typeof import('#lib/api/speech.ts')>()),
	getTranscript: vi.fn(async () => ({ summary_state: '', summary: '' }))
}));

vi.mock('#lib/api/phonebook.ts', async (importOriginal) => ({
	...(await importOriginal<typeof import('#lib/api/phonebook.ts')>()),
	listPhonebook: vi.fn(async () => ({ items: [], total: 0 })),
	phonebookEntry: vi.fn(async () => null)
}));

vi.mock('#lib/api/calls.ts', async (importOriginal) => ({
	...(await importOriginal<typeof import('#lib/api/calls.ts')>()),
	listCalls: vi.fn(async () => ({ items: [], total: 0 }))
}));

vi.mock('#lib/api/fax.ts', async (importOriginal) => ({
	...(await importOriginal<typeof import('#lib/api/fax.ts')>()),
	listMyFaxes: vi.fn(async () => ({ items: [], total: 0 }))
}));

type Strings = Parameters<typeof setStrings>[2];

const BOX: MyBox = {
	id: 'box-1',
	kind: 'extension',
	department_id: 'dept-1',
	extension_id: 'ext-1',
	number: '201',
	name: 'Alex Example',
	enabled: true,
	take_unanswered: true,
	pin_set: true,
	locked_until: null,
	skip_pin_own_device: true,
	play_caller_id: true,
	play_received_at: true,
	language: 'en',
	temporary_greeting: false,
	temporary_until: null,
	delivery: 'none',
	mail_address: '',
	operator: { kind: '', id: '' },
	max_messages: 50,
	dial_out: false,
	transcripts: 'off',
	members: [],
	new_messages: 1,
	total_messages: 1,
	size_bytes: 1024,
	greetings: [],
	created_at: '2026-12-30T01:00:00Z',
	updated_at: '2026-12-30T01:00:00Z',
	own: true
};

function message(over: Partial<Message> = {}): Message {
	return {
		id: 'msg-1',
		box_id: 'box-1',
		call_id: 'call-1',
		caller_number: '+493023125418',
		caller_name: 'Sam Example',
		caller_extension_id: null,
		received_at: '2026-12-30T02:00:00Z',
		duration_ms: 15000,
		size_bytes: 4096,
		heard: false,
		heard_at: null,
		forwarded_from_box_id: null,
		transcript: '',
		transcript_status: 'pending',
		...over
	};
}

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
	voicemail.box = null;
	voicemail.messages = [];
	voicemail.total = 0;
	voicemail.filter = '';
	voicemail.state = 'loading';
	voicemail.error = '';
	ui.selected = null;
	viewport.layout = 'wide';
	viewport.panes = true;
	vmApi.listMyBoxes.mockReset();
	vmApi.listMessages.mockReset();
	vmApi.listMyBoxes.mockResolvedValue({ items: [BOX], total: 1 });
});

afterEach(() => {
	cleanup();
	vi.restoreAllMocks();
	ui.selected = null;
});

test('VoicemailList refreshes when a live voicemail event arrives', async () => {
	const first = message({ id: 'msg-1', caller_name: 'Sam Example' });
	const second = message({ id: 'msg-2', caller_name: 'Pat Example' });
	vmApi.listMessages
		.mockResolvedValueOnce({ items: [first], total: 1 })
		.mockResolvedValueOnce({ items: [second, first], total: 2 });

	render(VoicemailList);
	await waitFor(() => expect(screen.getByText('Sam Example')).toBeVisible());
	expect(screen.queryByText('Pat Example')).toBeNull();

	dispatch({ type: 'voicemail.created', box_id: 'box-1' });
	await waitFor(() => expect(screen.getByText('Pat Example')).toBeVisible(), { timeout: 2000 });
});

test('Voicemail page updates the open message when a live reload brings its transcript', async () => {
	const pending = message({ id: 'msg-1', transcript: '', transcript_status: 'pending' });
	const ready = message({
		id: 'msg-1',
		transcript: 'Please call back about the delivery.',
		transcript_status: 'done'
	});
	vmApi.listMessages
		.mockResolvedValueOnce({ items: [pending], total: 1 })
		.mockResolvedValueOnce({ items: [ready], total: 1 });

	ui.selected = { kind: 'voicemail', message: pending };
	render(VoicemailPage);
	await waitFor(() => expect(screen.getByText(en.caller.voicemail.transcript_pending)).toBeVisible());

	dispatch({ type: 'voicemail.updated', box_id: 'box-1' });
	await waitFor(() => expect(screen.getByText('Please call back about the delivery.')).toBeVisible(), {
		timeout: 2000
	});
});
