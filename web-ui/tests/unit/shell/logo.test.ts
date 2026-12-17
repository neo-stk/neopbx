/**
 * The logos: an uploaded logo and its version for dark backgrounds
 * (logoDarkUrl), which the sidebar shows in place of the picture while the
 * page is dark; and the NeoPBX logo itself, drawn from the files of the
 * branding repository in the version for the background shown.
 */
import fs from 'node:fs';
import path from 'node:path';
import { cleanup, fireEvent, render } from '@testing-library/svelte';
import { afterEach, describe, expect, test, vi } from 'vitest';
import BrandLogo from '../../../src/lib/shell/BrandLogo.svelte';
import { logoAddress, logoPicture } from '../../../src/lib/shell/logo.ts';
import { theme } from '#lib/state/theme.svelte.ts';

afterEach(() => {
	cleanup();
	theme.shown = 'light';
});

describe('logoPicture', () => {
	test('the dark logo while dark, the logo otherwise', () => {
		expect(logoPicture('/uploads/a.png', '/uploads/b.png', true)).toBe('/uploads/b.png');
		expect(logoPicture('/uploads/a.png', '/uploads/b.png', false)).toBe('/uploads/a.png');
		expect(logoPicture('/uploads/a.png', '', true)).toBe('/uploads/a.png');
		expect(logoPicture('/uploads/a.png', undefined, true)).toBe('/uploads/a.png');
		// an address the pages may not load is none
		expect(logoPicture('/uploads/a.png', 'javascript:alert(1)', true)).toBe('/uploads/a.png');
		expect(logoPicture('/uploads/a.png', '//evil.example/x.png', true)).toBe('/uploads/a.png');
	});

	test('logoAddress takes this server and http(s) only', () => {
		expect(logoAddress('/uploads/a.png')).toBe('/uploads/a.png');
		expect(logoAddress('https://example.com/a.png')).toBe('https://example.com/a.png');
		expect(logoAddress('data:image/png;base64,AA')).toBe('');
		expect(logoAddress(null)).toBe('');
	});
});

describe('the NeoPBX logo comes from the branding files, for the background shown', () => {
	test('the full logo, named, light and dark', () => {
		const { container } = render(BrandLogo, {});
		const img = container.querySelector('img')!;
		expect(img).toHaveAttribute('alt', 'NeoPBX');
		expect(img.getAttribute('src')).toBe('/img/brand/logo-on-light.svg');
		cleanup();
		theme.shown = 'dark';
		const dark = render(BrandLogo, {});
		expect(dark.container.querySelector('img')!.getAttribute('src')).toBe('/img/brand/logo-on-dark.svg');
	});

	test('another name: the mark as decoration and the name as text', () => {
		const { container, getByText } = render(BrandLogo, { name: 'Nordlicht IT' });
		const img = container.querySelector('img')!;
		expect(img.getAttribute('src')).toBe('/img/brand/mark-on-light.svg');
		expect(img).toHaveAttribute('alt', '');
		expect(getByText('Nordlicht IT')).toBeInTheDocument();
	});

	test('the mark alone has no text', () => {
		const { container } = render(BrandLogo, { mark: true });
		expect(container.querySelector('img')!.getAttribute('src')).toBe('/img/brand/mark-on-light.svg');
		expect(container.textContent?.trim()).toBe('');
	});

	test('a file that does not load shows the name, not a broken image, and loads again (#2372)', async () => {
		vi.useFakeTimers();
		try {
			const { container, getByText } = render(BrandLogo, {});
			const first = container.querySelector('img')!;
			await fireEvent.error(first);
			expect(getByText('NeoPBX')).toBeInTheDocument();
			expect(container.querySelector('img')).toHaveClass('brand-logo-failed');
			// The server is back: the next try loads the file
			await vi.advanceTimersByTimeAsync(5000);
			const again = container.querySelector('img')!;
			// A new image, so the browser asks for the file again
			expect(again).not.toBe(first);
			await fireEvent.load(again);
			expect(again).not.toHaveClass('brand-logo-failed');
			expect(again).toHaveAttribute('alt', 'NeoPBX');
			expect(container.querySelector('.brand-name')).toBeNull();
		} finally {
			vi.useRealTimers();
		}
	});

	test('the logo files are the ones of the branding repository, as the README shows them', () => {
		// docs/assets/logo holds the same two files from neodeskapp/branding
		const read = (p: string) => fs.readFileSync(path.join(__dirname, '../../../..', p), 'utf8');
		for (const f of ['logo-on-light', 'logo-on-dark'])
			expect(read(`web-ui/static/img/brand/${f}.svg`)).toBe(read(`docs/assets/logo/${f}.svg`));
		for (const f of ['mark-on-light', 'mark-on-dark'])
			expect(read(`web-ui/static/img/brand/${f}.svg`)).toMatch(/^<svg[\s\S]*NeoPBX/);
	});
});
