/**
 * The chat archive with the real English strings: Chat settings offers Off
 * and the backup targets, says before saving that an unencrypted target
 * writes plain files, shows how far the archive got, and stays read only
 * without backup.view; turning it off asks first with the days not
 * archived yet, and an archive that stopped for a lost passphrase goes
 * plain only with its box ticked (#519); a team conversation says in its
 * line that it is archived, a conversation with someone outside does not.
 */
import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import type { ChatSettings } from '../../../src/lib/api/chat.ts';
import ConversationHeader from '../../../src/lib/chat/ConversationHeader.svelte';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import GeneralTab from '../../../src/routes/(console)/admin/messaging/GeneralTab.svelte';
import { conv } from './fixtures.ts';

type Strings = Parameters<typeof setStrings>[2];

const api = vi.hoisted(() => ({ getChatSettings: vi.fn(), saveChatSettings: vi.fn() }));
vi.mock('../../../src/lib/api/chat.ts', async (orig) => ({
	...(await orig<typeof import('../../../src/lib/api/chat.ts')>()),
	...api
}));
const dialogs = vi.hoisted(() => ({ confirm: vi.fn() }));
vi.mock('#lib/ui/dialogs.svelte.ts', async (orig) => ({
	...(await orig<typeof import('#lib/ui/dialogs.svelte.ts')>()),
	...dialogs
}));

function settings(fields: Partial<ChatSettings> = {}): ChatSettings {
	return {
		retention_days: 0,
		close_after_days: 0,
		edit_minutes: 60,
		max_file_bytes: 25 << 20,
		digest_minutes: 0,
		clamd_address: '',
		visitor_retention_days: 30,
		archive_target_id: '',
		archive_team_chats: false,
		can_edit: true,
		file_types: ['.pdf'],
		can_edit_archive: true,
		archive_targets: [
			{ id: '3', name: 'NAS' },
			{ id: '4', name: 'Offsite S3' }
		],
		archive: {
			archived_through: '',
			last_run_at: null,
			last_error: '',
			failed: false,
			second_name: '',
			encrypted: false,
			stays_encrypted: false,
			not_archived_days: 0
		},
		...fields
	};
}

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
	for (const f of Object.values(api)) f.mockReset();
	dialogs.confirm.mockReset();
});
afterEach(() => cleanup());

const plain = en.chat.settings.archive_plain;

