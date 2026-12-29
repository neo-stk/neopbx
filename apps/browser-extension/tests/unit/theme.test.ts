// @vitest-environment jsdom
import { describe, expect, it } from 'vitest';
import {
	applyExtensionTheme,
	contrastRatio,
	deserializeTheme,
	parseActiveTheme,
	renderExtensionThemeCSS,
	serializeTheme
} from '../../src/theme.ts';

const SLATE_CYAN_PAYLOAD = {
	source: 'package',
	revision: 'abc123def456',
	app_name: 'Slate Cyan',
	theme_mode: 'system',
	palettes: {
		light: {
			bgPrimary: '#ffffff',
			bgElevated: '#ffffff',
			textPrimary: '#171c20',
			textSecondary: '#46525c',
			borderSecondary: '#d8dfe5',
			accentBlue: '#006a9c',
			accentGreen: '#1b7a43',
			accentRed: '#c62828'
		},
		dark: {
			bgPrimary: '#181d21',
			bgElevated: '#20262c',
			textPrimary: '#e8edf1',
			textSecondary: '#a2b0bb',
			borderSecondary: '#303840',
			accentBlue: '#38bdf8',
			accentGreen: '#5cd18b',
			accentRed: '#ff8b7d'
		}
	},
	tokens: {
		light: { radius: '4px' }
	}
};

describe('extension theme sync', () => {
	it('parses a package theme and picks high-contrast accent text', () => {
		const theme = parseActiveTheme(SLATE_CYAN_PAYLOAD);
		expect(theme).not.toBeNull();
		expect(theme?.light.accent).toBe('#006a9c');
		expect(theme?.dark.accent).toBe('#38bdf8');
		expect(contrastRatio(theme!.light.accentText, theme!.light.accent)).toBeGreaterThanOrEqual(4.5);
		expect(contrastRatio(theme!.dark.accentText, theme!.dark.accent)).toBeGreaterThanOrEqual(4.5);
		expect(theme?.radius).toBe('4px');
	});

	it('returns null for built-in, invalid hex, or low-contrast payloads', () => {
		expect(parseActiveTheme({ source: 'builtin' })).toBeNull();
		expect(
			parseActiveTheme({
				...SLATE_CYAN_PAYLOAD,
				palettes: {
					...SLATE_CYAN_PAYLOAD.palettes,
					light: { ...SLATE_CYAN_PAYLOAD.palettes.light, accentBlue: 'url(evil)' }
				}
			})
		).toBeNull();
		expect(
			parseActiveTheme({
				...SLATE_CYAN_PAYLOAD,
				palettes: {
					...SLATE_CYAN_PAYLOAD.palettes,
					light: { ...SLATE_CYAN_PAYLOAD.palettes.light, textPrimary: '#e0e0e0' }
				}
			})
		).toBeNull();
	});

	it('injects, updates, and removes the theme style element cleanly', () => {
		const theme = parseActiveTheme(SLATE_CYAN_PAYLOAD)!;
		applyExtensionTheme(document, theme);
		const el = document.getElementById('neopbx-theme');
		expect(el).toBeInstanceOf(HTMLStyleElement);
		expect(el?.textContent).toContain('--accent:#006a9c');
		expect(el?.textContent).toContain('--accent:#38bdf8');

		const css = renderExtensionThemeCSS({ ...theme, mode: 'dark' });
		expect(css).toContain('color-scheme:dark');

		applyExtensionTheme(document, null);
		expect(document.getElementById('neopbx-theme')).toBeNull();
	});

	it('round-trips serialized themes and rejects corrupt storage values', () => {
		const theme = parseActiveTheme(SLATE_CYAN_PAYLOAD)!;
		expect(deserializeTheme(serializeTheme(theme))).toEqual(theme);
		expect(deserializeTheme('')).toBeNull();
		expect(deserializeTheme('{bad json')).toBeNull();
		expect(deserializeTheme(JSON.stringify({ ...theme, light: { ...theme.light, bg: 'red' } }))).toBeNull();
	});
});
