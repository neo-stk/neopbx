/**
 * The step-up of a provider account in a window of its own
 * (lib/identity/provider-step-up.ts, StepUpHost): the page keeps the
 * change, sends it again once the window answers done, says why when it
 * answers anything else, and keeps the change unsaved on Cancel. The
 * window's answer comes on the BroadcastChannel as the /step-up page sends
 * it. With the real English strings, against a fake server.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { ApiError, setCsrfToken } from '../../../src/lib/api/client.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import { STEP_UP_CHANNEL, readAnswer, tell, windowHref } from '../../../src/lib/identity/provider-step-up.ts';
import StepUpHost from '../../../src/lib/people/StepUpHost.svelte';
import { StepUpCancelled, stepUpRequest, withStepUp } from '../../../src/lib/people/step-up.svelte.ts';
import GeneralTab from '../../../src/lib/settings/tabs/GeneralTab.svelte';
import { session } from '../../../src/lib/state/session.svelte.ts';
import ToastHost from '#lib/ui/ToastHost.svelte';
import me from '../../fixtures/accounts/me.json';
import accountSettings from '../../fixtures/accounts/account-settings.json';
import general from '../../fixtures/settings/general.json';
import { fail, fakeServer, ok } from '../public/fake-server.ts';

type Strings = Parameters<typeof setStrings>[2];

let server: ReturnType<typeof fakeServer>;
let opened: string[];
let openResult: object | null;

const providerMe = ok({
	...me.data,
	identity_source: 'oidc',
	identity_provider_id: '1',
	identity_provider_name: 'Fernhill Login'
});

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
	setCsrfToken('t0k');
	server = fakeServer();
	opened = [];
	openResult = {};
	vi.stubGlobal(
		'open',
		vi.fn((url: string) => {
			opened.push(url);
			return openResult;
		})
	);
});

afterEach(() => {
	stepUpRequest.finish(false);
	vi.unstubAllGlobals();
	delete (window as unknown as { neopbxDesktop?: unknown }).neopbxDesktop;
});

/** The attempt of the last window StepUpHost opened */
function attemptOfWindow(): string {
	const url = new URL(opened.at(-1)!, 'http://localhost');
	return new URLSearchParams(url.searchParams.get('return_to')!.split('?')[1]).get('attempt')!;
}

/** The /step-up page in the window answers */
async function windowAnswers(answer: string) {
	await waitFor(() => expect(opened).toHaveLength(1));
	tell(attemptOfWindow(), readAnswer(answer)!);
}

describe('the answers', () => {
	test('known answers stay, unknown ones count as refused, none is null', () => {
		expect(readAnswer('done')).toBe('done');
		expect(readAnswer('not_signed_in_again')).toBe('not_signed_in_again');
		expect(readAnswer('failed')).toBe('refused');
		expect(readAnswer('')).toBeNull();
		expect(readAnswer(null)).toBeNull();
	});

	test('the window goes to the step-up and comes back to /step-up with its attempt', () => {
		expect(windowHref('ab12')).toBe('/api/auth/oidc/step-up?return_to=%2Fstep-up%3Fattempt%3Dab12');
	});

	test('an answer for another attempt is not this dialog’s', async () => {
		server.reply('GET /api/me', providerMe);
		render(StepUpHost);
		const proven = stepUpRequest.ask();
		await fireEvent.click(await screen.findByRole('button', { name: 'Continue' }));
		await waitFor(() => expect(opened).toHaveLength(1));
		const other = new BroadcastChannel(STEP_UP_CHANNEL);
		other.postMessage({ attempt: 'someone-else', answer: 'done' });
		other.close();
		await new Promise((r) => setTimeout(r, 30));
		expect(stepUpRequest.open).toBe(true);
		tell(attemptOfWindow(), 'done');
		await expect(proven).resolves.toBe(true);
	});
});

