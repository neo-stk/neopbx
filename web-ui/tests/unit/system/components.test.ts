/**
 * The system parts of Settings > Backup and updates with the real English
 * strings (the updates, the mail texts and the advanced settings; the
 * storage, alerts and standby settings are tested on their page,
 * tests/unit/settings/backup-page.test.ts). Each reads the answers recorded
 * from a seeded server (tests/fixtures/system) through a fake server that
 * keeps what the page sent.
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setCsrfToken } from '../../../src/lib/api/client.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import { session } from '../../../src/lib/state/session.svelte.ts';
import AdvancedTab from '../../../src/routes/(console)/admin/settings/backup/system/AdvancedTab.svelte';
import MailTemplateSheet from '../../../src/routes/(console)/admin/settings/backup/system/MailTemplateSheet.svelte';
import UpdatesTab from '../../../src/routes/(console)/admin/settings/backup/system/UpdatesTab.svelte';
import DialogHost from '#lib/ui/DialogHost.svelte';
import { closeDialogs } from '#lib/ui/dialogs.svelte.ts';
import { fakeServer, ok } from '../public/fake-server.ts';
import mailTemplate from '../../fixtures/system/mail-template.json';
import parameters from '../../fixtures/system/parameters.json';
import updates from '../../fixtures/system/updates.json';

type Strings = Parameters<typeof setStrings>[2];

let server: ReturnType<typeof fakeServer>;

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
	setCsrfToken('t0k');
	session.isOwner = true;
	session.permissions = ['server.config', 'backup.restore'];
	server = fakeServer();
});

afterEach(() => {
	vi.unstubAllGlobals();
	session.isOwner = false;
	session.permissions = [];
});

describe('UpdatesTab', () => {
	test('says the build has no release key and offers no install', async () => {
		server.reply('GET /api/system/updates', { body: updates });
		render(UpdatesTab);
		expect(await screen.findByText(/This build has no release key/)).toBeInTheDocument();
		expect(screen.getByText(updates.data.version)).toBeInTheDocument();
		expect(screen.queryByRole('button', { name: /^Install / })).toBeNull();
	});

	test('offers the install of a newer release when the server can install it', async () => {
		const available = {
			...updates.data,
			key_configured: true,
			checked_at: '2026-12-06T10:00:00.000Z',
			available: {
				version: '9.0.0',
				created_at: '2026-12-05T08:00:00.000Z',
				prerelease: false,
				page_url: 'https://example.com/r'
			},
			can_install: true
		};
		server.reply('GET /api/system/updates', ok(available));
		render(UpdatesTab);
		expect(await screen.findByRole('button', { name: 'Install 9.0.0…' })).toBeInTheDocument();
		expect(screen.getByText('NeoPBX 9.0.0 is available.')).toBeInTheDocument();
	});
});

describe('UpdatesTab on the VM image', () => {
	const appliance = {
		...updates.data,
		install_kind: 'appliance',
		key_configured: true,
		can_upload: true,
		previous_version: '0.0.79',
		last_result: {
			from: '0.0.79',
			to: '0.0.80',
			outcome: 'installed',
			at: '2026-12-08T03:10:00.000Z',
			reason: '',
			need_bytes: 0,
			free_bytes: 0
		}
	};
	afterEach(() => closeDialogs());

	test("shows the update service's step and offers nothing while it works", async () => {
		server.reply(
			'GET /api/system/updates',
			ok({
				...appliance,
				state: 'installing',
				can_upload: false,
				progress: {
					action: 'install',
					version: '0.0.81',
					step: 'backup',
					started_at: '2026-12-08T03:00:00.000Z'
				}
			})
		);
		render(UpdatesTab);
		expect(await screen.findByText('Making a backup before 0.0.81.')).toBeInTheDocument();
		expect(screen.getByText('VM image, updated by its update service')).toBeInTheDocument();
		expect(screen.queryByRole('button', { name: 'Upload an update file…' })).toBeNull();
		expect(screen.queryByRole('button', { name: /^Go back/ })).toBeNull();
	});

	test('goes back only after saying that the changes since the update are lost', async () => {
		server.reply('GET /api/system/updates', ok(appliance));
		server.reply('POST /api/system/updates/go-back', {
			status: 202,
			body: { success: true, data: { ...appliance, state: 'requested', requested_version: '0.0.79' } }
		});
		render(DialogHost);
		render(UpdatesTab);
		await userEvent.click(await screen.findByRole('button', { name: 'Go back to 0.0.79…' }));
		const dialog = await screen.findByRole('dialog', { name: 'Go back to NeoPBX 0.0.79?' });
		expect(within(dialog).getByText(/Everything changed since that update is lost/)).toBeInTheDocument();
		await userEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }));
		expect(server.posted('POST /api/system/updates/go-back')).toHaveLength(0);
		await userEvent.click(screen.getByRole('button', { name: 'Go back to 0.0.79…' }));
		await userEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Go back' }));
		await waitFor(() => expect(server.posted('POST /api/system/updates/go-back')).toHaveLength(1));
		expect(await screen.findByText('Requested. The update service takes over.')).toBeInTheDocument();
	});

	test('uploads the chosen update file as the body and says what it installs', async () => {
		server.reply('GET /api/system/updates', ok(appliance));
		server.reply('POST /api/system/updates/upload', {
			status: 202,
			body: {
				success: true,
				data: { ...appliance, state: 'requested', requested_version: '0.0.81', can_upload: false }
			}
		});
		const { container } = render(UpdatesTab);
		await screen.findByRole('button', { name: 'Upload an update file…' });
		const input = container.querySelector('input[type=file]') as HTMLInputElement;
		const file = new File(['bundle'], 'neopbx-appliance-0.0.81-linux-amd64.tar', {
			type: 'application/x-tar'
		});
		await userEvent.upload(input, file);
		expect(
			await screen.findByText('The file checks out. The update service installs 0.0.81 now.')
		).toBeInTheDocument();
		expect(server.posted('POST /api/system/updates/upload')).toHaveLength(1);
	});
});

describe('MailTemplateSheet', () => {
	test('a variable the default does not have blocks the save; a good change sends only that text', async () => {
		server.reply('GET /api/mail-templates/voicemail_quota', { body: mailTemplate });
		server.reply('PUT /api/mail-templates/voicemail_quota', { body: mailTemplate });
		render(MailTemplateSheet, {
			name: 'voicemail_quota',
			title: 'Voicemail is {percent}% full',
			lang: 'en',
			langName: 'English',
			onclose: () => {}
		});
		const subject = await screen.findByLabelText('Subject: subject');
		expect(screen.getByText('Language: English')).toBeInTheDocument();
		await fireEvent.input(subject, { target: { value: 'Full for {name}' } });
		expect(await screen.findByText('Not a variable of this text: {name}')).toBeInTheDocument();
		expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled();

		await fireEvent.input(subject, { target: { value: 'Fernhill voicemail at {percent}%' } });
		await userEvent.click(screen.getByRole('button', { name: 'Save' }));
		await waitFor(() =>
			expect(server.posted('PUT /api/mail-templates/voicemail_quota')).toEqual([
				{ lang: 'en', texts: { 'server.mail.voicemail_quota.subject': 'Fernhill voicemail at {percent}%' } }
			])
		);
	});
});

describe('AdvancedTab', () => {
	test('lists the settings with their source and sends the search to the server', async () => {
		server.reply('GET /api/system/parameters', { body: parameters }, { body: parameters });
		render(AdvancedTab);
		const list = await screen.findByRole('list', { name: 'Advanced settings' });
		expect((await within(list).findByText('NEOPBX_DATA_DIR')).closest('li')).toHaveTextContent('Environment');
		await fireEvent.input(screen.getByRole('searchbox', { name: 'Search settings' }), {
			target: { value: 'secret' }
		});
		await waitFor(() => expect(server.sent.some((s) => s.url.includes('q=secret'))).toBe(true), {
			timeout: 2000
		});
	});
});
