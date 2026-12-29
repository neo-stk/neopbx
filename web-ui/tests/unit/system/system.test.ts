// @vitest-environment node
/**
 * The System page's logic (src/lib/system/system.ts): which tab an address
 * opens, what the Updates and Standby tabs say at the top, the words of an
 * area's retention, the extra recipients of the notifications and the
 * changed texts of a mail.
 */
import { describe, expect, test } from 'vitest';
import type { MailTemplateText, Standby, StorageArea, UpdateStatus } from '../../../src/lib/api/system.ts';
import {
	changedTexts,
	installConfirmKey,
	looksLikeAddress,
	parseAddresses,
	parseTab,
	retentionSaid,
	standbySummary,
	tabHref,
	templateTitle,
	textKind,
	textLabel,
	textName,
	unknownVariables,
	updateSummary,
	usesUpdateService
} from '../../../src/lib/system/system.ts';

const status = (over: Partial<UpdateStatus> = {}): UpdateStatus => ({
	version: '0.1.0',
	install_kind: 'binary',
	channel: 'stable',
	check_enabled: true,
	key_configured: true,
	state: 'idle',
	checked_at: '2026-12-06T10:00:00.000Z',
	available: null,
	check_error: '',
	can_install: false,
	command: '',
	requested_version: '',
	last_result: null,
	progress: null,
	previous_version: '',
	can_upload: false,
	audio_ports_short: null,
	database_copy: 'server',
	space_short: null,
	database_kept_until: null,
	...over
});

const release = {
	version: '0.2.0',
	created_at: '2026-12-05T08:00:00.000Z',
	prerelease: false,
	page_url: 'https://example.com/r'
};

describe('tabs', () => {
	test('an unknown or missing tab opens Updates', () => {
		expect(parseTab(null)).toBe('updates');
		expect(parseTab('nonsense')).toBe('updates');
		expect(parseTab('STANDBY')).toBe('standby');
		expect(parseTab('mail')).toBe('mail');
	});

	test('Updates has the bare address, the others a ?tab=', () => {
		expect(tabHref('updates')).toBe('/admin/settings/backup#system-updates');
		expect(tabHref('alerts')).toBe('/admin/settings/backup#system-alerts');
		expect(tabHref('mail')).toBe('/admin/settings/backup#system-mail-texts');
	});
});

describe('the update summary', () => {
	test('a restart and a waiting request come before anything the last look found', () => {
		expect(updateSummary(status({ state: 'restarting', available: release })).key).toBe(
			'system.updates.restarting'
		);
		expect(updateSummary(status({ state: 'downloading', available: release }))).toMatchObject({
			key: 'system.updates.step_download',
			vars: { version: '0.2.0' },
			tone: 'waiting'
		});
		const requested = updateSummary(
			status({ state: 'requested', requested_version: '0.2.0', available: release })
		);
		expect(requested).toMatchObject({
			key: 'system.updates.requested',
			vars: { version: '0.2.0' },
			tone: 'waiting'
		});
	});

	test("the step of the VM image's update service comes first, also before a requested version", () => {
		const s = status({
			state: 'installing',
			requested_version: '0.2.0',
			progress: {
				action: 'install',
				version: '0.2.0',
				step: 'backup',
				started_at: '2026-12-08T03:00:00.000Z'
			}
		});
		expect(updateSummary(s)).toMatchObject({
			key: 'system.updates.step_backup',
			vars: { version: '0.2.0' },
			tone: 'waiting'
		});
	});

	test('a bad signature is a danger, any other failed look a warning', () => {
		expect(updateSummary(status({ check_error: 'update_bad_signature', available: release }))).toMatchObject({
			key: 'system.updates.bad_signature',
			tone: 'danger'
		});
		expect(updateSummary(status({ check_error: 'update_source_failed' }))).toMatchObject({
			key: 'system.updates.check_failed',
			tone: 'warning'
		});
	});

	test('a newer release names its version; no look yet and up to date differ', () => {
		expect(updateSummary(status({ available: release }))).toMatchObject({
			key: 'system.updates.available',
			vars: { version: '0.2.0' }
		});
		expect(updateSummary(status({ checked_at: null })).key).toBe('system.updates.not_checked');
		expect(updateSummary(status())).toMatchObject({ key: 'system.updates.up_to_date', tone: 'good' });
	});

	test('Docker with host update helper uses the update service confirmation and tracks live progress', () => {
		const dockerWithHelper = status({
			install_kind: 'docker',
			can_install: true,
			command: '',
			available: release,
			previous_version: '0.0.9'
		});
		const dockerManual = status({
			install_kind: 'docker',
			can_install: false,
			command: 'sudo /opt/neopbx/neopbx-docker.sh update --release 0.2.0',
			available: release
		});
		expect(usesUpdateService(dockerWithHelper)).toBe(true);
		expect(usesUpdateService(dockerManual)).toBe(false);
		expect(usesUpdateService(status({ install_kind: 'native' }))).toBe(true);
		expect(usesUpdateService(status({ install_kind: 'appliance' }))).toBe(true);
		expect(usesUpdateService(status({ install_kind: 'binary' }))).toBe(false);
		expect(installConfirmKey(dockerWithHelper)).toBe('system.updates.install_appliance_message');
		expect(installConfirmKey(status({ install_kind: 'native' }))).toBe(
			'system.updates.install_native_message'
		);
		expect(installConfirmKey(status({ install_kind: 'binary' }))).toBe('system.updates.install_message');
		expect(
			updateSummary(
				status({
					install_kind: 'docker',
					state: 'installing',
					progress: {
						action: 'install',
						version: '0.2.0',
						step: 'install',
						started_at: '2026-12-20T09:00:00Z'
					}
				})
			)
		).toMatchObject({
			key: 'system.updates.step_install',
			vars: { version: '0.2.0' },
			tone: 'waiting'
		});
	});
});

