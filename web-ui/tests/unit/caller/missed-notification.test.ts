/** The click on a missed call's notification (phone/history?show=missed) opens the missed calls. */
import { render, screen } from '@testing-library/svelte';
import { expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import CallList from '../../../src/lib/caller/CallList.svelte';
import History from '../../../src/routes/(caller)/phone/history/+page.svelte';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import { page } from '../chat/page.svelte.ts';

vi.mock('$app/navigation', () => import('../chat/page.svelte.ts'));
vi.mock('$app/state', () => import('../chat/page.svelte.ts'));

test('the old address keeps show=missed and the list starts with the missed calls', () => {
	setStrings('en', 'ltr', en as unknown as Parameters<typeof setStrings>[2]);
	page.url = new URL('http://localhost/phone/history?show=missed');
	render(History);
	expect(page.url.pathname + page.url.search).toBe('/phone/recent?show=missed');
	render(CallList);
	expect(screen.getByRole('button', { name: en.webcaller.history.missed })).toHaveAttribute(
		'aria-pressed',
		'true'
	);
});
