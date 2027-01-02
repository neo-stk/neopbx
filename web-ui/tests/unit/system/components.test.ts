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
import OsSection from '../../../src/routes/(console)/admin/settings/backup/system/OsSection.svelte';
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
	session.permissions = ['server.config', 'backup.restore', 'server.ssh'];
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

	test('says when the audio ports carry fewer calls than the call limits, and links to them', async () => {
		server.reply(
			'GET /api/system/updates',
			ok({ ...updates.data, audio_ports_short: { calls: 5, limits: 30 } })
		);
		render(UpdatesTab);
		expect(await screen.findByText('The audio ports are too few for the call limits')).toBeInTheDocument();
		expect(
			screen.getByText(
				/The audio ports carry 5 calls at once; the trunks' and bridges' call limits add up to 30\./
			)
		).toBeInTheDocument();
		expect(screen.getByRole('link', { name: 'Change the audio ports' })).toHaveAttribute(
			'href',
			'/admin/settings/network#rtp-group'
		);
	});

	test('says before an update that the disk has no room for the copy of the database', async () => {
		server.reply(
			'GET /api/system/updates',
			ok({ ...updates.data, space_short: { need_bytes: 3 * 1024 ** 3, free_bytes: 1024 ** 3 } })
		);
		render(UpdatesTab);
		expect(
			await screen.findByText(/no room for the copy of the database.*1.* free, 3.* needed/)
		).toBeInTheDocument();
	});

	test('asks for a backup before an update of a server on PostgreSQL', async () => {
		const available = {
			version: '9.0.0',
			created_at: '2026-12-05T08:00:00.000Z',
			prerelease: false,
			page_url: 'https://example.com/r'
		};
		server.reply('GET /api/system/updates', ok({ ...updates.data, available, database_copy: 'none' }));
		render(UpdatesTab);
		expect(await screen.findByText(/The database is PostgreSQL.*Make a backup first/)).toBeInTheDocument();
	});

	test('says nothing about the audio ports when they carry the call limits', async () => {
		server.reply('GET /api/system/updates', { body: updates });
		render(UpdatesTab);
		await screen.findByText(updates.data.version);
		expect(screen.queryByText('The audio ports are too few for the call limits')).toBeNull();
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

	test('says why the last update failed', async () => {
		server.reply(
			'GET /api/system/updates',
			ok({
				...appliance,
				last_result: { ...appliance.last_result, outcome: 'failed', reason: 'source_failed' }
			})
		);
		render(UpdatesTab);
		expect(await screen.findByText('The update from 0.0.79 to 0.0.80 failed')).toBeInTheDocument();
		expect(screen.getByText('The release source did not answer. Try again later.')).toBeInTheDocument();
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

	const sshOff = {
		available: true,
		enabled: false,
		user: '',
		keys: [],
		waiting: false,
		changed_at: null,
		changed_by: '',
		error: ''
	};

	test('switches SSH on with the pasted keys only after saying they get root', async () => {
		server.reply('GET /api/system/updates', ok(appliance));
		server.reply('GET /api/system/ssh', ok(sshOff));
		server.reply('PUT /api/system/ssh', {
			status: 202,
			body: { success: true, data: { ...sshOff, waiting: true } }
		});
		render(DialogHost);
		render(UpdatesTab);
		const keys = await screen.findByLabelText(/^Public keys/);
		expect(screen.getByRole('button', { name: 'Switch SSH on' })).toBeDisabled();
		const key = 'ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIK0 anna@laptop';
		await fireEvent.input(keys, { target: { value: key } });
		await userEvent.click(screen.getByRole('button', { name: 'Switch SSH on' }));
		const dialog = await screen.findByRole('dialog', { name: 'Switch SSH on?' });
		expect(
			within(dialog).getByText('Whoever holds one of these keys gets root on this VM.')
		).toBeInTheDocument();
		await userEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }));
		expect(server.posted('PUT /api/system/ssh')).toHaveLength(0);
		await userEvent.click(screen.getByRole('button', { name: 'Switch SSH on' }));
		await userEvent.click(
			within(await screen.findByRole('dialog')).getByRole('button', { name: 'Switch on' })
		);
		await waitFor(() => expect(server.posted('PUT /api/system/ssh')).toEqual([{ keys: key }]));
		expect(await screen.findByText('The VM carries the change out within seconds.')).toBeInTheDocument();
	});

	test('shows the keys SSH takes and switches it off without sending keys', async () => {
		const on = {
			...sshOff,
			enabled: true,
			user: 'admin',
			keys: [{ type: 'ssh-ed25519', fingerprint: 'SHA256:abc', comment: 'anna@laptop' }],
			changed_at: '2026-12-17T09:00:00Z',
			changed_by: 'olivia'
		};
		server.reply('GET /api/system/updates', ok(appliance));
		server.reply('GET /api/system/ssh', ok(on));
		server.reply('PUT /api/system/ssh', {
			status: 202,
			body: { success: true, data: { ...on, waiting: true } }
		});
		render(DialogHost);
		render(UpdatesTab);
		expect(await screen.findByText('On for admin')).toBeInTheDocument();
		expect(screen.getByText('SHA256:abc anna@laptop')).toBeInTheDocument();
		await userEvent.click(screen.getByRole('button', { name: 'Switch SSH off' }));
		await userEvent.click(
			within(await screen.findByRole('dialog')).getByRole('button', { name: 'Switch off' })
		);
		await waitFor(() => expect(server.posted('DELETE /api/system/ssh')).toHaveLength(1));
		expect(server.posted('PUT /api/system/ssh')).toHaveLength(0);
	});

	test('without server.ssh offers off but not on', async () => {
		session.isOwner = false;
		session.permissions = ['server.config'];
		server.reply('GET /api/system/updates', ok(appliance));
		server.reply('GET /api/system/ssh', ok({ ...sshOff, enabled: true, user: 'admin' }));
		render(UpdatesTab);
		expect(await screen.findByRole('button', { name: 'Switch SSH off' })).toBeInTheDocument();
		expect(screen.queryByLabelText(/^Public keys/)).toBeNull();
		expect(screen.queryByRole('button', { name: 'Save keys' })).toBeNull();
		expect(
			screen.getByText('Switching off closes SSH; what was changed as root while it was on stays.')
		).toBeInTheDocument();
	});

	test('shows no SSH outside the VM image', async () => {
		server.reply('GET /api/system/updates', { body: updates });
		render(UpdatesTab);
		await screen.findByText(updates.data.version);
		expect(screen.queryByRole('heading', { name: 'SSH' })).toBeNull();
		expect(server.posted('GET /api/system/ssh')).toHaveLength(0);
	});
});

