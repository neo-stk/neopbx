import {
	can,
	canPanel,
	canWrite,
	canWriteEverywhere,
	canWritePanel,
	clearSession,
	departmentsWith,
	holdsIn,
	sectionDenied,
	session,
	startRefusedByAddress,
	startRefusedFor,
	startSession
} from '#lib/state/session.svelte.ts';

import { bootInput, type BootInput } from './helpers/boot.ts';

/** The bootstrap answer as the server sends it: the envelope around the fixture */
const answer = (over: Partial<BootInput> = {}) => ({ success: true, data: { ...bootInput(), ...over } });
const boot = answer({
	user: { ...bootInput().user, avatar_version: 'pic-1' },
	permissions: ['extension.view'],
	lang: { ...bootInput().lang, strings_url: '/api/console/strings/en?v=1' }
});

const ok = (body: unknown) => new Response(JSON.stringify(body), { status: 200 });

type BootWindow = { __NEOPBX_BOOT__?: Record<string, unknown> };

afterEach(() => {
	delete (window as unknown as BootWindow).__NEOPBX_BOOT__;
	clearSession();
});

describe('startSession', () => {
	test('a session ended elsewhere keeps the reason the server gives, so sign-in says why (A239)', async () => {
		vi.stubGlobal(
			'fetch',
			vi.fn((url: string) =>
				Promise.resolve(
					url.includes('strings')
						? ok({})
						: new Response(JSON.stringify({ success: false, error: 'x', code: 'session_signed_out' }), {
								status: 401
							})
				)
			)
		);
		await expect(startSession()).rejects.toMatchObject({ status: 401, code: 'session_signed_out' });
		vi.unstubAllGlobals();
	});

	test('uses the requests the boot script started, and asks again on a second start', async () => {
		const fetchMock = vi.fn((url: string) => Promise.resolve(ok(url.includes('strings') ? {} : boot)));
		vi.stubGlobal('fetch', fetchMock);
		(window as unknown as BootWindow).__NEOPBX_BOOT__ = {
			lang: 'en',
			dir: 'ltr',
			strings_url: '/api/console/strings/en?v=1',
			strings: Promise.resolve(ok({})),
			session: Promise.resolve(ok(boot))
		};

		await startSession();
		expect(fetchMock).not.toHaveBeenCalled();
		expect(session.ready).toBe(true);

		// Try again after a failed start: the early responses are used up
		session.ready = false;
		await startSession();
		expect(fetchMock.mock.calls.map((c) => c[0])).toEqual([
			'/api/console/strings/en?v=1',
			'/api/console/bootstrap'
		]);
		expect(session.ready).toBe(true);
		vi.unstubAllGlobals();
	});

	test('the bootstrap fills the session: person, name, version, owner and the CSRF token', async () => {
		vi.stubGlobal(
			'fetch',
			vi.fn((url: string) =>
				Promise.resolve(
					ok(
						url.includes('strings')
							? {}
							: answer({ branding: { ...bootInput().branding, app_name: 'Fernhill IT' } })
					)
				)
			)
		);
		await startSession();
		expect(session.appName).toBe('Fernhill IT');
		expect(session.appVersion).toBe('0.0.2');
		expect(session.isOwner).toBe(true);
		expect(session.user?.role_label).toBe('Owner');
		expect(session.serverTimeZone).toBe('Europe/Berlin');
		vi.unstubAllGlobals();
	});

	test('a start the rate limit refuses carries the wait from Retry-After, also when only the strings are refused (#802)', async () => {
		const refused = () =>
			new Response(JSON.stringify({ success: false, error: 'Too many requests.', code: 'rate_limited' }), {
				status: 429,
				headers: { 'Retry-After': '17' }
			});
		vi.stubGlobal(
			'fetch',
			vi.fn((url: string) => Promise.resolve(url.includes('strings') ? ok({}) : refused()))
		);
		const err = await startSession().catch((e: unknown) => e);
		expect(err).toMatchObject({ status: 429, code: 'rate_limited' });
		expect(startRefusedFor(err)).toBe(17);
		expect(session.ready).toBe(false);

		// The strings refused and the session answered: not a start with an error body as its strings
		vi.stubGlobal(
			'fetch',
			vi.fn((url: string) => Promise.resolve(url.includes('strings') ? refused() : ok(boot)))
		);
		expect(startRefusedFor(await startSession().catch((e: unknown) => e))).toBe(17);
		expect(session.ready).toBe(false);
		expect(startRefusedFor(new Error('x'))).toBeNull();
		vi.unstubAllGlobals();
	});

	test('a start refused for the network address says so, a start refused for the person does not (#893)', async () => {
		const refused = (limitedBy: string) =>
			new Response(
				JSON.stringify({ success: false, error: 'x', code: 'rate_limited', limited_by: limitedBy }),
				{
					status: 429,
					headers: { 'Retry-After': '9' }
				}
			);
		for (const [by, want] of [
			['address', true],
			['person', false]
		] as const) {
			vi.stubGlobal(
				'fetch',
				vi.fn((url: string) => Promise.resolve(url.includes('strings') ? ok({}) : refused(by)))
			);
			expect(startRefusedByAddress(await startSession().catch((e: unknown) => e))).toBe(want);
		}
		expect(startRefusedByAddress(new Error('x'))).toBe(false);
		vi.unstubAllGlobals();
	});

	test('an answer without the envelope, or in another shape, does not start the console', async () => {
		vi.stubGlobal(
			'fetch',
			vi.fn((url: string) => Promise.resolve(ok(url.includes('strings') ? {} : bootInput())))
		);
		await expect(startSession()).rejects.toMatchObject({ code: 'invalid_response' });
		expect(session.ready).toBe(false);
		vi.unstubAllGlobals();
	});

	describe('a language picked in this browser before', () => {
		const setup = (b: ReturnType<typeof answer>) => {
			const fetchMock = vi.fn((url: string) =>
				Promise.resolve(
					ok(url.includes('strings') ? {} : url.includes('/console/language') ? { success: true } : b)
				)
			);
			vi.stubGlobal('fetch', fetchMock);
			return () => fetchMock.mock.calls.map((c) => c[0]);
		};
		afterEach(() => {
			localStorage.clear();
			vi.unstubAllGlobals();
		});

		test('comes back when the account has none', async () => {
			localStorage.setItem('neopbx_lang', 'de');
			const urls = setup(answer());
			await startSession();
			await vi.waitFor(() => expect(urls()).toContain('/api/console/language'));
			expect(urls()).toContain('/api/console/strings/de');
		});

		test('stays away when the account has its own language, and the current one is remembered', async () => {
			localStorage.setItem('neopbx_lang', 'de');
			const urls = setup(answer({ user: { ...bootInput().user, preferred_language: 'en' } }));
			await startSession();
			await new Promise((r) => setTimeout(r, 20));
			expect(urls().some((u) => u.includes('/console/language'))).toBe(false);
			expect(localStorage.getItem('neopbx_lang')).toBe('en');
		});
	});
});

