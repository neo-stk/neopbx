/**
 * The places settings live in, and the rules for their URLs (no DOM, unit
 * tested).
 *
 * A place is a tab of the Settings page (/settings?tab=<name>, General
 * without a tab) or a page of its own (Your account). The settings list
 * (search-index.ts), both searches and the links into settings go by
 * place. #<element-id> in an address points at one setting.
 *
 * The console starts with General and Your account; a feature that adds a
 * tab or a page of settings adds it here.
 */

import { SEARCH_INDEX, TAB_IDS } from './search-index.ts';

export const TABS = [
	'general',
	'appearance',
	'network',
	'media',
	'certificates',
	'calling',
	'signin',
	'sso',
	'directory',
	'mail',
	'fax',
	'backups',
	'recordings',
	'speech'
] as const;
export type TabId = (typeof TABS)[number];

/** The permission each tab needs: the server settings, the sign-in integrations, or the backups */
export const TAB_NEED: Readonly<Record<TabId, string>> = {
	general: 'server.config',
	appearance: 'server.config',
	network: 'server.config',
	media: 'server.config',
	certificates: 'server.config',
	calling: 'server.config',
	signin: 'server.config',
	sso: 'integration.view',
	directory: 'integration.view',
	mail: 'server.config',
	fax: 'server.config',
	backups: 'backup.view',
	recordings: 'server.config',
	speech: 'server.config'
};

/** The permissions that open the Settings page at all */
export const SETTINGS_NEEDS: readonly string[] = [...new Set(Object.values(TAB_NEED))];

/** The tab's name: page title, breadcrumb and search results */
export const TAB_TITLE: Readonly<Record<TabId, string>> = {
	general: 'settings.tab_general',
	appearance: 'settings.tab_appearance',
	network: 'settings.tab_network',
	media: 'settings.tab_media',
	certificates: 'settings.tab_certificates',
	calling: 'settings.tab_calling',
	signin: 'settings.tab_signin',
	sso: 'settings.tab_sso',
	directory: 'settings.tab_directory',
	mail: 'settings.tab_mail',
	fax: 'settings.tab_fax',
	backups: 'settings.tab_backups',
	recordings: 'settings.tab_recordings',
	speech: 'settings.tab_speech'
};

const TAB_DESC: Readonly<Record<TabId, string>> = {
	general: 'settings.page.general_desc',
	appearance: 'settings.page.appearance_desc',
	network: 'settings.page.network_desc',
	media: 'settings.page.media_desc',
	certificates: 'settings.page.certificates_desc',
	calling: 'settings.page.calling_desc',
	signin: 'settings.page.signin_desc',
	sso: 'settings.page.sso_desc',
	directory: 'settings.page.directory_desc',
	mail: 'settings.page.mail_desc',
	fax: 'settings.page.fax_desc',
	backups: 'settings.page.backups_desc',
	recordings: 'settings.page.recordings_desc',
	speech: 'settings.page.speech_desc'
};

/**
 * Pages of settings outside Settings: where they are, their name, the
 * section of the sidebar they are in ('' for none, as Your account, which
 * the account menu opens) and what they need: '' for every account, a
 * permission, or 'owner'
 */
/** The address of each Settings tab: the page of its section, which holds every tab of it */
export const TAB_HREF: Readonly<Record<TabId, string>> = {
	general: '/admin/settings/server',
	appearance: '/admin/settings/server',
	calling: '/admin/settings/server',
	network: '/admin/settings/network',
	media: '/admin/settings/network',
	certificates: '/admin/settings/network',
	signin: '/admin/settings/security',
	sso: '/admin/settings/security',
	directory: '/admin/settings/security',
	mail: '/admin/settings/mail',
	fax: '/admin/settings/mail',
	backups: '/admin/settings/backup',
	recordings: '/admin/settings/recording',
	speech: '/admin/settings/recording'
};

