// @vitest-environment node
import { describe, expect, test } from 'vitest';
import ownerNav from '../../fixtures/nav-owner.json';
import supervisorNav from '../../fixtures/nav-supervisor.json';
import userNav from '../../fixtures/nav-user.json';
import type { NavArea } from '../../../src/lib/api/console.ts';
import { resolveLegacyRedirect } from '../../../src/lib/shell/redirects.ts';

const owner = ownerNav as NavArea[];
const supervisor = supervisorNav as NavArea[];
const user = userNav as NavArea[];

describe('resolveLegacyRedirect', () => {
	test('root "/" lands on each role\'s highest area', () => {
		expect(resolveLegacyRedirect('/', '', '', owner)).toBe('/admin');
		expect(resolveLegacyRedirect('/', '', '', supervisor)).toBe('/supervisor/live');
		expect(resolveLegacyRedirect('/', '', '', user)).toBe('/phone');
	});

	test.each([
		['/users', '/admin/people'],
		['/extensions', '/admin/devices/rooms?link=all'],
		['/extensions/plan', '/admin/devices/rooms/plan'],
		['/admin/people/extensions', '/admin/devices/rooms?link=all'],
		['/admin/people/extensions/plan', '/admin/devices/rooms/plan'],
		['/admin/people/extensions/201', '/admin/devices/rooms/201'],
		['/departments', '/admin/people/departments'],
		['/roles', '/admin/people/roles'],
		['/numbers', '/admin/incoming-calls'],
		['/admin/incoming-calls/numbers', '/admin/incoming-calls'],
		['/office-hours', '/admin/incoming-calls/office-hours'],
		['/receptionists', '/admin/incoming-calls/menus'],
		['/ring-groups', '/admin/incoming-calls/ring-groups'],
		['/queues', '/admin/incoming-calls/queues'],
		['/call-flows', '/admin/incoming-calls/call-flows'],
		['/music-on-hold', '/admin/incoming-calls/announcements'],
		['/prompts', '/admin/incoming-calls/announcements'],
		['/voicemail/boxes', '/admin/incoming-calls/voicemail'],
		['/voicemail/settings', '/admin/incoming-calls/voicemail?tab=settings'],
		['/trunks', '/admin/lines'],
		['/call-rules', '/admin/lines/outgoing-rules'],
		['/sites', '/admin/lines/sites'],
		['/bridges', '/admin/lines/sites'],
		['/admin/lines/links', '/admin/lines/sites'],
		['/phones', '/admin/devices'],
		['/hot-desking', '/admin/devices/hot-desking'],
		['/paging-groups', '/admin/devices/paging'],
		['/conference-rooms', '/admin/devices/conferences'],
		['/chat', '/phone/chat/manage'],
		['/chat/settings', '/admin/messaging'],
		['/live-chat', '/admin/messaging/live-chat'],
		['/meetings', '/phone/meetings'],
		['/my-queues', '/phone/queues'],
		['/status', '/phone/status'],
		['/calls/live', '/supervisor/live'],
		['/queue-monitor', '/supervisor/live'],
		['/statuses', '/supervisor/live'],
		['/switchboard', '/supervisor/live'],
		['/parking', '/supervisor/live'],
		['/supervisor/live/queues', '/supervisor/live'],
		['/supervisor/live/statuses', '/supervisor/live'],
		['/supervisor/live/switchboard', '/supervisor/live'],
		['/supervisor/live/parking', '/supervisor/live'],
		['/supervisor/calls/recordings', '/supervisor/calls?recorded=1'],
		['/supervisor/calls/transcripts', '/supervisor/calls?transcript=1'],
		['/wallboard', '/supervisor/wallboard'],
		['/reports', '/supervisor/reports'],
		['/phone-system', '/admin/settings/network#phone-engine'],
		['/security', '/admin/settings/security#attack-protection'],
		['/recording-rules', '/admin/settings/recording#recording-rules'],
		['/system', '/admin/settings/backup#system-updates'],
		['/backups', '/admin/settings/backup'],
		['/admin/settings/security/sso', '/admin/settings/security#sso-directory'],
		['/admin/settings/security/directory', '/admin/settings/security#directory-sync'],
		['/admin/settings/security/protection', '/admin/settings/security#attack-protection'],
		['/admin/settings/backup/system', '/admin/settings/backup#system-updates'],
		['/integrations', '/admin/settings/integrations'],
		['/lookup-providers', '/admin/settings/integrations#caller-lookup'],
		['/tokens', '/admin/settings/integrations#api-tokens'],
		['/developer', '/admin/settings/integrations#api-reference'],
		['/audit', '/admin/settings/logs'],
		['/logs', '/admin/settings/logs?log=events'],
		['/admin/settings/server/appearance', '/admin/settings/server#brand-group'],
		['/admin/settings/server/calling', '/admin/settings/server#calling-numbers-group'],
		['/admin/settings/network/media', '/admin/settings/network#media-desk_phone'],
		['/admin/settings/network/certificates', '/admin/settings/network#certificate-in-use'],
		['/admin/settings/network/phone-engine', '/admin/settings/network#phone-engine'],
		['/admin/settings/mail/fax', '/admin/settings/mail#fax-settings'],
		['/admin/incoming-calls/fax', '/supervisor/calls/faxes?tab=boxes'],
		['/admin/settings/recording/speech', '/admin/settings/recording#speech-transcripts-group'],
		['/admin/settings/recording/rules', '/admin/settings/recording#recording-rules'],
		['/admin/settings/integrations/lookup', '/admin/settings/integrations#caller-lookup'],
		['/admin/settings/integrations/tokens', '/admin/settings/integrations#api-tokens'],
		['/admin/settings/integrations/api', '/admin/settings/integrations#api-reference'],
		['/admin/settings/integrations/click-to-call', '/admin/settings/integrations#click-to-call'],
		['/admin/settings/logs/events', '/admin/settings/logs?log=events']
	])('exact legacy path %s redirects to %s', (oldPath, expected) => {
		expect(resolveLegacyRedirect(oldPath, '', '', owner)).toBe(expected);
	});

	test.each([
		['general', '/admin/settings/server'],
		['appearance', '/admin/settings/server'],
		['calling', '/admin/settings/server'],
		['network', '/admin/settings/network'],
		['media', '/admin/settings/network'],
		['certificates', '/admin/settings/network'],
		['sign-in', '/admin/settings/security'],
		['signin', '/admin/settings/security'],
		['sso', '/admin/settings/security'],
		['directory', '/admin/settings/security'],
		['mail', '/admin/settings/mail'],
		['fax', '/admin/settings/mail'],
		['recordings', '/admin/settings/recording'],
		['speech', '/admin/settings/recording'],
		['backups', '/admin/settings/backup'],
		['backup', '/admin/settings/backup']
	])('/settings?tab=%s redirects to %s and preserves hash and extra params', (tab, expected) => {
		expect(resolveLegacyRedirect('/settings', `?tab=${tab}&foo=1`, '#field-id', owner)).toBe(
			`${expected}?foo=1#field-id`
		);
	});

	test('/settings without a known tab redirects to /admin/settings', () => {
		expect(resolveLegacyRedirect('/settings', '', '', owner)).toBe('/admin/settings');
		expect(resolveLegacyRedirect('/settings', '?tab=unknown', '#top', owner)).toBe(
			'/admin/settings?tab=unknown#top'
		);
	});

	test.each([
		['/settings', '?tab=sso', '', '/admin/settings/security#sso-directory'],
		['/settings', '?tab=directory', '', '/admin/settings/security#directory-sync'],
		['/security', '?tab=addresses', '', '/admin/settings/security#addresses-list'],
		['/security', '?tab=protection', '', '/admin/settings/security#automatic-blocks'],
		['/security', '?tab=feeds', '', '/admin/settings/security#security-feeds'],
		['/security', '?tab=events', '', '/admin/settings/security#security-events'],
		['/security', '?tab=passwords', '', '/admin/settings/security#password-policy'],
		['/security', '?tab=limits', '', '/admin/settings/security#call-limits'],
		['/admin/settings/security/protection', '?tab=passwords', '', '/admin/settings/security#password-policy'],
		[
			'/admin/settings/security/protection',
			'?tab=limits&foo=1',
			'#max-call-minutes',
			'/admin/settings/security?foo=1#max-call-minutes'
		],
		['/admin/settings/security/sso', '', '#sso-title', '/admin/settings/security#sso-title'],
		['/admin/settings/security/directory', '', '#ldap-host', '/admin/settings/security#ldap-host'],
		['/system', '?tab=updates', '', '/admin/settings/backup#system-updates'],
		['/system', '?tab=storage', '', '/admin/settings/backup#system-storage'],
		['/system', '?tab=alerts', '', '/admin/settings/backup#system-alerts'],
		['/system', '?tab=mail', '', '/admin/settings/backup#system-mail-texts'],
		['/system', '?tab=standby', '', '/admin/settings/backup#system-standby'],
		['/system', '?tab=advanced', '', '/admin/settings/backup#system-advanced'],
		['/admin/settings/backup/system', '?tab=storage', '', '/admin/settings/backup#system-storage'],
		[
			'/admin/settings/backup/system',
			'?tab=alerts&foo=1',
			'#alert-interval',
			'/admin/settings/backup?foo=1#alert-interval'
		]
	])('unified Settings redirect %s%s%s -> %s', (oldPath, search, hash, expected) => {
		expect(resolveLegacyRedirect(oldPath, search, hash, owner)).toBe(expected);
	});

	test('split tabs move cleanly to their new sibling tabs', () => {
		expect(resolveLegacyRedirect('/call-rules', '?tab=emergency&dept=2', '#e911', owner)).toBe(
			'/admin/lines/emergency?dept=2#e911'
		);
		expect(resolveLegacyRedirect('/call-rules', '?tab=inbound', '', owner)).toBe(
			'/admin/lines/outgoing-rules?tab=inbound'
		);
		expect(resolveLegacyRedirect('/call-rules', '?tab=blocked', '', owner)).toBe(
			'/admin/lines/outgoing-rules?tab=blocked'
		);
		expect(resolveLegacyRedirect('/chat/settings', '?tab=sms', '#provider', owner)).toBe(
			'/admin/messaging/sms#provider'
		);
		expect(resolveLegacyRedirect('/chat/settings', '?tab=quick-replies', '', owner)).toBe(
			'/admin/messaging?tab=quick-replies'
		);
		expect(resolveLegacyRedirect('/logs', '?tab=retention', '#days', owner)).toBe(
			'/admin/settings/logs?log=events#days'
		);
		expect(resolveLegacyRedirect('/admin/settings/logs/events', '?tab=retention', '', owner)).toBe(
			'/admin/settings/logs?log=events#logs-more'
		);
		expect(resolveLegacyRedirect('/logs', '?level=error&page=2', '', owner)).toBe(
			'/admin/settings/logs?log=events&level=error&page=2'
		);
		expect(resolveLegacyRedirect('/tokens', '?all=1&page=3', '', owner)).toBe(
			'/admin/settings/integrations?tokens=all&tokens_page=3#api-tokens'
		);
		expect(resolveLegacyRedirect('/admin/settings/integrations/tokens', '?all=1', '', owner)).toBe(
			'/admin/settings/integrations?tokens=all#api-tokens'
		);
		expect(resolveLegacyRedirect('/integrations', '?page=2', '', owner)).toBe(
			'/admin/settings/integrations?webhooks_page=2'
		);
		expect(resolveLegacyRedirect('/voicemail/boxes', '?tab=settings', '', owner)).toBe(
			'/admin/incoming-calls/voicemail?tab=settings'
		);
		expect(resolveLegacyRedirect('/phones', '?tab=supported', '', owner)).toBe(
			'/admin/devices?tab=supported'
		);
		expect(resolveLegacyRedirect('/extensions/plan', '?department=2', '', owner)).toBe(
			'/admin/devices/rooms/plan?department=2'
		);
	});

	test('parameterised detail deep links preserve their ids, query params and hashes', () => {
		expect(resolveLegacyRedirect('/users/42', '', '', owner)).toBe('/admin/people/users/42');
		expect(resolveLegacyRedirect('/extensions/201', '?tab=devices', '#creds', owner)).toBe(
			'/admin/devices/rooms/201?tab=devices#creds'
		);
		expect(resolveLegacyRedirect('/departments/3', '', '', owner)).toBe('/admin/people/departments/3');
		expect(resolveLegacyRedirect('/roles/supervisor', '', '', owner)).toBe('/admin/people/roles/supervisor');
		expect(resolveLegacyRedirect('/numbers/12', '', '', owner)).toBe('/admin/incoming-calls/numbers/12');
		expect(resolveLegacyRedirect('/office-hours/5', '', '', owner)).toBe(
			'/admin/incoming-calls/office-hours/5'
		);
		expect(resolveLegacyRedirect('/receptionists/7', '', '', owner)).toBe('/admin/incoming-calls/menus/7');
		expect(resolveLegacyRedirect('/call-flows/9', '', '', owner)).toBe('/admin/incoming-calls/call-flows/9');
		expect(resolveLegacyRedirect('/trunks/2', '', '', owner)).toBe('/admin/lines/providers/2');
		expect(resolveLegacyRedirect('/sites/8', '', '', owner)).toBe('/admin/lines/sites/8');
		expect(resolveLegacyRedirect('/phones/11', '', '', owner)).toBe('/admin/devices/phones/11');
		expect(resolveLegacyRedirect('/devices/11/keys', '', '', owner)).toBe('/admin/devices/11/keys');
		expect(resolveLegacyRedirect('/devices/11/keys', '', '', user)).toBe('/phone/devices/11/keys');
		expect(resolveLegacyRedirect('/conference-rooms/4', '', '', owner)).toBe('/admin/devices/conferences/4');
		expect(resolveLegacyRedirect('/statuses/6', '', '', owner)).toBe('/supervisor/live/statuses/6');
		expect(resolveLegacyRedirect('/wallboard/3', '', '', owner)).toBe('/supervisor/wallboard/3');
	});

	test('query params and hashes survive ordinary legacy redirects', () => {
		expect(resolveLegacyRedirect('/reports', '?schedule=4', '#run', owner)).toBe(
			'/supervisor/reports?schedule=4#run'
		);
		expect(resolveLegacyRedirect('/voicemail/settings', '?box=2', '#greeting', owner)).toBe(
			'/admin/incoming-calls/voicemail?tab=settings&box=2#greeting'
		);
	});

	test('/voicemail splits bare visits (Quiet caller) from box/message/tab deep links (Voicemail settings)', () => {
		expect(resolveLegacyRedirect('/voicemail', '', '', user)).toBe('/phone/voicemail');
		expect(resolveLegacyRedirect('/voicemail', '?box=1&message=9', '', user)).toBe(
			'/phone/voicemail/manage?box=1&message=9'
		);
		expect(resolveLegacyRedirect('/voicemail', '?tab=greetings', '', owner)).toBe(
			'/phone/voicemail/manage?tab=greetings'
		);
	});

	test('dual-use routes pick Supervisor for supervisors/owners and Phone for plain users', () => {
		expect(resolveLegacyRedirect('/calls', '?from=2026-12-01', '', owner)).toBe(
			'/supervisor/calls?from=2026-12-01'
		);
		expect(resolveLegacyRedirect('/calls', '?from=2026-12-01', '', supervisor)).toBe(
			'/supervisor/calls?from=2026-12-01'
		);
		expect(resolveLegacyRedirect('/calls', '?from=2026-12-01', '', user)).toBe(
			'/phone/calls?from=2026-12-01'
		);

		expect(resolveLegacyRedirect('/recordings', '', '', owner)).toBe('/supervisor/calls?recorded=1');
		expect(resolveLegacyRedirect('/recordings', '', '', supervisor)).toBe('/supervisor/calls?recorded=1');
		expect(resolveLegacyRedirect('/recordings', '?direction=outbound', '', owner)).toBe(
			'/supervisor/calls?recorded=1&direction=outbound'
		);
		expect(resolveLegacyRedirect('/recordings', '', '', user)).toBe('/phone/recordings');

		expect(resolveLegacyRedirect('/transcripts', '', '', owner)).toBe('/supervisor/calls?transcript=1');
		expect(resolveLegacyRedirect('/transcripts', '', '', supervisor)).toBe('/supervisor/calls?transcript=1');
		expect(resolveLegacyRedirect('/transcripts', '?q=VPN', '', owner)).toBe(
			'/supervisor/calls?transcript=1&q=VPN'
		);
		expect(resolveLegacyRedirect('/transcripts', '', '', user)).toBe('/phone/transcripts');

		expect(resolveLegacyRedirect('/fax', '', '', owner)).toBe('/supervisor/calls/faxes');
		expect(resolveLegacyRedirect('/fax', '', '', user)).toBe('/phone/fax');

		expect(resolveLegacyRedirect('/click-to-call', '?code=AB12', '', owner)).toBe(
			'/phone/click-to-call?code=AB12'
		);
		expect(resolveLegacyRedirect('/click-to-call', '', '', [])).toBe(
			'/admin/settings/integrations#click-to-call'
		);
	});
});
