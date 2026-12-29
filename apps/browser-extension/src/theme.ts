/**
 * Safe theme token parsing, contrast checks, caching, and CSS custom property
 * injection for the browser extension's own pages (popup, options, confirm).
 * Only validated #rrggbb colours, pixel radii, and light/dark modes are kept;
 * raw server CSS is never injected into the extension origin.
 */

export interface ExtensionThemePalette {
	bg: string;
	text: string;
	muted: string;
	rule: string;
	accent: string;
	accentText: string;
	ok: string;
	danger: string;
	field: string;
}

export interface ExtensionTheme {
	revision: string;
	mode: 'light' | 'dark' | 'system';
	radius: string;
	appName: string;
	light: ExtensionThemePalette;
	dark: ExtensionThemePalette;
}

const DEFAULT_LIGHT: ExtensionThemePalette = {
	bg: '#ffffff',
	text: '#141616',
	muted: '#5b6366',
	rule: '#d9dedf',
	accent: '#1b62cf',
	accentText: '#ffffff',
	ok: '#1a7f37',
	danger: '#b42318',
	field: '#ffffff'
};

const DEFAULT_DARK: ExtensionThemePalette = {
	bg: '#141616',
	text: '#e8ecec',
	muted: '#a3abae',
	rule: '#343a3c',
	accent: '#58a6ff',
	accentText: '#0b1220',
	ok: '#4ac26b',
	danger: '#ff7b72',
	field: '#1d2122'
};

const RE_HEX6 = /^#[0-9a-f]{6}$/i;
const RE_RADIUS = /^(?:0|[0-9]{1,2}(?:\.[0-9]+)?px)$/;
const STYLE_ID = 'neopbx-theme';

const isRecord = (v: unknown): v is Record<string, unknown> => typeof v === 'object' && v !== null;

function hex(v: unknown): string {
	if (typeof v !== 'string') return '';
	const s = v.trim().toLowerCase();
	return RE_HEX6.test(s) ? s : '';
}

function luminance(h: string): number {
	const r = parseInt(h.slice(1, 3), 16) / 255;
	const g = parseInt(h.slice(3, 5), 16) / 255;
	const b = parseInt(h.slice(5, 7), 16) / 255;
	const lin = (c: number) => (c <= 0.03928 ? c / 12.92 : Math.pow((c + 0.055) / 1.055, 2.4));
	return 0.2126 * lin(r) + 0.7152 * lin(g) + 0.0722 * lin(b);
}

export function contrastRatio(fg: string, bg: string): number {
	const l1 = luminance(fg);
	const l2 = luminance(bg);
	return (Math.max(l1, l2) + 0.05) / (Math.min(l1, l2) + 0.05);
}

function pickAccentText(accent: string): string {
	const white = contrastRatio('#ffffff', accent);
	const dark = contrastRatio('#0b1220', accent);
	if (white >= 4.5 && white >= dark) return '#ffffff';
	if (dark >= 4.5) return '#0b1220';
	return white >= dark ? '#ffffff' : '#0b1220';
}

function parsePalette(raw: unknown, fallback: ExtensionThemePalette): ExtensionThemePalette | null {
	if (!isRecord(raw)) return null;
	const bg = hex(raw.bgPrimary);
	const text = hex(raw.textPrimary);
	const muted = hex(raw.textSecondary);
	const accent = hex(raw.accentBlue);
	if (!bg || !text || !muted || !accent) return null;
	if (contrastRatio(text, bg) < 4.5 || contrastRatio(muted, bg) < 4.5) return null;
	return {
		bg,
		text,
		muted,
		rule: hex(raw.borderSecondary) || fallback.rule,
		accent,
		accentText: pickAccentText(accent),
		ok: hex(raw.accentGreen) || fallback.ok,
		danger: hex(raw.accentRed) || fallback.danger,
		field: hex(raw.bgElevated) || bg
	};
}

function parseRadius(raw: unknown): string {
	if (typeof raw !== 'string') return '4px';
	const s = raw.trim().toLowerCase();
	if (!RE_RADIUS.test(s)) return '4px';
	if (s === '0') return '0';
	const px = parseFloat(s);
	return Number.isFinite(px) && px >= 0 && px <= 16 ? s : '4px';
}

function parseMode(raw: unknown): 'light' | 'dark' | 'system' {
	return raw === 'light' || raw === 'dark' || raw === 'system' ? raw : 'system';
}