describe('where a permission holds (the bootstrap grants)', () => {
	beforeEach(() => {
		session.permissions = ['ringgroup.edit', 'account.create', 'extension.edit'];
		session.isOwner = false;
		session.access = null;
		session.grants = {
			everywhere: [],
			departments: [
				{ id: '2', name: 'Sales', permissions: ['account.create', 'extension.edit', 'ringgroup.edit'] },
				{ id: '3', name: 'Support', permissions: ['ringgroup.edit'] }
			]
		};
	});

	test('a permission in every department of a membership is not one that reaches every department (#367)', () => {
		expect(canWrite('ringgroup.edit')).toBe(true);
		expect(canWriteEverywhere('ringgroup.edit')).toBe(false);
		session.grants = { ...session.grants, everywhere: ['ringgroup.edit'] };
		expect(canWriteEverywhere('ringgroup.edit')).toBe(true);
	});

	test('a permission holds in the departments that name it, or everywhere (#883)', () => {
		expect(holdsIn('extension.edit', '2')).toBe(true);
		expect(holdsIn('extension.edit', '3')).toBe(false);
		session.grants = { ...session.grants, everywhere: ['extension.edit'] };
		expect(holdsIn('extension.edit', '3')).toBe(true);
	});

	test('the departments where one may add an account, for a person who cannot list departments (#150)', () => {
		expect(departmentsWith('account.create')).toEqual([{ id: '2', name: 'Sales' }]);
	});
});