export const PAGES = {
	account: { href: '/account', title: 'account.title', section: '', need: '' },
	security: {
		href: '/admin/settings/security',
		title: 'server.nav.settings_security',
		section: 'server.nav.settings',
		need: 'server.config'
	},
	system: {
		href: '/admin/settings/backup',
		title: 'server.nav.settings_backup',
		section: 'server.nav.settings',
		need: 'server.config'
	},
	voicemail: {
		href: '/admin/incoming-calls/voicemail?tab=settings',
		title: 'server.nav.shared_voicemail',
		section: 'server.nav.entry_incoming_calls',
		need: 'server.config'
	},
	integrations: {
		href: '/admin/settings/integrations',
		title: 'server.nav.settings_integrations',
		section: 'server.nav.settings',
		need: 'server.config'
	}
} as const satisfies Record<string, { href: string; title: string; section: string; need: string }>;
export type PageId = keyof typeof PAGES;

export type PlaceId = TabId | PageId;

/** The sentence under the title */
export function tabDescKey(tab: TabId): string {
	return TAB_DESC[tab];
}

export function isTab(name: string | null | undefined): name is TabId {
	return !!name && (TABS as readonly string[]).includes(name);
}

export function isPage(name: string | null | undefined): name is PageId {
	return !!name && Object.hasOwn(PAGES, name);
}

export function isPlace(name: string | null | undefined): name is PlaceId {
	return isTab(name) || isPage(name);
}

/** ?tab= value to a tab: case does not matter, anything else is General */
export function parseTab(raw: string | null | undefined): TabId {
	const name = String(raw ?? '').toLowerCase();
	return isTab(name) ? name : 'general';
}

export function tabAllowed(tab: TabId, can: (permission: string) => boolean): boolean {
	return can(TAB_NEED[tab]);
}

/** The tab to show: the one asked for when allowed, else the first allowed one */
export function allowedTab(asked: TabId, can: (permission: string) => boolean): TabId {
	if (tabAllowed(asked, can)) return asked;
	return TABS.find((tab) => tabAllowed(tab, can)) ?? asked;
}

/**
 * Whether a person may open a place: a tab by tabAllowed, a page by what
 * it needs (nothing, a permission, or the owner)
 */
export function placeAllowed(place: PlaceId, can: (permission: string) => boolean, owner = false): boolean {
	if (!isPage(place)) return tabAllowed(place, can);
	const need: string = PAGES[place].need;
	if (need === '') return true;
	if (need === 'owner') return owner;
	return can(need);
}

/** The place's name: the tab title or the page title */
export function placeTitle(place: PlaceId): string {
	return isPage(place) ? PAGES[place].title : TAB_TITLE[place];
}

/** "#mail-host" → "mail-host" (decoded; a broken escape stays as it is) */
export function decodeHash(hash: string): string {
	const raw = hash.replace(/^#/, '');
	try {
		return decodeURIComponent(raw);
	} catch {
		return raw;
	}
}

let idPlace: Map<string, PlaceId> | null = null;

/** The tab or page that holds an element id, or null when none has it */
export function placeOfId(id: string): PlaceId | null {
	if (!idPlace) {
		idPlace = new Map();
		for (const [place, ids] of Object.entries(TAB_IDS)) {
			if (!isPlace(place)) continue;
			for (const one of ids.split(' ')) if (one) idPlace.set(one, place);
		}
		for (const row of SEARCH_INDEX) if (isPlace(row[0]) && !idPlace.has(row[1])) idPlace.set(row[1], row[0]);
	}
	return idPlace.get(id) ?? null;
}

/** The query string for a tab: General has none */
export function tabSearch(tab: TabId, rest?: URLSearchParams): string {
	const q = new URLSearchParams(rest);
	if (tab === 'general') q.delete('tab');
	else q.set('tab', tab);
	const s = q.toString();
	return s ? `?${s}` : '';
}

/** The address of a place, with #<id> when given (without the base) */
export function placeHref(place: PlaceId, id?: string): string {
	const hash = id ? `#${encodeURIComponent(id)}` : '';
	return isPage(place) ? `${PAGES[place].href}${hash}` : `${TAB_HREF[place]}${hash}`;
}