describe("the VM image's own system on the updates tab", () => {
	const appliance = { ...updates.data, install_kind: 'appliance', key_configured: true };
	const os = {
		available: true,
		settings: { window_start: 3, window_hours: 3, restart: true },
		waiting: false,
		status: {
			at: '2026-12-17T03:20:00Z',
			updates: 3,
			security_updates: 2,
			security_since: '2026-12-10T03:00:00Z',
			packages: ['base-files', 'libc6', 'openssl'],
			last_run: '2026-12-17T03:12:00Z',
			restart_needed: true,
			restart_packages: ['linux-image-amd64'],
			restart_since: '2026-12-16T03:40:00Z',
			restart_hold: { at: '2026-12-17T05:55:00Z', reason: 'calls', calls: 2, since: '2026-12-17T03:30:00Z' },
			last_restart: {
				at: '2026-12-12T05:30:00Z',
				packages: ['linux-image-amd64'],
				needed_since: '2026-12-11T03:20:00Z',
				held_since: '2026-12-11T03:30:00Z'
			},
			clock_synced: false,
			journal_bytes: 1048576,
			error: ''
		}
	};

	test('shows what the root timer saw and sends only the changed window', async () => {
		server.reply('GET /api/system/updates', ok(appliance));
		server.reply('GET /api/system/os', ok(os));
		server.reply('PUT /api/system/os', {
			status: 202,
			body: {
				success: true,
				data: { ...os, waiting: true, settings: { window_start: 1, window_hours: 3, restart: false } }
			}
		});
		render(UpdatesTab);
		expect(await screen.findByText('3, 2 of them security updates')).toBeInTheDocument();
		expect(screen.getByText('Needed for linux-image-amd64')).toBeInTheDocument();
		expect(screen.getByText('Until no call is up (2 at the last check)')).toBeInTheDocument();
		expect(screen.getByText('Waited for')).toBeInTheDocument();
		expect(screen.getByText('1 day 2 hr')).toBeInTheDocument();
		expect(screen.getByText('Not synced')).toBeInTheDocument();
		const save = screen.getByRole('button', { name: 'Save' });
		expect(save).toBeDisabled();
		await fireEvent.change(screen.getByLabelText(/^Update window/), { target: { value: '1' } });
		await userEvent.click(screen.getByLabelText(/^Restart the VM in the window/));
		await userEvent.click(save);
		await waitFor(() =>
			expect(server.posted('PUT /api/system/os')).toEqual([{ window_start: 1, restart: false }])
		);
		expect(await screen.findByText('The VM carries the change out within seconds.')).toBeInTheDocument();
	});

	test('sends a longer window alone, and says when a restart waits for NeoPBX to update itself', async () => {
		const held = {
			...os.status,
			last_restart: null,
			restart_hold: {
				at: '2026-12-17T03:10:00Z',
				reason: 'server_update',
				calls: 0,
				since: '2026-12-17T03:10:00Z'
			}
		};
		server.reply('GET /api/system/updates', ok(appliance));
		server.reply('GET /api/system/os', ok({ ...os, status: held }));
		server.reply('PUT /api/system/os', {
			status: 202,
			body: { success: true, data: { ...os, waiting: true } }
		});
		render(UpdatesTab);
		expect(await screen.findByText('Until NeoPBX has updated itself')).toBeInTheDocument();
		expect(screen.queryByText('Last restart for updates')).not.toBeInTheDocument();
		await fireEvent.change(screen.getByLabelText(/^Length/), { target: { value: '5' } });
		await userEvent.click(screen.getByRole('button', { name: 'Save' }));
		await waitFor(() => expect(server.posted('PUT /api/system/os')).toEqual([{ window_hours: 5 }]));
	});

	test('says when the VM has not checked its system yet', async () => {
		server.reply('GET /api/system/updates', ok(appliance));
		server.reply('GET /api/system/os', ok({ ...os, status: null }));
		render(UpdatesTab);
		expect(await screen.findByText('The VM has not checked its system yet.')).toBeInTheDocument();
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
		const subject = await screen.findByLabelText('Subject');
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

describe('OsSection', () => {
	afterEach(() => vi.useRealTimers());

	test('leaves a field the person changes alone while a saved change waits', async () => {
		vi.useFakeTimers();
		const os = (window_start: number, waiting: boolean) =>
			ok({
				available: true,
				settings: { window_start, window_hours: 3, restart: true },
				waiting,
				status: null
			});
		server.reply('GET /api/system/os', os(4, true));
		server.reply('GET /api/system/os', os(5, false));
		render(OsSection);
		await vi.advanceTimersByTimeAsync(100);
		const hours = screen.getByRole('combobox', { name: new RegExp(en.system.os.window_hours) });
		await fireEvent.change(hours, { target: { value: '6' } });
		await vi.advanceTimersByTimeAsync(3100);
		expect((hours as HTMLSelectElement).selectedOptions[0]?.textContent).toMatch(/6/);
		// One nobody touched follows what is stored
		const start = screen.getAllByRole('combobox')[0] as HTMLSelectElement;
		expect(start.selectedOptions[0]?.textContent).toBe('05:00');
	});
});
