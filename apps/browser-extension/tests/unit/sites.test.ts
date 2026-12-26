import { describe, expect, it } from 'vitest';
import { allowedOrigins, hostOfInput, originOf, scriptMatches, siteEnabled } from '../../src/sites.ts';

const server = 'https://pbx.fernhill.example';

describe('sites', () => {
	it('only web pages can get links', () => {
		expect(originOf('https://shop.example/a?b')).toBe('https://shop.example');
		expect(originOf('chrome://settings')).toBeNull();
		expect(originOf('file:///home/x.html')).toBeNull();
		expect(originOf(undefined)).toBeNull();
	});

	it('by default a site gets links only when the person granted it, and never the server', () => {
		const granted = ['https://crm.example/*', `${server}/*`];
		const s = { mode: 'allow' as const, blocked: [] };
		expect(siteEnabled('https://crm.example', s, granted, server)).toBe(true);
		expect(siteEnabled('https://news.example', s, granted, server)).toBe(false);
		expect(siteEnabled(server, s, granted, server)).toBe(false);
		expect(allowedOrigins(granted, server)).toEqual(['https://crm.example']);
		expect(scriptMatches(s, granted, server)).toEqual({
			matches: ['https://crm.example/*'],
			excludeMatches: []
		});
	});

	it('runs nowhere while nothing is granted', () => {
		expect(scriptMatches({ mode: 'allow', blocked: [] }, [`${server}/*`], server)).toBeNull();
	});

	it('in mode all runs everywhere but blocked sites and the server, once every site is granted', () => {
		const s = { mode: 'all' as const, blocked: ['bank.example'] };
		const all = ['http://*/*', 'https://*/*'];
		expect(scriptMatches(s, all, server)).toEqual({
			matches: ['http://*/*', 'https://*/*'],
			excludeMatches: ['*://bank.example/*', '*://pbx.fernhill.example/*']
		});
		expect(siteEnabled('https://bank.example', s, all, server)).toBe(false);
		expect(siteEnabled('https://crm.example', s, all, server)).toBe(true);
		// Without the grant, mode all falls back to the granted sites
		expect(scriptMatches(s, ['https://crm.example/*'], server)?.matches).toEqual(['https://crm.example/*']);
		expect(siteEnabled('https://crm.example', s, ['https://crm.example/*'], server)).toBe(true);
		expect(siteEnabled('https://other.example', s, ['https://crm.example/*'], server)).toBe(false);
	});

	it('reads a site to block as people type it', () => {
		expect(hostOfInput('Bank.Example')).toBe('bank.example');
		expect(hostOfInput('https://www.bank.example/login')).toBe('www.bank.example');
		expect(hostOfInput('localhost')).toBeNull();
		expect(hostOfInput('')).toBeNull();
	});
});
