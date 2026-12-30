/**
 * A settings page with a field it marks as wrong saves nothing, neither the
 * wrong value nor another one in its place, and says so at Save.
 */
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import CallFlowLimitsTab from '#lib/settings/tabs/CallFlowLimitsTab.svelte';
import CallingTab from '#lib/settings/tabs/CallingTab.svelte';
import RecordingsTab from '#lib/settings/tabs/RecordingsTab.svelte';
import ServerSettings from '#lib/voicemail/ServerSettings.svelte';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import { session } from '#lib/state/session.svelte.ts';
import GeneralTab from '../../../src/routes/(console)/admin/messaging/GeneralTab.svelte';
import MeetingsPage from '../../../src/routes/(console)/phone/meetings/MeetingsPage.svelte';

const api = vi.hoisted(() => ({
	saveRecordingSettings: vi.fn(),
	saveCallingSettings: vi.fn(),
	saveCallHandling: vi.fn(),
	saveSettings: vi.fn(),
	saveVoicemailSettings: vi.fn(),
	saveMeetingSettings: vi.fn(),
	saveChatSettings: vi.fn()
}));
vi.mock('#lib/api/recordings.ts', async (orig) => ({
	...(await orig<object>()),
	getRecordingSettings: async () => ({
		stereo: true,
		retention_days: 90,
		message_retention_days: 30,
		quota_bytes: 0,
		min_free_bytes: 500 * 1024 * 1024,
		encrypt: false,
		archive_target_id: '',
		archive_after_days: 0,
		archive_mode: 'copy',
		toggle_code: '*1',
		pause_code: '*2',
		storage: {
			count: 0,
			used_bytes: 0,
			quota_bytes: 0,
			free_bytes: -1,
			min_free_bytes: 0,
			full: false,
			reason: ''
		}
	}),
	saveRecordingSettings: api.saveRecordingSettings
}));
vi.mock('#lib/api/callrules.ts', async (orig) => ({
	...(await orig<object>()),
	getCallingSettings: async () => ({
		country: 'DE',
		area_code: '30',
		journal_retention_days: 365,
		forwarded_caller: 'own',
		phones_forward_outside: false,
		inbound_fallback_extension_id: ''
	}),
	listCountries: async () => [],
	saveCallingSettings: api.saveCallingSettings
}));
vi.mock('#lib/api/supervisor.ts', async (orig) => ({
	...(await orig<object>()),
	getMonitorSettings: async () => ({ tone: false })
}));
vi.mock('#lib/api/media.ts', async (orig) => ({
	...(await orig<object>()),
	getCallHandling: async () => ({
		music_on_hold_class: 'default',
		transfer_ring_seconds: 20,
		transfer_ring_back: true,
		dial_by_name_per_day: 30,
		transfer_code: ''
	}),
	listMusicClasses: async () => [],
	saveCallHandling: api.saveCallHandling
}));
vi.mock('#lib/api/trunks.ts', async (orig) => ({
	...(await orig<object>()),
	listDestinations: async () => []
}));
vi.mock('#lib/api/callflows.ts', async (orig) => ({
	...(await orig<object>()),
	getSettings: async () => ({
		sms_per_flow_hour: 20,
		sms_per_recipient_day: 3,
		mails_per_flow_hour: 60,
		mails_per_recipient_day: 100,
		posts_per_flow_hour: 120
	}),
	saveSettings: api.saveSettings
}));

