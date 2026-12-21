/**
 * NeoPBX hands its data to the shared UI kit (web-ui/kit, neo-stk/ui):
 * the signed-in person, the navigation, NeoPBX's logo and links, and what
 * saving a language, a theme or the accessibility settings means here.
 * The root layout calls setupNeoPBXKit() before anything draws; the unit
 * tests call it in tests/unit/setup.ts. Nothing here is read before the kit
 * asks, so a test's mock of one of these modules still works.
 */

import { saveAccessibility } from '#lib/api/accessibility.ts';
import { ApiError } from '#lib/api/client.ts';
import { t } from '#lib/i18n/i18n.svelte.ts';
import { link } from '#lib/nav.ts';
import { chooseLanguage } from '#lib/shell/language.ts';
import { logoAddress, logoPicture } from '#lib/shell/logo.ts';
import { signOut } from '#lib/shell/sign-out.ts';
import { chooseTheme } from '#lib/shell/theme-choice.ts';
import { avatarDirectory, refreshAvatarDirectory } from '#lib/state/avatars.svelte.ts';
import { homeBadge } from '#lib/state/home-badge.svelte.ts';
import { canWrite, session } from '#lib/state/session.svelte.ts';
import { DOCS_URL, REPO_URL } from '#lib/util/links.ts';
import { setupKit } from '#kit/kit/host.ts';

/** The keys NeoPBX keeps in the browser start with this; /console-boot.js reads neopbx_accessibility */
export const STORAGE_PREFIX = 'neopbx_';

/** The rail's logo: the uploaded one (Settings › Appearance), else NeoPBX's mark */
function railLogo(dark: boolean): string {
	const b = session.raw?.branding;
	const own = b ? logoAddress(b.logo_url) : '';
	if (own && b) return logoPicture(own, b.logo_dark_url, dark);
	return link(`/img/brand/mark-on-${dark ? 'dark' : 'light'}.svg`);
}

export function setupNeoPBXKit(): void {
	setupKit({
		storagePrefix: STORAGE_PREFIX,
		appName: () => session.appName,
		serverName: () => session.serverName,
		appVersion: () => session.appVersion,
		railLogo: (dark) => railLogo(dark),
		helpLinks: () => [
			{ href: DOCS_URL, icon: 'menu_book', label: t('help.panel.link_docs') },
			{ href: REPO_URL, icon: 'code', label: t('help.panel.link_repo') },
			{
				href: `${DOCS_URL}/project/accessibility`,
				icon: 'fact_check',
				label: t('help.panel.link_accessibility')
			}
		],
		nav: () => session.nav,
		areaOrder: ['admin', 'supervisor', 'phone'],
		exactPaths: ['/', '/admin'],
		fallbackHref: '/phone',
		// Admin Home's attention count, beside Home in the Admin area
		entryBadge: (area, entry) => (area.id === 'admin' && entry.href === '/admin' ? homeBadge.count : 0),
		user: () => {
			const u = session.user;
			return u
				? {
						id: u.id,
						username: u.username,
						displayName: u.display_name,
						roleLabel: u.role_label,
						avatarVersion: u.avatar_version
					}
				: null;
		},
		canWrite: (permission) => canWrite(permission),
		isOwner: () => session.isOwner,
		accountHref: '/account',
		avatarUrl: (id, version) =>
			`/api/users/${encodeURIComponent(id)}/avatar?v=${encodeURIComponent(version)}`,
		avatars: {
			get versions() {
				return avatarDirectory.versions;
			},
			get ids() {
				return avatarDirectory.ids;
			},
			refresh: () => refreshAvatarDirectory()
		},
		loadStrings: async (code) => {
			const res = await fetch(`/api/console/strings/${encodeURIComponent(code)}`, {
				credentials: 'same-origin',
				headers: { Accept: 'application/json' }
			});
			if (!res.ok) throw new Error(`HTTP ${res.status}`);
			return (await res.json()) as Record<string, unknown>;
		},
		chooseLanguage: (code) => chooseLanguage(code),
		chooseTheme: (choice) => chooseTheme(choice),
		signOut: () => signOut(),
		saveA11y: (settings) => saveAccessibility(settings),
		readError: (err) => {
			if (!(err instanceof ApiError)) return null;
			const field =
				err.data && typeof err.data === 'object' ? (err.data as { field?: unknown }).field : undefined;
			return { message: err.message, field: typeof field === 'string' && field ? field : null };
		}
	});
}
