/**
 * The mail of a scheduled report links to /supervisor/reports?schedule=ID:
 * the page shows the scheduled reports with that one's sheet open, and the
 * sheet stays closed once the person closed it.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import { session } from '../../../src/lib/state/session.svelte.ts';
import ReportsPage from '../../../src/routes/(console)/supervisor/reports/+page.svelte';
import definitions from '../../fixtures/reports/definitions.json';
import runs from '../../fixtures/reports/runs.json';
import schedules from '../../fixtures/reports/schedules.json';
import { fakeServer, ok } from '../public/fake-server.ts';

const linked = schedules.data.items[0]!;

vi.mock('$app/state', async () => {
	const { default: list } = await import('../../fixtures/reports/schedules.json');
	return {
		page: { url: new URL(`http://localhost/supervisor/reports?schedule=${list.data.items[0]!.id}`) }
	};
});
vi.mock('$app/navigation', () => ({ goto: vi.fn(), beforeNavigate: vi.fn() }));

afterEach(() => {
	vi.unstubAllGlobals();
	session.permissions = [];
});

test('the link in the mail opens the schedule, and closing it closes it', async () => {
	setStrings('en', 'ltr', en as unknown as Parameters<typeof setStrings>[2]);
	session.permissions = ['report.view', 'report.schedule'];
	const server = fakeServer();
	server.reply('GET /api/reports', ok(definitions.data));
	server.reply('GET /api/report-schedules', ok(schedules.data));
	server.reply(`GET /api/report-schedules/${linked.id}/runs`, ok(runs.data));
	server.reply('GET /api/users', ok({ items: [], total: 0, limit: 50, offset: 0 }));
	render(ReportsPage);
	const sheet = await screen.findByRole('dialog');
	expect(sheet.textContent).toContain(linked.name);
	await fireEvent.click(screen.getByRole('button', { name: en.common.close }));
	await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
});
