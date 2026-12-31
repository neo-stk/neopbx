/**
 * Safe theme token parsing, contrast checks, and CSS custom property injection
 * for the desktop app's native pages (setup, incoming, link-confirm, pickers,
 * and offline). Only validated #rrggbb colours, pixel radii, and light/dark
 * modes are accepted; raw server CSS is never injected into Electron pages.
 */

export interface DesktopThemePalette {
	bg: string;
	canvas: string;
	raised: string;
	fill: string;
	hover: string;
	pressed: string;
	ink: string;
	ink2: string;
	ink3: string;
	inverse: string;
	line: string;
	lineStrong: string;
	tint: string;
	lime: string;
	limeHover: string;
	limePressed: string;
	onLime: string;
	limeInk: string;
	red: string;
	redHover: string;
	redPressed: string;
	onRed: string;
	amber: string;
	focus: string;
}

export interface DesktopTheme {
	revision: string;
	appName: string;
	mode: 'light' | 'dark' | 'system';
	radiusS: string;
	radiusM: string;
	radiusL: string;
	light: DesktopThemePalette;
	dark: DesktopThemePalette;
}

const DEFAULT_LIGHT: DesktopThemePalette = {
	bg: '#ffffff',
	canvas: '#eff1ed',
	raised: '#ffffff',
	fill: '#f3f5f2',
	hover: '#eef1ec',
	pressed: '#e1e6de',
	ink: '#1b1e1f',
	ink2: '#59615d',
	ink3: '#8b938e',
	inverse: '#ffffff',
	line: '#e4e8e2',
	lineStrong: '#cdd3cb',
	tint: '#f6f9f1',
	lime: '#4d8f06',
	limeHover: '#58a00b',
	limePressed: '#5fa814',
	onLime: '#141616',
	limeInk: '#3a7104',
	red: '#c0272d',
	redHover: '#a82127',
	redPressed: '#931c21',
	onRed: '#ffffff',
	amber: '#9a5b00',
	focus: '#1f6feb'
};

