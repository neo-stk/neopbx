// @vitest-environment node
/**
 * The fixtures of the people pages (tests/fixtures/accounts, answers
 * recorded from a real server with invented people) have exactly the
 * shapes of neopbx-server/openapi/openapi.json, and the console reads each
 * of them through the schema its page uses. A fixture that leaves the
 * server's shape, or a schema that no longer reads the server's answer,
 * fails here, so the fixture server and the browser tests never run on a
 * shape the server does not send.
 */
import fs from 'node:fs';
import path from 'node:path';
import * as v from 'valibot';
import { describe, expect, test } from 'vitest';
import { wrapped } from '../../../src/lib/api/client.ts';
import { answerSchema, check, fixtureOf, type Json } from '../helpers/openapi.ts';
import { AccountSettings } from '../../../src/lib/api/accountSettings.ts';
import { PromptSetPage } from '../../../src/lib/api/announcements.ts';
import { AuditPage } from '../../../src/lib/api/audit.ts';
import { Extension } from '../../../src/lib/api/extensions.ts';
import {
	Backup,
	BackupOperation,
	BackupPage,
	BackupSchedule,
	BackupStatus,
	RemoteBackupPage,
	BackupTarget,
	BackupTargetPage,
	BackupTargetTest,
	FoundFilePage
} from '../../../src/lib/api/backups.ts';
import { CertificateStatus } from '../../../src/lib/api/certificates.ts';
import {
	LdapSettings,
	OidcProviderPage,
	OidcRedirectUrl,
	SignInOptions
} from '../../../src/lib/api/identity.ts';
import {
	Department,
	DepartmentPage,
	MemberPage,
	MemberRemoved,
	MemberSet
} from '../../../src/lib/api/departments.ts';
import { MailSettings, OutboxPage } from '../../../src/lib/api/mail.ts';
import { Me, StepUp, TotpStart, OwnSecurityEventPage } from '../../../src/lib/api/me.ts';
import { PasskeyAdded, PasskeyPage, UserPasskeyPage } from '../../../src/lib/api/passkeys.ts';
import { PersonCreated, PersonDetail, PersonPage } from '../../../src/lib/api/people.ts';
import { DestinationOptionPage } from '../../../src/lib/api/trunks.ts';
import { ExtensionStatusPage, Forwarding } from '../../../src/lib/api/forwarding.ts';
import { PermissionCatalog, Role, RolePage } from '../../../src/lib/api/roles.ts';
import { TokenCreated, TokenPage } from '../../../src/lib/api/tokens.ts';
import {
	AppInvitationCreated,
	AppInvitationPage,
	AppSessionPage,
	Ended,
	PanelAccessRows,
	PasswordLink,
	SessionPage,
	User,
	UserCreated,
	UserPage
} from '../../../src/lib/api/users.ts';

const root = path.resolve(__dirname, '../../..');
/** A fixture of tests/fixtures/accounts, or of another folder when the name has one ("identity/ldap") */
const fixture = (name: string): Json =>
	name.includes('/') ? fixtureOf('.')(name) : fixtureOf('accounts')(name);

