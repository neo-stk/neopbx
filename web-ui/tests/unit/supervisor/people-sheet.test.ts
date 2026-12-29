/** The people on Supervisor > Live follow the status events: the end of a status, and who joins the one shown */
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import type { ExtensionStatus } from '../../../src/lib/api/forwarding.ts';
import PeopleSheet from '../../../src/lib/supervisor/PeopleSheet.svelte';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import { dispatch } from '#lib/shell/live-events.svelte.ts';

let people: ExtensionStatus[];
/** Holds an answer back after the server has read the list */
let slow: Promise<void> | undefined;

const person = (id: string, name: string, over: Partial<ExtensionStatus> = {}): ExtensionStatus => ({
	extension_id: id,
	number: `20${id}`,
	name,
	department_id: '1',
	status: 'available',
	message: '',
	until: null,
	revert_to: '',
	on_call: false,
	names: { custom_1: '', custom_2: '' },
	changed_at: null,
	...over
});

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Parameters<typeof setStrings>[2]);
	slow = undefined;
	people = [
		person('1', 'Clara Fernhill', { status: 'dnd', until: '2026-12-07T16:00:00.000Z' }),
		person('2', 'Ben Schulz')
	];
	vi.stubGlobal(
		'fetch',
		vi.fn(async (input: string) => {
			const want = new URL(input, 'http://localhost').searchParams.get('status');
			const items = people.filter((p) => !want || p.status === want);
			await slow;
			const data = { items, total: items.length, limit: 500, offset: 0 };
			return new Response(JSON.stringify({ success: true, data }), {
				headers: { 'Content-Type': 'application/json' }
			});
		})
	);
	render(PeopleSheet, { settable: new Set<string>(), compact: false, onset: vi.fn(), onclose: vi.fn() });
});
afterEach(() => vi.unstubAllGlobals());

/** Somebody sets a status: the server has it, then says so */
function set(id: string, status: ExtensionStatus['status'], until: string | null = null) {
	people = people.map((p) => (p.extension_id === id ? { ...p, status, until } : p));
	dispatch({ type: 'extension.status', status: { extension_id: id, status, message: '', until } });
}

test('drops the end of a status that was replaced', async () => {
	expect(await screen.findByText(/until/i)).toBeInTheDocument();
	set('1', 'available');
	await waitFor(() => expect(screen.queryByText(/until/i)).toBeNull());
});

test('shows someone who changes to the status the list is filtered by', async () => {
	await screen.findByText('Ben Schulz');
	await fireEvent.change(screen.getByRole('combobox'), { target: { value: 'dnd' } });
	await waitFor(() => expect(screen.queryByText('Ben Schulz')).toBeNull());
	// Also when the filtered answer on its way is from before the change
	set('2', 'dnd');
	await new Promise((done) => setTimeout(done, 0));
	await waitFor(() => expect(screen.getByText('Ben Schulz')).toBeInTheDocument());
});

test('takes the answer of a slow list while statuses change, with the changes', async () => {
	await screen.findByText('Ben Schulz');
	let answer = () => {};
	slow = new Promise((done) => (answer = done));
	const asked = () =>
		vi.mocked(fetch).mock.calls.filter(([url]) => String(url).includes('/api/statuses')).length;
	const before = asked();
	vi.useFakeTimers();
	try {
		await fireEvent.change(screen.getByRole('combobox'), { target: { value: 'dnd' } });
		for (const until of ['2026-12-07T17:00:00.000Z', null]) {
			set('1', 'dnd', until);
			await vi.advanceTimersByTimeAsync(1000);
		}
		set('2', 'dnd');
		await vi.advanceTimersByTimeAsync(1000);
		expect(asked()).toBe(before + 1);
		answer();
		await vi.advanceTimersByTimeAsync(0);
		expect(screen.getByText('Clara Fernhill')).toBeInTheDocument();
		expect(screen.queryByText(/until/i)).toBeNull();
		// Who joined meanwhile is not in that answer: asked for once more
		await vi.advanceTimersByTimeAsync(1000);
		expect(screen.getByText('Ben Schulz')).toBeInTheDocument();
		expect(asked()).toBe(before + 2);
	} finally {
		vi.useRealTimers();
	}
});
