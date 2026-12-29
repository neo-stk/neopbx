/**
 * Settings > Backup and updates as the console shows it (the section's
 * page, not its parts one by one), with the real English strings. The
 * answers are fixtures recorded from a seeded server, served by a fake
 * server that keeps what the page sent.
 *
 * - the backups, targets and the parts of More are rows inside the column
 * - every setting of the section, the update channel and the daily look
 *   included, saves through the one Save bar; there is no second Save
 * - the schedule, storage, alert and standby checks refuse before asking
 *   the server
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setCsrfToken } from '../../../src/lib/api/client.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import { session } from '../../../src/lib/state/session.svelte.ts';
import DialogHost from '#lib/ui/DialogHost.svelte';
import BackupPage from '../../../src/routes/(console)/admin/settings/backup/+page.svelte';
import { fail, fakeServer, ok } from '../public/fake-server.ts';
import backups from '../../fixtures/backups/backups.json';
import foundFilesAnswer from '../../fixtures/backups/found-files.json';
import operation from '../../fixtures/backups/operation.json';
import schedule from '../../fixtures/backups/schedule.json';
import backupStatus from '../../fixtures/backups/status.json';
import targets from '../../fixtures/backups/targets.json';
import alerts from '../../fixtures/system/alerts.json';
import clock from '../../fixtures/system/clock.json';
import parameters from '../../fixtures/system/parameters.json';
import standby from '../../fixtures/system/standby.json';
import storage from '../../fixtures/system/storage.json';
import updates from '../../fixtures/system/updates.json';

const foundFiles = foundFilesAnswer.data;

type Strings = Parameters<typeof setStrings>[2];

let server: ReturnType<typeof fakeServer>;

const EMPTY = ok({ items: [], total: 0, limit: 200, offset: 0 });

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
	setCsrfToken('t0k');
	session.isOwner = true;
	session.permissions = ['backup.view', 'backup.run', 'backup.restore', 'server.config'];
	server = fakeServer();
});

afterEach(() => {
	vi.unstubAllGlobals();
	session.isOwner = false;
	session.permissions = [];
});

/** The answers the page and its parts ask for once */
function serve(
	over: { backups?: Parameters<typeof server.reply>[1]; status?: unknown; found?: unknown } = {}
) {
	server.reply('GET /api/backups', over.backups ?? { body: backups });
	server.reply('GET /api/backups/status', { body: over.status ?? backupStatus }, { body: backupStatus });
	server.reply(
		'GET /api/backups/found-files',
		ok(over.found ?? { ...foundFiles, items: [], total: 0, not_looked_at: [] }),
		ok({ ...foundFiles, items: [], total: 0, not_looked_at: [] })
	);
	server.reply('GET /api/backups/schedule', { body: schedule });
	server.reply('GET /api/backup-targets', { body: targets }, { body: targets });
	server.reply('GET /api/system/updates', { body: updates });
	server.reply('GET /api/system/storage', { body: storage });
	server.reply('GET /api/system/clock', { body: clock });
	server.reply('GET /api/settings/alerts', { body: alerts });
	server.reply('GET /api/system/standby', { body: standby });
	server.reply('GET /api/system/parameters', { body: parameters });
	server.reply('GET /api/mail-templates', EMPTY);
}

const bar = () => screen.findByRole('region', { name: 'Unsaved changes' });

async function saveBar() {
	await userEvent.click(within(await bar()).getByRole('button', { name: 'Save changes' }));
}

describe('Files a restored database does not know', () => {
	test('are listed with whose they are, and taking them back asks for their ids', async () => {
		serve({ found: foundFiles });
		server.reply('POST /api/backups/found-files/adopt', ok({ done: 1, failed: [] }));
		render(BackupPage);
		const list = await screen.findByRole('list', { name: 'Files without an entry' });
		expect(list).toHaveTextContent('For 201 Ben Example, On the server, Copy on NAS');
		// One this server did not make says why it cannot be taken back
		expect(list).toHaveTextContent('Copy on NAS, This server cannot tell whether it made this copy');
		expect(screen.getByText('Could not be checked: Recordings, Offsite')).toBeInTheDocument();
		// Only the file whose owner is known offers it
		await userEvent.click(
			within(list).getByRole('button', { name: /fax\/00112233445566778899aabbccddeeff/ })
		);
		expect(screen.queryByRole('menuitem', { name: 'Take back' })).toBeNull();
		await userEvent.keyboard('{Escape}');
		await userEvent.click(within(list).getByRole('button', { name: /voicemail\/messages/ }));
		await userEvent.click(await screen.findByRole('menuitem', { name: 'Take back' }));
		await waitFor(() =>
			expect(server.sent.find((r) => r.method === 'POST')).toMatchObject({
				body: { ids: ['voicemail:00112233445566778899aabb'] }
			})
		);
		// None is left: the group goes
		await waitFor(() => expect(screen.queryByRole('list', { name: 'Files without an entry' })).toBeNull());
	});
});