const area = (over: Partial<StorageArea>): StorageArea => ({
	key: 'recordings',
	size_bytes: 0,
	rows: 0,
	retention_days: null,
	retention_count: null,
	settings_path: '',
	...over
});

describe('retention', () => {
	test('no setting, kept forever and a number of days', () => {
		expect(retentionSaid(area({ retention_days: null })).key).toBe('system.storage.retention_none');
		expect(retentionSaid(area({ retention_days: 0 })).key).toBe('system.storage.retention_forever');
		expect(retentionSaid(area({ retention_days: 90 }))).toEqual({
			key: 'system.storage.retention_days',
			vars: { days: 90 }
		});
	});

	test('backups say their count, with the days when both limit them', () => {
		expect(retentionSaid(area({ key: 'backups', retention_days: 30, retention_count: 7 }))).toEqual({
			key: 'system.storage.retention_backups',
			vars: { count: 7, days: 30 }
		});
		expect(retentionSaid(area({ key: 'backups', retention_days: 0, retention_count: 7 }))).toEqual({
			key: 'system.storage.retention_backups_count',
			vars: { count: 7 }
		});
		expect(retentionSaid(area({ key: 'backups', retention_days: 14, retention_count: 0 }))).toEqual({
			key: 'system.storage.retention_days',
			vars: { days: 14 }
		});
	});
});

describe('extra recipients', () => {
	test('split on lines, commas and spaces, each address once whatever its case', () => {
		expect(
			parseAddresses('a@fernhill.example\nB@fernhill.example, b@fernhill.example;  c@fernhill.example \n\n')
		).toEqual(['a@fernhill.example', 'B@fernhill.example', 'c@fernhill.example']);
		expect(parseAddresses('  ')).toEqual([]);
	});

	test('the rough check takes an address and refuses the rest', () => {
		expect(looksLikeAddress('it@fernhill.example')).toBe(true);
		expect(looksLikeAddress('it@fernhill')).toBe(false);
		expect(looksLikeAddress('fernhill.example')).toBe(false);
	});
});

