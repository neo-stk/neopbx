// @vitest-environment node
import fs from 'node:fs';
import path from 'node:path';
import * as v from 'valibot';
import { beforeAll, describe, expect, test } from 'vitest';
import enStrings from '../../../../neopbx-server/console/static/files/lang/en.json';
import { wrapped } from '../../../src/lib/api/client.ts';
import {
	ATTENTION_KINDS,
	ConsoleHome,
	type HomeActivityItem,
	type HomeAttentionItem,
	type HomeSetupStep
} from '../../../src/lib/api/home.ts';
import {
	activityHeadline,
	activityLine,
	attentionCopy,
	nextSetupStepKey,
	changesHomeAttention,
	reloadsHome,
	setupStepCopy,
	visibleFigureCount
} from '../../../src/lib/home/home.ts';
import { formatDateTime } from '#lib/i18n/format.ts';
import { i18n } from '#lib/i18n/i18n.svelte.ts';
import healthyFixture from '../../fixtures/home/healthy.json';
import runningFixture from '../../fixtures/home/running.json';
import setupFixture from '../../fixtures/home/setup.json';

beforeAll(() => {
	i18n.strings = enStrings as unknown as Record<string, string>;
	i18n.lang = 'en';
});

describe('Admin Home API schema and fixtures', () => {
	test.each([
		['running', runningFixture],
		['setup', setupFixture],
		['healthy', healthyFixture]
	])('%s fixture validates against ConsoleHome schema', (_name, raw) => {
		const parsed = v.parse(wrapped(ConsoleHome), raw);
		expect(parsed.company).toBe('Fernhill IT');
	});

	test('ConsoleHome schema matches openapi.json member-for-member', () => {
		const spec = JSON.parse(
			fs.readFileSync(path.resolve(__dirname, '../../../../neopbx-server/openapi/openapi.json'), 'utf8')
		) as { components: { schemas: Record<string, { properties?: Record<string, unknown> }> } };
		const apiHome = spec.components.schemas.ConsoleHome?.properties ?? {};
		expect(Object.keys(apiHome).sort()).toEqual(
			['attention', 'company', 'figures', 'mode', 'recent_activity', 'server_name', 'setup'].sort()
		);
		const apiItem = spec.components.schemas.HomeAttentionItem?.properties as {
			kind?: { enum?: string[] };
		};
		expect(apiItem.kind?.enum).toEqual([...ATTENTION_KINDS]);
	});
});

