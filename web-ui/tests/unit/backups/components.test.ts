/**
 * The backup parts with the real English strings: the sheet of a new
 * backup, the restore dialog and the targets (the list and the schedule
 * are tested on their page, tests/unit/settings/backup-page.test.ts). Requests go to a fake server that keeps what they sent;
 * the answers are fixtures recorded from a seeded server.
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setCsrfToken } from '../../../src/lib/api/client.ts';
import type { Backup, BackupStatus, BackupTarget } from '../../../src/lib/api/backups.ts';
import BackupSheet from '../../../src/lib/backups/BackupSheet.svelte';
import RestoreDialog from '../../../src/lib/backups/RestoreDialog.svelte';
import TargetsGroup from '../../../src/lib/backups/TargetsGroup.svelte';
import { stepUpRequest } from '../../../src/lib/people/step-up.svelte.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import { session } from '../../../src/lib/state/session.svelte.ts';
import DialogHost from '#lib/ui/DialogHost.svelte';
import ToastHost from '#lib/ui/ToastHost.svelte';
import { fail, fakeServer, ok } from '../public/fake-server.ts';
import backups from '../../fixtures/backups/backups.json';
import remoteBackups from '../../fixtures/backups/remote-backups.json';
import status from '../../fixtures/backups/status.json';
import targets from '../../fixtures/backups/targets.json';
import operation from '../../fixtures/backups/operation.json';

type Strings = Parameters<typeof setStrings>[2];

let server: ReturnType<typeof fakeServer>;

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
	setCsrfToken('t0k');
	session.isOwner = true;
	session.permissions = ['backup.view', 'backup.run'];
	server = fakeServer();
});

afterEach(() => {
	vi.unstubAllGlobals();
	session.isOwner = false;
	session.permissions = [];
});

const encrypted = backups.data.items[0] as Backup;
const plain = backups.data.items[1] as Backup;

describe('BackupSheet', () => {
	test("names the settings file's secrets where a backup holds the file", () => {
		const withSettings = {
			...status.data,
			contents: [
				...status.data.contents,
				{ group: 'settings_file', size_bytes: 900, optional: false, key: true }
			]
		} as BackupStatus;
		render(BackupSheet, { status: withSettings, onclose: vi.fn(), onstarted: vi.fn() });
		expect(
			screen.getByText(/Like the database, the settings file holds the server's passwords and keys\./)
		).toBeInTheDocument();
	});

	test('checks the passphrase, then starts the backup with the targets chosen', async () => {
		server.reply('GET /api/backup-targets', { body: targets });
		server.reply('POST /api/backups', { status: 202, body: operation });
		const onstarted = vi.fn();
		render(BackupSheet, { status: status.data as BackupStatus, onclose: vi.fn(), onstarted });
		const user = userEvent.setup();
		await user.type(screen.getByLabelText('Name'), 'Before the update');
		expect(screen.getByText(/Without a passphrase the backup holds no keys/)).toBeInTheDocument();
		// This server's backups hold no settings file, so the sheet does
		// not speak of one
		expect(screen.queryByText(/the settings file holds the server's passwords/)).not.toBeInTheDocument();
		await user.type(screen.getByLabelText('Passphrase', { selector: 'input' }), 'correct horse battery');
		await user.type(screen.getByLabelText('Passphrase again', { selector: 'input' }), 'correct horse batery');
		await user.click(screen.getByRole('button', { name: 'Start backup' }));
		expect(await screen.findByText('The two passphrases are not the same.')).toBeInTheDocument();
		expect(server.posted('POST /api/backups')).toEqual([]);
		await user.clear(screen.getByLabelText('Passphrase again', { selector: 'input' }));
		await user.type(
			screen.getByLabelText('Passphrase again', { selector: 'input' }),
			'correct horse battery'
		);
		await user.click(await screen.findByRole('checkbox', { name: 'Fernhill NAS' }));
		await user.click(screen.getByRole('button', { name: 'Start backup' }));
		await waitFor(() => expect(onstarted).toHaveBeenCalled());
		expect(server.posted('POST /api/backups')).toEqual([
			{ name: 'Before the update', passphrase: 'correct horse battery', leave_out: [], target_ids: ['1'] }
		]);
	});

	test('a backup with keys waits for the step-up and is then sent again', async () => {
		server.reply('GET /api/backup-targets', { body: targets });
		server.reply('POST /api/backups', fail(403, 'step_up_required', 'Confirm your password first.'));
		const onstarted = vi.fn();
		render(BackupSheet, { status: status.data as BackupStatus, onclose: vi.fn(), onstarted });
		const user = userEvent.setup();
		await user.type(screen.getByLabelText('Passphrase', { selector: 'input' }), 'correct horse battery');
		await user.type(
			screen.getByLabelText('Passphrase again', { selector: 'input' }),
			'correct horse battery'
		);
		await user.click(screen.getByRole('button', { name: 'Start backup' }));
		await waitFor(() => expect(stepUpRequest.open).toBe(true));
		expect(onstarted).not.toHaveBeenCalled();
		server.reply('POST /api/backups', { status: 202, body: operation });
		stepUpRequest.finish(true);
		await waitFor(() => expect(onstarted).toHaveBeenCalled());
		expect(server.posted('POST /api/backups')).toHaveLength(2);
	});
});

describe('RestoreDialog', () => {
	test('an encrypted backup asks for its passphrase and says what is replaced', async () => {
		server.reply('POST /api/backups/' + encrypted.id + '/restore', { status: 202, body: operation });
		const onstarted = vi.fn();
		render(RestoreDialog, { backup: encrypted, onclose: vi.fn(), onstarted });
		expect(screen.getByText(/Everything on this server is replaced/)).toBeInTheDocument();
		const user = userEvent.setup();
		await user.click(screen.getByRole('button', { name: 'Restore' }));
		expect(await screen.findByText("Enter the backup's passphrase.")).toBeInTheDocument();
		await user.type(screen.getByLabelText('Passphrase', { selector: 'input' }), 'correct horse battery');
		await user.click(screen.getByRole('button', { name: 'Restore' }));
		await waitFor(() => expect(onstarted).toHaveBeenCalled());
		expect(server.posted('POST /api/backups/' + encrypted.id + '/restore')).toEqual([
			{ passphrase: 'correct horse battery' }
		]);
	});

	test("a backup without keys from another server asks for that server's secret", async () => {
		render(RestoreDialog, {
			backup: { ...plain, secret_matches: false },
			onclose: vi.fn(),
			onstarted: vi.fn()
		});
		expect(screen.getByLabelText("The old server's secret")).toBeInTheDocument();
		expect(screen.queryByLabelText('Passphrase', { selector: 'input' })).toBeNull();
	});

	test('a backup on the server without a signature warns and takes its name typed', async () => {
		const path = `POST /api/backups/${plain.id}/restore`;
		server.reply(path, { status: 202, body: operation });
		const onstarted = vi.fn();
		render(RestoreDialog, {
			backup: { ...plain, name: 'Uploaded', signed: false },
			onclose: vi.fn(),
			onstarted
		});
		expect(screen.getByText(/This backup has no signature/)).toBeInTheDocument();
		const user = userEvent.setup();
		await user.click(screen.getByRole('button', { name: 'Restore' }));
		expect(server.posted(path)).toEqual([]);
		await user.type(screen.getByLabelText('Type Uploaded to restore it'), 'Uploaded');
		await user.click(screen.getByRole('button', { name: 'Restore' }));
		await waitFor(() => expect(onstarted).toHaveBeenCalled());
		expect(server.posted(path)).toEqual([{ confirm: 'Uploaded' }]);
	});

	test("the server's refusal shows in the dialog", async () => {
		server.reply(
			'POST /api/backups/' + plain.id + '/restore',
			fail(409, 'backup_busy', 'A backup or restore is running.')
		);
		render(RestoreDialog, { backup: plain, onclose: vi.fn(), onstarted: vi.fn() });
		await fireEvent.click(screen.getByRole('button', { name: 'Restore' }));
		expect(await screen.findByText('A backup or restore is running.')).toBeInTheDocument();
	});
});

describe('without backup.restore', () => {
	// A system admin holds backup.run but not backup.restore: a backup with
	// keys and the targets are the owner's (review 85 of #2254)
	beforeEach(() => {
		session.isOwner = false;
		session.permissions = ['backup.view', 'backup.run'];
	});

	test('the sheet offers no passphrase and says why', () => {
		render(BackupSheet, { status: status.data as BackupStatus, onclose: vi.fn(), onstarted: vi.fn() });
		expect(screen.getByText(/Your backups hold no keys and no settings file\./)).toBeInTheDocument();
		expect(screen.queryByLabelText('Passphrase', { selector: 'input' })).toBeNull();
	});

	test('names the targets that are at the same place', async () => {
		const first = targets.data.items[0]!;
		server.reply('GET /api/backup-targets', {
			body: {
				...targets,
				data: {
					...targets.data,
					items: [
						{ ...first, same_place_as: ['Office NAS'] },
						{ ...first, id: '2', name: 'Office NAS', same_place_as: [first.name] },
						{ ...first, id: '3', name: 'Cellar NAS' }
					]
				}
			}
		});
		render(TargetsGroup);
		expect(await screen.findByText('Same place as Office NAS')).toBeInTheDocument();
		expect(screen.getByText(`Same place as ${first.name}`)).toBeInTheDocument();
		expect(screen.getAllByText(/^Same place as/)).toHaveLength(2);
	});

	test('the targets can be read but not set up', async () => {
		server.reply('GET /api/backup-targets', { body: targets });
		render(TargetsGroup);
		expect(await screen.findByText('Fernhill NAS')).toBeInTheDocument();
		expect(screen.queryByRole('button', { name: /add/i })).toBeNull();
		expect(screen.queryByRole('button', { name: /actions for/i })).toBeNull();
	});
});

describe('TargetsGroup', () => {
	test('says when another server uses a target, and goes on with this one once somebody confirms', async () => {
		const tg = targets.data.items[0]!;
		const shared = { ...tg, other_server_since: '2026-12-23T08:00:00.000Z' };
		const path = `POST /api/backup-targets/${tg.id}/take-over`;
		server.reply(
			'GET /api/backup-targets',
			{ body: { ...targets, data: { ...targets.data, items: [shared] } } },
			{ body: targets }
		);
		server.reply(path, { body: { success: true, data: tg } });
		render(DialogHost);
		render(TargetsGroup);
		expect(await screen.findByText(/^Another server with the same id uses it\./)).toBeInTheDocument();
		const user = userEvent.setup();
		const say = async (button: string) => {
			await user.click(screen.getByRole('button', { name: `Actions for ${tg.name}` }));
			await user.click(await screen.findByRole('menuitem', { name: 'This server goes on here…' }));
			expect(await screen.findByText(/also those the other server made/)).toBeInTheDocument();
			await user.click(screen.getByRole('button', { name: button }));
		};
		await say('Cancel');
		expect(server.posted(path)).toEqual([]);
		await say('Go on here');
		await waitFor(() => expect(screen.queryByText(/^Another server with the same id/)).toBeNull());
		expect(server.posted(path)).toHaveLength(1);
	});

	test("asks for the password when a standby's target is removed, and removes it then", async () => {
		const tg = targets.data.items[0]!;
		const path = `DELETE /api/backup-targets/${tg.id}`;
		server.reply('GET /api/backup-targets', { body: targets });
		server.reply(path, fail(403, 'step_up_required', 'This change needs your password again.'), {
			body: { success: true, data: { deleted: true } }
		});
		render(DialogHost);
		render(TargetsGroup);
		const user = userEvent.setup();
		await user.click(await screen.findByRole('button', { name: `Actions for ${tg.name}` }));
		await user.click(await screen.findByRole('menuitem', { name: en.backups.target_remove_menu }));
		await user.click(await screen.findByRole('button', { name: en.backups.target_remove }));
		await waitFor(() => expect(stepUpRequest.open).toBe(true));
		stepUpRequest.finish(true);
		await waitFor(() => expect(server.posted(path)).toHaveLength(2));
	});

	test('restores a backup that is only on the target, and warns when it has no signature', async () => {
		const [locked, unsigned] = remoteBackups.data.items;
		const tg = targets.data.items[0]!;
		const list = `/api/backup-targets/${tg.id}/backups`;
		server.reply('GET /api/backup-targets', { body: targets });
		server.reply(`GET ${list}`, { body: remoteBackups }, { body: remoteBackups });
		server.reply(
			`POST ${list}/${locked!.backup.id}/restore`,
			fail(422, 'backup_passphrase_wrong', 'The passphrase does not open this backup.')
		);
		server.reply(`POST ${list}/${unsigned!.backup.id}/restore`, { status: 202, body: operation });
		const onstarted = vi.fn();
		render(TargetsGroup, { onstarted });
		const user = userEvent.setup();
		const open = async (row: RegExp) => {
			await user.click(await screen.findByRole('button', { name: `Actions for ${tg.name}` }));
			await user.click(await screen.findByRole('menuitem', { name: 'Restore from here…' }));
			expect(await screen.findByText(/no key for them or they are damaged: 1\./)).toBeInTheDocument();
			await user.click(screen.getByText(row));
		};
		await open(/Opens with its passphrase/);
		await user.type(await screen.findByLabelText('Passphrase', { selector: 'input' }), 'a wrong passphrase');
		expect(screen.queryByText(/This backup has no signature/)).toBeNull();
		await user.click(screen.getByRole('button', { name: 'Restore' }));
		expect(await screen.findByText('The passphrase does not open this backup.')).toBeInTheDocument();
		await user.click(screen.getByRole('button', { name: 'Cancel' }));

		await open(/Opens with this server's key/);
		expect(await screen.findByText(/This backup has no signature/)).toBeInTheDocument();
		expect(screen.getByText(/also holds a signed backup from/)).toBeInTheDocument();
		// Nothing is sent before its name, here its id, is typed
		const id = unsigned!.backup.id;
		await user.click(screen.getByRole('button', { name: 'Restore' }));
		expect(server.posted(`POST ${list}/${id}/restore`)).toEqual([]);
		await user.type(screen.getByLabelText(`Type ${id} to restore it`), id);
		await user.click(screen.getByRole('button', { name: 'Restore' }));
		await waitFor(() => expect(onstarted).toHaveBeenCalled());
		expect(server.posted(`POST ${list}/${id}/restore`)).toEqual([{ confirm: id }]);
	});

	test("adds a folder on the server's own disk only once somebody confirms", async () => {
		const added = { ...(targets.data.items[0] as BackupTarget), id: '9', name: 'Cellar', own_disk: true };
		server.reply('GET /api/backup-targets', ok(targets.data), ok(targets.data));
		const refused = fail(409, 'backup_target_own_disk', 'The folder /mnt/backup is on this disk.');
		server.reply('POST /api/backup-targets', refused, refused, ok(added));
		render(TargetsGroup);
		render(DialogHost);
		const user = userEvent.setup();
		await user.click(await screen.findByRole('button', { name: 'Add target' }));
		const sheet = within(await screen.findByRole('dialog', { name: /Add target/ }));
		await user.type(sheet.getByLabelText(/^Name/), 'Cellar');
		await user.type(sheet.getByLabelText(/^Path on the server/), '/mnt/backup');
		await user.click(sheet.getByRole('button', { name: 'Add target' }));
		expect(await screen.findByText(/^\/mnt\/backup is on the server's own disk\./)).toBeInTheDocument();
		await user.click(screen.getAllByRole('button', { name: 'Cancel' }).at(-1)!);
		expect(
			(await sheet.findAllByText('Not saved. Mount the drive, then save again.')).length
		).toBeGreaterThan(0);
		await user.click(sheet.getByRole('button', { name: 'Add target' }));
		await user.click(await screen.findByRole('button', { name: 'Use this disk' }));
		await waitFor(() => expect(server.posted('POST /api/backup-targets')).toHaveLength(3));
		const sent = server.posted('POST /api/backup-targets');
		expect(sent[1]).not.toHaveProperty('own_disk');
		expect(sent[2]).toMatchObject({ name: 'Cellar', path: '/mnt/backup', own_disk: true });
	});

	test("asks about a folder on the server's own disk, and says so once somebody confirms", async () => {
		const own = { ...(targets.data.items[0] as BackupTarget), on_own_disk: true, own_disk: false };
		server.reply(
			'GET /api/backup-targets',
			ok({ ...targets.data, items: [own] }),
			ok({ ...targets.data, items: [{ ...own, own_disk: true }] })
		);
		server.reply(`PATCH /api/backup-targets/${own.id}`, ok({ ...own, own_disk: true }));
		render(TargetsGroup);
		render(DialogHost);
		const user = userEvent.setup();
		expect(await screen.findByText(/^On the server's own disk\./)).toBeInTheDocument();
		await user.click(screen.getByRole('button', { name: `Actions for ${own.name}` }));
		await user.click(await screen.findByRole('menuitem', { name: "Use the server's own disk…" }));
		await user.click(await screen.findByRole('button', { name: 'Use this disk' }));
		await waitFor(() => expect(server.posted(`PATCH /api/backup-targets/${own.id}`)).toHaveLength(1));
		expect(server.posted(`PATCH /api/backup-targets/${own.id}`)[0]).toMatchObject({
			path: own.path,
			own_disk: true
		});
		await waitFor(() => expect(screen.queryByText(/^On the server's own disk\./)).toBeNull());
	});

	test('a test says what the rights of the target leave open', async () => {
		server.reply('GET /api/backup-targets', ok(targets.data));
		const { id, name } = targets.data.items[0] as BackupTarget;
		server.reply(
			`POST /api/backup-targets/${id}/test`,
			ok({
				ok: true,
				backups_count: 2,
				error_code: null,
				error: null,
				host_key: null,
				warning_code: 'backup_target_not_tried',
				warning: 'No test file was written.'
			})
		);
		render(TargetsGroup);
		render(ToastHost);
		const user = userEvent.setup();
		await user.click(await screen.findByRole('button', { name: `Actions for ${name}` }));
		await user.click(await screen.findByRole('menuitem', { name: 'Test' }));
		expect(await screen.findByText(`${name} answers and holds 2 backups.`)).toBeInTheDocument();
		expect(screen.getByText('No test file was written.')).toBeInTheDocument();
	});

	test('a test that meets an unknown host key asks to trust it and saves it', async () => {
		const sftp: BackupTarget = {
			...(targets.data.items[0] as BackupTarget),
			id: '2',
			name: 'Offsite SFTP',
			kind: 'sftp',
			path: '',
			host: 'backup.fernhill-it.example',
			port: 22,
			user: 'pbx',
			password_set: true
		};
		server.reply(
			'GET /api/backup-targets',
			ok({ items: [sftp], total: 1, limit: 200, offset: 0 }),
			ok({ items: [sftp], total: 1, limit: 200, offset: 0 })
		);
		server.reply(
			'POST /api/backup-targets/2/test',
			ok({
				ok: false,
				backups_count: 0,
				error_code: 'backup_target_host_key',
				error: 'not trusted',
				host_key: { presented: 'ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIExample', fingerprint: 'SHA256:abc' },
				warning_code: null,
				warning: null
			})
		);
		server.reply(
			'PATCH /api/backup-targets/2',
			ok({ ...sftp, host_key: 'ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIExample' })
		);
		render(TargetsGroup);
		render(DialogHost);
		const user = userEvent.setup();
		await user.click(await screen.findByRole('button', { name: 'Actions for Offsite SFTP' }));
		await user.click(await screen.findByRole('menuitem', { name: 'Test' }));
		expect(await screen.findByText(/shows the host key SHA256:abc/)).toBeInTheDocument();
		await user.click(screen.getByRole('button', { name: 'Trust this key' }));
		await waitFor(() => expect(server.posted('PATCH /api/backup-targets/2')).toHaveLength(1));
		expect(server.posted('PATCH /api/backup-targets/2')[0]).toMatchObject({
			kind: 'sftp',
			host: 'backup.fernhill-it.example',
			host_key: 'ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIExample'
		});
		expect(server.posted('PATCH /api/backup-targets/2')[0]).not.toHaveProperty('password');
	});

	test('a test that meets another certificate than the trusted one asks for the password again', async () => {
		const ftp: BackupTarget = {
			...(targets.data.items[0] as BackupTarget),
			id: '2',
			name: 'Old NAS',
			kind: 'ftp',
			path: '',
			host: 'nas.fernhill-it.example',
			port: 21,
			user: 'pbx',
			tls: 'explicit',
			host_key: 'AA:BB',
			password_set: true
		};
		server.reply('GET /api/backup-targets', ok({ items: [ftp], total: 1, limit: 200, offset: 0 }));
		server.reply(
			'POST /api/backup-targets/2/test',
			ok({
				ok: false,
				backups_count: 0,
				error_code: 'backup_target_certificate',
				error: 'not trusted',
				host_key: { presented: 'CC:DD', fingerprint: 'CC:DD' },
				warning_code: null,
				warning: null
			})
		);
		render(TargetsGroup);
		render(DialogHost);
		const user = userEvent.setup();
		await user.click(await screen.findByRole('button', { name: 'Actions for Old NAS' }));
		await user.click(await screen.findByRole('menuitem', { name: 'Test' }));
		await user.click(await screen.findByRole('button', { name: 'Trust this certificate' }));
		const sheet = await screen.findByRole('dialog', { name: /Edit target/ });
		expect(within(sheet).getByLabelText('Trusted certificate')).toHaveValue('CC:DD');
		await user.click(within(sheet).getByRole('button', { name: 'Save target' }));
		expect(await within(sheet).findByText('Enter the password.')).toBeInTheDocument();
		expect(server.posted('PATCH /api/backup-targets/2')).toHaveLength(0);
	});
});
