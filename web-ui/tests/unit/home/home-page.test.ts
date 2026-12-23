import { cleanup, render, screen, waitFor, within } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeAll, beforeEach, describe, expect, test, vi } from 'vitest';
import enStrings from '../../../../neopbx-server/console/static/files/lang/en.json';
import { ApiError } from '../../../src/lib/api/client.ts';
import type { NavArea } from '../../../src/lib/api/console.ts';
import type { ConsoleHome } from '../../../src/lib/api/home.ts';
import { i18n } from '#lib/i18n/i18n.svelte.ts';
import {
	homeBadge,
	refreshHomeBadge,
	resetHomeBadge,
	setHomeAttentionCount
} from '../../../src/lib/state/home-badge.svelte.ts';
import { clearSession, session } from '../../../src/lib/state/session.svelte.ts';
import healthyFixture from '../../fixtures/home/healthy.json';
import runningFixture from '../../fixtures/home/running.json';
import setupFixture from '../../fixtures/home/setup.json';
import ownerNav from '../../fixtures/nav-owner.json';
import userNav from '../../fixtures/nav-user.json';

const getConsoleHomeMock = vi.fn<(signal?: AbortSignal) => Promise<ConsoleHome>>();
const listeners = new Set<(event: { type: string }) => void>();

vi.mock('$app/paths', () => ({ resolve: (p: string) => '/app' + (p || '/'), asset: (p: string) => '/' + p }));
vi.mock('#lib/api/home.ts', () => ({
	getConsoleHome: (signal?: AbortSignal) => getConsoleHomeMock(signal)
}));
vi.mock('#lib/shell/live-events.svelte.ts', () => ({
	onConsoleEvents: (fn: (event: { type: string }) => void) => {
		listeners.add(fn);
		return () => listeners.delete(fn);
	}
}));

beforeAll(() => {
	i18n.strings = enStrings as unknown as Record<string, string>;
	i18n.lang = 'en';
});

beforeEach(() => {
	getConsoleHomeMock.mockReset();
	listeners.clear();
	setHomeAttentionCount(0);
	session.nav = ownerNav as NavArea[];
	session.appName = 'NeoPBX';
	session.serverName = 'Fernhill IT';
});

afterEach(() => {
	cleanup();
	vi.useRealTimers();
	session.nav = [];
	setHomeAttentionCount(0);
});

