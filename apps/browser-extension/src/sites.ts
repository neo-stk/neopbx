/**
 * Where the extension finds numbers. By default only on sites the person
 * switched on, each one an optional host permission the browser asked
 * for (mode "allow"). In mode "all" the person granted every site once,
 * and blocked sites are left out. The server's own pages never get links.
 */

export type Mode = 'allow' | 'all';

/** Every site, as the browser asks for it in mode all. */
export const ALL_SITES = ['http://*/*', 'https://*/*'];

/** The origin of a page that can get links: http or https only. */
export function originOf(url: string | undefined): string | null {
	if (!url) return null;
	try {
		const u = new URL(url);
		return u.protocol === 'https:' || u.protocol === 'http:' ? u.origin : null;
	} catch {
		return null;
	}
}

/** The host permission pattern of an origin: "https://example.com/*". */
export const patternOf = (origin: string) => `${origin}/*`;

/** The pattern that matches a host on any scheme: "*://example.com/*". */
export const hostPattern = (host: string) => `*://${host}/*`;

/** The origin a granted pattern stands for, or null for a wildcard. */
export function originOfPattern(pattern: string): string | null {
	const m = /^(https?):\/\/([^/*]+)\/\*$/.exec(pattern);
	return m ? `${m[1]}://${m[2]}` : null;
}

/** A site as people type it into the block list: "example.com", "https://www.example.com/x" gives the host. */
export function hostOfInput(input: string): string | null {
	const t = input.trim().toLowerCase();
	if (!t) return null;
	try {
		const u = new URL(/^[a-z]+:\/\//.test(t) ? t : `https://${t}`);
		return /^[a-z0-9.-]+(:\d+)?$/.test(u.host) && u.host.includes('.') ? u.host : null;
	} catch {
		return null;
	}
}

export interface SiteSettings {
	mode: Mode;
	/** Hosts that never get links in mode all */
	blocked: string[];
}

/** Whether the browser granted every site. */
export function grantsAll(granted: readonly string[]): boolean {
	return (
		ALL_SITES.every((p) => granted.includes(p)) ||
		granted.includes('<all_urls>') ||
		granted.includes('*://*/*')
	);
}

/**
 * The mode that counts now: when the person took the grant for every site
 * back in the browser's settings, mode all works as mode allow.
 */
export function modeNow(s: SiteSettings, granted: readonly string[]): Mode {
	return s.mode === 'all' && grantsAll(granted) ? 'all' : 'allow';
}

/** Whether a page of this origin gets links now. */
export function siteEnabled(
	origin: string,
	s: SiteSettings,
	granted: readonly string[],
	server: string | null
): boolean {
	if (origin === server) return false;
	const host = new URL(origin).host;
	if (modeNow(s, granted) === 'all') return !s.blocked.includes(host);
	return granted.includes(patternOf(origin));
}

/** The sites switched on in mode allow: the granted origins without the server's. */
export function allowedOrigins(granted: readonly string[], server: string | null): string[] {
	return granted
		.map(originOfPattern)
		.filter((o): o is string => o !== null && o !== server)
		.sort();
}

/**
 * The registration of the content script: which pages it runs on, or
 * null when it runs on none.
 */
export function scriptMatches(
	s: SiteSettings,
	granted: readonly string[],
	server: string | null
): { matches: string[]; excludeMatches: string[] } | null {
	const serverHost = server ? new URL(server).host : null;
	const exclude = [...s.blocked, ...(serverHost ? [serverHost] : [])].map(hostPattern);
	if (modeNow(s, granted) === 'all') return { matches: ALL_SITES, excludeMatches: [...new Set(exclude)] };
	const matches = allowedOrigins(granted, server).map(patternOf);
	return matches.length ? { matches, excludeMatches: [] } : null;
}