describe('mail texts', () => {
	test('the live chat names its two mails, the shared texts their own title, the rest their subject (#653)', () => {
		const t = (key: string) => `<${key}>`;
		expect(templateTitle({ name: 'live_chat', subject: '' }, t)).toBe('<system.mail.template_live_chat>');
		expect(templateTitle({ name: 'common', subject: '' }, t)).toBe('<system.mail.template_common>');
		// A forwarded fax's subject is a received fax's too
		expect(templateTitle({ name: 'fax_forwarded', subject: 'Fax from {from}' }, t)).toBe(
			'<system.mail.template_fax_forwarded>'
		);
		expect(templateTitle({ name: 'welcome', subject: 'Welcome to Fernhill IT' }, t)).toBe(
			'Welcome to Fernhill IT'
		);
		expect(templateTitle({ name: 'odd', subject: '' }, t)).toBe('odd');
		expect(textKind('server.mail.live_chat.offline_subject')).toBe('system.mail.text_subject');
		expect(textKind('server.mail.live_chat.transcript_subject')).toBe('system.mail.text_subject');
		expect(textKind('server.mail.fax_mail_refused.how_subject')).toBe('system.mail.text_other');
	});

	const texts: MailTemplateText[] = [
		{ key: 'server.mail.welcome.subject', default: 'Welcome to {company}', text: '', variables: ['company'] },
		{ key: 'server.mail.welcome.lead', default: 'Your account is ready.', text: 'Old change', variables: [] },
		{ key: 'server.mail.welcome.action', default: 'Sign in', text: '', variables: [] }
	];

	test('the name and the kind of a text come from the last part of its key', () => {
		expect(textName('server.mail.welcome.subject')).toBe('subject');
		expect(textKind('server.mail.welcome.subject')).toBe('system.mail.text_subject');
		expect(textKind('server.mail.welcome.lead_reset')).toBe('system.mail.text_lead');
		expect(textKind('server.mail.common.open_console')).toBe('system.mail.text_button');
		expect(textKind('server.mail.common.footer_admin')).toBe('system.mail.text_footer');
		expect(textKind('server.mail.voicemail.caller')).toBe('system.mail.text_other');
	});

	test('a text is labelled by its kind, and by the first words of its default when its kind comes twice (#643)', () => {
		const say = (key: string, vars?: Record<string, string>) =>
			vars ? `${key}:${vars.kind}|${vars.name}` : `<${key}>`;
		const lead1 = { key: 'server.mail.backup_failed.lead_manual', default: 'Backup stopped on {host} today' };
		const lead2 = {
			key: 'server.mail.backup_failed.lead_schedule',
			default: 'The scheduled backup did not run.'
		};
		const button = { key: 'server.mail.backup_failed.action', default: 'Open the backups' };
		const subject = { key: 'server.mail.backup_failed.subject', default: 'Backup failed' };
		const two = [lead1, lead2, button, subject];
		expect(textLabel(lead1, two, say)).toBe(
			'system.mail.text_label:<system.mail.text_lead>|Backup stopped on … today'
		);
		expect(textLabel(lead2, two, say)).toBe(
			'system.mail.text_label:<system.mail.text_lead>|The scheduled backup did not run.'
		);
		expect(textLabel(button, two, say)).toBe('<system.mail.text_button>');
		expect(textLabel(subject, two, say)).toBe('<system.mail.text_subject>');
		const long = { key: 'server.mail.x.lead', default: 'One two three four five six seven eight' };
		expect(textLabel(long, [long, { key: 'server.mail.x.lead_b' }], say)).toContain(
			'|One two three four five six…'
		);
	});

	test('only texts that differ from what is saved go out; a text back at its default takes the change back', () => {
		const draft = {
			'server.mail.welcome.subject': 'Hello from {company}',
			'server.mail.welcome.lead': 'Your account is ready.',
			'server.mail.welcome.action': 'Sign in'
		};
		expect(changedTexts(texts, draft)).toEqual({
			'server.mail.welcome.subject': 'Hello from {company}',
			'server.mail.welcome.lead': ''
		});
		expect(changedTexts(texts, { 'server.mail.welcome.lead': 'Old change' })).toEqual({});
	});

	test('variables the default does not have are named once', () => {
		expect(unknownVariables('Hi {name}, {company} and {name} {count}', ['company'])).toEqual([
			'name',
			'count'
		]);
		expect(unknownVariables('Welcome to {company}', ['company'])).toEqual([]);
	});
});

const standby = (over: Partial<Standby> = {}, state: Partial<Standby['state']> = {}): Standby => ({
	role: 'standby',
	running: true,
	active_url: 'https://pbx.fernhill.example',
	target_id: '1',
	passphrase_set: true,
	sync_minutes: 15,
	probe_seconds: 30,
	failures_to_take_over: 6,
	auto_take_over: false,
	witness: true,
	witness_decided: true,
	hook: '',
	other_active: null,
	state: {
		witness_state: 'off',
		witness_seen_at: null,
		witness_error: '',
		active: 'up',
		probed_at: null,
		failures: 0,
		synced_at: null,
		sync_error: '',
		backup_id: 'b1',
		backup_created_at: '2026-12-06T09:00:00.000Z',
		backup_version: '0.1.0',
		took_over_at: null,
		...state
	},
	...over
});

describe('the standby summary', () => {
	test('an active server, and a role that waits for the next start', () => {
		expect(standbySummary(standby({ role: 'active', running: false })).key).toBe(
			'system.standby.summary_active'
		);
		expect(standbySummary(standby({ role: 'active', running: true })).key).toBe(
			'system.standby.summary_restart_active'
		);
		expect(standbySummary(standby({ role: 'standby', running: false })).key).toBe(
			'system.standby.summary_restart_standby'
		);
	});

	test('a running standby: a failed sync, no backup yet, or ready with the backup version', () => {
		expect(standbySummary(standby({}, { sync_error: 'no answer' }))).toMatchObject({ tone: 'danger' });
		expect(standbySummary(standby({}, { backup_id: '' })).key).toBe('system.standby.summary_no_backup');
		expect(standbySummary(standby())).toEqual({
			key: 'system.standby.summary_ready',
			vars: { version: '0.1.0' },
			tone: 'good'
		});
	});
});