vi.mock('#lib/api/voicemail.ts', async (orig) => ({
	...(await orig<object>()),
	getSettings: async () => ({ quota_bytes: 500 * 1024 * 1024, attach_max_bytes: 10 * 1024 * 1024 }),
	getUsage: async () => null,
	saveSettings: api.saveVoicemailSettings
}));
vi.mock('#lib/api/meetings.ts', async (orig) => ({
	...(await orig<object>()),
	listMeetings: async () => ({ items: [], total: 0 }),
	getPersonalRoom: async () => null,
	meetingsStatus: async () => null,
	meetingSettings: async () => ({
		max_participants: 50,
		recording_retention_days: 90,
		dial_in_number: ''
	}),
	saveMeetingSettings: api.saveMeetingSettings
}));
vi.mock('#lib/api/chat.ts', async (orig) => ({
	...(await orig<object>()),
	getChatSettings: async () => ({
		can_edit: true,
		can_edit_archive: false,
		retention_days: 90,
		visitor_retention_days: 30,
		close_after_days: 7,
		edit_minutes: 60,
		max_file_bytes: 25 * 1024 * 1024,
		file_types: ['.pdf'],
		digest_minutes: 0,
		clamd_address: '',
		archive_target_id: '',
		archive_targets: [],
		archive_team_chats: false,
		archive: {}
	}),
	saveChatSettings: api.saveChatSettings
}));

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Parameters<typeof setStrings>[2]);
	for (const f of Object.values(api)) f.mockReset();
});
afterEach(() => cleanup());

const rec = en.settings.recordings;
const calling = en.settings.calling;
test.each([
	['the retention of recordings', RecordingsTab, rec.retention, ''],
	['the free space recordings leave', RecordingsTab, rec.min_free, '1.5'],
	['the storage recordings may take', RecordingsTab, rec.quota, 'much'],
	['the retention of calls', CallingTab, calling.retention, ''],
	['the ring time of transfers', CallingTab, calling.transfer_ring, ''],
	['the transfer code', CallingTab, calling.transfer_code, '5'],
	['a limit of call flows', CallFlowLimitsTab, en.settings.call_flow_limits.sms_per_flow_hour, '0']
])('%s is not saved while it is wrong', async (_name, tab, label, wrong) => {
	render(tab as typeof RecordingsTab);
	const field = await screen.findByLabelText<HTMLInputElement>(label);
	await fireEvent.input(field, { target: { value: wrong } });
	expect(field.getAttribute('aria-invalid')).toBe('true');
	await fireEvent.click(screen.getByRole('button', { name: 'Save changes' }));
	expect(await screen.findByText(new RegExp(en.certs.fix_fields))).toBeInTheDocument();
	for (const save of Object.values(api)) expect(save).not.toHaveBeenCalled();
	expect(field.value).toBe(wrong);
});

test.each([
	['the quota of voicemail', ServerSettings, en.voicemail.srv_quota, '-5', 'Save changes'],
	['the attachment size of voicemail', ServerSettings, en.voicemail.srv_attach_max, '0.4', 'Save changes'],
	[
		'the retention of meeting recordings',
		MeetingsPage,
		en.meetings.field_retention,
		'',
		en.meetings.settings_save
	],
	[
		'the participants of a meeting',
		MeetingsPage,
		en.meetings.field_max_participants,
		'1',
		en.meetings.settings_save
	],
	['the retention of chats', GeneralTab, en.chat.settings.retention, '', en.chat.settings.save],
	[
		'the days until a quiet chat closes',
		GeneralTab,
		en.chat.settings.close_after,
		'-1',
		en.chat.settings.save
	]
])('%s is not saved while it is wrong', async (_name, page, label, wrong, saveLabel) => {
	session.permissions = ['server.config'];
	render(page as typeof RecordingsTab);
	const field = await screen.findByLabelText<HTMLInputElement>(label);
	await waitFor(() => expect(field.value).not.toBe(''));
	await fireEvent.input(field, { target: { value: wrong } });
	expect(field.getAttribute('aria-invalid')).toBe('true');
	await fireEvent.click(screen.getByRole('button', { name: saveLabel }));
	expect(await screen.findByText(new RegExp(en.certs.fix_fields))).toBeInTheDocument();
	for (const save of Object.values(api)) expect(save).not.toHaveBeenCalled();
});

test('a retention of 0 days is saved as typed', async () => {
	render(RecordingsTab);
	const field = await screen.findByLabelText<HTMLInputElement>(rec.retention);
	await fireEvent.input(field, { target: { value: '0' } });
	await fireEvent.click(screen.getByRole('button', { name: 'Save changes' }));
	await vi.waitFor(() =>
		expect(api.saveRecordingSettings).toHaveBeenCalledExactlyOnceWith({ retention_days: 0 })
	);
});