describe('StepUpHost for a provider account', () => {
	test('Continue opens the window and the page stays; done sends the request again', async () => {
		server.reply('GET /api/me', providerMe);
		const assign = vi.fn();
		vi.stubGlobal('location', { ...window.location, pathname: '/admin/settings/server', search: '', assign });
		render(StepUpHost);
		const run = vi
			.fn<() => Promise<string>>()
			.mockRejectedValueOnce(new ApiError('Confirm it is you first.', 403, { code: 'step_up_required' }))
			.mockResolvedValueOnce('saved');
		const result = withStepUp(run);
		expect(
			await screen.findByText(
				'Confirm at Fernhill Login that it is you. It opens in a new window, and your change stays on this page.'
			)
		).toBeInTheDocument();
		expect(screen.queryByLabelText('Your password')).toBeNull();
		await fireEvent.click(screen.getByRole('button', { name: 'Continue' }));
		expect(opened[0]).toMatch(/^\/api\/auth\/oidc\/step-up\?return_to=%2Fstep-up%3Fattempt%3D[0-9a-f]{24}$/);
		expect(assign).not.toHaveBeenCalled();
		expect(
			await screen.findByText(
				'Sign in at Fernhill Login in the new window. Your change is saved as soon as it confirms.'
			)
		).toBeInTheDocument();
		expect(screen.getByRole('button', { name: 'Open again' })).toBeInTheDocument();
		tell(attemptOfWindow(), 'done');
		await expect(result).resolves.toBe('saved');
		expect(run).toHaveBeenCalledTimes(2);
	});

	test('a provider that let the person through says why, with what to do and the docs; Try again opens a new window', async () => {
		server.reply('GET /api/me', providerMe);
		render(StepUpHost);
		const proven = stepUpRequest.ask();
		await fireEvent.click(await screen.findByRole('button', { name: 'Continue' }));
		await windowAnswers('not_signed_in_again');
		const alert = await screen.findByRole('alert');
		expect(alert).toHaveTextContent(
			'Fernhill Login did not ask you to sign in again, so it could not confirm it is you. Sign out at Fernhill Login, sign in there again and try once more.'
		);
		expect(alert).toHaveTextContent(
			'If it keeps happening, an administrator can check how Fernhill Login handles this.'
		);
		expect(screen.getByRole('link', { name: 'See the docs' })).toHaveAttribute(
			'href',
			'https://neopbx.org/docs/administration/provider-check#what-neopbx-asks-for'
		);
		expect(stepUpRequest.open).toBe(true);
		await fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
		expect(opened).toHaveLength(2);
		expect(screen.queryByRole('alert')).toBeNull();
		tell(attemptOfWindow(), 'done');
		await expect(proven).resolves.toBe(true);
	});

	test.each([
		[
			'other_person',
			'You signed in at Fernhill Login as someone else. Sign in there as yourself and try again.'
		],
		['too_late', 'The confirmation took too long. Try again.'],
		['refused', 'Fernhill Login did not confirm it is you. The sign-in there was cancelled or refused.'],
		['unavailable', 'Fernhill Login cannot be reached right now. Try again in a moment.']
	])('the answer %s is said in the dialog, and Cancel ends it unconfirmed', async (answer, sentence) => {
		server.reply('GET /api/me', providerMe);
		render(StepUpHost);
		const proven = stepUpRequest.ask();
		await fireEvent.click(await screen.findByRole('button', { name: 'Continue' }));
		await windowAnswers(answer);
		expect(await screen.findByRole('alert')).toHaveTextContent(sentence);
		expect(screen.queryByRole('link', { name: 'See the docs' })).toBeNull();
		await fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
		await expect(proven).resolves.toBe(false);
	});

	test('where no window opens, the page itself goes to the provider', async () => {
		openResult = null;
		server.reply('GET /api/me', providerMe);
		const assign = vi.fn();
		vi.stubGlobal('location', { ...window.location, pathname: '/settings', search: '?tab=sso', assign });
		render(StepUpHost);
		void stepUpRequest.ask();
		await fireEvent.click(await screen.findByRole('button', { name: 'Continue' }));
		expect(assign).toHaveBeenCalledWith('/api/auth/oidc/step-up?return_to=%2Fsettings%3Ftab%3Dsso');
	});

	test('a desktop app without the step-up window gets the page flow, never a window it would hand to the browser', async () => {
		(window as unknown as { neopbxDesktop: object }).neopbxDesktop = { version: 1 };
		server.reply('GET /api/me', providerMe);
		const assign = vi.fn();
		vi.stubGlobal('location', { ...window.location, pathname: '/account', search: '', assign });
		render(StepUpHost);
		void stepUpRequest.ask();
		// It is not told that a window opens and the change stays on the page
		expect(
			await screen.findByText(
				'Confirm at Fernhill Login that it is you. You come back to this page afterwards.'
			)
		).toBeTruthy();
		await fireEvent.click(await screen.findByRole('button', { name: 'Continue' }));
		expect(opened).toEqual([]);
		expect(assign).toHaveBeenCalledWith('/api/auth/oidc/step-up?return_to=%2Faccount');
	});

	test('back from the page flow, the page says why once', async () => {
		server.reply('GET /api/me', providerMe);
		const replace = vi.spyOn(history, 'replaceState');
		vi.stubGlobal('location', {
			...window.location,
			href: 'http://localhost/admin/settings/server?step_up=not_signed_in_again',
			pathname: '/admin/settings/server',
			search: '?step_up=not_signed_in_again'
		});
		render(ToastHost);
		render(StepUpHost);
		expect(
			await screen.findByText(
				'Fernhill Login did not ask you to sign in again, so it could not confirm it is you. Sign out at Fernhill Login, sign in there again and try once more.'
			)
		).toBeInTheDocument();
		expect(replace.mock.calls.at(-1)?.[2]).toBe('/admin/settings/server');
	});
});