/** fixture, operation, and the schema the console reads it with */
const CASES: [string, string, string, v.GenericSchema][] = [
	['users', 'get', '/api/users', UserPage],
	['user', 'get', '/api/users/{id}', User],
	['people', 'get', '/api/people', PersonPage],
	['person', 'get', '/api/people/{id}', PersonDetail],
	['extension', 'get', '/api/extensions/{id}', Extension],
	['forwarding', 'get', '/api/extensions/{id}/forwarding', Forwarding],
	['forward-targets', 'get', '/api/extensions/{id}/forwarding/targets', DestinationOptionPage],
	['statuses', 'get', '/api/statuses', ExtensionStatusPage],
	['user-created', 'post', '/api/users', UserCreated],
	['person-created', 'post', '/api/people', PersonCreated],
	['password-link', 'post', '/api/users/{id}/password-link', PasswordLink],
	['app-invitations', 'get', '/api/users/{id}/app-invitations', AppInvitationPage],
	['app-invitation-created', 'post', '/api/users/{id}/app-invitations', AppInvitationCreated],
	['user-sessions', 'get', '/api/users/{id}/sessions', SessionPage],
	['ended', 'delete', '/api/users/{id}/sessions', Ended],
	['user-panel-access', 'get', '/api/users/{id}/panel-access', PanelAccessRows],
	['departments', 'get', '/api/departments', DepartmentPage],
	['prompt-sets', 'get', '/api/prompts/sets', PromptSetPage],
	['department', 'get', '/api/departments/{id}', Department],
	['members', 'get', '/api/departments/{id}/members', MemberPage],
	['member-set', 'put', '/api/departments/{id}/members/{user_id}', MemberSet],
	['member-removed', 'delete', '/api/departments/{id}/members/{user_id}', MemberRemoved],
	['roles', 'get', '/api/roles', RolePage],
	['role', 'get', '/api/roles/{key}', Role],
	['role-custom', 'get', '/api/roles/{key}', Role],
	['permissions', 'get', '/api/permissions', PermissionCatalog],
	['role-panel-access', 'get', '/api/roles/{key}/panel-access', PanelAccessRows],
	['tokens', 'get', '/api/tokens', TokenPage],
	['token-created', 'post', '/api/tokens', TokenCreated],
	['audit', 'get', '/api/audit-log', AuditPage],
	['me', 'get', '/api/me', Me],
	['me-sessions', 'get', '/api/me/sessions', SessionPage],
	['me-security-events', 'get', '/api/me/security-events', OwnSecurityEventPage],
	['me-app-sessions', 'get', '/api/me/app-sessions', AppSessionPage],
	['totp-start', 'post', '/api/me/second-factor/totp', TotpStart],
	['step-up', 'post', '/api/auth/step-up', StepUp],
	['account-settings', 'get', '/api/settings/accounts', AccountSettings],
	['identity/providers', 'get', '/api/settings/oidc/providers', OidcProviderPage],
	['identity/redirect-url', 'get', '/api/settings/oidc/redirect-url', OidcRedirectUrl],
	['identity/ldap', 'get', '/api/settings/ldap', LdapSettings],
	['identity/sign-in-options', 'get', '/api/auth/sign-in-options', SignInOptions],
	['passkeys', 'get', '/api/me/passkeys', PasskeyPage],
	['user-passkeys', 'get', '/api/users/{id}/passkeys', UserPasskeyPage],
	['passkey-added', 'post', '/api/me/passkeys', PasskeyAdded],
	['mail/mail-settings', 'get', '/api/settings/mail', MailSettings],
	['mail/outbox', 'get', '/api/settings/mail/outbox', OutboxPage],
	['certificates-self-signed', 'get', '/api/certificates', CertificateStatus],
	['certificates-uploaded', 'post', '/api/certificates/upload', CertificateStatus],
	['backups/backups', 'get', '/api/backups', BackupPage],
	['backups/backup', 'get', '/api/backups/{id}', Backup],
	['backups/remote-backups', 'get', '/api/backup-targets/{id}/backups', RemoteBackupPage],
	['backups/status', 'get', '/api/backups/status', BackupStatus],
	['backups/operation', 'post', '/api/backups', BackupOperation],
	['backups/schedule', 'get', '/api/backups/schedule', BackupSchedule],
	['backups/targets', 'get', '/api/backup-targets', BackupTargetPage],
	['backups/target-created', 'post', '/api/backup-targets', BackupTarget],
	['backups/target-test', 'post', '/api/backup-targets/{id}/test', BackupTargetTest],
	['backups/found-files', 'get', '/api/backups/found-files', FoundFilePage]
];

describe('the fixtures of the people pages', () => {
	test.each(CASES)('%s has the shape of %s %s in openapi.json', (name, method, route) => {
		expect(check(answerSchema(method, route), fixture(name))).toEqual([]);
	});

	test.each(CASES)('%s reads through the console schema', (name, _method, _route, schema) => {
		const parsed = v.safeParse(wrapped(schema), fixture(name));
		expect(parsed.issues?.map((i) => `${v.getDotPath(i)}: ${i.message}`) ?? []).toEqual([]);
	});

	test('every fixture file is checked', () => {
		const files = fs
			.readdirSync(path.join(root, 'tests/fixtures/accounts'))
			.map((f) => f.replace(/\.json$/, ''))
			.sort();
		const nested = ['identity', 'mail', 'backups'].flatMap((dir) =>
			fs.readdirSync(path.join(root, 'tests/fixtures', dir)).map((f) => `${dir}/${f.replace(/\.json$/, '')}`)
		);
		expect([...files, ...nested].sort()).toEqual([...new Set(CASES.map((c) => c[0]))].sort());
	});
});

describe('the shape check can fail', () => {
	const user = () => structuredClone(fixture('user')) as { data: Record<string, Json> };
	const schema = () => answerSchema('get', '/api/users/{id}');

	test('a member the server does not send', () => {
		const u = user();
		u.data.nickname = 'Jo';
		expect(check(schema(), u as Json)).toEqual(['$.data.nickname: not in the schema']);
	});

	test('a missing member, a wrong type and a value outside the enum', () => {
		const u = user();
		delete u.data.email;
		u.data.has_password = 'yes';
		u.data.status = 'locked';
		expect(check(schema(), u as Json)).toEqual([
			'$.data.email: missing',
			'$.data.status: "locked" not in enum',
			'$.data.has_password: string, wanted boolean'
		]);
	});

	test('the console schema refuses an id sent as a number', () => {
		const u = user();
		u.data.id = 2;
		expect(v.safeParse(wrapped(User), u).success).toBe(false);
	});
});