describe('attentionCopy describes each condition', () => {
	const cases: { item: HomeAttentionItem; title: string; detail: string; action: string }[] = [
		{
			// A maker's authority that ends in the coming year (#3012)
			item: {
				kind: 'phone_maker_authority_ending',
				severity: 'warning',
				count: 2,
				href: '/admin/settings/backup#system-updates',
				details: { maker: 'Algo', ends: '2028-12-14T20:21:11.000Z', ended: 'false', required: 'false' }
			},
			title: 'NeoPBX can check Algo device certificates only until December 14, 2028',
			detail: 'Otherwise these phones count as phones without a device certificate from then on.',
			action: 'Open updates'
		},
		{
			item: {
				kind: 'phone_maker_authority_ending',
				severity: 'warning',
				count: 2,
				href: '/admin/settings/backup#system-updates',
				details: { maker: 'Algo', ends: '2028-12-14T20:21:11.000Z', ended: 'true', required: 'true' }
			},
			title: 'NeoPBX can no longer check Algo device certificates',
			detail:
				'Until then these phones count as phones without a device certificate. Without one they get no settings',
			action: 'Open updates'
		},
		{
			// Phones with a certificate of an authority this version has a newer one of (#3155)
			item: {
				kind: 'phone_maker_authority_ending',
				severity: 'warning',
				count: 2,
				href: '/admin/devices/phones',
				details: {
					maker: 'Algo',
					ends: '2028-12-14T20:21:11.000Z',
					ended: 'false',
					required: 'false',
					newer: 'true',
					names: '201 Gate, 202 Yard'
				}
			},
			title: '2 Algo phones have device certificates that count only until December 14, 2028',
			detail: 'they count as phones without a device certificate: 201 Gate, 202 Yard',
			action: 'Open the phones'
		},
		{
			// Asks for its URL while its window is closed
			item: {
				kind: 'phone_identity_changed',
				severity: 'warning',
				count: 1,
				href: '/admin/devices/phones/7',
				details: { name: '201 Gate', names: '201 Gate', window: 'true' }
			},
			title: '201 Gate: the desk phone gets no new settings',
			detail: 'Open the window of each to let it in: 201 Gate',
			action: 'Open the phone'
		},
		{
			item: {
				kind: 'phone_certificate_ended',
				severity: 'warning',
				count: 1,
				href: '/admin/devices/phones/7',
				details: { name: '201 Gate', names: '201 Gate', required: 'false' }
			},
			title: '1 desk phone gets no settings since its certificate expired',
			detail: 'Open the window of each to let it in: 201 Gate',
			action: 'Open the phone'
		},
		{
			item: {
				kind: 'phone_certificate_ended',
				severity: 'warning',
				count: 2,
				href: '/admin/devices/phones',
				details: { names: '201 Gate, 202 Yard', required: 'true' }
			},
			title: '2 desk phones get no settings since their certificates expired',
			detail: 'Device certificates is set to Require. Choose another setting',
			action: 'Open the phones'
		},
		{
			item: {
				kind: 'call_flow_messages_lost',
				severity: 'warning',
				count: 2,
				href: '/admin/settings/logs?log=events&search=recording.message',
				details: {}
			},
			title: '2 messages from callers were lost',
			detail: 'The event log says why.',
			action: 'Open the event log'
		},
		{
			item: {
				kind: 'phone_login_pending',
				severity: 'warning',
				count: 2,
				href: '/admin/settings/network#phone-engine',
				details: {}
			},
			title: 'Login change waiting for the phone system',
			detail: 'automatically',
			action: 'Open phone engine'
		},
		{
			item: {
				kind: 'phone_engine_down',
				severity: 'critical',
				count: 1,
				href: '/admin/settings/network#phone-engine',
				details: {}
			},
			title: 'Phone engine is not connected',
			detail: 'Asterisk',
			action: 'Open phone engine'
		},
		{
			item: {
				kind: 'phone_engine_off',
				severity: 'warning',
				count: 1,
				href: '/admin/settings/network#phone-engine',
				details: {}
			},
			title: 'Phone engine is switched off',
			detail: 'without Asterisk',
			action: 'Open phone engine'
		},
		{
			item: {
				kind: 'lines_down',
				severity: 'critical',
				count: 1,
				href: '/admin/lines/providers/1',
				details: { name: 'Main line', names: 'Main line' }
			},
			title: 'Main line is down',
			detail: 'Main line is not registered.',
			action: 'Open lines'
		},
		{
			item: {
				kind: 'lines_down',
				severity: 'critical',
				count: 2,
				href: '/admin/lines',
				details: { names: 'Main line, Backup line' }
			},
			title: '2 lines are down',
			detail: 'Main line, Backup line are not registered.',
			action: 'Open lines'
		},
		{
			// A line on its second server (#213)
			item: {
				kind: 'lines_on_second_server',
				severity: 'warning',
				count: 1,
				href: '/admin/lines/providers/1',
				details: { name: 'Main line', names: 'Main line' }
			},
			title: 'Main line runs on its second server',
			detail: 'The first server stopped taking the sign-in. The line moves back once it takes it again.',
			action: 'Open lines'
		},
		{
			item: {
				kind: 'lines_on_second_server',
				severity: 'warning',
				count: 2,
				href: '/admin/lines',
				details: { names: 'Main line, Backup line' }
			},
			title: '2 lines run on their second server',
			detail: 'The first server stopped taking the sign-in. The line moves back once it takes it again.',
			action: 'Open lines'
		},
		{
			// One line with why, in the words of its page
			item: {
				kind: 'lines_down',
				severity: 'critical',
				count: 1,
				href: '/admin/lines/providers/1',
				details: { name: 'Main line', names: 'Main line', reason: 'rejected' }
			},
			title: 'Main line is down',
			detail: 'The provider refused the sign-in.',
			action: 'Open lines'
		},
		{
			// Since when the log says the state began
			item: {
				kind: 'lines_down',
				severity: 'critical',
				count: 1,
				href: '/admin/lines/providers/1',
				details: {
					name: 'Main line',
					names: 'Main line',
					reason: 'rejected',
					since: '2026-12-08T06:02:00.000Z'
				}
			},
			title: 'Main line is down',
			detail: 'The provider refused the sign-in. Down since ',
			action: 'Open lines'
		},
		{
			// A state the server found at its start, which the log does not date
			item: {
				kind: 'lines_down',
				severity: 'critical',
				count: 1,
				href: '/admin/lines/providers/1',
				details: {
					name: 'Main line',
					names: 'Main line',
					reason: 'rejected',
					since: '2026-12-08T06:02:00.000Z',
					since_at_least: 'true'
				}
			},
			title: 'Main line is down',
			detail: 'The provider refused the sign-in. Down since at least ',
			action: 'Open lines'
		},
		{
			item: {
				kind: 'emergency',
				severity: 'critical',
				count: 1,
				href: '/admin/lines/emergency',
				details: { gap: 'none' }
			},
			title: 'Emergency calls cannot go out',
			detail: 'No line is on. An emergency call from this system goes nowhere.',
			action: 'Open emergency calls'
		},
		{
			item: {
				kind: 'emergency',
				severity: 'warning',
				count: 1,
				href: '/admin/lines/emergency',
				details: { gap: 'no_trunk_set' }
			},
			title: 'No line is chosen for emergency calls',
			detail: 'Emergency calls take whichever line is on.',
			action: 'Open emergency calls'
		},
		{
			item: {
				kind: 'emergency',
				severity: 'warning',
				count: 1,
				href: '/admin/lines/emergency',
				details: { gap: 'trunk_off' }
			},
			title: 'The line for emergency calls is off',
			detail: 'Emergency calls take the other lines that are on.',
			action: 'Open emergency calls'
		},
		{
			item: {
				kind: 'emergency',
				severity: 'warning',
				count: 1,
				href: '/admin/lines/emergency',
				details: { gap: 'department_trunk_off', department: 'Sales' }
			},
			title: 'The emergency line of Sales is off',
			detail: 'Their emergency calls take the other lines that are on.',
			action: 'Open emergency calls'
		},
		{
			item: {
				kind: 'emergency',
				severity: 'warning',
				count: 2,
				href: '/admin/lines/emergency',
				details: { gap: 'department_trunk_off', department: 'Sales' }
			},
			title: 'The emergency lines of 2 departments are off',
			detail: 'Their emergency calls take the other lines that are on.',
			action: 'Open emergency calls'
		},
		{
			item: {
				kind: 'people_unreachable',
				severity: 'warning',
				count: 2,
				href: '/admin/people',
				details: { no_device: '1', offline: '1' }
			},
			title: '2 people cannot be reached',
			detail: '1 without a device, 1 offline.',
			action: 'Review in People'
		},
		{
			item: {
				kind: 'people_unreachable',
				severity: 'warning',
				count: 1,
				href: '/admin/people',
				details: { no_device: '1', offline: '0', no_device_names: 'Tomasz (400)' }
			},
			title: '1 person cannot be reached',
			detail: 'No device assigned: Tomasz (400).',
			action: 'Review in People'
		},
		{
			item: {
				kind: 'voicemail_full',
				severity: 'critical',
				count: 1,
				href: '/admin/incoming-calls/voicemail',
				details: { full: '1', nearly_full: '0', names: 'Reception (100)' }
			},
			title: '1 voicemail box is full',
			detail: 'Check Reception (100) and remove old messages.',
			action: 'Open voicemail'
		},
		{
			item: {
				kind: 'voicemail_full',
				severity: 'warning',
				count: 2,
				href: '/admin/incoming-calls/voicemail',
				details: { full: '0', nearly_full: '2', names: 'Sales (200), Support (300)' }
			},
			title: '2 voicemail boxes are nearly full',
			detail: 'Check Sales (200), Support (300) and remove old messages.',
			action: 'Open voicemail'
		},
		{
			item: {
				kind: 'fax_printer_stopped',
				severity: 'warning',
				count: 3,
				href: '/admin/settings/mail#fax-printers',
				details: { printer: 'Office', reason: 'no_paper', printers: '1' }
			},
			title: '3 faxes wait for their printer',
			detail: 'Office: The printer is out of paper.',
			action: 'Open fax settings'
		},
		{
			item: {
				kind: 'fax_printer_stopped',
				severity: 'warning',
				count: 1,
				href: '/supervisor/calls/faxes?fax=17',
				details: { printer: 'Office', reason: 'computer_gone', printers: '1' }
			},
			title: '1 fax waits for its printer',
			detail: 'Office: The computer with this printer has been off for more than a day.',
			action: 'Print on another printer'
		},
		{
			item: {
				kind: 'fax_printer_left',
				severity: 'warning',
				count: 2,
				href: '/supervisor/calls/faxes?tab=boxes&edit=3',
				details: { printer: 'Office', computer: 'Front desk' }
			},
			title: 'Office prints no more faxes',
			detail: 'The account signed in on Front desk was deleted. Choose another printer for its fax boxes.',
			action: 'Choose another printer'
		},
		{
			item: {
				kind: 'fax_archive_failed',
				severity: 'warning',
				count: 2,
				href: '/admin/settings/mail#fax-archive',
				details: { error: 'the target is switched off' }
			},
			title: 'Faxes are not being archived',
			detail: 'the target is switched off',
			action: 'Open fax settings'
		},
		{
			item: {
				kind: 'recording_archive_failed',
				severity: 'warning',
				count: 3,
				href: '/admin/settings/recording',
				details: { error: 'S3 answered 403 AccessDenied' }
			},
			title: 'Recordings are not being archived',
			detail: 'S3 answered 403 AccessDenied',
			action: 'Open recording settings'
		},
		{
			item: {
				kind: 'recordings_not_archived',
				severity: 'warning',
				count: 3,
				href: '/admin/settings/backup',
				details: {
					oldest_at: new Date(Date.now() - 80.5 * 86_400_000).toISOString(),
					error: 'No space left on device'
				}
			},
			title: '3 recordings could not be archived',
			detail: 'The oldest is 80 days old. The server tries again every hour. No space left on device',
			action: 'Open backups'
		},
		{
			item: {
				kind: 'files_without_entry',
				severity: 'warning',
				count: 12,
				href: '/admin/settings/backup#found-files',
				details: { kept_until: '2027-01-22T09:00:00.000Z' }
			},
			title: '12 files have no entry since the restore',
			detail:
				'The restored database does not know them. The server deletes none by itself before Jan 22, 2027.',
			action: 'Open backups'
		},
		{
			item: {
				kind: 'recordings_not_deleted',
				severity: 'warning',
				count: 2,
				href: '/phone/recordings?state=not_deleted',
				details: { error: 'permission denied' }
			},
			title: '2 recordings could not be deleted',
			detail: 'The server tries again every hour. permission denied',
			action: 'Open recordings'
		},
		{
			item: {
				kind: 'backup_target_away',
				severity: 'critical',
				count: 1,
				href: '/admin/settings/backup',
				details: { targets: 'NAS', files: '/mnt/nas/recordings/.neopbx-files' }
			},
			title: 'A backup target is away',
			detail:
				'The folder of NAS does not hold the copies the server expects. No copy is made or removed there until its drive is back. If the place is meant to start empty, create the empty file /mnt/nas/recordings/.neopbx-files.',
			action: 'Open backups'
		},
		{
			item: {
				kind: 'backup_target_away',
				severity: 'critical',
				count: 1,
				href: '/admin/settings/backup',
				details: { targets: 'NAS', backups: 'true', files: '/mnt/nas/.neopbx-files' }
			},
			title: 'A backup target is away',
			detail:
				'The folder of NAS does not hold the copies the server expects. No copy is made or removed there until its drive is back. The server keeps its own scheduled backups until then. If the place is meant to start empty, create the empty file /mnt/nas/.neopbx-files.',
			action: 'Open backups'
		},
		{
			item: {
				kind: 'backup_target_moved',
				severity: 'critical',
				count: 1,
				href: '/admin/settings/backup',
				details: {
					target: 'NAS',
					was: '/mnt/old',
					place: '/mnt/new',
					files: '/mnt/new/recordings/.neopbx-files'
				}
			},
			title: 'NAS points to a place without its copies',
			detail:
				'The earlier copies are in /mnt/old, not in /mnt/new. No copy is made or removed until you move them there or point the target back. If the place is meant to start empty, create the empty file /mnt/new/recordings/.neopbx-files.',
			action: 'Open backups'
		},
		{
			item: {
				kind: 'standby_sync_failed',
				severity: 'warning',
				count: 1,
				href: '/admin/settings/backup#system-standby',
				details: { error: 'the file is too large', backup_created_at: '2026-12-22T01:30:00.000Z' }
			},
			title: "The standby server cannot get the active server's backup",
			detail: 'The newest checked backup is from December 22, 2026. the file is too large',
			action: 'Open standby settings'
		},
		{
			item: {
				kind: 'standby_takeover_unfinished',
				severity: 'critical',
				count: 1,
				href: '/admin/settings/backup#system-standby',
				details: { since: '2026-12-22T01:30:00.000Z', error: 'the disk is full' }
			},
			title: 'The takeover is not finished',
			detail: `The hook script moved the address to this server on ${formatDateTime('2026-12-22T01:30:00.000Z')}. This server goes on by itself until it has taken over, so the old server must not run beside it. If you moved the address back, turn off "Take over by itself". the disk is full`,
			action: 'Open standby settings'
		},
		{
			item: {
				kind: 'standby_other_active',
				severity: 'critical',
				count: 1,
				href: '/admin/settings/backup#system-standby',
				details: { state: 'both_active', since: '2026-12-22T01:30:00.000Z' }
			},
			title: 'Two servers are active',
			detail: `Another server took over on ${formatDateTime('2026-12-22T01:30:00.000Z')}, and the lines of this one are signed in too. Say which one goes on.`,
			action: 'Open standby settings'
		},
		{
			item: {
				kind: 'standby_witness',
				severity: 'warning',
				count: 1,
				href: '/admin/settings/backup#system-standby',
				details: { reason: 'suggest' }
			},
			title: 'A broken network can make both servers active',
			detail:
				'This standby server takes over by itself without looking for signs of life of the active server. Turn on “Look for signs of life first”, or leave it off there if the backup target stands beside the active server.',
			action: 'Open standby settings'
		},
		{
			item: {
				kind: 'standby_witness',
				severity: 'critical',
				count: 1,
				href: '/admin/settings/backup#system-standby',
				details: { reason: 'away', error: 'connection refused' }
			},
			title: 'The standby server cannot tell whether the active server is gone',
			detail:
				'It does not answer, and its signs of life cannot be read, so this server does not take over by itself. If the active server is gone, take over by hand. connection refused',
			action: 'Open standby settings'
		},
		{
			item: {
				kind: 'malware_check_failing',
				severity: 'warning',
				count: 1,
				href: '/admin/messaging',
				details: { since: '2026-12-22T01:30:00.000Z', error: 'connection refused' }
			},
			title: 'Chat files cannot be checked for malware',
			detail: `Every file sent in a chat has been refused since ${formatDateTime('2026-12-22T01:30:00.000Z')}. connection refused`,
			action: 'Open Chat settings'
		},
		{
			item: {
				kind: 'voicemail_wrong_pins',
				severity: 'warning',
				count: 1,
				href: '/admin/incoming-calls/voicemail',
				details: { names: 'Sales (200)' }
			},
			title: 'Wrong voicemail PINs, again and again',
			detail: 'Locked for now: Sales (200). If nobody of yours mistyped, set a longer PIN.',
			action: 'Open voicemail'
		},
		{
			item: {
				kind: 'backup_failed',
				severity: 'critical',
				count: 1,
				href: '/admin/settings/backup',
				details: { target: 'backup.example.com', error: 'S3 answered 403 AccessDenied' }
			},
			title: 'Last backup failed',
			detail: 'Could not finish uploading to backup.example.com. S3 answered 403 AccessDenied',
			action: 'Open backups'
		},
		{
			item: {
				kind: 'backup_overdue',
				severity: 'warning',
				count: 1,
				href: '/admin/settings/backup',
				details: { frequency: 'daily' }
			},
			title: 'Scheduled backup is overdue',
			detail: 'No backup has completed on schedule.',
			action: 'Open backups'
		},
		{
			item: {
				kind: 'disk_full',
				severity: 'critical',
				count: 1,
				href: '/admin/settings/backup#system-storage',
				details: { free_percent: '2', free_bytes: '2000000000', total_bytes: '100000000000' }
			},
			title: 'Disk space is full',
			detail: '2 GB free of 100 GB (2%).',
			action: 'Open system'
		},
		{
			item: {
				kind: 'disk_low',
				severity: 'warning',
				count: 1,
				href: '/admin/settings/backup#system-storage',
				details: { free_percent: '11' }
			},
			title: 'Disk space is running low',
			detail: '11% free.',
			action: 'Open system'
		},
		{
			item: {
				kind: 'sip_requests_limited',
				severity: 'warning',
				count: 1,
				href: '/admin/settings/security#security-events',
				details: { address: '203.0.113.9', phone: 'Desk phone', extension: '201' }
			},
			title: 'Desk phone (201) sends too many SIP requests',
			detail: 'What is over the limit is left out. Emergency calls go through.',
			action: 'Open security events'
		},
		{
			item: {
				kind: 'sip_requests_limited',
				severity: 'warning',
				count: 1,
				href: '/admin/settings/security#security-events',
				details: { address: '203.0.113.9' }
			},
			title: '203.0.113.9 sends too many SIP requests',
			detail: 'What is over the limit is left out. Emergency calls go through.',
			action: 'Open security events'
		},
		{
			item: {
				kind: 'address_blocked',
				severity: 'warning',
				count: 2,
				href: '/admin/settings/security/protection',
				details: { address: '203.0.113.0/24', names: '201 Ada Lang, Harbour office', entry: '4' }
			},
			title: "201 Ada Lang, Harbour office can't connect: 203.0.113.0/24 is blocked",
			detail: 'Unblocking removes the entry from the address list.',
			action: 'Unblock'
		},
		{
			item: {
				kind: 'address_blocked',
				severity: 'warning',
				count: 1,
				href: '/admin/settings/security/protection',
				details: { address: '203.0.113.9', names: '201 Ada Lang' }
			},
			title: "201 Ada Lang can't connect: 203.0.113.9 is blocked",
			detail: 'The address is on a feed. Unblocking adds it to the allowed ones.',
			action: 'Unblock'
		},
		{
			item: {
				kind: 'clock_wrong',
				severity: 'warning',
				count: 1,
				href: '/admin/settings/backup#system-clock',
				details: { seconds: '312.4' }
			},
			title: "The server's clock is wrong",
			detail: 'It is 312.4 seconds off. Calls, certificates and sign-in codes need the right time.',
			action: 'Open system'
		},
		{
			item: {
				kind: 'recording_storage_full',
				severity: 'critical',
				count: 1,
				href: '/admin/settings/recording',
				details: { reason: 'disk' }
			},
			title: 'New calls are not recorded',
			detail: 'The disk has too little free space.',
			action: 'Open recording settings'
		},
		{
			item: {
				kind: 'directory_certificate_expiring',
				severity: 'critical',
				count: 1,
				href: '/admin/settings/security#ldap-enabled',
				details: { host: 'dc.fernhill.example', days: '0', ended: 'true' }
			},
			title: "The directory's certificate authority has ended",
			detail: 'Save the new one for dc.fernhill.example, or nobody can sign in with a directory account.',
			action: 'Open the directory settings'
		},
		{
			item: {
				kind: 'certificate_expired',
				severity: 'critical',
				count: 1,
				href: '/admin/settings/network#certificate-in-use',
				details: { host: 'pbx.example.com' }
			},
			title: 'TLS certificate has expired',
			detail: 'The certificate for pbx.example.com has expired.',
			action: 'Open certificates'
		},
		{
			item: {
				kind: 'certificate_expiring',
				severity: 'warning',
				count: 1,
				href: '/admin/settings/network#certificate-in-use',
				details: { days: '9', host: 'pbx.example.com' }
			},
			title: 'TLS certificate expires in 9 days',
			detail: 'pbx.example.com',
			action: 'Open certificates'
		},
		{
			item: {
				kind: 'phone_config_not_loaded',
				severity: 'critical',
				count: 1,
				href: '/admin/settings/network#phone-engine',
				details: {}
			},
			title: 'The phone system could not load its new dialling rules',
			detail:
				'Calls keep running on the dialling rules from before, and the server tries again on its own. If this stays, open the phone engine, read the last error and restart Asterisk there.',
			action: 'Open phone engine'
		},
		{
			item: {
				kind: 'number_emergency',
				severity: 'warning',
				count: 2,
				href: '/admin/lines/emergency',
				details: { number: '9112', emergency: '112', numbers: '9112, 9110' }
			},
			title: '2 internal numbers call the emergency services',
			detail: 'Dialling 9112, 9110 calls the emergency services.',
			action: 'Open emergency calls'
		},
		{
			item: {
				kind: 'dial_code_emergency',
				severity: 'warning',
				count: 2,
				href: '/admin/lines/dial-codes',
				details: { code: '*31#5', feature: 'status.away', codes: '*31#5, #5' }
			},
			title: '2 dial codes call the emergency services',
			detail: 'Dialling *31#5, #5 calls the emergency services instead of their features.',
			action: 'Open dial codes'
		},
		{
			item: {
				kind: 'dial_code_emergency',
				severity: 'warning',
				count: 1,
				href: '/admin/lines/dial-codes',
				details: { code: '*31#5', feature: 'status.away', codes: '*31#5' }
			},
			title: 'A dial code calls the emergency services',
			detail: 'Dialling *31#5 calls the emergency services instead of its feature.',
			action: 'Open dial codes'
		},
		{
			item: {
				kind: 'emergency_line_caller_id',
				severity: 'warning',
				count: 1,
				href: '/admin/lines/providers/4',
				details: { line: 'Branch line', department: 'Sales' }
			},
			title: 'The emergency line Branch line cannot send the emergency caller ID',
			detail:
				"Emergency calls of Sales over it show the line's own number. Choose another emergency line for Sales, or set this line to send the caller ID.",
			action: 'Open the line'
		},
		{
			item: {
				kind: 'emergency_line_caller_id',
				severity: 'warning',
				count: 1,
				href: '/admin/lines/providers/4',
				details: { line: 'Branch line', department: '' }
			},
			title: 'The emergency line Branch line cannot send the emergency caller ID',
			detail:
				"Emergency calls over it show the line's own number. Choose another emergency line, or set this line to send the caller ID.",
			action: 'Open the line'
		},
		{
			item: {
				kind: 'site_emergency_line',
				severity: 'critical',
				count: 1,
				href: '/admin/lines/emergency',
				details: {
					site: 'Vienna office',
					line_state: 'off',
					line: 'A1 Telekom Austria',
					numbers: '122, 133, 144'
				}
			},
			title: 'Emergency calls from Vienna office may not reach anyone',
			detail:
				'Its emergency line A1 Telekom Austria is off. Until it is on, dialling 122, 133, and 144 reaches nobody.',
			action: 'Open emergency calls'
		},
		{
			item: {
				kind: 'site_own_line',
				severity: 'warning',
				count: 1,
				href: '/admin/lines/sites/3',
				details: { site: 'Potsdam warehouse', line_state: 'refused' }
			},
			title: 'The emergency line of Potsdam warehouse does not work',
			detail:
				'The device refuses the user name or password. If the site loses the connection to the server, emergency calls may not go out.',
			action: 'Open'
		},
		{
			item: {
				kind: 'rtp_blocked_port',
				severity: 'warning',
				count: 1,
				href: '/admin/settings/network#rtp-group',
				details: { start: '10000', end: '12000' }
			},
			title: 'Some browser calls have no sound',
			detail: 'The audio ports 10000 to 12000 include port 10080, which browsers never send to.',
			action: 'Change the audio ports'
		},
		{
			item: {
				kind: 'line_addresses_cut',
				severity: 'warning',
				count: 2,
				href: '/admin/lines',
				details: { names: 'Main line, Backup line' }
			},
			title: "Calls use only some of the providers' addresses",
			detail:
				'The host names of these lines lead to more addresses than the phone system takes, so calls go out to only some of them: Main line, Backup line. Enter a host name with fewer addresses, or the address itself.',
			action: 'Open lines'
		},
		{
			item: {
				kind: 'bridge_without_limit',
				severity: 'warning',
				count: 1,
				href: '/admin/lines/sites',
				details: { names: 'Hamburg office' }
			},
			title: 'Outside calls over a bridge have no daily limit',
			detail:
				"The other side may call out over this server's lines: Hamburg office. Set the minutes per day.",
			action: 'Open bridges'
		},
		{
			item: {
				kind: 'plain_http_open',
				severity: 'warning',
				count: 1,
				href: '/admin/settings/network#certificate-in-use',
				details: { port: '3376' }
			},
			title: 'The console also answers without TLS',
			detail:
				'With HTTPS on, port 3376 still answers plain HTTP on the network, so a sign-in there is not encrypted. NEOPBX_PLAIN_HOST=127.0.0.1 in the settings file keeps it on this machine.',
			action: 'Open HTTPS settings'
		},
		{
			item: {
				kind: 'devices_without_tls',
				severity: 'warning',
				count: 2,
				href: '/admin/settings/network#certificate-in-use',
				details: { cause: 'off' }
			},
			title: '2 devices set to TLS run without TLS',
			detail:
				'SIP over TLS is off or the server has no certificate for it, so these phones run without TLS. A device that requires TLS or encrypted audio takes emergency calls only.',
			action: 'Open certificates'
		},
		{
			item: {
				kind: 'devices_without_tls',
				severity: 'warning',
				count: 1,
				href: '/admin/settings/network#phone-engine',
				details: { cause: 'restart' }
			},
			title: '1 device set to TLS runs without TLS',
			detail:
				'Asterisk has not started SIP over TLS yet. Until it does, these phones run without TLS, and a device that requires TLS or encrypted audio takes emergency calls only.',
			action: 'Open phone engine'
		},
		{
			item: {
				kind: 'handsets_differ',
				severity: 'warning',
				count: 1,
				href: '/admin/devices/phones/7',
				details: { names: '202 Klara Hoffmann' }
			},
			title: 'DECT handsets are set up differently from their base',
			detail:
				"A base uses one transport and one encryption setting for all its handsets. The devices of 202 Klara Hoffmann are set to something else, so calls may not reach them. Give them the settings of the base's own device.",
			action: 'Open the base'
		},
		{
			item: {
				kind: 'rtp_too_small',
				severity: 'warning',
				count: 1,
				href: '/admin/settings/network#rtp-group',
				details: { calls: '5', limits: '30' }
			},
			title: 'The audio ports are too few for the call limits',
			detail: "The audio ports carry 5 calls at once; the trunks' and bridges' call limits add up to 30.",
			action: 'Change the audio ports'
		},
		{
			item: {
				kind: 'music_unreadable',
				severity: 'warning',
				count: 1,
				href: '/admin/incoming-calls/announcements',
				details: { path: 'sounds/music-default-2/music' }
			},
			title: 'Callers on hold hear no music',
			detail:
				'Asterisk cannot read sounds/music-default-2/music in the media folder, so callers on hold and in queues hear nothing. The server puts its own files right when it starts; give anything else in the media folder the server as owner.',
			action: 'Open music on hold'
		},
		{
			item: {
				kind: 'sound_packs_missing',
				severity: 'warning',
				count: 1,
				href: '/admin/incoming-calls/announcements',
				details: { packs: 'en-cori-96b26e75257f' }
			},
			title: 'Prompts or music are missing in calls',
			detail:
				'The server could not install these sound packs: en-cori-96b26e75257f. It tries again each time it starts, and its log says why.',
			action: 'Open announcements'
		},
		{
			item: {
				kind: 'recordings_without_call',
				severity: 'warning',
				count: 2,
				href: '/supervisor/calls/recordings',
				details: {}
			},
			title: 'Call recordings were found without their call',
			detail:
				'The server stopped before it could save who talked. Listen to them and delete what you do not need.',
			action: 'Open recordings'
		},
		{
			item: {
				kind: 'call_settings_old',
				severity: 'warning',
				count: 1,
				href: '',
				details: { since: '2026-12-05T09:30:00.000Z', reason: 'timeout' }
			},
			title: `Calls run on older settings since ${formatDateTime('2026-12-05T09:30:00.000Z')}`,
			detail:
				'The database does not answer in time. What was changed since then does not hold for calls yet. The server tries again on its own.',
			action: ''
		},
		{
			item: {
				kind: 'recordings_behind',
				severity: 'warning',
				count: 1,
				href: '/admin/incoming-calls/announcements',
				details: {}
			},
			title: 'A change of the recordings does not play yet',
			detail:
				'The server could not read the recordings of prompts and announcements. It tries again each time this page opens.',
			action: 'Open announcements'
		},
		{
			item: {
				kind: 'files_away',
				severity: 'critical',
				count: 1,
				href: '/admin/settings/backup#system-storage',
				details: { folder: 'recordings', file: '.neopbx-files' }
			},
			title: 'The files of call recordings are missing',
			detail:
				'The folder recordings in the media folder does not hold the files the server expects. Check whether its drive is mounted. Until the files are back, nothing in it is deleted for its age. If the files are lost for good, create an empty file named .neopbx-files in that folder.',
			action: 'Open system'
		},
		{
			item: {
				kind: 'files_away',
				severity: 'critical',
				count: 1,
				href: '/admin/settings/backup#system-storage',
				details: { folder: 'fax', file: '.neopbx-files' }
			},
			title: 'The documents of faxes are missing',
			detail:
				'The folder fax in the media folder does not hold the files the server expects. Check whether its drive is mounted. Until the files are back, nothing in it is deleted for its age. If the files are lost for good, create an empty file named .neopbx-files in that folder.',
			action: 'Open system'
		},
		{
			item: {
				kind: 'files_away',
				severity: 'critical',
				count: 1,
				href: '/admin/settings/backup#system-storage',
				details: { folder: '/srv/meetings', area: 'meetings', file: '.neopbx-files' }
			},
			title: 'The files of meeting recordings are missing',
			detail:
				'The folder /srv/meetings does not hold the files the server expects. Check whether its drive is mounted. Until the files are back, nothing in it is deleted for its age. If the files are lost for good, create an empty file named .neopbx-files in that folder.',
			action: 'Open system'
		},
		{
			item: {
				kind: 'recordings_waiting',
				severity: 'warning',
				count: 2,
				href: '/admin/settings/backup#system-storage',
				details: {}
			},
			title: '2 recordings wait for their drive',
			detail:
				'Made while the drive with the recordings was away. They play as usual, and the server moves them once the drive is back.',
			action: 'Open system'
		},
		{
			item: {
				kind: 'recordings_waiting',
				severity: 'warning',
				count: 1,
				href: '/admin/settings/backup#system-storage',
				details: { error: 'no space left on device' }
			},
			title: '1 recording waits for its drive',
			detail:
				'The server could not move them to the drive and tries again every minute. no space left on device',
			action: 'Open system'
		},
		{
			item: {
				kind: 'files_waiting',
				severity: 'warning',
				count: 3,
				href: '/admin/settings/backup#system-storage',
				details: {}
			},
			title: '3 files wait for their drive',
			detail:
				'Voicemail, faxes or meeting recordings that arrived while their drive was away. They open as usual in the console, and the server moves them once the drive is back.',
			action: 'Open system'
		},
		{
			item: {
				kind: 'backup_targets_same_place',
				severity: 'warning',
				count: 2,
				href: '/admin/settings/backup',
				details: { targets: 'Cellar NAS, Office NAS' }
			},
			title: 'Cellar NAS, Office NAS are at the same place',
			detail:
				'They share their files: what the server removes for one is gone for the other too. Let the schedule and the archives use one of them and delete the other. Its files stay there.',
			action: 'Open backups'
		},
		{
			item: {
				kind: 'backup_target_other_server',
				severity: 'critical',
				count: 1,
				href: '/admin/settings/backup#backup-targets',
				details: { targets: 'Office NAS' }
			},
			title: 'Another server uses Office NAS',
			detail:
				'It has the same id as this one, as a copy of a whole install or a restored backup has. Neither of the two removes anything there until you say which one goes on. Give the other one a target of its own.',
			action: 'Open backups'
		},
		{
			item: {
				kind: 'files_away',
				severity: 'critical',
				count: 1,
				href: '/admin/settings/backup#system-storage',
				details: { folder: 'voicemail/greetings', file: '.neopbx-files' }
			},
			title: 'The voicemail greetings are missing',
			detail:
				'The folder voicemail/greetings in the media folder does not hold the files the server expects. Check whether its drive is mounted. Nothing can be uploaded there until the files are back. If the files are lost for good, create an empty file named .neopbx-files in that folder.',
			action: 'Open system'
		},
		{
			item: {
				kind: 'meeting_recordings_cut',
				severity: 'warning',
				count: 2,
				href: '/admin/settings/backup#system-storage',
				details: {}
			},
			title: '2 meeting recordings ended early',
			detail:
				'The server ended them, because its own disk was nearly full. They play up to there. Make room, or give the recordings a drive of their own.',
			action: 'Open system'
		},
		{
			item: {
				kind: 'meeting_recordings_failed',
				severity: 'warning',
				count: 1,
				href: '/admin/settings/backup#system-storage',
				details: { reason: 'drive_away' }
			},
			title: '1 meeting recording failed',
			detail:
				'The last one failed because the drive for the meeting recordings was not there. Check whether it is mounted.',
			action: 'Open system'
		},
		{
			item: {
				kind: 'mail_failing',
				severity: 'critical',
				count: 3,
				href: '/admin/settings/mail',
				details: { failed: '3', retrying: '0' }
			},
			title: 'Mail delivery is failing',
			detail: '3 messages failed to send.',
			action: 'Open mail'
		},
		{
			item: {
				kind: 'update_ready',
				severity: 'warning',
				count: 1,
				href: '/admin/settings/backup#system-updates',
				details: { current: '1.4.2', available: '1.4.3' }
			},
			title: 'Update 1.4.3 is ready',
			detail: 'Running 1.4.2.',
			action: 'Open updates'
		},
		{
			item: {
				kind: 'emails_unconfirmed',
				severity: 'warning',
				count: 12,
				href: '/admin/people?flag=email_unconfirmed',
				details: {}
			},
			title: '12 addresses do not link to single sign-on',
			detail: 'Nobody confirmed them',
			action: 'Review in People'
		},
		{
			item: {
				kind: 'emails_duplicate',
				severity: 'warning',
				count: 2,
				href: '/admin/people?flag=email_duplicate',
				details: {}
			},
			title: '2 accounts share a confirmed address',
			detail: 'Single sign-on links none of them.',
			action: 'Review in People'
		},
		{
			item: {
				kind: 'directory_accounts_disabled',
				severity: 'warning',
				count: 1,
				href: '/admin/people?flag=directory_entry_gone',
				details: {}
			},
			title: '1 directory account was disabled',
			detail: 'enabled again when their own entry is back',
			action: 'Review in People'
		},
		{
			item: {
				kind: 'directory_accounts_unchecked',
				severity: 'warning',
				count: 3,
				href: '/admin/people?flag=directory_unchecked',
				details: { hours: '24' }
			},
			title: '3 directory accounts could not be checked',
			detail: 'for more than 24 hours',
			action: 'Review in People'
		},
		{
			item: {
				kind: 'directory_check_held',
				severity: 'warning',
				count: 40,
				href: '/admin/settings/security#ldap-enabled',
				details: { accounts: '42' }
			},
			title: 'The directory check held back',
			detail: 'The directory says 40 of 42 entries are gone at once',
			action: 'Open the directory settings'
		},
		{
			item: {
				kind: 'phones_not_back',
				severity: 'warning',
				count: 12,
				href: '/admin/devices',
				details: { late: 'false' }
			},
			title: '12 phones are not back since Asterisk restarted',
			detail: 'Most do within two minutes.',
			action: 'Open the phones'
		},
		{
			item: {
				kind: 'phones_not_back',
				severity: 'warning',
				count: 1,
				href: '/admin/devices',
				details: { late: 'true', names: '202 Bob Lind' }
			},
			title: '1 phone is not back since Asterisk restarted',
			detail: 'Check their power and network: 202 Bob Lind',
			action: 'Open the phones'
		},
		{
			// The VM may not restart by itself
			item: {
				kind: 'appliance_restart_waiting',
				severity: 'warning',
				count: 1,
				href: '/admin/settings/backup#system-updates',
				details: { packages: 'linux-image-amd64', allowed: 'false', since: '2026-12-10T03:20:00.000Z' }
			},
			title: 'The VM needs a restart for linux-image-amd64',
			detail: 'The VM may not restart by itself in the update window.',
			action: 'Open system updates'
		},
		{
			// It may, but calls were up in every window
			item: {
				kind: 'appliance_restart_waiting',
				severity: 'warning',
				count: 1,
				href: '/admin/settings/backup#system-updates',
				details: { packages: 'linux-image-amd64', allowed: 'true', since: '2026-12-10T03:20:00.000Z' }
			},
			title: 'The VM needs a restart for linux-image-amd64',
			detail: 'The restart has waited since ',
			action: 'Open system updates'
		},
		{
			item: {
				kind: 'appliance_clock_not_synced',
				severity: 'warning',
				count: 1,
				href: '/admin/settings/backup#system-updates',
				details: {}
			},
			title: "The VM's clock is not synced",
			detail: 'Check that the VM reaches a time server (NTP).',
			action: 'Open system updates'
		},
		{
			item: {
				kind: 'appliance_backup_on_vm_only',
				severity: 'warning',
				count: 1,
				href: '/admin/settings/backup',
				details: {}
			},
			title: 'Backups stay on the VM',
			detail: "A backup on the VM's own disk is lost with the VM.",
			action: 'Add a backup target'
		},
		{
			item: {
				kind: 'appliance_update_rolled_back',
				severity: 'warning',
				count: 1,
				href: '/admin/settings/backup#system-updates',
				details: { from: '9.8.0', to: '9.9.0' }
			},
			title: 'The update to 9.9.0 rolled back',
			detail: 'The VM went back to 9.8.0.',
			action: 'Open system updates'
		}
	];

	test.each(cases)('$item.kind -> $title', ({ item, title, detail, action }) => {
		const c = attentionCopy(item);
		expect(c.title).toBe(title);
		expect(c.detail).toContain(detail);
		expect(c.actionLabel).toBe(action);
	});

	test('a full live chat widget says its name and how long, several say how many', () => {
		const item = {
			kind: 'live_chat_widget_full' as const,
			severity: 'warning' as const,
			href: '/admin/messaging/live-chat'
		};
		const one = attentionCopy({
			...item,
			count: 1,
			details: { name: 'Website', names: 'Website', seconds: '4500' }
		});
		expect(one.title).toBe('Website has been full for 1 hour 15 minutes');
		expect(attentionCopy({ ...item, count: 1, details: { name: 'Website', seconds: '1620' } }).title).toBe(
			'Website has been full for 27 minutes'
		);
		expect(one.detail).toBe("New visitors can't start a chat now.");
		expect(one.actionLabel).toBe('Open Live chat');
		const two = attentionCopy({ ...item, count: 2, details: { names: 'Website, Shop', seconds: '900' } });
		expect(two.title).toBe('2 chat widgets have been full for a while');
		expect(two.detail).toBe("Website, Shop: new visitors can't start a chat now.");
	});

	test('a refused desk phone is named, several are counted', () => {
		const item = { kind: 'phone_identity_changed' as const, severity: 'warning' as const };
		const one = attentionCopy({
			...item,
			count: 1,
			href: '/admin/devices/phones/4',
			details: { name: '201 Lena Hartmann', names: '201 Lena Hartmann' }
		});
		expect(one.title).toBe('201 Lena Hartmann: the desk phone gets no new settings');
		expect(one.actionLabel).toBe('Open the phone');
		const two = attentionCopy({
			...item,
			count: 2,
			href: '/admin/devices/phones',
			details: { names: '201 Lena Hartmann, 202 Ben Kohl' }
		});
		expect(two.title).toBe('2 desk phones get no new settings');
		expect(two.detail).toContain('201 Lena Hartmann, 202 Ben Kohl');
	});

	test('the chat archive behind says how many days, and the error only when the server sends it', () => {
		const item = {
			kind: 'chat_archive_behind' as const,
			severity: 'warning' as const,
			href: '/admin/messaging'
		};
		const owner = attentionCopy({
			...item,
			count: 1,
			details: { days: '1', through: '2026-12-15', failed: 'true', error: '2026-12-16: /srv/nas is full' }
		});
		expect(owner.title).toBe('The chat archive is 1 day behind');
		expect(owner.detail).toMatch(
			/^Archived up to (15 December 2026|December 15, 2026)\. The last run failed: 2026-12-16: \/srv\/nas is full$/
		);
		expect(owner.actionLabel).toBe('Open Chat settings');
		const manager = attentionCopy({
			...item,
			count: 3,
			details: { days: '3', through: '2026-12-15', failed: 'true' }
		});
		expect(manager.title).toBe('The chat archive is 3 days behind');
		expect(manager.detail).toMatch(
			/^Archived up to (15 December 2026|December 15, 2026)\. The last run failed\.$/
		);
		const late = attentionCopy({
			...item,
			count: 1,
			details: { days: '1', through: '2026-12-15', failed: 'false' }
		});
		expect(late.detail).toMatch(/^Archived up to (15 December 2026|December 15, 2026)\.$/);
	});

	test('the waiting security updates say how many and since when', () => {
		const since = '2026-12-10T03:12:00.000Z';
		const item = {
			kind: 'appliance_security_updates' as const,
			severity: 'warning' as const,
			href: '/admin/settings/backup#system-updates',
			details: { count: '2', since }
		};
		expect(attentionCopy({ ...item, count: 2 }).title).toBe(
			`2 security updates of the VM's system have waited since ${formatDateTime(since)}`
		);
		expect(attentionCopy({ ...item, count: 1 }).title).toBe(
			`A security update of the VM's system has waited since ${formatDateTime(since)}`
		);
	});
});