describe('Backup and updates lists', () => {
	test('shows the backups and targets as rows, not tables, with what each holds', async () => {
		serve();
		render(BackupPage);
		const list = await screen.findByRole('list', { name: 'Backups' });
		await waitFor(() => expect(list).toHaveTextContent('Before the phone rollout'));
		expect(within(list).getByText('Encrypted, with keys')).toBeInTheDocument();
		expect(within(list).getByText('Without keys')).toBeInTheDocument();
		expect(list).toHaveTextContent('By the schedule');
		expect(screen.getByText(/Backups are kept in \/var\/lib\/neopbx\/backups/)).toBeInTheDocument();
		expect(screen.getByText('A backup made now would hold')).toBeInTheDocument();
		expect(screen.getByRole('button', { name: 'Back up now' })).toBeEnabled();
		expect(await screen.findByRole('list', { name: 'Targets' })).toHaveTextContent('Fernhill NAS');
		expect(screen.queryByRole('table', { name: 'Backups' })).toBeNull();
		expect(screen.queryByRole('table', { name: 'Targets' })).toBeNull();
		expect(document.querySelector('.is-wide-group')).toBeNull();
	});

	test('says when a backup lacks the settings file because the server could not read it', async () => {
		const items = backups.data.items.map((b, i) =>
			i === 0 ? { ...b, left_out: [{ group: 'settings_file', reason: 'unreadable' }] } : b
		);
		serve({ backups: { body: { ...backups, data: { ...backups.data, items } } } });
		render(BackupPage);
		const list = await screen.findByRole('list', { name: 'Backups' });
		await waitFor(() => expect(list).toHaveTextContent('Before the phone rollout'));
		expect(
			within(list).getAllByText(/without the settings file, which the server could not read/)
		).toHaveLength(1);
	});

	test('says so when there is none, and offers no buttons without backup.run', async () => {
		session.isOwner = false;
		session.permissions = ['backup.view'];
		serve({ backups: EMPTY });
		render(BackupPage);
		expect(await screen.findByText('There are no backups yet.')).toBeInTheDocument();
		expect(screen.queryByRole('button', { name: 'Back up now' })).toBeNull();
		expect(screen.queryByRole('button', { name: 'Upload backup…' })).toBeNull();
		expect(screen.getByLabelText('Backups to keep')).toBeDisabled();
		expect(screen.queryByRole('region', { name: 'Unsaved changes' })).toBeNull();
	});

	test('a failed load of the backups says so with a retry button', async () => {
		serve({ backups: fail(500, 'internal') });
		render(BackupPage);
		expect(await screen.findByText('The backups could not be loaded.')).toBeInTheDocument();
		expect(screen.getAllByRole('button', { name: /Retry|Try again/ }).length).toBeGreaterThan(0);
	});

	test('a running backup shows what it does', async () => {
		serve({ status: ok({ ...backupStatus.data, running: { ...operation.data, step: 'upload' } }).body });
		render(BackupPage);
		expect(await screen.findByText('A backup is being made')).toBeInTheDocument();
		expect(screen.getByText('Copying to the targets')).toBeInTheDocument();
		expect(screen.getByRole('button', { name: 'Back up now' })).toBeDisabled();
	});

	test('lists each kind of data with its retention and where it is set', async () => {
		serve();
		render(BackupPage);
		const table = await screen.findByRole('table', { name: 'What the data takes' });
		const recordings = within(table).getByRole('row', { name: /Recordings/ });
		expect(recordings).toHaveTextContent('Days: 90');
		expect(within(recordings).getByRole('link', { name: 'Change' })).toHaveAttribute(
			'href',
			expect.stringContaining('/admin/settings/recording')
		);
		expect(within(table).getByRole('row', { name: /Database/ })).toHaveTextContent('No retention setting');
		expect(screen.getByText('/var/lib/neopbx/data')).toBeInTheDocument();
	});

	test('lists the advanced settings as rows with their source', async () => {
		serve();
		render(BackupPage);
		const list = await screen.findByRole('list', { name: 'Advanced settings' });
		const row = (await within(list).findByText('NEOPBX_DATA_DIR')).closest('li')!;
		expect(row).toHaveTextContent('Environment');
	});
});