describe('Admin Home page', () => {
	test('renders running system triage, metric ribbon and recent activity without a device table', async () => {
		getConsoleHomeMock.mockResolvedValueOnce(runningFixture.data as unknown as ConsoleHome);
		const Page = (await import('../../../src/routes/(console)/admin/+page.svelte')).default;
		const { container } = render(Page);

		// Each item is a plain row: its severity in a mark and in words, its action a text button
		const backup = (await screen.findByText('Last backup failed')).closest('.attention-row');
		expect(backup).toHaveClass('is-critical');
		expect(backup?.querySelector('.attention-title')).toHaveTextContent(/^Error: Last backup failed$/);
		const people = screen.getByText('2 people cannot be reached').closest('.attention-row');
		expect(people).toHaveClass('is-warning');
		expect(people?.querySelector('.attention-title')).toHaveTextContent(
			/^Warning: 2 people cannot be reached$/
		);
		expect(screen.queryByText(/^\d+ items?$/)).toBeNull();
		expect(screen.getByRole('link', { name: 'Open backups' })).not.toHaveClass('btn-primary');
		expect(screen.getByRole('link', { name: 'Open backups' })).toHaveAttribute(
			'href',
			'/app/admin/settings/backup'
		);
		expect(screen.getByRole('link', { name: 'Review in People' })).toHaveAttribute(
			'href',
			'/app/admin/people?reach=unreachable'
		);

		const summary = screen.getByRole('navigation', { name: 'System summary' });
		expect(within(summary).getByText('7 of 9')).toBeInTheDocument();
		expect(within(summary).getByText('2 of 2')).toBeInTheDocument();
		expect(within(summary).getByText('1.4.2')).toBeInTheDocument();
		expect(within(summary).getByText('Update 1.4.3 ready')).toBeInTheDocument();

		// The entry names what changed in its sentence, and only there
		expect(
			screen.getByText('Clara Fernhill updated Berlin office hours in Office hours')
		).toBeInTheDocument();
		expect(screen.queryByText('Berlin office hours')).toBeNull();
		expect(screen.getByRole('link', { name: 'All logs' })).toHaveAttribute(
			'href',
			'/app/admin/settings/logs'
		);
		expect(container.querySelector('table')).toBeNull();
		expect(homeBadge.count).toBe(2);
	});

	test('lists each folder that is away and each target that was moved', async () => {
		const base = runningFixture.data as unknown as ConsoleHome;
		const away = (folder: string) => ({
			kind: 'files_away',
			severity: 'critical',
			count: 1,
			href: '/admin/settings/backup#system-storage',
			details: { folder, file: '.neopbx-files' }
		});
		const moved = (target: string) => ({
			kind: 'backup_target_moved',
			severity: 'critical',
			count: 1,
			href: '/admin/settings/backup',
			details: { target, place: '/mnt/new', was: '/mnt/old', files: '/mnt/new/recordings/.neopbx-files' }
		});
		getConsoleHomeMock.mockResolvedValueOnce({
			...base,
			attention: [
				away('recordings'),
				away('voicemail'),
				away('fax'),
				moved('Office NAS'),
				moved('Cellar NAS')
			]
		} as unknown as ConsoleHome);
		const Page = (await import('../../../src/routes/(console)/admin/+page.svelte')).default;
		render(Page);

		await screen.findByRole('heading', { name: 'Needs attention' });
		expect(document.querySelectorAll('.attention-list > li')).toHaveLength(5);
	});

	test('renders one line when there are no attention items', async () => {
		getConsoleHomeMock.mockResolvedValueOnce(healthyFixture.data as ConsoleHome);
		const Page = (await import('../../../src/routes/(console)/admin/+page.svelte')).default;
		render(Page);

		expect(await screen.findByText('Everything is running normally')).toBeInTheDocument();
		expect(screen.queryByRole('heading', { name: 'Needs attention' })).toBeNull();
		expect(screen.getByText('Up to date')).toBeInTheDocument();
		expect(screen.getByText('No recent changes yet.')).toBeInTheDocument();
		expect(homeBadge.count).toBe(0);
	});

	test('renders 4-step setup guide on a new system with primary action only on the next undone step', async () => {
		getConsoleHomeMock.mockResolvedValueOnce(setupFixture.data as ConsoleHome);
		const Page = (await import('../../../src/routes/(console)/admin/+page.svelte')).default;
		const { container } = render(Page);

		expect(await screen.findByText('Set up Fernhill IT')).toBeInTheDocument();
		expect(screen.getByText('1 of 4 steps done')).toBeInTheDocument();
		expect(screen.getByText('Main line is connected.')).toBeInTheDocument();

		const primaryButtons = container.querySelectorAll('.btn-primary');
		expect(primaryButtons).toHaveLength(1);
		expect(primaryButtons[0]?.textContent?.trim()).toBe('Add numbers');
		expect(screen.getByRole('link', { name: 'Add numbers' })).toHaveAttribute(
			'href',
			'/app/admin/incoming-calls'
		);
		expect(screen.getByRole('link', { name: 'Edit line' })).toHaveAttribute(
			'href',
			'/app/admin/lines/providers/1'
		);
		expect(homeBadge.count).toBe(0);
	});

	test('shows loading skeleton while fetching and error state with working retry on failure', async () => {
		let rejectFirst!: (err: Error) => void;
		getConsoleHomeMock.mockImplementationOnce(
			() =>
				new Promise<ConsoleHome>((_res, rej) => {
					rejectFirst = rej;
				})
		);
		const Page = (await import('../../../src/routes/(console)/admin/+page.svelte')).default;
		const { container } = render(Page);

		expect(container.querySelector('[aria-busy="true"]')).not.toBeNull();

		rejectFirst(new ApiError('Boom', 500, { code: 'server_error' }));
		expect(await screen.findByText('Could not load Home')).toBeInTheDocument();

		getConsoleHomeMock.mockResolvedValueOnce(healthyFixture.data as ConsoleHome);
		await userEvent.click(screen.getByRole('button', { name: enStrings.actions.retry }));
		expect(await screen.findByText('Everything is running normally')).toBeInTheDocument();
		expect(getConsoleHomeMock).toHaveBeenCalledTimes(2);
	});

	test('shows NoAccess without calling the API when account has no Admin area', async () => {
		session.nav = userNav as NavArea[];
		const Page = (await import('../../../src/routes/(console)/admin/+page.svelte')).default;
		render(Page);

		expect(screen.getByText(enStrings.errors.forbidden_title)).toBeInTheDocument();
		expect(getConsoleHomeMock).not.toHaveBeenCalled();
	});

	test('loads once without polling and refreshes on relevant live events', async () => {
		vi.useFakeTimers();
		getConsoleHomeMock
			.mockResolvedValueOnce(runningFixture.data as unknown as ConsoleHome)
			.mockResolvedValueOnce(healthyFixture.data as ConsoleHome);
		const Page = (await import('../../../src/routes/(console)/admin/+page.svelte')).default;
		render(Page);

		await waitFor(() => expect(getConsoleHomeMock).toHaveBeenCalledTimes(1));

		// Idle for 60 seconds: must NOT poll
		await vi.advanceTimersByTimeAsync(60_000);
		expect(getConsoleHomeMock).toHaveBeenCalledTimes(1);

		// Unrelated live event does not reload
		for (const fn of listeners) fn({ type: 'chat.message' });
		await vi.advanceTimersByTimeAsync(1_000);
		expect(getConsoleHomeMock).toHaveBeenCalledTimes(1);

		// Relevant live event reloads once after debounce
		for (const fn of listeners) fn({ type: 'trunk.state' });
		await vi.advanceTimersByTimeAsync(600);
		await waitFor(() => expect(getConsoleHomeMock).toHaveBeenCalledTimes(2));
	});

	test('coalesces a rapid burst of 30 device.registration events into one request without starving an in-flight load', async () => {
		vi.useFakeTimers();
		let resolveSecond!: (v: ConsoleHome) => void;
		getConsoleHomeMock
			.mockResolvedValueOnce(runningFixture.data as unknown as ConsoleHome)
			.mockImplementationOnce(
				() =>
					new Promise<ConsoleHome>((res) => {
						resolveSecond = res;
					})
			)
			.mockResolvedValueOnce(healthyFixture.data as ConsoleHome);

		const Page = (await import('../../../src/routes/(console)/admin/+page.svelte')).default;
		render(Page);
		await waitFor(() => expect(getConsoleHomeMock).toHaveBeenCalledTimes(1));

		// Burst of 30 rapid device registration events within 300 ms -> coalesced into 1 reload
		for (let i = 0; i < 30; i++) {
			for (const fn of listeners) fn({ type: 'device.registration' });
			await vi.advanceTimersByTimeAsync(10);
		}
		expect(getConsoleHomeMock).toHaveBeenCalledTimes(1);

		await vi.advanceTimersByTimeAsync(500);
		expect(getConsoleHomeMock).toHaveBeenCalledTimes(2);

		// More events arriving while request #2 is still in flight do NOT abort request #2;
		// they queue a single trailing refresh after request #2 finishes.
		for (let i = 0; i < 10; i++) {
			for (const fn of listeners) fn({ type: 'device.registration' });
			await vi.advanceTimersByTimeAsync(100);
		}
		expect(getConsoleHomeMock).toHaveBeenCalledTimes(2);

		resolveSecond(runningFixture.data as unknown as ConsoleHome);
		await vi.advanceTimersByTimeAsync(600);
		await waitFor(() => expect(getConsoleHomeMock).toHaveBeenCalledTimes(3));
		expect(homeBadge.count).toBe(0);
	});

	test('steady live traffic still refreshes the page about twice a second, never more', async () => {
		vi.useFakeTimers();
		getConsoleHomeMock.mockResolvedValue(runningFixture.data as unknown as ConsoleHome);
		const Page = (await import('../../../src/routes/(console)/admin/+page.svelte')).default;
		render(Page);
		await waitFor(() => expect(getConsoleHomeMock).toHaveBeenCalledTimes(1));
		// A call event every 100 ms for 3 seconds
		for (let i = 0; i < 30; i++) {
			for (const fn of listeners) fn({ type: 'call.started' });
			await vi.advanceTimersByTimeAsync(100);
		}
		const calls = getConsoleHomeMock.mock.calls.length;
		expect(calls).toBeGreaterThanOrEqual(5);
		expect(calls).toBeLessThanOrEqual(8);
	});

	test('sidebar badge matches GET /api/console/home and resets on clearSession', async () => {
		resetHomeBadge();
		expect(homeBadge.loaded).toBe(false);
		expect(homeBadge.count).toBe(0);

		getConsoleHomeMock.mockResolvedValueOnce(runningFixture.data as unknown as ConsoleHome);
		await refreshHomeBadge();
		expect(homeBadge.loaded).toBe(true);
		expect(homeBadge.count).toBe(2);

		clearSession();
		expect(homeBadge.loaded).toBe(false);
		expect(homeBadge.count).toBe(0);

		// A new system shows the guide, not the list: no count beside Home
		getConsoleHomeMock.mockResolvedValueOnce({
			...(setupFixture.data as unknown as ConsoleHome),
			attention: (runningFixture.data as unknown as ConsoleHome).attention
		});
		await refreshHomeBadge();
		expect(homeBadge.count).toBe(0);
	});
});
