// @vitest-environment jsdom
import { describe, expect, it } from 'vitest';
import { collectRingingAlertsFrom, type RingingHostLike } from '../../src/incoming-alerts.ts';
import {
	applyDesktopTheme,
	contrastRatio,
	parseDesktopTheme,
	renderDesktopThemeCSS
} from '../../src/theme.ts';

const SLATE_CYAN_PAYLOAD = {
	source: 'package',
	revision: 'abc123def456',
	app_name: 'Slate Cyan',
	theme_mode: 'system',
	palettes: {
		light: {
			bgPrimary: '#ffffff',
			bgSecondary: '#f4f6f8',
			bgTertiary: '#e7ecf0',
			bgElevated: '#ffffff',
			textPrimary: '#171c20',
			textSecondary: '#46525c',
			borderPrimary: '#6b7782',
			borderSecondary: '#d8dfe5',
			accentBlue: '#006a9c',
			accentGreen: '#1b7a43',
			accentRed: '#c62828',
			accentYellow: '#825200'
		},
		dark: {
			bgPrimary: '#181d21',
			bgSecondary: '#14181c',
			bgTertiary: '#252c33',
			bgElevated: '#20262c',
			textPrimary: '#e8edf1',
			textSecondary: '#a2b0bb',
			borderPrimary: '#6b7985',
			borderSecondary: '#303840',
			accentBlue: '#38bdf8',
			accentGreen: '#5cd18b',
			accentRed: '#ff8b7d',
			accentYellow: '#f0be59'
		}
	},
	caller: {
		light: {
			bg: '#ffffff',
			canvas: '#f0f3f6',
			ink: '#171c20',
			lime: '#197a42',
			on_lime: '#ffffff',
			red: '#c62828',
			on_red: '#ffffff',
			focus: '#006a9c',
			radius_s: '4px',
			radius_m: '6px',
			radius_l: '8px'
		},
		dark: {
			bg: '#181d21',
			canvas: '#121619',
			ink: '#e8edf1',
			lime: '#1b7a43',
			on_lime: '#ffffff',
			red: '#c8372c',
			on_red: '#ffffff',
			focus: '#38bdf8',
			radius_s: '4px',
			radius_m: '6px',
			radius_l: '8px'
		}
	}
};

describe('desktop app native page theme sync', () => {
	it('parses a package theme and keeps high-contrast call button pairs', () => {
		const theme = parseDesktopTheme(SLATE_CYAN_PAYLOAD);
		expect(theme).not.toBeNull();
		expect(theme?.light.focus).toBe('#006a9c');
		expect(theme?.dark.bg).toBe('#181d21');
		expect(theme?.radiusS).toBe('4px');
		expect(contrastRatio(theme!.light.onLime, theme!.light.lime)).toBeGreaterThanOrEqual(4.5);
		expect(contrastRatio(theme!.dark.onRed, theme!.dark.red)).toBeGreaterThanOrEqual(4.5);
	});

	it('returns null for built-in themes and falls back on unsafe or low-contrast pairs', () => {
		expect(parseDesktopTheme({ source: 'builtin' })).toBeNull();
		const bad = parseDesktopTheme({
			...SLATE_CYAN_PAYLOAD,
			caller: {
				...SLATE_CYAN_PAYLOAD.caller,
				light: {
					...SLATE_CYAN_PAYLOAD.caller.light,
					lime: '#eeff00',
					on_lime: '#ffffff',
					bg: 'url(evil)'
				}
			}
		});
		expect(bad).not.toBeNull();
		expect(bad?.light.bg).toBe('#ffffff');
		expect(contrastRatio(bad!.light.onLime, bad!.light.lime)).toBeGreaterThanOrEqual(4.5);
	});

	it('renders CSS custom properties and manages the theme style tag', () => {
		const theme = parseDesktopTheme(SLATE_CYAN_PAYLOAD)!;
		const css = renderDesktopThemeCSS(theme);
		expect(css).toContain('--focus:#006a9c');
		expect(css).toContain('--bg:#181d21');
		expect(css).toContain('--radius-s:4px');

		applyDesktopTheme(document, theme);
		expect(document.getElementById('neopbx-theme')?.textContent).toContain('--focus:#006a9c');
		applyDesktopTheme(document, null);
		expect(document.getElementById('neopbx-theme')).toBeNull();
	});

	it('keeps Answer readable while pressed in dark themes that set caller.pressed', () => {
		const darkWithPressed = parseDesktopTheme({
			...SLATE_CYAN_PAYLOAD,
			caller: {
				...SLATE_CYAN_PAYLOAD.caller,
				dark: {
					...SLATE_CYAN_PAYLOAD.caller.dark,
					pressed: '#222830',
					lime: '#a3e635',
					on_lime: '#141616'
				}
			}
		})!;
		expect(darkWithPressed.dark.pressed).toBe('#222830');
		expect(darkWithPressed.dark.limePressed).not.toBe('#222830');
		expect(contrastRatio(darkWithPressed.dark.onLime, darkWithPressed.dark.limePressed)).toBeGreaterThanOrEqual(4.5);
		expect(contrastRatio(darkWithPressed.dark.onLime, darkWithPressed.dark.limeHover)).toBeGreaterThanOrEqual(4.5);
	});

	it('attaches the originating phone system theme to each incoming call alert', () => {
		const themeA = parseDesktopTheme(SLATE_CYAN_PAYLOAD)!;
		const themeB = parseDesktopTheme({
			...SLATE_CYAN_PAYLOAD,
			revision: 'other-sys-rev',
			caller: {
				...SLATE_CYAN_PAYLOAD.caller,
				light: { ...SLATE_CYAN_PAYLOAD.caller.light, focus: '#7c2d12' }
			}
		})!;
		const systems = [
			{ id: 'sys-a', name: 'Office A' },
			{ id: 'sys-b', name: 'Office B' },
			{ id: 'sys-c', name: 'Office C' }
		];
		const hosts = new Map<string, RingingHostLike>([
			['sys-a', { offline: false, theme: themeA, state: { in_call: false, ringing: [] } }],
			[
				'sys-b',
				{
					offline: false,
					theme: themeB,
					state: { in_call: false, ringing: [{ call_id: 'c1', number: '+493023125001', name: 'Caller B' }] }
				}
			],
			[
				'sys-c',
				{
					offline: false,
					theme: null,
					state: { in_call: false, ringing: [{ call_id: 'c2', number: '+493023125002', name: 'Caller C' }] }
				}
			]
		]);

		const alerts = collectRingingAlertsFrom(systems, hosts, () => ({}));
		expect(alerts).toHaveLength(2);
		expect(alerts[0]!.system_id).toBe('sys-b');
		expect(alerts[0]!.theme).toBe(themeB);
		expect(alerts[1]!.system_id).toBe('sys-c');
		expect(alerts[1]!.theme).toBeNull();

		applyDesktopTheme(document, alerts[0]!.theme ?? null);
		expect(document.getElementById('neopbx-theme')?.textContent).toContain('--focus:#7c2d12');
		expect(document.getElementById('neopbx-theme')?.textContent).not.toContain('--focus:#006a9c');

		applyDesktopTheme(document, alerts[1]!.theme ?? null);
		expect(document.getElementById('neopbx-theme')).toBeNull();
	});
});
