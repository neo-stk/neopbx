/**
 * The provisioning dialog of a DECT base set up by hand lists each
 * handset's login under its own heading (#1121). No SIP password comes
 * with the dialog: each one is fetched on its own Show password, for that
 * device only (decision P91), and a refusal says why.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setCsrfToken } from '../../../src/lib/api/client.ts';
import type { PhoneProvisioning } from '../../../src/lib/api/phones.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import ProvisioningDialog from '../../../src/lib/phones/ProvisioningDialog.svelte';
import fixture from '../../fixtures/phones/provisioning.json';

type Strings = Parameters<typeof setStrings>[2];

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
	setCsrfToken('test-csrf');
});
afterEach(() => vi.unstubAllGlobals());

const json = (status: number, body: unknown) =>
	new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });

// What POST /api/devices/18/password/reveal answers
const revealed = {
	id: '18',
	extension_id: '9',
	department_id: '2',
	name: 'Handset',
	kind: 'desk_phone',
	transport: 'udp',
	sip_username: 'dev-18',
	emergency_caller_id: '',
	enabled: true,
	credential_expires_at: null,
	client_kind: '',
	last_seen_at: null,
	created_at: '2026-12-11T01:19:55.199Z',
	updated_at: '2026-12-11T01:19:55.199Z',
	sip_server: 'pbx.fernhill.example',
	sip_port: 5060
};

describe('ProvisioningDialog', () => {
	test("a base's handsets show their logins and no password", () => {
		const fetch = vi.fn();
		vi.stubGlobal('fetch', fetch);
		render(ProvisioningDialog, { data: fixture.data as unknown as PhoneProvisioning, onclose: () => {} });
		expect(screen.getByRole('heading', { name: en.phones.handset_line.replace('{slot}', '2') })).toBeTruthy();
		expect(screen.getByText('dev-18')).toBeTruthy();
		expect(screen.getAllByRole('button', { name: en.phones.byhand_show_password })).toHaveLength(2);
		expect(fetch).not.toHaveBeenCalled();
	});

	test('a handset on another transport than its base shows its own (#2611)', () => {
		const shown = (handset: object) => {
			const data = structuredClone(fixture.data);
			Object.assign(data.manual.handsets[0]!, handset);
			const { unmount } = render(ProvisioningDialog, {
				data: data as unknown as PhoneProvisioning,
				onclose: () => {}
			});
			const n = [screen.queryAllByText('udp').length, screen.queryAllByText('5060').length];
			unmount();
			return n;
		};
		expect(shown({})).toEqual([1, 1]);
		expect(shown({ transport: 'tls', sip_port: 5061 })).toEqual([0, 0]);
	});

	test("Show password fetches that one device's password", async () => {
		const calls: string[] = [];
		vi.stubGlobal(
			'fetch',
			vi.fn(async (url: string, init?: RequestInit) => {
				calls.push(`${init?.method} ${url}`);
				return json(200, { success: true, data: { ...revealed, sip_password: 'handset-pass-18' } });
			})
		);
		render(ProvisioningDialog, { data: fixture.data as unknown as PhoneProvisioning, onclose: () => {} });
		const buttons = screen.getAllByRole('button', { name: en.phones.byhand_show_password });
		await fireEvent.click(buttons[1]!);
		await waitFor(() => expect(calls).toEqual(['POST /api/devices/18/password/reveal']));
		await waitFor(() => expect(screen.getByText('handset-pass-18')).toBeTruthy());
		expect(calls).toEqual(['POST /api/devices/18/password/reveal']);
		expect(screen.getAllByRole('button', { name: en.phones.byhand_show_password })).toHaveLength(1);
	});

	test('past the limit the dialog says so', async () => {
		const limited = en.api_errors.sip_limit_show_password;
		vi.stubGlobal(
			'fetch',
			vi.fn(async () => json(429, { success: false, error: limited, code: 'password_reveal_limited' }))
		);
		render(ProvisioningDialog, { data: fixture.data as unknown as PhoneProvisioning, onclose: () => {} });
		await fireEvent.click(screen.getAllByRole('button', { name: en.phones.byhand_show_password })[0]!);
		await waitFor(() => expect(screen.getByText(limited)).toBeTruthy());
	});

	test('a desk phone shows no handset', () => {
		const data = structuredClone(fixture.data) as unknown as PhoneProvisioning;
		data.manual.handsets = [];
		render(ProvisioningDialog, { data, onclose: () => {} });
		expect(screen.queryByRole('heading', { name: en.phones.handset_line.replace('{slot}', '2') })).toBeNull();
	});
});