describe('One Save bar for the whole section', () => {
	test('the update channel and the daily look save through the Save bar; the part has no Save of its own', async () => {
		serve();
		// The recorded server looks for releases by hand: the switch turns the daily look on
		server.reply('PUT /api/settings/updates', ok({ channel: 'prerelease', check_enabled: true }));
		render(BackupPage);
		const channel = await screen.findByLabelText('Channel');
		expect(screen.queryByRole('button', { name: 'Save' })).toBeNull();
		expect(screen.queryByRole('region', { name: 'Unsaved changes' })).toBeNull();

		await userEvent.selectOptions(channel, 'prerelease');
		await userEvent.click(screen.getByRole('checkbox', { name: 'Look for releases daily' }));
		expect(await bar()).toHaveTextContent('2 unsaved changes');
		await saveBar();
		await waitFor(() =>
			expect(server.posted('PUT /api/settings/updates')).toEqual([
				{ channel: 'prerelease', check_enabled: true }
			])
		);
		await waitFor(() => expect(screen.queryByRole('region', { name: 'Unsaved changes' })).toBeNull());
	});

	test('saves the whole schedule once something changed', async () => {
		serve();
		server.reply('PUT /api/backups/schedule', ok({ ...schedule.data, keep_count: 14 }));
		render(BackupPage);
		await fireEvent.input(await screen.findByLabelText('Backups to keep'), { target: { value: '14' } });
		await saveBar();
		await waitFor(() => expect(server.posted('PUT /api/backups/schedule')).toHaveLength(1));
		expect(server.posted('PUT /api/backups/schedule')[0]).toEqual({
			enabled: true,
			frequency: 'daily',
			time: '02:30',
			weekday: 1,
			keep_count: 14,
			keep_days: 30,
			leave_out: [],
			target_ids: ['1']
		});
	});

	test('puts the change on the schedule somebody else saved meanwhile, and saves it only when asked again', async () => {
		serve();
		// The copy on screen says on; meanwhile somebody moved it to 04:00
		const theirs = { ...schedule.data, revision: 'theirs', time: '04:00' };
		server.reply('GET /api/backups/schedule', ok(theirs));
		server.reply('GET /api/backup-targets', { body: targets });
		server.reply(
			'PUT /api/backups/schedule',
			fail(412, 'changed_meanwhile'),
			ok({ ...theirs, revision: 'both', keep_count: 14 })
		);
		render(BackupPage);
		await fireEvent.input(await screen.findByLabelText('Backups to keep'), { target: { value: '14' } });
		await saveBar();
		expect(await screen.findByText(/Someone else changed the schedule meanwhile/)).toBeInTheDocument();
		expect(screen.getByLabelText('Time')).toHaveValue('04:00');
		expect(screen.getByLabelText('Backups to keep')).toHaveValue(14);
		expect(server.posted('PUT /api/backups/schedule')).toHaveLength(1);
		await saveBar();
		await waitFor(() => expect(server.posted('PUT /api/backups/schedule')).toHaveLength(2));
		expect(server.posted('PUT /api/backups/schedule')[1]).toMatchObject({
			enabled: true,
			time: '04:00',
			keep_count: 14
		});
		await waitFor(() => expect(screen.queryByRole('region', { name: 'Unsaved changes' })).toBeNull());
	});

	test('refuses to keep nothing', async () => {
		serve();
		render(BackupPage);
		await fireEvent.input(await screen.findByLabelText('Backups to keep'), { target: { value: '0' } });
		await fireEvent.input(screen.getByLabelText('Days to keep'), { target: { value: '0' } });
		expect(screen.getByText(/Keep a number of backups or a number of days/)).toBeInTheDocument();
		await saveBar();
		expect(await screen.findByText(/Fix the marked settings first/)).toBeInTheDocument();
		expect(server.posted('PUT /api/backups/schedule')).toEqual([]);
	});

	test('refuses a full limit above the low one without asking the server, and saves good limits', async () => {
		serve();
		server.reply('PUT /api/settings/storage', ok({ low_free_percent: 20, full_free_percent: 5 }));
		server.reply('GET /api/system/storage', { body: storage });
		server.reply('GET /api/system/clock', { body: clock });
		render(BackupPage);
		const full = await screen.findByLabelText(/^Almost full below/);
		await fireEvent.input(full, { target: { value: '20' } });
		await saveBar();
		expect((await screen.findAllByText(/The second limit must be from 1 to 49/)).length).toBeGreaterThan(0);
		expect(server.posted('PUT /api/settings/storage')).toEqual([]);

		await fireEvent.input(full, { target: { value: '5' } });
		await fireEvent.input(screen.getByLabelText(/^Getting full below/), { target: { value: '20' } });
		await saveBar();
		await waitFor(() =>
			expect(server.posted('PUT /api/settings/storage')).toEqual([
				{ low_free_percent: 20, full_free_percent: 5 }
			])
		);
	});

	test('saves the topics and the extra addresses, one per line, each once', async () => {
		serve();
		server.reply('PUT /api/settings/alerts', { body: alerts });
		render(BackupPage);
		const box = await screen.findByLabelText('More addresses');
		expect(box).toHaveValue('it-alerts@fernhill.example');
		await userEvent.click(screen.getByRole('checkbox', { name: 'A trunk goes down' }));
		await fireEvent.input(box, {
			target: { value: 'it-alerts@fernhill.example\noncall@fernhill.example, IT-alerts@fernhill.example' }
		});
		await saveBar();
		await waitFor(() => expect(server.posted('PUT /api/settings/alerts')).toHaveLength(1));
		const body = server.posted('PUT /api/settings/alerts')[0]!;
		expect(body.addresses).toEqual(['it-alerts@fernhill.example', 'oncall@fernhill.example']);
		expect((body.topics as Record<string, boolean>).trunk_down).toBe(true);
	});

	test('refuses an alert line that is no address', async () => {
		serve();
		render(BackupPage);
		await fireEvent.input(await screen.findByLabelText('More addresses'), {
			target: { value: 'not an address' }
		});
		await saveBar();
		expect((await screen.findAllByText('Each line must be one mail address.')).length).toBeGreaterThan(0);
		expect(server.posted('PUT /api/settings/alerts')).toEqual([]);
	});

	test('says the server is active, and a system admin without backup.restore gets no save', async () => {
		session.isOwner = false;
		session.permissions = ['server.config'];
		server.reply('GET /api/system/updates', { body: updates });
		server.reply('GET /api/system/storage', { body: storage });
		server.reply('GET /api/system/clock', { body: clock });
		server.reply('GET /api/settings/alerts', { body: alerts });
		server.reply('GET /api/system/standby', { body: standby });
		server.reply('GET /api/system/parameters', { body: parameters });
		render(BackupPage);
		expect(await screen.findByText('This server is the active server.')).toBeInTheDocument();
		expect(screen.getByLabelText('Role')).toBeDisabled();
	});

	test('checks the address of the active server before it saves', async () => {
		serve();
		render(BackupPage);
		await userEvent.selectOptions(await screen.findByLabelText('Role'), 'standby');
		await fireEvent.input(screen.getByLabelText('Address of the active server'), {
			target: { value: 'pbx.fernhill.example' }
		});
		await saveBar();
		expect(
			(await screen.findAllByText('Enter an address that starts with https:// or http://.')).length
		).toBeGreaterThan(0);
		expect(server.posted('PUT /api/system/standby')).toEqual([]);
	});

	test('names the file that Sync now left out although the standby has a backup', async () => {
		const data = { ...standby.data, role: 'standby', running: true };
		const left = 'neopbx-20261229-020000-scheduled-0a1b2c.tar: the passphrase does not open the backup';
		server.reply('GET /api/system/standby', ok(data));
		serve();
		server.reply(
			'POST /api/system/standby/sync',
			ok({ ...data, state: { ...data.state, sync_error: left } })
		);
		render(BackupPage);
		await userEvent.click(await screen.findByRole('button', { name: 'Sync now' }));
		expect(await screen.findAllByText(left)).toHaveLength(2);
		expect(screen.queryByText(en.system.standby.synced)).toBeNull();
	});

	test('offers the two choices when another server has taken over', async () => {
		const other_active = {
			state: 'stepped_back',
			since: '2026-12-22T01:30:00.000Z',
			active_url: 'https://pbx.fernhill.example',
			target_id: '1'
		};
		server.reply('GET /api/system/standby', ok({ ...standby.data, other_active }));
		serve();
		server.reply('POST /api/system/standby/go-on', ok(standby.data));
		render(DialogHost);
		render(BackupPage);
		await userEvent.click(await screen.findByRole('button', { name: 'Make this one the standby' }));
		expect(screen.getByLabelText('Role')).toHaveValue('standby');
		expect(screen.getByLabelText('Address of the active server')).toHaveValue('https://pbx.fernhill.example');
		await userEvent.click(screen.getByRole('button', { name: 'Go on with this one' }));
		expect(await screen.findByText(/^This server signs its lines in\./)).toBeInTheDocument();
		await userEvent.click(screen.getAllByRole('button', { name: 'Go on with this one' }).at(-1)!);
		await waitFor(() => expect(server.posted('POST /api/system/standby/go-on')).toHaveLength(1));
		await waitFor(() => expect(screen.queryByText('Another server has taken over from this one')).toBeNull());
	});

	test('decides about the witness only when somebody does', async () => {
		const data = {
			...standby.data,
			role: 'standby',
			running: true,
			active_url: 'https://pbx.fernhill.example',
			target_id: '1',
			auto_take_over: true,
			witness: false,
			witness_decided: false
		};
		server.reply('GET /api/system/standby', ok(data));
		serve();
		server.reply('PUT /api/system/standby', ok(data));
		server.reply('PUT /api/system/standby', ok({ ...data, witness_decided: true }));
		render(BackupPage);
		await fireEvent.input(await screen.findByLabelText('Hook script'), {
			target: { value: '/usr/local/bin/move' }
		});
		await saveBar();
		await waitFor(() => expect(server.posted('PUT /api/system/standby')).toHaveLength(1));
		expect(server.posted('PUT /api/system/standby')[0]).not.toHaveProperty('witness');
		await userEvent.click(await screen.findByRole('button', { name: 'Leave off' }));
		await waitFor(() => expect(server.posted('PUT /api/system/standby')).toHaveLength(2));
		expect(server.posted('PUT /api/system/standby')[1]).toEqual({ witness: false });
		await waitFor(() => expect(screen.queryByRole('button', { name: 'Leave off' })).toBeNull());
	});

	test('reads the state again after a sync that failed, which says why in full', async () => {
		const data = { ...standby.data, role: 'standby', running: true };
		const why = "the target has no backup of the active server; it left out 3 with this server's own id";
		server.reply('GET /api/system/standby', ok(data));
		server.reply('GET /api/system/standby', ok({ ...data, state: { ...data.state, sync_error: why } }));
		serve();
		server.reply('POST /api/system/standby/sync', fail(409, 'standby_none_found'));
		render(BackupPage);
		await userEvent.click(await screen.findByRole('button', { name: 'Sync now' }));
		expect(await screen.findByText(why)).toBeInTheDocument();
		expect(screen.getByText(/server says standby_none_found/)).toBeInTheDocument();
	});
});

describe('Help only where the reader needs it', () => {
	test('the schedule switch and the update channel have no line that repeats their name', async () => {
		serve();
		render(BackupPage);
		const schedule = (await screen.findByLabelText('Make backups by schedule')).closest('.setting-row')!;
		expect(schedule.querySelector('.setting-help')).toBeNull();
		const channel = screen.getByLabelText('Channel').closest('.setting-row')!;
		expect(channel.querySelector('.setting-help')).toBeNull();
		// A hint that says a consequence stays
		const daily = screen.getByRole('checkbox', { name: 'Look for releases daily' }).closest('.setting-row')!;
		expect(daily).toHaveTextContent('A new version goes to the event log and the notifications.');
	});
});
