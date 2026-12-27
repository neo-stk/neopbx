/**
 * /api/console/*: what the console needs before it can draw a page. The
 * shapes are written down for the server in web-ui/API-NEEDS.md.
 */

import * as v from 'valibot';
import { PasswordPolicy } from './password-policy.ts';
import { Ok, api, wrapped, TimeMsSet } from './client.ts';
import { AccessibilitySaved } from './accessibility.ts';

/** A sub-page of a navigation entry, shown as a tab under the page title or a Settings section */
export const NavTab = v.object({
	id: v.string(),
	/** Its address without the base: "/admin/people/extensions" */
	href: v.string(),
	/** Its name in the console language */
	text: v.string(),
	/** More words the search finds it by */
	keywords: v.string()
});
export type NavTab = v.InferOutput<typeof NavTab>;

/** One entry in an area's flat menu list */
export const NavEntry = v.object({
	id: v.string(),
	/** Its landing address without the base */
	href: v.string(),
	/** Its name in the console language */
	text: v.string(),
	/** More words the search finds it by */
	keywords: v.string(),
	/** Sub-pages shown as a tab row under the page title (or side list on Settings) */
	tabs: v.array(NavTab)
});
export type NavEntry = v.InferOutput<typeof NavEntry>;

/** One area on the far-left rail (phone, supervisor, admin); only sent when the account may open it */
export const NavArea = v.object({
	id: v.string(),
	icon: v.string(),
	text: v.string(),
	href: v.string(),
	entries: v.array(NavEntry)
});
export type NavArea = v.InferOutput<typeof NavArea>;

export const Language = v.object({
	code: v.string(),
	name: v.string(),
	native: v.string(),
	flag: v.string(),
	rtl: v.boolean()
});

const Palette = v.nullable(v.record(v.string(), v.string()));

/**
 * The person's panel access policy: each section's level, which page
 * belongs to which section (path exact, or prefix with its sub-pages), and
 * the read and write permission each section stands for.
 */
export const PanelAccess = v.object({
	sections: v.record(v.string(), v.picklist(['none', 'read', 'write'])),
	pages: v.array(
		v.object({ path: v.optional(v.string()), prefix: v.optional(v.string()), section: v.string() })
	),
	catalog: v.array(v.object({ key: v.string(), read: v.nullable(v.string()), write: v.nullable(v.string()) }))
});
export type PanelAccess = v.InferOutput<typeof PanelAccess>;

/** When the session signs the person out, as the session guard reads it */
export const SessionPolicy = v.object({
	idle_timeout_ms: v.number(),
	warn_before_ms: v.number(),
	/** 0: no fixed end */
	max_age_ms: v.number()
});
export type SessionPolicy = v.InferOutput<typeof SessionPolicy>;

export const Bootstrap = v.object({
	user: v.object({
		id: v.string(),
		username: v.string(),
		/** First and last name, else the username */
		display_name: v.string(),
		role: v.string(),
		/** The role's name in the console language (a custom role's own name) */
		role_label: v.string(),
		preferred_language: v.nullable(v.string()),
		/** Changes when the picture changes; null without a picture */
		avatar_version: v.nullable(v.string()),
		/** The account's accessibility settings, null when it never saved any */
		accessibility: v.nullable(AccessibilitySaved),
		/** How the person reads dates and numbers: IANA zone ('' for the browser's), Formats, Clock */
		time_zone: v.string(),
		formats: v.string(),
		clock: v.string(),
		/** The account's own theme: '' follows the console's default */
		theme: v.string()
	}),
	permissions: v.array(v.string()),
	/** Where the permissions hold: every department, or per department of a membership */
	grants: v.object({
		everywhere: v.array(v.string()),
		departments: v.array(v.object({ id: v.string(), name: v.string(), permissions: v.array(v.string()) }))
	}),
	access: v.nullable(PanelAccess),
	/** The owner: every permission, whatever the role table says */
	is_owner: v.boolean(),
	nav: v.array(NavArea),
	lang: v.object({
		code: v.string(),
		dir: v.picklist(['ltr', 'rtl']),
		strings_url: v.string(),
		available: v.array(Language)
	}),
	branding: v.object({
		app_name: v.string(),
		app_description: v.string(),
		theme_mode: v.string(),
		/** An uploaded logo for light backgrounds ('' for the NeoPBX logo) */
		logo_url: v.string(),
		/** The logo for dark backgrounds, shown instead while the console is dark ('' for none) */
		logo_dark_url: v.string(),
		footer_text: v.string(),
		revision: v.string()
	}),
	palettes: v.object({ light: Palette, dark: Palette }),
	session_policy: SessionPolicy,
	csrf_token: v.string(),
	app_version: v.string(),
	/** The server's time zone: schedules, backups and reports count their days in it */
	server_time_zone: v.string(),
	/** Settings › General: the server's name ('' for none), default formats and clock ('' for none) */
	server_name: v.string(),
	/** The server can send mail; links go by mail only then */
	mail_ready: v.optional(v.boolean(), false),
	/** The rules a new password must meet */
	password_policy: v.optional(PasswordPolicy),
	default_formats: v.string(),
	default_clock: v.string(),
	/** The Formats locales Your account › Preferences offers */
	formats_locales: v.array(v.string()),
	/** Only while an admin views the console as this account (Sign in as) */
	impersonation: v.nullable(
		v.object({
			admin_username: v.string(),
			/** The admin's first and last name, else the username */
			admin_display_name: v.string(),
			reason: v.string(),
			started_at: TimeMsSet,
			expires_at: TimeMsSet,
			can_extend: v.boolean(),
			server_now: TimeMsSet,
			/** Permissions of the person this session lacks, as the admin lacks them */
			left_out: v.array(v.string())
		})
	)
});
export type Bootstrap = v.InferOutput<typeof Bootstrap>;

export function getBootstrap(): Promise<Bootstrap> {
	return api(wrapped(Bootstrap), '/api/console/bootstrap');
}

/** Save the console language on the account (and in the language cookie) */
export function saveLanguage(code: string): Promise<unknown> {
	return api(Ok, '/api/console/language', { method: 'PUT', body: { code } });
}
