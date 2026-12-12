/**
 * Legacy console address redirects: every address from the old console moves
 * cleanly to its new Rail address, keeping query parameters, deep links and
 * fragment hashes intact. Pure functions, tested without a DOM.
 */

import type { NavArea } from '#lib/api/console.ts';
import { defaultHref, navHasHref } from '#lib/shell/nav-model.ts';

/** Static /settings?tab=<x> mappings into the eight-section Settings layout */
export const SETTINGS_TAB_MAP: Readonly<Record<string, string>> = {
	general: '/admin/settings/server',
	appearance: '/admin/settings/server#brand-group',
	calling: '/admin/settings/server#calling-numbers-group',
	network: '/admin/settings/network',
	media: '/admin/settings/network#media-desk_phone',
	certificates: '/admin/settings/network#certificate-in-use',
	'sign-in': '/admin/settings/security',
	signin: '/admin/settings/security',
	sso: '/admin/settings/security#sso-directory',
	directory: '/admin/settings/security#directory-sync',
	mail: '/admin/settings/mail',
	fax: '/admin/settings/mail#fax-settings',
	recordings: '/admin/settings/recording',
	speech: '/admin/settings/recording#speech-transcripts-group',
	backups: '/admin/settings/backup',
	backup: '/admin/settings/backup'
};

const SECURITY_TAB_HASH: Readonly<Record<string, string>> = {
	addresses: '#addresses-list',
	protection: '#automatic-blocks',
	feeds: '#security-feeds',
	events: '#security-events',
	passwords: '#password-policy',
	limits: '#call-limits'
};

const SYSTEM_TAB_HASH: Readonly<Record<string, string>> = {
	updates: '#system-updates',
	storage: '#system-storage',
	alerts: '#system-alerts',
	mail: '#system-mail-texts',
	standby: '#system-standby',
	advanced: '#system-advanced'
};

/** Exact legacy path -> new path mappings */
export const LEGACY_EXACT_MAP: Readonly<Record<string, string>> = {
	'/users': '/admin/people',
	'/extensions': '/admin/devices/rooms?link=all',
	'/extensions/plan': '/admin/devices/rooms/plan',
	'/admin/people/extensions': '/admin/devices/rooms?link=all',
	'/admin/people/extensions/plan': '/admin/devices/rooms/plan',
	'/departments': '/admin/people/departments',
	'/roles': '/admin/people/roles',
	'/numbers': '/admin/incoming-calls',
	'/admin/incoming-calls/numbers': '/admin/incoming-calls',
	'/office-hours': '/admin/incoming-calls/office-hours',
	'/receptionists': '/admin/incoming-calls/menus',
	'/ring-groups': '/admin/incoming-calls/ring-groups',
	'/queues': '/admin/incoming-calls/queues',
	'/call-flows': '/admin/incoming-calls/call-flows',
	'/music-on-hold': '/admin/incoming-calls/announcements',
	'/prompts': '/admin/incoming-calls/announcements',
	'/voicemail/boxes': '/admin/incoming-calls/voicemail',
	'/voicemail/settings': '/admin/incoming-calls/voicemail?tab=settings',
	'/trunks': '/admin/lines',
	'/call-rules': '/admin/lines/outgoing-rules',
	'/sites': '/admin/lines/sites',
	'/bridges': '/admin/lines/sites',
	'/admin/lines/links': '/admin/lines/sites',
	'/phones': '/admin/devices',
	'/hot-desking': '/admin/devices/hot-desking',
	'/paging-groups': '/admin/devices/paging',
	'/conference-rooms': '/admin/devices/conferences',
	'/chat': '/phone/chat/manage',
	'/chat/settings': '/admin/messaging',
	'/live-chat': '/admin/messaging/live-chat',
	'/meetings': '/phone/meetings',
	'/my-queues': '/phone/queues',
	'/status': '/phone/status',
	'/calls/live': '/supervisor/live',
	'/queue-monitor': '/supervisor/live',
	'/statuses': '/supervisor/live',
	'/switchboard': '/supervisor/live',
	'/parking': '/supervisor/live',
	'/supervisor/live/queues': '/supervisor/live',
	'/supervisor/live/statuses': '/supervisor/live',
	'/supervisor/live/switchboard': '/supervisor/live',
	'/supervisor/live/parking': '/supervisor/live',
	'/supervisor/calls/recordings': '/supervisor/calls?recorded=1',
	'/supervisor/calls/transcripts': '/supervisor/calls?transcript=1',
	'/wallboard': '/supervisor/wallboard',
	'/reports': '/supervisor/reports',
	'/phone-system': '/admin/settings/network#phone-engine',
	'/security': '/admin/settings/security#attack-protection',
	'/recording-rules': '/admin/settings/recording#recording-rules',
	'/system': '/admin/settings/backup#system-updates',
	'/backups': '/admin/settings/backup',
	'/admin/settings/security/sso': '/admin/settings/security#sso-directory',
	'/admin/settings/security/directory': '/admin/settings/security#directory-sync',
	'/admin/settings/security/protection': '/admin/settings/security#attack-protection',
	'/admin/settings/backup/system': '/admin/settings/backup#system-updates',
	'/integrations': '/admin/settings/integrations',
	'/lookup-providers': '/admin/settings/integrations#caller-lookup',
	'/developer': '/admin/settings/integrations#api-reference',
	'/audit': '/admin/settings/logs',
	'/admin/settings/server/appearance': '/admin/settings/server#brand-group',
	'/admin/settings/server/calling': '/admin/settings/server#calling-numbers-group',
	'/admin/settings/network/media': '/admin/settings/network#media-desk_phone',
	'/admin/settings/network/certificates': '/admin/settings/network#certificate-in-use',
	'/admin/settings/network/phone-engine': '/admin/settings/network#phone-engine',
	'/admin/settings/mail/fax': '/admin/settings/mail#fax-settings',
	'/admin/incoming-calls/fax': '/supervisor/calls/faxes?tab=boxes',
	'/admin/settings/recording/speech': '/admin/settings/recording#speech-transcripts-group',
	'/admin/settings/recording/rules': '/admin/settings/recording#recording-rules',
	'/admin/settings/integrations/lookup': '/admin/settings/integrations#caller-lookup',
	'/admin/settings/integrations/api': '/admin/settings/integrations#api-reference',
	'/admin/settings/integrations/click-to-call': '/admin/settings/integrations#click-to-call'
};