/** Parses a GET /api/theme/active `data` payload into validated extension tokens. */
export function parseActiveTheme(data: unknown): ExtensionTheme | null {
	if (!isRecord(data) || data.source !== 'package') return null;
	const palettes = isRecord(data.palettes) ? data.palettes : null;
	if (!palettes) return null;
	const light = parsePalette(palettes.light, DEFAULT_LIGHT);
	const dark = parsePalette(palettes.dark, DEFAULT_DARK);
	if (!light || !dark) return null;
	const tokens = isRecord(data.tokens) ? data.tokens : null;
	const lightTok = tokens && isRecord(tokens.light) ? tokens.light : null;
	return {
		revision: typeof data.revision === 'string' ? data.revision.slice(0, 64) : '',
		mode: parseMode(data.theme_mode),
		radius: parseRadius(lightTok?.radius),
		appName: typeof data.app_name === 'string' ? data.app_name.trim().slice(0, 64) : '',
		light,
		dark
	};
}

function varsBlock(p: ExtensionThemePalette, radius: string): string {
	return [
		`--bg:${p.bg}`,
		`--text:${p.text}`,
		`--muted:${p.muted}`,
		`--rule:${p.rule}`,
		`--accent:${p.accent}`,
		`--accent-text:${p.accentText}`,
		`--ok:${p.ok}`,
		`--danger:${p.danger}`,
		`--field:${p.field}`,
		`--radius:${radius}`
	].join(';');
}

/** Renders validated CSS custom properties for the extension pages. */
export function renderExtensionThemeCSS(theme: ExtensionTheme | null): string {
	if (!theme) return '';
	if (theme.mode === 'dark') {
		return `:root{color-scheme:dark;${varsBlock(theme.dark, theme.radius)}}`;
	}
	if (theme.mode === 'light') {
		return `:root{color-scheme:light;${varsBlock(theme.light, theme.radius)}}`;
	}
	return [
		`:root{color-scheme:light dark;${varsBlock(theme.light, theme.radius)}}`,
		`@media (prefers-color-scheme:dark){:root{${varsBlock(theme.dark, theme.radius)}}}`
	].join('\n');
}

/** Applies or clears the validated theme stylesheet via textContent. */
export function applyExtensionTheme(doc: Document, theme: ExtensionTheme | null): void {
	const existing = doc.getElementById(STYLE_ID);
	if (!theme) {
		existing?.remove();
		return;
	}
	const css = renderExtensionThemeCSS(theme);
	if (!css) {
		existing?.remove();
		return;
	}
	const style = existing instanceof HTMLStyleElement ? existing : doc.createElement('style');
	style.id = STYLE_ID;
	style.textContent = css;
	if (!existing && doc.head) doc.head.appendChild(style);
}

/** Serializes a validated ExtensionTheme for storage. */
export function serializeTheme(theme: ExtensionTheme | null): string {
	return theme ? JSON.stringify(theme) : '';
}

function validateStoredPalette(raw: unknown): ExtensionThemePalette | null {
	if (!isRecord(raw)) return null;
	const bg = hex(raw.bg);
	const text = hex(raw.text);
	const muted = hex(raw.muted);
	const rule = hex(raw.rule);
	const accent = hex(raw.accent);
	const accentText = hex(raw.accentText);
	const ok = hex(raw.ok);
	const danger = hex(raw.danger);
	const field = hex(raw.field);
	if (!bg || !text || !muted || !rule || !accent || !accentText || !ok || !danger || !field) return null;
	if (contrastRatio(text, bg) < 4.5 || contrastRatio(muted, bg) < 4.5) return null;
	return { bg, text, muted, rule, accent, accentText, ok, danger, field };
}

/** Deserializes and re-validates a cached ExtensionTheme from storage. */
export function deserializeTheme(raw: string): ExtensionTheme | null {
	if (!raw) return null;
	try {
		const parsed = JSON.parse(raw) as unknown;
		if (!isRecord(parsed)) return null;
		const light = validateStoredPalette(parsed.light);
		const dark = validateStoredPalette(parsed.dark);
		if (!light || !dark) return null;
		return {
			revision: typeof parsed.revision === 'string' ? parsed.revision.slice(0, 64) : '',
			mode: parseMode(parsed.mode),
			radius: parseRadius(parsed.radius),
			appName: typeof parsed.appName === 'string' ? parsed.appName.trim().slice(0, 64) : '',
			light,
			dark
		};
	} catch {
		return null;
	}
}