describe('Settings › Server with a provider account', () => {
	beforeEach(() => {
		session.permissions = ['server.config'];
		server.reply('GET /api/settings/general', { body: general });
		server.reply('GET /api/settings/accounts', { body: accountSettings });
	});
	afterEach(() => {
		session.permissions = [];
	});

	async function changeName() {
		render(ToastHost);
		render(GeneralTab);
		const field = await screen.findByLabelText('Server name');
		await fireEvent.input(field, { target: { value: 'Fernhill IT Berlin' } });
		server.reply('PATCH /api/settings/general', fail(403, 'step_up_required', 'Confirm it is you first.'));
		server.reply('GET /api/me', providerMe);
		await fireEvent.click(screen.getByRole('button', { name: 'Save changes' }));
		await fireEvent.click(await screen.findByRole('button', { name: 'Continue' }));
		return field as HTMLInputElement;
	}

	test('the change is saved once the window confirms', async () => {
		await changeName();
		server.reply('PATCH /api/settings/general', ok({ ...general.data, server_name: 'Fernhill IT Berlin' }));
		await windowAnswers('done');
		await waitFor(() => expect(server.posted('PATCH /api/settings/general')).toHaveLength(2));
		expect(server.posted('PATCH /api/settings/general')[1]).toEqual({ server_name: 'Fernhill IT Berlin' });
		expect(await screen.findByText('Saved: Server name Fernhill IT Berlin.')).toBeInTheDocument();
	});

	test('a failed confirmation keeps what was typed, unsaved, to try again', async () => {
		const field = await changeName();
		await windowAnswers('not_signed_in_again');
		await screen.findByRole('alert');
		await fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
		await waitFor(() => expect(stepUpRequest.open).toBe(false));
		expect(field.value).toBe('Fernhill IT Berlin');
		expect(server.posted('PATCH /api/settings/general')).toHaveLength(1);
		expect(screen.getByRole('button', { name: 'Save changes' })).toBeEnabled();
	});
});

test('a cancelled step-up is StepUpCancelled', async () => {
	const result = withStepUp(async () => {
		throw new ApiError('Confirm it is you first.', 403, { code: 'step_up_required' });
	});
	await waitFor(() => expect(stepUpRequest.open).toBe(true));
	stepUpRequest.finish(false);
	await expect(result).rejects.toBeInstanceOf(StepUpCancelled);
});

test('a provider account is not told it needs its password', async () => {
	server.reply('GET /api/me', providerMe);
	render(StepUpHost);
	void stepUpRequest.ask();
	await screen.findByRole('button', { name: 'Continue' });
	expect(screen.queryByText('This change needs your password again.')).toBeNull();
});

test('a provider that sent no sign-in time is named for it, with the docs of that provider', async () => {
	server.reply(
		'GET /api/me',
		ok({
			...me.data,
			identity_source: 'oidc',
			identity_provider_id: '1',
			identity_provider_name: 'Fernhill Entra',
			identity_provider_kind: 'microsoft_entra_id'
		})
	);
	render(StepUpHost);
	const proven = stepUpRequest.ask();
	await fireEvent.click(await screen.findByRole('button', { name: 'Continue' }));
	await windowAnswers('no_sign_in_time');
	const alert = await screen.findByRole('alert');
	expect(alert).toHaveTextContent(
		'Fernhill Entra confirmed it is you but did not say when you signed in, so NeoPBX cannot accept it. An administrator has to let Fernhill Entra send the sign-in time.'
	);
	expect(alert).not.toHaveTextContent('did not ask you to sign in again');
	// Another try would fail the same way until an administrator changes the provider
	expect(screen.queryByRole('button', { name: 'Try again' })).toBeNull();
	expect(screen.getByRole('link', { name: 'See the docs' })).toHaveAttribute(
		'href',
		'https://neopbx.org/docs/administration/provider-check#microsoft-entra-id'
	);
	await fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
	await expect(proven).resolves.toBe(false);
});

test('signed out while the window was at the provider: the dialog says so and leads to the sign-in page', async () => {
	server.reply('GET /api/me', providerMe);
	const assign = vi.fn();
	vi.stubGlobal('location', { ...window.location, pathname: '/admin/settings/server', search: '', assign });
	render(StepUpHost);
	const proven = stepUpRequest.ask();
	await fireEvent.click(await screen.findByRole('button', { name: 'Continue' }));
	await windowAnswers('signed_out');
	expect(await screen.findByRole('alert')).toHaveTextContent(
		'You were signed out meanwhile. Sign in again and make the change once more.'
	);
	expect(screen.queryByRole('button', { name: 'Try again' })).toBeNull();
	await fireEvent.click(screen.getByRole('button', { name: 'Go to the sign-in page' }));
	expect(assign).toHaveBeenCalledWith('/login?return=%2Fadmin%2Fsettings%2Fserver');
	stepUpRequest.finish(false);
	await expect(proven).resolves.toBe(false);
});
