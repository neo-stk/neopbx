import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setCsrfToken } from '#lib/api/client.ts';
import type { ReportDefinition, ReportSchedule } from '#lib/api/reports.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import ScheduleSheet from '../../../src/routes/(console)/supervisor/reports/ScheduleSheet.svelte';
import { fakeServer } from '../public/fake-server.ts';

afterEach(() => vi.unstubAllGlobals());

test('sends a report by hand only as it is saved', async () => {
	setStrings('en', 'ltr', en as unknown as Parameters<typeof setStrings>[2]);
	setCsrfToken('t0k');
	const server = fakeServer();
	const schedule = {
		id: '3',
		name: 'Queues weekly',
		report_id: 'queue_performance',
		params: {},
		format: 'pdf',
		frequency: 'weekly',
		hour: 7,
		weekday: 1,
		month_day: 1,
		time_zone: '',
		enabled: true,
		recipients: [{ account_id: '1', name: 'Lena Meyer', email: 'lena@fernhill.example' }]
	} as unknown as ReportSchedule;
	render(ScheduleSheet, {
		schedule,
		defs: [{ id: 'queue_performance', name: 'Queues', params: [] }] as unknown as ReportDefinition[],
		start: null,
		onclose: () => {},
		onsaved: () => {}
	});
	const send = screen.getByRole('button', { name: en.reports.send_now });
	const csv = screen.getByRole('radio', { name: new RegExp(en.reports.format_csv) });
	await fireEvent.click(csv);
	expect(send).toBeDisabled();
	expect(screen.getByText(en.reports.send_save_first)).toBeInTheDocument();
	await fireEvent.click(screen.getByRole('radio', { name: new RegExp(en.reports.format_pdf) }));
	await fireEvent.click(send);
	await waitFor(() => expect(server.posted('POST /api/report-schedules/3/send')).toHaveLength(1));
});