describe('panel access policies (as the server applies them)', () => {
	const access = {
		sections: { home: 'read', extensions: 'read', users: 'none' } as Record<
			string,
			'none' | 'read' | 'write'
		>,
		pages: [
			{ path: '/', section: 'home' },
			{ prefix: '/extensions', section: 'extensions' },
			{ prefix: '/users', section: 'users' }
		],
		catalog: [
			{ key: 'extensions', read: 'extension.view', write: 'extension.edit' },
			{ key: 'users', read: 'user.view', write: 'user.edit' }
		]
	};
	beforeEach(() => {
		session.permissions = ['extension.view', 'extension.edit', 'user.view'];
		session.isOwner = false;
		session.access = access;
	});

	test('a read-only section turns off its write permission on its pages and wherever else it is used', () => {
		session.path = '/extensions';
		expect(can('extension.view')).toBe(true);
		expect(can('extension.edit')).toBe(false);
		session.path = '/extensions/201';
		expect(can('extension.edit')).toBe(false);
		// A page outside any section (a Settings section of several parts): the
		// permission's own section caps it, as the server does for every request
		session.path = '/calls';
		expect(can('extension.view')).toBe(true);
		expect(can('extension.edit')).toBe(false);
		// A permission of no section: the role decides
		session.permissions = [...session.permissions, 'call.make'];
		expect(can('call.make')).toBe(true);
	});

	test('a section with one permission for read and write: read opens the page, write is asked by canWrite', () => {
		session.access = {
			...access,
			sections: { ...access.sections, reports: 'read' },
			pages: [...access.pages, { prefix: '/reports', section: 'reports' }],
			catalog: [...access.catalog, { key: 'reports', read: 'audit.view', write: 'audit.view' }]
		};
		session.permissions = ['audit.view', 'extension.view', 'extension.edit'];
		session.path = '/reports';
		expect(can('audit.view')).toBe(true);
		expect(canWrite('audit.view')).toBe(false);
		session.access = { ...session.access, sections: { ...session.access.sections, reports: 'write' } };
		expect(canWrite('audit.view')).toBe(true);
		// The section only takes away: without the permission in the role, write is no help
		session.permissions = ['extension.view'];
		expect(can('audit.view')).toBe(false);
		expect(canWrite('audit.view')).toBe(false);
	});

	test('canWrite in a section with two permissions, and outside any section', () => {
		session.path = '/extensions';
		expect(canWrite('extension.view')).toBe(false);
		expect(canWrite('extension.edit')).toBe(false);
		session.path = '/calls';
		expect(canWrite('extension.edit')).toBe(false);
		expect(canWrite('user.edit')).toBe(false);
		session.access = { ...access, sections: { ...access.sections, extensions: 'write' } };
		expect(canWrite('extension.edit')).toBe(true);
	});

	test('canPanel and canWritePanel enforce per-panel caps on multi-panel pages', () => {
		session.access = {
			sections: { settings: 'read', backup: 'write', integrations: 'none' },
			pages: [],
			catalog: [
				{ key: 'settings', read: 'server.config', write: 'server.config' },
				{ key: 'backup', read: 'backup.view', write: 'backup.run' },
				{ key: 'integrations', read: 'integration.view', write: 'integration.edit' }
			]
		};
		session.permissions = ['server.config', 'backup.view', 'backup.run', 'integration.view'];
		session.path = '/admin/settings/backup';
		expect(canPanel('server.config', 'settings')).toBe(true);
		expect(canWritePanel('server.config', 'settings')).toBe(false);
		expect(canWrite('server.config')).toBe(false);
		expect(canPanel('backup.view', 'backup')).toBe(true);
		expect(canWritePanel('backup.run', 'backup')).toBe(true);
		expect(canPanel('integration.view', 'integrations')).toBe(false);
		expect(canWritePanel('integration.edit', 'integrations')).toBe(false);
	});

	test('the owner keeps every permission, as the server does', () => {
		session.isOwner = true;
		session.path = '/extensions';
		expect(can('extension.edit')).toBe(true);
	});

	test('a section without read access is refused, as the guard does; other pages and no policy never are', () => {
		expect(sectionDenied('/users')).toBe(true);
		expect(sectionDenied('/users/7')).toBe(true);
		expect(sectionDenied('/usersfoo')).toBe(false);
		expect(sectionDenied('/extensions')).toBe(false);
		expect(sectionDenied('/calls')).toBe(false);
		session.access = null;
		expect(sectionDenied('/users')).toBe(false);
	});

	test('the bootstrap brings the access block, and signing out forgets it', async () => {
		vi.stubGlobal(
			'fetch',
			vi.fn((url: string) => Promise.resolve(ok(url.includes('strings') ? {} : answer({ access }))))
		);
		await startSession();
		expect(session.access?.sections.users).toBe('none');
		clearSession();
		expect(session.access).toBeNull();
	});
});