const DEFAULT_DARK: DesktopThemePalette = {
	bg: '#141616',
	canvas: '#0c0e0e',
	raised: '#1b1e1e',
	fill: '#1e2222',
	hover: '#232828',
	pressed: '#2c3232',
	ink: '#e4e7e7',
	ink2: '#a3abaa',
	ink3: '#6c7574',
	inverse: '#141616',
	line: '#2b3231',
	lineStrong: '#3d4645',
	tint: '#171c14',
	lime: '#a3e635',
	limeHover: '#b2ee55',
	limePressed: '#bdf26b',
	onLime: '#141616',
	limeInk: '#a3e635',
	red: '#d93036',
	redHover: '#c62a30',
	redPressed: '#b2252a',
	onRed: '#ffffff',
	amber: '#f0a43a',
	focus: '#58a6ff'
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

function parseRadius(raw: unknown, fallback: string): string {
	if (typeof raw !== 'string') return fallback;
	const s = raw.trim().toLowerCase();
	if (!RE_RADIUS.test(s)) return fallback;
	if (s === '0') return '0';
	const px = parseFloat(s);
	return Number.isFinite(px) && px >= 0 && px <= 16 ? s : fallback;
}

function parseMode(raw: unknown): 'light' | 'dark' | 'system' {
	return raw === 'light' || raw === 'dark' || raw === 'system' ? raw : 'system';
}

function parsePalette(
	callerRaw: unknown,
	palRaw: unknown,
	fallback: DesktopThemePalette
): DesktopThemePalette {
	const c = isRecord(callerRaw) ? callerRaw : {};
	const p = isRecord(palRaw) ? palRaw : {};
	const out: DesktopThemePalette = {
		bg: hex(c.bg) || hex(p.bgPrimary) || fallback.bg,
		canvas: hex(c.canvas) || hex(p.bgSecondary) || fallback.canvas,
		raised: hex(c.raised) || hex(p.bgElevated) || fallback.raised,
		fill: hex(c.fill) || hex(p.bgTertiary) || fallback.fill,
		hover: hex(c.hover) || fallback.hover,
		pressed: hex(c.pressed) || fallback.pressed,
		ink: hex(c.ink) || hex(p.textPrimary) || fallback.ink,
		ink2: hex(c.ink_2) || hex(p.textSecondary) || fallback.ink2,
		ink3: hex(c.ink_3) || fallback.ink3,
		inverse: hex(c.bg) || hex(p.bgPrimary) || fallback.inverse,
		line: hex(c.line) || hex(p.borderSecondary) || fallback.line,
		lineStrong: hex(c.line_strong) || hex(p.borderPrimary) || fallback.lineStrong,
		tint: hex(c.tint) || fallback.tint,
		lime: hex(c.lime) || fallback.lime,
		limeHover: hex(c.lime_hover) || hex(c.lime) || fallback.limeHover,
		limePressed: hex(c.lime_pressed) || hex(c.lime_hover) || hex(c.lime) || fallback.limePressed,
		onLime: hex(c.on_lime) || fallback.onLime,
		limeInk: hex(c.lime_ink) || fallback.limeInk,
		red: hex(c.red) || hex(p.accentRed) || fallback.red,
		redHover: hex(c.red_hover) || hex(c.red) || fallback.redHover,
		redPressed: hex(c.red_pressed) || hex(c.red_hover) || hex(c.red) || fallback.redPressed,
		onRed: hex(c.on_red) || fallback.onRed,
		amber: hex(c.amber) || hex(p.accentYellow) || fallback.amber,
		focus: hex(c.focus) || hex(p.accentBlue) || fallback.focus
	};
	if (contrastRatio(out.ink, out.bg) < 4.5) {
		out.bg = fallback.bg;
		out.ink = fallback.ink;
		out.inverse = fallback.inverse;
	}
	if (contrastRatio(out.onLime, out.lime) < 4.5) {
		out.lime = fallback.lime;
		out.limeHover = fallback.limeHover;
		out.limePressed = fallback.limePressed;
		out.onLime = fallback.onLime;
	} else {
		if (contrastRatio(out.onLime, out.limeHover) < 4.5) out.limeHover = out.lime;
		if (contrastRatio(out.onLime, out.limePressed) < 4.5) out.limePressed = out.limeHover;
	}
	if (contrastRatio(out.onRed, out.red) < 4.5) {
		out.red = fallback.red;
		out.redHover = fallback.redHover;
		out.redPressed = fallback.redPressed;
		out.onRed = fallback.onRed;
	} else {
		if (contrastRatio(out.onRed, out.redHover) < 4.5) out.redHover = out.red;
		if (contrastRatio(out.onRed, out.redPressed) < 4.5) out.redPressed = out.redHover;
	}
	return out;
}

/** Parses a GET /api/theme/active `data` payload into validated desktop tokens. */
export function parseDesktopTheme(data: unknown): DesktopTheme | null {
	if (!isRecord(data) || data.source !== 'package') return null;
	const palettes = isRecord(data.palettes) ? data.palettes : null;
	if (!palettes) return null;
	const caller = isRecord(data.caller) ? data.caller : null;
	const tokens = isRecord(data.tokens) ? data.tokens : null;
	const lightTok = tokens && isRecord(tokens.light) ? tokens.light : null;
	const lightCaller = caller && isRecord(caller.light) ? caller.light : null;
	return {
		revision: typeof data.revision === 'string' ? data.revision.slice(0, 64) : '',
		appName: typeof data.app_name === 'string' ? data.app_name.trim().slice(0, 64) : '',
		mode: parseMode(data.theme_mode),
		radiusS: parseRadius(lightCaller?.radius_s ?? lightTok?.radius_s ?? lightTok?.radius, '8px'),
		radiusM: parseRadius(lightCaller?.radius_m ?? lightTok?.radius_m ?? lightTok?.radius, '12px'),
		radiusL: parseRadius(lightCaller?.radius_l ?? lightTok?.radius_l ?? lightTok?.radius, '16px'),
		light: parsePalette(caller?.light, palettes.light, DEFAULT_LIGHT),
		dark: parsePalette(caller?.dark, palettes.dark, DEFAULT_DARK)
	};
}

function varsBlock(p: DesktopThemePalette, rS: string, rM: string, rL: string): string {
	return [
		`--bg:${p.bg}`,
		`--canvas:${p.canvas}`,
		`--raised:${p.raised}`,
		`--fill:${p.fill}`,
		`--hover:${p.hover}`,
		`--pressed:${p.pressed}`,
		`--ink:${p.ink}`,
		`--ink-2:${p.ink2}`,
		`--ink-3:${p.ink3}`,
		`--inverse:${p.inverse}`,
		`--line:${p.line}`,
		`--line-strong:${p.lineStrong}`,
		`--tint:${p.tint}`,
		`--lime:${p.lime}`,
		`--lime-hover:${p.limeHover}`,
		`--lime-pressed:${p.limePressed}`,
		`--on-lime:${p.onLime}`,
		`--lime-ink:${p.limeInk}`,
		`--red:${p.red}`,
		`--red-hover:${p.redHover}`,
		`--red-pressed:${p.redPressed}`,
		`--on-red:${p.onRed}`,
		`--amber:${p.amber}`,
		`--focus:${p.focus}`,
		`--radius-s:${rS}`,
		`--radius-m:${rM}`,
		`--radius-l:${rL}`
	].join(';');
}

/** Renders validated CSS custom properties for desktop native pages. */
export function renderDesktopThemeCSS(theme: DesktopTheme | null): string {
	if (!theme) return '';
	if (theme.mode === 'dark') {
		return `:root{color-scheme:dark;${varsBlock(theme.dark, theme.radiusS, theme.radiusM, theme.radiusL)}}`;
	}
	if (theme.mode === 'light') {
		return `:root{color-scheme:light;${varsBlock(theme.light, theme.radiusS, theme.radiusM, theme.radiusL)}}`;
	}
	return [
		`:root{color-scheme:light dark;${varsBlock(theme.light, theme.radiusS, theme.radiusM, theme.radiusL)}}`,
		`@media (prefers-color-scheme:dark){:root{${varsBlock(theme.dark, theme.radiusS, theme.radiusM, theme.radiusL)}}}`
	].join('\n');
}

/** Applies or clears the validated desktop theme stylesheet via textContent. */
export function applyDesktopTheme(doc: Document, theme: DesktopTheme | null): void {
	const existing = doc.getElementById(STYLE_ID);
	if (!theme) {
		existing?.remove();
		return;
	}
	const css = renderDesktopThemeCSS(theme);
	if (!css) {
		existing?.remove();
		return;
	}
	const style = existing instanceof HTMLStyleElement ? existing : doc.createElement('style');
	style.id = STYLE_ID;
	style.textContent = css;
	if (!existing && doc.head) doc.head.appendChild(style);
}
