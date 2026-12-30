/**
 * The shared parts of the office hours and IVR pages, with the real
 * English strings: the week grid, the state of office hours and the
 * destination picker.
 */
import { fireEvent, render, screen } from '@testing-library/svelte';
import { beforeEach, describe, expect, test } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import type { ScheduleRange } from '../../../src/lib/api/schedules.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import { offered, place, serveDestinations } from '../destination-list.ts';
import DestinationPicker from '../../../src/lib/ivr/DestinationPicker.svelte';
import HoursStatus from '../../../src/lib/officehours/HoursStatus.svelte';
import WeekEditor from '../../../src/lib/officehours/WeekEditor.svelte';

type Strings = Parameters<typeof setStrings>[2];

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
});

describe('WeekEditor', () => {
	test('every range is two named time fields, and the day can get more hours and lose them', async () => {
		const props = $state({
			hours: [{ day: 'monday', start: '08:00', end: '17:00' }] as ScheduleRange[],
			breaks: [] as ScheduleRange[]
		});
		render(WeekEditor, { props });
		const from = screen.getByLabelText('Monday, open from') as HTMLInputElement;
		expect(from.value).toBe('08:00');
		expect((screen.getByLabelText('Monday, open until') as HTMLInputElement).value).toBe('17:00');
		// A closed day opens with its switch
		const tuesday = screen.getByRole('switch', { name: 'Tuesday open' });
		expect(tuesday.getAttribute('aria-checked')).toBe('false');
		await fireEvent.click(tuesday);
		expect(props.hours).toEqual([
			{ day: 'monday', start: '08:00', end: '17:00' },
			{ day: 'tuesday', start: '08:00', end: '17:00' }
		]);
		await fireEvent.click(screen.getByRole('button', { name: 'Add break on Monday' }));
		expect(props.breaks).toEqual([{ day: 'monday', start: '12:00', end: '12:30' }]);
		await fireEvent.click(screen.getByRole('button', { name: 'Remove these hours on Monday' }));
		expect(props.hours).toEqual([{ day: 'tuesday', start: '08:00', end: '17:00' }]); // Switching a day off clears its hours and its breaks
		await fireEvent.click(screen.getByRole('button', { name: 'Add break on Tuesday' }));
		await fireEvent.click(screen.getByRole('switch', { name: 'Tuesday open' }));
		expect(props.hours).toEqual([]);
		expect(props.breaks).toEqual([{ day: 'monday', start: '12:00', end: '12:30' }]);
	});

	test("today's row is marked and its bar shows the time now", () => {
		const { container } = render(WeekEditor, {
			props: {
				hours: [{ day: 'wednesday', start: '08:00', end: '17:00' }] as ScheduleRange[],
				breaks: [] as ScheduleRange[],
				now: { day: 'wednesday' as const, minutes: 720 }
			}
		});
		const row = container.querySelector('tr[data-day="wednesday"]');
		expect(row?.textContent).toContain('(today)');
		expect((row?.querySelector('.now') as HTMLElement | null)?.style.insetInlineStart).toBe('50%');
		expect(container.querySelectorAll('.now')).toHaveLength(1);
	});

	test('an end before the start says so, and 00:00 as the end is midnight', async () => {
		const props = $state({
			hours: [{ day: 'friday', start: '08:00', end: '17:00' }] as ScheduleRange[],
			breaks: [] as ScheduleRange[]
		});
		render(WeekEditor, { props });
		const until = screen.getByLabelText('Friday, open until') as HTMLInputElement;
		await fireEvent.change(until, { target: { value: '07:00' } });
		expect(screen.getByRole('alert').textContent).toBe('The end comes after the start.');
		await fireEvent.change(until, { target: { value: '00:00' } });
		expect(props.hours[0]!.end).toBe('24:00');
		expect(screen.queryByRole('alert')).toBeNull();
	});

	test('read only, it shows the times without controls to change them', () => {
		render(WeekEditor, {
			props: { hours: [{ day: 'monday', start: '08:00', end: '17:00' }], breaks: [], disabled: true }
		});
		expect(screen.queryByRole('button', { name: /Add hours/ })).toBeNull();
		expect((screen.getByLabelText('Monday, open from') as HTMLInputElement).disabled).toBe(true);
	});
});

describe('HoursStatus', () => {
	test('says the state, the holiday and that it was set by hand', () => {
		render(HoursStatus, {
			props: {
				value: {
					state: 'holiday',
					reason: 'holiday',
					holiday: 'Good Friday',
					open_day: '',
					until: null,
					next: '',
					time_zone: 'Europe/Berlin'
				}
			}
		});
		expect(screen.getByText('Holiday: Good Friday')).toBeTruthy();
		render(HoursStatus, {
			props: {
				value: {
					state: 'closed',
					reason: 'override',
					holiday: '',
					open_day: '',
					until: null,
					next: '',
					time_zone: 'Europe/Berlin'
				}
			}
		});
		expect(screen.getByText('set by hand')).toBeTruthy();
	});
});

describe('DestinationPicker', () => {
	test('names extensions and menus by number, and keeps a destination it does not know', async () => {
		serveDestinations([
			place('extension', '5', '202', 'Reception'),
			place('ivr_menu', '2', '801', 'Support menu'),
			place('ivr_menu', '3', '802', 'This menu'),
			place('queue', '4', '803', 'A kind menus do not offer')
		]);
		const props = $state({ value: 'queue:9', none: 'Nobody', self: 'ivr_menu:3', 'aria-label': 'Goes to' });
		render(DestinationPicker, { props });
		const field = screen.getByLabelText('Goes to');
		await vi.waitFor(() => expect(field).toHaveValue('A destination you cannot see'));
		expect(await offered(field)).toEqual(['Nobody', 'Extension 202, Reception', 'Menu 801, Support menu']);
		expect(props.value).toBe('queue:9');
		await fireEvent.click(screen.getByRole('option', { name: 'Menu 801, Support menu' }));
		expect(props.value).toBe('ivr_menu:2');
	});
});
