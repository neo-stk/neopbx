/**
 * The extension sheet's note on the lines a hidden call never uses
 * (P161a (5)), with the real English strings and recorded answers.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setCsrfToken } from '../../../src/lib/api/client.ts';
import type { Department } from '../../../src/lib/api/departments.ts';
import type { Extension } from '../../../src/lib/api/extensions.ts';
import ExtensionSheet from '../../../src/lib/extensions/ExtensionSheet.svelte';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import department from '../../fixtures/accounts/department.json';
import extension from '../../fixtures/accounts/extension.json';

type Strings = Parameters<typeof setStrings>[2];

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
	setCsrfToken('t0k');
});

afterEach(() => {
	vi.unstubAllGlobals();
});

const json = (body: unknown) =>
	new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } });

test('while the extension hides its number the sheet names the lines a hidden call never uses', async () => {
	const lines = [{ id: '7', name: 'No hiding line' }];
	const fetchMock = vi.fn<typeof fetch>((input) => {
		const url = String(input);
		if (url.includes('/api/extensions/102')) {
			return Promise.resolve(
				json({ success: true, data: { ...extension.data, lines_that_cannot_hide: lines } })
			);
		}
		if (url.includes('/api/departments/3')) {
			return Promise.resolve(
				json({ success: true, data: { ...department.data, lines_that_cannot_hide: lines } })
			);
		}
		return Promise.resolve(json({ success: true, data: { department_id: '3', numbers: [] } }));
	});
	vi.stubGlobal('fetch', fetchMock);
	render(ExtensionSheet, {
		extension: extension.data as unknown as Extension,
		departments: [department.data as unknown as Department],
		onclose: vi.fn(),
		onsaved: vi.fn()
	});
	const named = en.callrules.lines_cannot_hide.replace('{lines}', 'No hiding line');
	// The department shows the number: nothing to name
	expect(screen.queryByText(named)).not.toBeInTheDocument();
	const choice = screen.getByRole('combobox', { name: /Show the number on outside calls/ });
	await fireEvent.change(choice, { target: { value: 'never' } });
	expect(await screen.findByText(named)).toBeInTheDocument();
	expect(fetchMock.mock.calls.some((c) => String(c[0]).includes('/api/extensions/102'))).toBe(true);
	await fireEvent.change(choice, { target: { value: 'always' } });
	await waitFor(() => expect(screen.queryByText(named)).not.toBeInTheDocument());
});