/** Parameterised prefix redirects: old prefix -> new prefix (preserving the trailing segment) */
const PREFIX_MAP: ReadonlyArray<readonly [string, string]> = [
	['/users/', '/admin/people/users/'],
	['/extensions/', '/admin/devices/rooms/'],
	['/admin/people/extensions/', '/admin/devices/rooms/'],
	['/departments/', '/admin/people/departments/'],
	['/roles/', '/admin/people/roles/'],
	['/numbers/', '/admin/incoming-calls/numbers/'],
	['/office-hours/', '/admin/incoming-calls/office-hours/'],
	['/receptionists/', '/admin/incoming-calls/menus/'],
	['/call-flows/', '/admin/incoming-calls/call-flows/'],
	['/trunks/', '/admin/lines/providers/'],
	['/sites/', '/admin/lines/sites/'],
	['/phones/', '/admin/devices/phones/'],
	['/conference-rooms/', '/admin/devices/conferences/'],
	['/statuses/', '/supervisor/live/statuses/'],
	['/wallboard/', '/supervisor/wallboard/']
];

function appendRest(dest: string, params: URLSearchParams, hash: string): string {
	const [destNoHash, defaultHash] = dest.split('#');
	const [destPath, existingQuery] = (destNoHash ?? '').split('?');
	const merged = new URLSearchParams(existingQuery ?? '');
	for (const [k, v] of params) {
		if (!merged.has(k)) merged.append(k, v);
	}
	const qs = merged.toString();
	const finalHash = hash || (defaultHash ? `#${defaultHash}` : '');
	return `${destPath}${qs ? `?${qs}` : ''}${finalHash}`;
}

/**
 * Resolve a legacy address to its new Rail address, preserving query strings
 * and fragment hashes. Dual-use personal/supervisor paths pick the destination
 * that matches what the signed-in account can see in `nav`.
 */
