/**
 * Conflict confirmation in InstallThemeSheet:
 * - displays package name/ID, both versions, and both signers with short key fingerprints;
 * - blocks confirmation for non-owners when requires_owner is true;
 * - retries the upload with allow_signer_change / allow_downgrade once confirmed by an owner.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setCsrfToken } from '../../../src/lib/api/client.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import InstallThemeSheet from '../../../src/lib/settings/InstallThemeSheet.svelte';
import { session } from '../../../src/lib/state/session.svelte.ts';
import { stepUpRequest } from '../../../src/lib/people/step-up.svelte.ts';
import { closeDialogs } from '#lib/ui/dialogs.svelte.ts';

type Strings = Parameters<typeof setStrings>[2];

const json = (body: unknown, status = 200) =>
	new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });

const SIGNER_CONFLICT = {
	success: false,
	error: 'This package is signed by a different key than the installed version.',
	code: 'theme_signer_changed',
	conflict: {
		package_id: 'org.example.theme.acme',
		package_name: 'Acme Theme',
		current_version: '2.0.0',
		next_version: '1.5.0',
		next_sha256: 'a'.repeat(64),
		current_signer: {
			signed: true,
			key_id: 'acme-key-1',
			name: 'Acme Release',
			key_fingerprint: 'abcdef123456'
		},
		next_signer: {
			signed: false
		},
		signer_changed: true,
		downgrade: true,
		requires_owner: true
	}
};

const INSTALLED = {
	success: true,
	data: {
		id: '42',
		package_id: 'org.example.theme.acme',
		name: 'Acme Theme',
		version: '1.5.0',
		description: '',
		author: 'Acme',
		license: 'MIT',
		signed: false,
		verified: false,
		signer_key_id: '',
		source_kind: 'upload',
		active: false,
		department_configurable: true,
		has_custom_css: false,
		revision: 'rev1',
		light_swatches: ['#ffffff', '#f4f6f8', '#006a9c', '#171c20'],
		dark_swatches: ['#181d21', '#14181c', '#38bdf8', '#e8edf1'],
		created_at: '2026-12-29T12:00:00Z',
		updated_at: '2026-12-29T12:00:00Z'
	}
};

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
	setCsrfToken('csrf-test');
	session.isOwner = true;
});

afterEach(() => {
	vi.unstubAllGlobals();
	stepUpRequest.finish(false);
	closeDialogs();
	session.isOwner = false;
});

describe('InstallThemeSheet conflict confirmation', () => {
	test('shows both signers and versions and retries with confirmation flags for owners', async () => {
		const fetchMock = vi
			.fn()
			.mockResolvedValueOnce(json(SIGNER_CONFLICT, 409))
			.mockResolvedValueOnce(json(INSTALLED, 200));
		vi.stubGlobal('fetch', fetchMock);

		const oninstalled = vi.fn();
		const onclose = vi.fn();
		render(InstallThemeSheet, { requireSigned: false, directories: [], onclose, oninstalled });

		const input = document.querySelector('input[type="file"]') as HTMLInputElement;
		const file = new File(['zip'], 'acme.neopkg', { type: 'application/zip' });
		await fireEvent.change(input, { target: { files: [file] } });
		await fireEvent.click(screen.getByRole('button', { name: 'Install theme' }));

		expect(await screen.findByText('Replace package with different signer?')).toBeInTheDocument();
		expect(screen.getByText('Acme Theme (org.example.theme.acme)')).toBeInTheDocument();
		expect(screen.getByText('2.0.0')).toBeInTheDocument();
		expect(screen.getByText('1.5.0')).toBeInTheDocument();
		expect(screen.getByText('Acme Release (acme-key-1, abcdef123456)')).toBeInTheDocument();
		expect(screen.getByText('Unsigned')).toBeInTheDocument();

		await fireEvent.click(screen.getByRole('button', { name: 'Replace package' }));
		await waitFor(() => expect(oninstalled).toHaveBeenCalledTimes(1));

		const retryBody = fetchMock.mock.calls[1]![1]!.body as FormData;
		expect(retryBody.get('allow_signer_change')).toBe('true');
		expect(retryBody.get('allow_downgrade')).toBe('true');
		expect(retryBody.get('expected_sha256')).toBe('a'.repeat(64));
	});

	test('shows owner-only notice and hides Replace button for non-owners on signer change', async () => {
		session.isOwner = false;
		const fetchMock = vi.fn().mockResolvedValueOnce(json(SIGNER_CONFLICT, 409));
		vi.stubGlobal('fetch', fetchMock);

		render(InstallThemeSheet, {
			requireSigned: false,
			directories: [],
			onclose: vi.fn(),
			oninstalled: vi.fn()
		});

		const input = document.querySelector('input[type="file"]') as HTMLInputElement;
		const file = new File(['zip'], 'acme.neopkg', { type: 'application/zip' });
		await fireEvent.change(input, { target: { files: [file] } });
		await fireEvent.click(screen.getByRole('button', { name: 'Install theme' }));

		expect(await screen.findByText('Replace package with different signer?')).toBeInTheDocument();
		expect(screen.getByText(en.settings.appearance.packages_confirm_owner_only)).toBeInTheDocument();
		expect(screen.queryByRole('button', { name: 'Replace package' })).toBeNull();
	});
});