describe('Chat settings: the archive', () => {
	test('offers Off and the backup targets, and warns before saving that the files go out unencrypted', async () => {
		api.getChatSettings.mockResolvedValue(settings());
		render(GeneralTab);
		const select = (await screen.findByLabelText(en.chat.settings.archive)) as HTMLSelectElement;
		expect([...select.options].map((o) => o.textContent?.trim())).toEqual(['Off', 'NAS', 'Offsite S3']);
		expect(screen.queryByText(plain)).toBeNull();
		expect(screen.queryByLabelText(en.chat.settings.archive_team)).toBeNull();
		await fireEvent.change(select, { target: { value: '3' } });
		expect(screen.getByText(plain)).toBeTruthy();
		const team = screen.getByLabelText(en.chat.settings.archive_team) as HTMLInputElement;
		expect(team.checked).toBe(false);
	});

	test('says nothing about plain files when the backups are encrypted, and shows how far the archive got', async () => {
		api.getChatSettings.mockResolvedValue(
			settings({
				archive_target_id: '3',
				archive: {
					archived_through: '2026-12-16',
					last_run_at: '2026-12-17T00:05:00.000Z',
					last_error: '',
					failed: false,
					second_name: '',
					encrypted: true,
					stays_encrypted: false,
					not_archived_days: 0
				}
			})
		);
		render(GeneralTab);
		expect(await screen.findByText(/^Archived up to (16 December 2026|December 16, 2026)$/)).toBeTruthy();
		expect(screen.queryByText(plain)).toBeNull();
	});

	test('shows the last error instead', async () => {
		api.getChatSettings.mockResolvedValue(
			settings({
				archive_target_id: '3',
				archive: {
					archived_through: '2026-12-15',
					last_run_at: null,
					last_error: '2026-12-16: disk full',
					failed: true,
					second_name: '',
					encrypted: true,
					stays_encrypted: false,
					not_archived_days: 0
				}
			})
		);
		render(GeneralTab);
		expect(await screen.findByText('The last archive run failed: 2026-12-16: disk full')).toBeTruthy();
	});

	test('says in the status line that the files are not encrypted', async () => {
		api.getChatSettings.mockResolvedValue(
			settings({
				archive_target_id: '3',
				archive: {
					archived_through: '2026-12-16',
					last_run_at: '2026-12-17T00:05:00.000Z',
					last_error: '',
					failed: false,
					second_name: 'chat-2026-12-16-2.tar.gz',
					encrypted: false,
					stays_encrypted: false,
					not_archived_days: 0
				}
			})
		);
		render(GeneralTab);
		expect(
			await screen.findByText(/^Archived up to (16 December 2026|December 16, 2026), not encrypted$/)
		).toBeTruthy();
		expect(
			screen.getByText(en.chat.settings.archive_second_name.replace('{name}', 'chat-2026-12-16-2.tar.gz'))
		).toBeTruthy();
	});

	test('says only that the last run failed to a reader without backup.view', async () => {
		api.getChatSettings.mockResolvedValue(
			settings({
				can_edit_archive: false,
				archive_targets: [],
				archive_target_id: '3',
				archive: {
					archived_through: '2026-12-15',
					last_run_at: '2026-12-17T00:05:00.000Z',
					last_error: 'The last archive run failed.',
					failed: true,
					second_name: '',
					encrypted: true,
					stays_encrypted: false,
					not_archived_days: 0
				}
			})
		);
		render(GeneralTab);
		expect(await screen.findByText(en.chat.settings.archive_failed_hidden)).toBeTruthy();
		expect(screen.queryByText(/failed: /)).toBeNull();
	});

	test('stays read only without backup.view, and the save leaves the archive out', async () => {
		api.getChatSettings.mockResolvedValue(
			settings({ can_edit_archive: false, archive_targets: [], archive_target_id: '3' })
		);
		api.saveChatSettings.mockResolvedValue(settings({ can_edit_archive: false, archive_targets: [] }));
		render(GeneralTab);
		const select = (await screen.findByLabelText(en.chat.settings.archive)) as HTMLSelectElement;
		expect(select.disabled).toBe(true);
		expect(screen.getByText(en.chat.settings.archive_needs_backup_view)).toBeTruthy();
		await fireEvent.click(screen.getByRole('button', { name: en.chat.settings.save }));
		await vi.waitFor(() => expect(api.saveChatSettings).toHaveBeenCalled());
		const sent = api.saveChatSettings.mock.calls[0]![0];
		expect(sent).not.toHaveProperty('archive_target_id');
		expect(sent).not.toHaveProperty('archive_team_chats');
	});

	test('turning it off asks first, naming the days not archived yet, and a cancel keeps it on', async () => {
		const on = settings({
			archive_target_id: '3',
			archive: {
				archived_through: '2026-12-14',
				last_run_at: '2026-12-17T00:05:00.000Z',
				last_error: 'disk full',
				failed: true,
				second_name: '',
				encrypted: true,
				stays_encrypted: true,
				not_archived_days: 2
			}
		});
		api.getChatSettings.mockResolvedValue(on);
		api.saveChatSettings.mockResolvedValue(settings());
		dialogs.confirm.mockResolvedValue(false);
		render(GeneralTab);
		const select = (await screen.findByLabelText(en.chat.settings.archive)) as HTMLSelectElement;
		await fireEvent.change(select, { target: { value: '' } });
		await fireEvent.click(screen.getByRole('button', { name: en.chat.settings.save }));
		await vi.waitFor(() => expect(dialogs.confirm).toHaveBeenCalledTimes(1));
		const asked = dialogs.confirm.mock.calls[0]![0];
		expect(asked.title).toBe(en.chat.settings.archive_off_title);
		expect(asked.message).toBe(
			'2 days of chats were not archived yet. Retention may delete them once the archive is off.'
		);
		expect(asked.confirmLabel).toBe(en.chat.settings.archive_off_confirm);
		expect(api.saveChatSettings).not.toHaveBeenCalled();
		dialogs.confirm.mockResolvedValue(true);
		await fireEvent.click(screen.getByRole('button', { name: en.chat.settings.save }));
		await vi.waitFor(() => expect(api.saveChatSettings).toHaveBeenCalledTimes(1));
		expect(api.saveChatSettings.mock.calls[0]![0]).toMatchObject({ archive_target_id: '' });
	});

	test('turning it off without days behind does not ask', async () => {
		api.getChatSettings.mockResolvedValue(settings({ archive_target_id: '3' }));
		api.saveChatSettings.mockResolvedValue(settings());
		render(GeneralTab);
		const select = (await screen.findByLabelText(en.chat.settings.archive)) as HTMLSelectElement;
		await fireEvent.change(select, { target: { value: '' } });
		await fireEvent.click(screen.getByRole('button', { name: en.chat.settings.save }));
		await vi.waitFor(() => expect(api.saveChatSettings).toHaveBeenCalledTimes(1));
		expect(dialogs.confirm).not.toHaveBeenCalled();
	});

	test('an archive stopped for a lost passphrase goes plain only with its box ticked', async () => {
		const stopped = settings({
			archive_target_id: '3',
			archive: {
				archived_through: '2026-12-15',
				last_run_at: '2026-12-17T00:05:00.000Z',
				last_error: 'the backup schedule has no passphrase any more',
				failed: true,
				second_name: '',
				encrypted: false,
				stays_encrypted: true,
				not_archived_days: 1
			}
		});
		api.getChatSettings.mockResolvedValue(stopped);
		api.saveChatSettings.mockResolvedValue(stopped);
		render(GeneralTab);
		expect(await screen.findByText(en.chat.settings.archive_stopped_plain)).toBeTruthy();
		expect(screen.queryByText(/^The last archive run failed/)).toBeNull();
		await fireEvent.click(screen.getByRole('button', { name: en.chat.settings.save }));
		await vi.waitFor(() => expect(api.saveChatSettings).toHaveBeenCalledTimes(1));
		expect(api.saveChatSettings.mock.calls[0]![0]).not.toHaveProperty('archive_without_encryption');
		const box = screen.getByLabelText(en.chat.settings.archive_plain_confirm) as HTMLInputElement;
		await fireEvent.click(box);
		await fireEvent.click(screen.getByRole('button', { name: en.chat.settings.save }));
		await vi.waitFor(() => expect(api.saveChatSettings).toHaveBeenCalledTimes(2));
		expect(api.saveChatSettings.mock.calls[1]![0]).toMatchObject({
			archive_target_id: '3',
			archive_without_encryption: true
		});
	});
});

describe('ConversationHeader', () => {
	const props = { me: '1', onchange: () => {}, ongone: () => {}, onmembers: () => {}, ontransfer: () => {} };

	test('a team conversation says that it is archived while the server archives team chats', () => {
		const { container } = render(ConversationHeader, { ...props, conversation: conv(), archived: true });
		expect(container.querySelector('.sub')?.textContent).toContain(en.chat.team_archived);
		cleanup();
		const off = render(ConversationHeader, { ...props, conversation: conv(), archived: false });
		expect(off.container.querySelector('.sub')?.textContent).not.toContain(en.chat.team_archived);
	});

	test('a conversation with someone outside does not', () => {
		const { container } = render(ConversationHeader, {
			...props,
			conversation: conv({
				kind: 'external',
				channel: 'sms',
				channel_address: '+493023125831',
				state: 'active'
			}),
			archived: true
		});
		expect(container.querySelector('.sub')?.textContent).not.toContain(en.chat.team_archived);
	});
});