export function resolveLegacyRedirect(
	pathname: string,
	search: Pick<URLSearchParams, 'toString'> | string = '',
	hash = '',
	nav: readonly NavArea[] = []
): string {
	const clean = pathname.replace(/\/+$/, '') || '/';
	const params = new URLSearchParams(typeof search === 'string' ? search : search.toString());

	// Root "/" -> highest available area
	if (clean === '/') {
		return appendRest(defaultHref(nav), params, hash);
	}

	// /settings?tab=<x> -> exact new Settings section/sub-page
	if (clean === '/settings') {
		const tab = (params.get('tab') ?? '').toLowerCase();
		const mapped = tab && Object.hasOwn(SETTINGS_TAB_MAP, tab) ? SETTINGS_TAB_MAP[tab] : undefined;
		if (mapped) {
			params.delete('tab');
			return appendRest(mapped, params, hash);
		}
		return appendRest('/admin/settings', params, hash);
	}

	// /security and /admin/settings/security/protection (?tab=...) -> single Security page
	if (clean === '/security' || clean === '/admin/settings/security/protection') {
		const tab = (params.get('tab') ?? '').toLowerCase();
		const mappedHash = tab && Object.hasOwn(SECURITY_TAB_HASH, tab) ? SECURITY_TAB_HASH[tab] : undefined;
		if (mappedHash) params.delete('tab');
		return appendRest(`/admin/settings/security${mappedHash ?? '#attack-protection'}`, params, hash);
	}

	// /system and /admin/settings/backup/system (?tab=...) -> single Backup and updates page
	if (clean === '/system' || clean === '/admin/settings/backup/system') {
		const tab = (params.get('tab') ?? '').toLowerCase();
		const mappedHash = tab && Object.hasOwn(SYSTEM_TAB_HASH, tab) ? SYSTEM_TAB_HASH[tab] : undefined;
		if (mappedHash) params.delete('tab');
		return appendRest(`/admin/settings/backup${mappedHash ?? '#system-updates'}`, params, hash);
	}

	// API tokens and webhooks share the Integrations page: their lists keep
	// their own place in the address (?tokens=all&tokens_page=, ?webhooks_page=)
	if (clean === '/tokens' || clean === '/admin/settings/integrations/tokens') {
		if (params.get('all') === '1') params.set('tokens', 'all');
		params.delete('all');
		const p = params.get('page');
		params.delete('page');
		if (p) params.set('tokens_page', p);
		return appendRest('/admin/settings/integrations#api-tokens', params, hash);
	}
	if (clean === '/integrations' && params.has('page')) {
		const p = params.get('page') ?? '';
		params.delete('page');
		params.set('webhooks_page', p);
		return appendRest('/admin/settings/integrations', params, hash);
	}

	// The event log is one of the two logs on the Logs page; its retention sits under More
	if (clean === '/logs' || clean === '/admin/settings/logs/events') {
		if (params.get('tab') === 'retention') {
			params.delete('tab');
			return appendRest('/admin/settings/logs?log=events#logs-more', params, hash);
		}
		return appendRest('/admin/settings/logs?log=events', params, hash);
	}

	// /chat/settings?tab=sms -> /admin/messaging/sms
	if (clean === '/chat/settings' && params.get('tab') === 'sms') {
		params.delete('tab');
		return appendRest('/admin/messaging/sms', params, hash);
	}

	// /call-rules?tab=emergency -> /admin/lines/emergency
	if (clean === '/call-rules' && params.get('tab') === 'emergency') {
		params.delete('tab');
		return appendRest('/admin/lines/emergency', params, hash);
	}

	// /voicemail: links with box/tab/message go to the full Voicemail settings/management view;
	// bare /voicemail opens Phone > Voicemail in the Quiet web caller
	if (clean === '/voicemail') {
		if (params.has('box') || params.has('tab') || params.has('message')) {
			return appendRest('/phone/voicemail/manage', params, hash);
		}
		return appendRest('/phone/voicemail', params, hash);
	}

	// Dual-use personal/supervisor or admin pages
	if (clean === '/calls') {
		const dest = navHasHref(nav, '/supervisor/calls') ? '/supervisor/calls' : '/phone/calls';
		return appendRest(dest, params, hash);
	}
	if (clean === '/recordings') {
		const dest = navHasHref(nav, '/supervisor/calls') ? '/supervisor/calls?recorded=1' : '/phone/recordings';
		return appendRest(dest, params, hash);
	}
	if (clean === '/transcripts') {
		const dest = navHasHref(nav, '/supervisor/calls')
			? '/supervisor/calls?transcript=1'
			: '/phone/transcripts';
		return appendRest(dest, params, hash);
	}
	if (clean === '/fax') {
		const dest = navHasHref(nav, '/supervisor/calls/faxes') ? '/supervisor/calls/faxes' : '/phone/fax';
		return appendRest(dest, params, hash);
	}
	if (clean === '/click-to-call') {
		// Pairing codes and personal setup live in Phone > Click to call; admins also have it in Settings
		const dest = navHasHref(nav, '/phone/click-to-call')
			? '/phone/click-to-call'
			: '/admin/settings/integrations#click-to-call';
		return appendRest(dest, params, hash);
	}

	// /devices/:id/keys -> Admin > Devices when the account can open it, else Phone
	if (/^\/devices\/[^/]+\/keys$/.test(clean)) {
		const prefix = navHasHref(nav, '/admin/devices') ? '/admin' : '/phone';
		return appendRest(`${prefix}${clean}`, params, hash);
	}

	// Exact static redirects
	const exact = Object.hasOwn(LEGACY_EXACT_MAP, clean) ? LEGACY_EXACT_MAP[clean] : undefined;
	if (exact) {
		return appendRest(exact, params, hash);
	}

	// Prefix deep links (/users/12 -> /admin/people/users/12, etc.)
	for (const [oldPrefix, newPrefix] of PREFIX_MAP) {
		if (clean.startsWith(oldPrefix)) {
			return appendRest(newPrefix + clean.slice(oldPrefix.length), params, hash);
		}
	}

	return appendRest(defaultHref(nav), params, hash);
}
