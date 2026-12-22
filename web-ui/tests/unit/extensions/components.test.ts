/**
 * The shared parts of the extension pages with the real English strings:
 * the preview of a bulk change and the dialog that shows a device's SIP
 * login once.
 */
import { render, screen, within } from '@testing-library/svelte';
import { beforeEach, describe, expect, test } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import type { DeviceSecret } from '../../../src/lib/api/extensions.ts';
import BulkPreview from '../../../src/lib/extensions/BulkPreview.svelte';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import CredentialsDialog from '../../../src/lib/extensions/CredentialsDialog.svelte';

type Strings = Parameters<typeof setStrings>[2];

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
});

const row = (over: Partial<Parameters<typeof BulkPreview>[1]['rows'][number]>) => ({
	key: '0',
	number: '210',
	name: 'Meeting room',
	ok: true,
	note: '',
	...over
});

/** The count line's text as a reader hears it */
const countLine = () => document.querySelector('.bulk-preview p')?.textContent?.replace(/\s+/g, ' ').trim();

describe('BulkPreview', () => {
	test('says how many are left out and why, row by row', () => {
		render(BulkPreview, {
			rows: [
				row({ key: '0' }),
				row({
					key: '1',
					number: '210',
					name: 'Twin',
					ok: false,
					note: 'This internal number is taken.'
				}),
				row({ key: '2', number: '211', name: 'Door phone' })
			]
		});
		expect(countLine()).toBe('1 row is left out. Extensions to add: 2.');
		const table = screen.getByRole('table', { name: 'Preview' });
		const twin = within(table).getByText('Twin').closest('tr') as HTMLElement;
		expect(within(twin).getByText('Left out')).toBeInTheDocument();
		expect(within(twin).getByText('This internal number is taken.')).toBeInTheDocument();
		const door = within(table).getByText('Door phone').closest('tr') as HTMLElement;
		expect(within(door).getByText('Will be added')).toBeInTheDocument();
		expect(
			within(table)
				.getAllByRole('columnheader')
				.map((h) => h.textContent?.trim())
		).toEqual(['Number', 'Name', 'What happens']);
	});

	test('without anything left out it counts what is added', () => {
		render(BulkPreview, { rows: [row({ key: '0' }), row({ key: '1', number: '211' })] });
		expect(countLine()).toBe('2 extensions will be added.');
	});
});

describe('CredentialsDialog', () => {
	const secret = (over: Partial<DeviceSecret>): DeviceSecret => ({
		id: '12',
		extension_id: '1',
		department_id: '1',
		name: 'Headset softphone',
		kind: 'sip',
		transport: 'udp',
		sip_username: 'dev-12',
		emergency_caller_id: '',
		enabled: true,
		credential_expires_at: null,
		client_kind: '',
		last_seen_at: null,
		created_at: '2026-12-05T09:00:00.000Z',
		updated_at: '2026-12-05T09:00:00.000Z',
		sip_password: 'made-up-for-the-test',
		sip_server: 'pbx.fernhill.example',
		sip_port: 5060,
		...over
	});

	test('a new softphone: the warning, every value with Copy, and the QR code', async () => {
		render(CredentialsDialog, { secret: secret({}), reason: 'new', onclose: () => {} });
		const dialog = await screen.findByRole('dialog', { name: 'SIP login of Headset softphone' });
		expect(within(dialog).getByText(/Copy the password now/)).toBeInTheDocument();
		expect(within(dialog).getByText('pbx.fernhill.example:5060')).toBeInTheDocument();
		expect(within(dialog).getAllByText('dev-12')).toHaveLength(2);
		expect(within(dialog).getByRole('button', { name: 'Copy SIP password' })).toBeInTheDocument();
		// The password has a visible label like the other values
		expect(within(dialog).getByText('SIP password')).toBeVisible();
		expect(
			within(dialog).getByRole('img', { name: 'QR code with the SIP login of Headset softphone' })
		).toBeInTheDocument();
	});

	test('a desk phone shown again: no warning and no QR code', async () => {
		render(CredentialsDialog, {
			secret: secret({ kind: 'desk_phone', name: 'Desk phone' }),
			reason: 'shown',
			onclose: () => {}
		});
		const dialog = await screen.findByRole('dialog', { name: 'SIP login of Desk phone' });
		expect(within(dialog).queryByText(/Copy the password now/)).toBeNull();
		expect(within(dialog).queryByRole('img')).toBeNull();
	});

	test('the web caller: no server or port, a note that it signs in by itself', async () => {
		render(CredentialsDialog, {
			secret: secret({ kind: 'web', transport: 'ws', sip_port: 0, name: 'Web caller' }),
			reason: 'new',
			onclose: () => {}
		});
		const dialog = await screen.findByRole('dialog', { name: 'SIP login of Web caller' });
		expect(within(dialog).queryByText('Server')).toBeNull();
		expect(within(dialog).getByText(/The web caller signs in with these by itself/)).toBeInTheDocument();
		expect(within(dialog).queryByRole('img')).toBeNull();
	});
});
