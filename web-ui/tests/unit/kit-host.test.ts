/**
 * NeoPBX's side of the shared UI kit (web-ui/kit): setupNeoPBXKit hands the
 * kit the session, the navigation, NeoPBX's logo and links, its picture
 * addresses and what saving means here, and the kit's parts show it.
 */
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { cleanup, render, screen } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, test, vi } from 'vitest';
import { ApiError } from '#lib/api/client.ts';
import { host } from '#kit/kit/host.ts';
import { chooseTheme } from '#lib/shell/theme-choice.ts';
import { resetAvatarDirectory } from '#lib/state/avatars.svelte.ts';
import { homeBadge, resetHomeBadge, setHomeAttentionCount } from '#lib/state/home-badge.svelte.ts';
import { applyBootstrap, clearSession, session } from '#lib/state/session.svelte.ts';
import { setTheme, theme } from '#lib/state/theme.svelte.ts';
import Avatar from '#lib/ui/Avatar.svelte';
import { toast } from '#lib/ui/toasts.svelte.ts';
import { PREF } from '#lib/util/storage.ts';
import { DOCS_URL, REPO_URL } from '#lib/util/links.ts';
import { bootstrap } from './helpers/boot.ts';

vi.mock('$app/paths', () => ({ resolve: (p: string) => p || '/', asset: (p: string) => '/' + p }));

afterEach(() => {
	cleanup();
	clearSession();
	resetHomeBadge();
	vi.unstubAllGlobals();
});

describe('what the kit reads', () => {
	test("the browser keys are NeoPBX's, the ones /console-boot.js reads", () => {
		const boot = readFileSync(resolve(__dirname, '../../boot/console-boot.js'), 'utf8');
		expect(PREF.a11y).toBe('neopbx_accessibility');
		expect(boot).toContain(`'${PREF.a11y}'`);
		expect(PREF.lang).toBe('neopbx_lang');
		expect(PREF.presence).toBe('neopbx_my_presence');
	});

	test('the signed-in person and the navigation come from the session', () => {
		applyBootstrap(
			bootstrap({ user: { username: 'olga', display_name: 'Olga Berg', role_label: 'Operator' } })
		);
		expect(host().user()).toMatchObject({
			username: 'olga',
			displayName: 'Olga Berg',
			roleLabel: 'Operator'
		});
		expect(host().nav()).toBe(session.nav);
		expect(host().appName()).toBe(session.appName);
	});

	test("Admin Home's attention count goes beside Home, and nowhere else", () => {
		setHomeAttentionCount(4);
		const admin = { id: 'admin', icon: 'admin', text: 'Admin', href: '/admin', entries: [] };
		const home = { id: 'home', href: '/admin', text: 'Home', keywords: '', tabs: [] };
		const people = { id: 'people', href: '/admin/people', text: 'People', keywords: '', tabs: [] };
		expect(host().entryBadge?.(admin, home)).toBe(4);
		expect(host().entryBadge?.(admin, people)).toBe(0);
		expect(homeBadge.count).toBe(4);
	});

	test("the rail shows NeoPBX's mark, or the logo uploaded under Appearance", () => {
		expect(host().railLogo(false)).toBe('/img/brand/mark-on-light.svg');
		expect(host().railLogo(true)).toBe('/img/brand/mark-on-dark.svg');
		applyBootstrap(
			bootstrap({ branding: { logo_url: '/branding/logo.png', logo_dark_url: '/branding/logo-dark.png' } })
		);
		expect(host().railLogo(false)).toBe('/branding/logo.png');
		expect(host().railLogo(true)).toBe('/branding/logo-dark.png');
	});

	test("Help links NeoPBX's documentation, source code and accessibility statement", () => {
		expect(
			host()
				.helpLinks()
				.map((l) => l.href)
		).toEqual([DOCS_URL, REPO_URL, `${DOCS_URL}/project/accessibility`]);
		expect(DOCS_URL).toMatch(/^https:\/\/neopbx\.org\//);
		expect(REPO_URL).toBe('https://github.com/neo-stk/neopbx');
	});

	test("an API error's message and field reach the form", () => {
		expect(
			host().readError(new ApiError('Use a port from 1 to 65535.', 400, { data: { field: 'port' } }))
		).toEqual({ message: 'Use a port from 1 to 65535.', field: 'port' });
		expect(host().readError(new ApiError('Offline', 0))).toEqual({ message: 'Offline', field: null });
		expect(host().readError(new TypeError('x'))).toBeNull();
	});
});

describe('pictures', () => {
	test('a picture address names the account and the version', () => {
		expect(host().avatarUrl('u7', 'v 2')).toBe('/api/users/u7/avatar?v=v%202');
	});

	test('two avatars without a picture version read the list of who has one once', async () => {
		resetAvatarDirectory();
		const fetch = vi.fn((input: string) =>
			Promise.resolve(
				Response.json(
					new URL(input, 'http://localhost').pathname === '/api/users/avatars'
						? {
								success: true,
								data: {
									items: [{ id: '5', username: 'anna', avatar_version: 'v9', extension_numbers: [] }],
									total: 1
								}
							}
						: { success: false }
				)
			)
		);
		vi.stubGlobal('fetch', fetch);
		const { container } = render(Avatar, { user: { id: 5, username: 'anna' }, size: 'md' });
		const other = render(Avatar, { user: { id: 6, username: 'bert' } });
		await vi.waitFor(() =>
			expect(container.querySelector('img')).toHaveAttribute('src', '/api/users/5/avatar?v=v9')
		);
		expect(other.container.querySelector('img')).toBeNull();
		expect(fetch.mock.calls.filter(([u]) => String(u).includes('/api/users/avatars'))).toHaveLength(1);
		resetAvatarDirectory();
	});
});

describe('the theme from the account menu', () => {
	test('is saved on the account; a refused save puts the old choice back and says why', async () => {
		applyBootstrap(bootstrap({}));
		setTheme('default');
		const sent: unknown[] = [];
		vi.stubGlobal(
			'fetch',
			vi.fn(async (_url: string, init: RequestInit) => {
				sent.push(JSON.parse(String(init.body)));
				return new Response(JSON.stringify({ success: false, error: 'nope' }), { status: 500 });
			})
		);
		const error = vi.spyOn(toast, 'error');
		const AccountMenu = (await import('#lib/shell/AccountMenu.svelte')).default;
		render(AccountMenu);
		await userEvent.click(screen.getAllByRole('button')[0]!);
		await userEvent.click(screen.getByRole('menuitemradio', { name: 'theme.dark' }));
		await vi.waitFor(() => expect(sent).toEqual([{ theme: 'dark' }]));
		await vi.waitFor(() => expect(theme.choice).toBe('default'));
		expect(error).toHaveBeenCalled();
		vi.stubGlobal(
			'fetch',
			vi.fn(async (_url: string, init: RequestInit) => {
				sent.push(JSON.parse(String(init.body)));
				return new Response(readFileSync(resolve(__dirname, '../fixtures/accounts/me.json'), 'utf8'), {
					status: 200,
					headers: { 'Content-Type': 'application/json' }
				});
			})
		);
		expect(await chooseTheme('dark')).toBe(true);
		expect(theme.choice).toBe('dark');
		expect(sent.at(-1)).toEqual({ theme: 'dark' });
		setTheme('default');
	});
});