describe('setup guide and activity helpers', () => {
	test('nextSetupStepKey finds the first undone step', () => {
		const setup = v.parse(wrapped(ConsoleHome), setupFixture).setup;
		expect(nextSetupStepKey(setup)).toBe('add_numbers');
		const doneSetup = v.parse(wrapped(ConsoleHome), runningFixture).setup;
		expect(nextSetupStepKey(doneSetup)).toBeNull();
	});

	test('setupStepCopy reflects done and undone states', () => {
		const doneLine: HomeSetupStep = {
			key: 'connect_line',
			done: true,
			href: '/admin/lines/providers/1',
			summary: 'Main line'
		};
		expect(setupStepCopy(doneLine)).toEqual({
			title: 'Connect a line',
			description: 'Main line is connected.',
			actionLabel: 'Edit line'
		});
		const undoneNumbers: HomeSetupStep = {
			key: 'add_numbers',
			done: false,
			href: '/admin/incoming-calls',
			summary: ''
		};
		expect(setupStepCopy(undoneNumbers).actionLabel).toBe('Add numbers');
	});

	test('activityHeadline builds plain sentences without raw dot codes', () => {
		const base: HomeActivityItem = {
			id: '1',
			at: '2026-12-08T09:12:00.000Z',
			actor_name: 'Clara Fernhill',
			action: 'schedule.updated',
			target_type: 'schedule',
			target_id: '1',
			summary: ''
		};
		expect(activityHeadline(base)).toBe('Clara Fernhill updated Office hours');
		expect(activityHeadline({ ...base, actor_name: '', action: 'backup.failed' })).toBe('Backups failed');
		expect(activityHeadline({ ...base, action: 'phonebook.created' })).toBe('Clara Fernhill added Phonebook');
		expect(activityHeadline({ ...base, action: 'trunk.deleted' })).toBe('Clara Fernhill removed Trunks');
	});

	test('activityLine names the thing in the sentence and does not repeat it under it', () => {
		const base: HomeActivityItem = {
			id: '1',
			at: '2026-12-08T09:12:00.000Z',
			actor_name: 'Mira Novak',
			action: 'phonebook.created',
			target_type: 'phonebook',
			target_id: '7',
			summary: 'Praxis Dr. Albrecht'
		};
		expect(activityLine(base)).toEqual({
			title: 'Mira Novak added Praxis Dr. Albrecht to Phonebook',
			sub: ''
		});
		expect(activityLine({ ...base, action: 'schedule.updated', summary: 'Berlin' }).title).toBe(
			'Mira Novak updated Berlin in Office hours'
		);
		expect(activityLine({ ...base, action: 'trunk.deleted', summary: 'Main line' }).title).toBe(
			'Mira Novak removed Main line from Trunks'
		);
		// A failure keeps its reason on the second line
		expect(activityLine({ ...base, actor_name: '', action: 'backup.failed', summary: 'disk full' })).toEqual({
			title: 'Backups failed',
			sub: 'disk full'
		});
		// Without a name the sentence names the area only
		expect(activityLine({ ...base, summary: '' })).toEqual({ title: 'Mira Novak added Phonebook', sub: '' });
	});

	test('visibleFigureCount counts only non-null figures and reloadsHome filters events', () => {
		const full = v.parse(wrapped(ConsoleHome), runningFixture);
		expect(visibleFigureCount(full)).toBe(4);
		expect(
			visibleFigureCount({
				...full,
				figures: { people: full.figures.people, lines: null, live_calls: null, version: null }
			})
		).toBe(1);

		expect(reloadsHome('call.started')).toBe(true);
		expect(changesHomeAttention('call.started')).toBe(false);
		expect(changesHomeAttention('device.registration')).toBe(true);
		expect(changesHomeAttention('extension.presence')).toBe(false);
		expect(reloadsHome('trunk.state')).toBe(true);
		expect(reloadsHome('voicemail.message_created')).toBe(true);
		expect(reloadsHome('voicemail.message_deleted')).toBe(true);
		expect(reloadsHome('voicemail.box_updated')).toBe(true);
		expect(reloadsHome('app_enrolment.redeemed')).toBe(true);
		expect(reloadsHome('voicemail.changed')).toBe(false);
		expect(reloadsHome('resync')).toBe(true);
		expect(reloadsHome('chat.message')).toBe(false);
	});
});
