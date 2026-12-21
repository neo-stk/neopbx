/**
 * The shared parts of the people pages: panel access, the sessions list,
 * the step-up dialog with withStepUp, and the one-time password link.
 * They run with the real English strings and the recorded server answers.
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setCsrfToken } from '../../../src/lib/api/client.ts';
import { getDepartment } from '../../../src/lib/api/departments.ts';
import { removeSecondFactor, type Session } from '../../../src/lib/api/users.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import LinesThatCannotHide from '../../../src/lib/callrules/LinesThatCannotHide.svelte';
import PanelAccessEditor from '../../../src/lib/people/PanelAccessEditor.svelte';
import PasswordLinkView from '../../../src/lib/people/PasswordLinkView.svelte';
import SessionsList from '../../../src/lib/people/SessionsList.svelte';
import StepUpHost from '../../../src/lib/people/StepUpHost.svelte';
import { StepUpCancelled, stepUpRequest, withStepUp } from '../../../src/lib/people/step-up.svelte.ts';
import DepartmentSheet from '../../../src/routes/(console)/admin/people/departments/DepartmentSheet.svelte';
import department from '../../fixtures/accounts/department.json';
import me from '../../fixtures/accounts/me.json';
import stepUp from '../../fixtures/accounts/step-up.json';
import user from '../../fixtures/accounts/user.json';

type Strings = Parameters<typeof setStrings>[2];

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
	setCsrfToken('t0k');
});

afterEach(() => {
	vi.unstubAllGlobals();
	stepUpRequest.finish(false);
});

const json = (body: unknown, status = 200) =>
	new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });

describe('LinesThatCannotHide', () => {
	test("joins the line names with the console language's own separator and word (#349)", () => {
		setStrings('ar', 'rtl', { callrules: { lines_cannot_hide: '{lines}' } } as unknown as Strings);
		render(LinesThatCannotHide, {
			lines: [
				{ id: '1', name: 'Alpha' },
				{ id: '2', name: 'Beta' }
			]
		});
		expect(screen.getByText(/^Alpha\s\S+\s?Beta$/)).toBeInTheDocument();
		expect(screen.queryByText(/,/)).not.toBeInTheDocument();
	});
});

describe('DepartmentSheet', () => {
	async function edit(canEdit: boolean, response: Response, lines: { id: string; name: string }[] = []) {
		// Reads answer the department, the change the given answer
		const fetchMock = vi.fn<typeof fetch>((_input, init) =>
			Promise.resolve(
				(init?.method ?? 'GET') === 'GET'
					? json({
							success: true,
							data: {
								...department.data,
								can_edit_company_settings: canEdit,
								...(lines.length ? { lines_that_cannot_hide: lines } : {})
							}
						})
					: response.clone()
			)
		);
		vi.stubGlobal('fetch', fetchMock);
		const onsaved = vi.fn();
		render(DepartmentSheet, { department: await getDepartment('3'), onclose: vi.fn(), onsaved });
		return {
			fetchMock,
			onsaved,
			published: screen.getByRole('checkbox', { name: en.departments.published }),
			start: screen.getByRole('textbox', { name: 'From' }),
			end: screen.getByRole('textbox', { name: 'To' }),
			save: screen.getByRole('button', { name: 'Save' })
		};
	}

	test('a group administrator can read company settings and still save the name', async () => {
		const { fetchMock, onsaved, published, start, end, save } = await edit(false, json(department));
		expect(published).toBeChecked();
		expect(published).toBeDisabled();
		expect(start).toHaveValue('300');
		expect(end).toHaveValue('399');
		expect(start).toBeDisabled();
		expect(end).toBeDisabled();
		// Hiding the number is the company's own preference (P161 (3))
		const hide = screen.getByRole('checkbox', { name: /Hide the number on outside calls/ });
		expect(hide).toBeEnabled();
		await fireEvent.click(hide);
		await fireEvent.input(screen.getByRole('textbox', { name: /^Name/ }), { target: { value: 'Service' } });
		await fireEvent.click(save);
		await waitFor(() => expect(onsaved).toHaveBeenCalledOnce());
		expect(JSON.parse(String(fetchMock.mock.calls.find((c) => c[1]?.method === 'PATCH')?.[1]?.body))).toEqual(
			{
				name: 'Service',
				hide_number: true
			}
		);
	});

	test("the company's own administrator switches video calls between colleagues off (#396)", async () => {
		const { fetchMock, onsaved, save } = await edit(false, json(department));
		const video = screen.getByRole('checkbox', { name: /Video calls between colleagues/ });
		expect(video).toBeChecked();
		expect(video).toBeEnabled();
		await fireEvent.click(video);
		await fireEvent.click(save);
		await waitFor(() => expect(onsaved).toHaveBeenCalledOnce());
		expect(JSON.parse(String(fetchMock.mock.calls.find((c) => c[1]?.method === 'PATCH')?.[1]?.body))).toEqual(
			{ video_calls: false }
		);
	});

	test('a server administrator can change the range and publication', async () => {
		const { fetchMock, onsaved, published, start, end, save } = await edit(true, json(department));
		expect(published).toBeEnabled();
		expect(start).toBeEnabled();
		expect(end).toBeEnabled();
		await fireEvent.click(published);
		await fireEvent.input(start, { target: { value: '310' } });
		await fireEvent.input(end, { target: { value: '390' } });
		await fireEvent.click(save);
		await waitFor(() => expect(onsaved).toHaveBeenCalledOnce());
		expect(JSON.parse(String(fetchMock.mock.calls.find((c) => c[1]?.method === 'PATCH')?.[1]?.body))).toEqual(
			{
				published: false,
				number_range_start: '310',
				number_range_end: '390'
			}
		);
	});

	test('while hiding is on it names the lines a hidden call never uses', async () => {
		await edit(true, json(department), [
			{ id: '7', name: 'No hiding line' },
			{ id: '', name: '' }
		]);
		const named = en.callrules.lines_cannot_hide.replace('{lines}', 'No hiding line and ');
		expect(screen.queryByText(named, { exact: false })).not.toBeInTheDocument();
		await fireEvent.click(screen.getByRole('checkbox', { name: /Hide the number on outside calls/ }));
		expect(await screen.findByText(named, { exact: false })).toBeInTheDocument();
		await fireEvent.click(screen.getByRole('checkbox', { name: /Hide the number on outside calls/ }));
		await waitFor(() => expect(screen.queryByText(named, { exact: false })).not.toBeInTheDocument());
	});

	test('a change in permission while editing explains the refusal at the field', async () => {
		const error = "Only a server administrator can change a company's number range and publication.";
		const { published, save } = await edit(
			true,
			json({ success: false, code: 'company_settings_admin_only', error }, 403)
		);
		await fireEvent.click(published);
		await fireEvent.click(save);
		await waitFor(() => expect(published).toHaveAccessibleDescription(expect.stringContaining(error)));
	});
});

describe('PanelAccessEditor', () => {
	test('shows each section with its row, and saves only the sections that have a level', async () => {
		const save = vi.fn(async (sections: Record<string, string>) => ({ sections }));
		render(PanelAccessEditor, {
			id: 't',
			load: async () => ({ sections: { users: 'read' as const } }),
			save: save as never
		});
		const users = await screen.findByRole('combobox', { name: 'Level for Users' });
		expect(users).toHaveValue('read');
		expect(screen.getByRole('combobox', { name: 'Level for Audit log' })).toHaveValue('');

		await fireEvent.change(screen.getByRole('combobox', { name: 'Level for Recordings' }), {
			target: { value: 'none' }
		});
		await fireEvent.click(screen.getByRole('button', { name: 'Save panel access' }));
		await waitFor(() => expect(save).toHaveBeenCalledTimes(1));
		expect(save.mock.calls[0]?.[0]).toEqual({ users: 'read', recordings: 'none' });
		expect(await screen.findByText('Panel access saved.')).toBeInTheDocument();
	});

	test('without save the levels are words and the count says how many are capped', async () => {
		render(PanelAccessEditor, {
			id: 't',
			load: async () => ({ sections: { users: 'write' as const, audit: 'none' as const } })
		});
		expect(await screen.findByText('2 sections are capped.')).toBeInTheDocument();
		expect(screen.queryByRole('combobox')).toBeNull();
		expect(screen.getByText('Read and change')).toBeInTheDocument();
		expect(screen.queryByRole('button', { name: 'Save panel access' })).toBeNull();
	});

	test('a failed load says so and offers Try again', async () => {
		let fail = true;
		render(PanelAccessEditor, {
			id: 't',
			load: async () => {
				if (fail) throw new Error('No connection');
				return { sections: {} };
			}
		});
		expect(await screen.findByText('No connection')).toBeInTheDocument();
		fail = false;
		await fireEvent.click(screen.getByRole('button', { name: /Try again|Retry/ }));
		expect(await screen.findByText('No section is capped.')).toBeInTheDocument();
	});
});

const SESSIONS: Session[] = [
	{
		id: '11',
		created_at: '2026-12-05T08:00:00.000Z',
		last_seen_at: '2026-12-05T09:00:00.000Z',
		expires_at: null,
		remember: false,
		ip: '192.0.2.10',
		user_agent: 'Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0',
		current: true,
		impersonating_id: null
	},
	{
		id: '12',
		created_at: '2026-12-04T08:00:00.000Z',
		last_seen_at: '2026-12-04T09:00:00.000Z',
		expires_at: null,
		remember: true,
		ip: '',
		user_agent: 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/140.0 Safari/537.36',
		current: false,
		impersonating_id: null
	}
];

describe('SessionsList', () => {
	test('names each session, marks this browser, and ends another one', async () => {
		let list = [...SESSIONS];
		const end = vi.fn(async (id: string) => {
			list = list.filter((s) => s.id !== id);
		});
		render(SessionsList, { label: 'Sessions', load: async () => list, end });
		const rows = await screen.findAllByRole('listitem');
		expect(rows).toHaveLength(2);
		expect(within(rows[0]!).getByText('Firefox on Linux')).toBeInTheDocument();
		expect(within(rows[0]!).getByText('This browser')).toBeInTheDocument();
		expect(within(rows[0]!).queryByRole('button', { name: 'End' })).toBeNull();

		await fireEvent.click(within(rows[1]!).getByRole('button', { name: 'End' }));
		expect(end).toHaveBeenCalledWith('12');
		expect(await screen.findByText('Chrome on Windows signed out.')).toBeInTheDocument();
		await waitFor(() => expect(screen.getAllByRole('listitem')).toHaveLength(1));
	});

	test('a refused end says why near the list', async () => {
		render(SessionsList, {
			label: 'Sessions',
			load: async () => SESSIONS,
			end: async () => {
				throw new Error('You cannot end this session.');
			}
		});
		const rows = await screen.findAllByRole('listitem');
		await fireEvent.click(within(rows[1]!).getByRole('button', { name: 'End' }));
		expect(await screen.findByText('You cannot end this session.')).toBeInTheDocument();
	});
});

describe('withStepUp and the step-up dialog', () => {
	test('a request refused with step_up_required asks for the password, proves it and runs again', async () => {
		let stepped = false;
		const fetchMock = vi.fn(async (url: string, init?: RequestInit) => {
			if (url === '/api/me') return json({ ...me, data: { ...me.data, second_factor: '' } });
			if (url === '/api/auth/step-up') {
				stepped = JSON.parse(String(init?.body)).password === 'right';
				return stepped
					? json(stepUp)
					: json({ success: false, error: 'The password is wrong.', code: 'step_up_failed' }, 403);
			}
			if (url === '/api/users/2/second-factor')
				return stepped
					? json(user)
					: json({ success: false, error: 'Confirm your password first.', code: 'step_up_required' }, 403);
			return json({ success: false, error: 'not found' }, 404);
		});
		vi.stubGlobal('fetch', fetchMock);
		render(StepUpHost);

		const done = withStepUp(() => removeSecondFactor('2'));
		const dialog = await screen.findByRole('dialog', { name: 'Confirm it is you' });
		// The account has no second factor: no code is asked for
		await waitFor(() => expect(fetchMock).toHaveBeenCalledWith('/api/me', expect.anything()));
		expect(within(dialog).queryByLabelText(/Code from your app/)).toBeNull();

		await fireEvent.input(within(dialog).getByLabelText(/Your password/), { target: { value: 'wrong' } });
		await fireEvent.click(within(dialog).getByRole('button', { name: 'Confirm' }));
		expect(await within(dialog).findByText('The password is wrong.')).toBeInTheDocument();

		await fireEvent.input(within(dialog).getByLabelText(/Your password/), { target: { value: 'right' } });
		await fireEvent.click(within(dialog).getByRole('button', { name: 'Confirm' }));
		const answer = await done;
		expect(answer.username).toBe('jonas');
		const calls = fetchMock.mock.calls.filter(([u]) => u === '/api/users/2/second-factor');
		expect(calls).toHaveLength(2);
		expect(calls[1]?.[1]?.method).toBe('DELETE');
		await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
	});

	test('an account with a second factor is asked for the code too', async () => {
		vi.stubGlobal(
			'fetch',
			vi.fn(async (url: string) =>
				url === '/api/me' ? json({ ...me, data: { ...me.data, second_factor: 'totp' } }) : json({}, 404)
			)
		);
		render(StepUpHost);
		void stepUpRequest.ask();
		const dialog = await screen.findByRole('dialog', { name: 'Confirm it is you' });
		expect(await within(dialog).findByLabelText(/Code from your app/)).toBeInTheDocument();
	});

	test('Cancel ends the action with StepUpCancelled and nothing is sent again', async () => {
		const run = vi.fn(async () => {
			throw Object.assign(new Error('x'), { name: 'ApiError' });
		});
		vi.stubGlobal(
			'fetch',
			vi.fn(async (url: string) =>
				url === '/api/me'
					? json(me)
					: json({ success: false, error: 'Confirm first.', code: 'step_up_required' }, 403)
			)
		);
		render(StepUpHost);
		const done = withStepUp(() => removeSecondFactor('2'));
		const dialog = await screen.findByRole('dialog', { name: 'Confirm it is you' });
		await fireEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }));
		await expect(done).rejects.toBeInstanceOf(StepUpCancelled);
		expect(run).not.toHaveBeenCalled();
	});

	test('any other refusal is passed on without asking', async () => {
		vi.stubGlobal(
			'fetch',
			vi.fn(async () => json({ success: false, error: 'Not allowed.', code: 'permission_denied' }, 403))
		);
		await expect(withStepUp(() => removeSecondFactor('2'))).rejects.toThrow('Not allowed.');
		expect(stepUpRequest.open).toBe(false);
	});
});

describe('PasswordLinkView', () => {
	test('shows the link once with its end and a copy button', () => {
		render(PasswordLinkView, {
			link: {
				url: 'http://localhost:3376/set-password#example-link-token',
				expires_at: '2026-12-08T10:00:00.000Z',
				mail_queued: false
			},
			name: 'Noah Wolf'
		});
		expect(screen.getByText('Copy the link now. It is not shown again.')).toBeInTheDocument();
		expect(screen.getByText(/Noah Wolf sets a password with this link/)).toBeInTheDocument();
		expect(screen.getByText('http://localhost:3376/set-password#example-link-token')).toBeInTheDocument();
		expect(screen.getByRole('button', { name: /Copy/ })).toBeInTheDocument();
	});

	test('says where the link went when it was mailed too', () => {
		render(PasswordLinkView, {
			link: {
				url: 'http://localhost:3376/set-password#example-link-token',
				expires_at: '2026-12-08T10:00:00.000Z',
				mail_queued: true
			},
			name: 'Noah Wolf',
			email: 'noah.wolf@fernhill.example'
		});
		expect(screen.getByText('The link also went to noah.wolf@fernhill.example by mail.')).toBeInTheDocument();
		expect(screen.queryByText('Copy the link now. It is not shown again.')).toBeNull();
	});
});
