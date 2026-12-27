/**
 * The CSV import sheet with the real English strings: it checks the file
 * before it offers anything, says per row what is wrong, and sends
 * good_rows only when rows are left out.
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { beforeEach, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import type { ImportAnswer, ImportMode, ImportRow } from '../../../src/lib/api/imports.ts';
import { refusedName, rowNotes } from '../../../src/lib/imports/imports.ts';
import ImportSheet from '../../../src/lib/imports/ImportSheet.svelte';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import { eventKey } from '../../../src/lib/account/security-events.ts';

type Strings = Parameters<typeof setStrings>[2];
beforeEach(() => setStrings('en', 'ltr', en as unknown as Strings));

const cell = (row: number, column: string, error: string) => ({ row, column, code: 'x', error });
const answer = (bad: boolean, created = 0): ImportAnswer<ImportRow> => ({
	read: 2,
	valid: bad ? 1 : 2,
	created,
	rows: [
		{ row: 2, ok: true },
		{ row: 3, ok: !bad }
	],
	refused: bad ? [cell(3, 'DID', 'This number is on a trunk already.')] : [],
	left_out: [cell(2, 'EmailAddress', 'No account has this address.')],
	ignored_columns: ['MAC'],
	warnings: [],
	refused_file: bad ? 'number,error\n2,DID: This number is on a trunk already.\n' : ''
});

async function open(bad: boolean, warning = '') {
	const warnings = warning ? [{ code: 'x', error: warning }] : [];
	const send = vi.fn((_: File, mode: ImportMode) =>
		Promise.resolve({ ...answer(bad, mode.check ? 0 : 1), warnings })
	);
	const onsaved = vi.fn();
	const { unmount } = render(ImportSheet, {
		props: {
			title: 'Import numbers',
			intro: 'Columns.',
			columns: [],
			send,
			onclose: () => {},
			onsaved
		}
	});
	const file = new File(['number\n1\n2\n'], 'list.csv', { type: 'text/csv' });
	await fireEvent.change(screen.getByLabelText('CSV file'), { target: { files: [file] } });
	await screen.findByRole('table', { name: 'Preview' });
	return { send, onsaved, unmount, modes: () => send.mock.calls.map((c) => c[1]) };
}

test('checks the file, names the refused cell and imports only the good rows', async () => {
	const { modes, onsaved } = await open(true);
	expect(modes()).toEqual([{ check: true }]);
	const rows = within(screen.getByRole('table', { name: 'Preview' })).getAllByRole('row');
	expect(within(rows[2]!).getByText('Left out')).toBeInTheDocument();
	expect(within(rows[2]!).getByText('DID: This number is on a trunk already.')).toBeInTheDocument();
	expect(within(rows[1]!).getByText('EmailAddress: No account has this address.')).toBeInTheDocument();
	expect(screen.getByText('Columns not read: MAC.')).toBeInTheDocument();
	await fireEvent.click(screen.getByRole('button', { name: 'Import 1 row' }));
	await waitFor(() => expect(onsaved).toHaveBeenCalledOnce());
	expect(modes()).toEqual([{ check: true }, { good_rows: true }]);
});

test('imports the whole file when nothing is refused', async () => {
	const { modes } = await open(false);
	await fireEvent.click(screen.getByRole('button', { name: 'Import 2 rows' }));
	await waitFor(() => expect(modes()).toEqual([{ check: true }, {}]));
});

test('offers the rows left out as a file, and only then', async () => {
	const made: Blob[] = [];
	URL.createObjectURL = (b) => (made.push(b as Blob), 'blob:x');
	URL.revokeObjectURL = () => {};
	const name = vi.fn();
	const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (
		this: HTMLAnchorElement
	) {
		name(this.download);
	});
	const { unmount } = await open(true);
	await fireEvent.click(screen.getByRole('button', { name: 'Save the rows left out' }));
	expect(name).toHaveBeenCalledWith('list-left-out.csv');
	expect(await made[0]!.text()).toContain('DID: This number is on a trunk already.');
	click.mockRestore();
	unmount();
	await open(false);
	expect(screen.queryByRole('button', { name: 'Save the rows left out' })).toBeNull();
	expect(refusedName('')).toBe('import-left-out.csv');
});

test('a warning of the check is shown, and the import waits for it', async () => {
	await open(false, 'Set the console address first.');
	expect(screen.getByText('Set the console address first.')).toBeInTheDocument();
	expect(screen.getByRole('button', { name: 'Import 2 rows' })).toBeDisabled();
});

test('keeps several notes of a row together', () => {
	const a = answer(true);
	a.refused.push(cell(3, 'Name', 'Too long.'));
	expect(rowNotes(a).get(3)).toEqual(['DID: This number is on a trunk already.', 'Name: Too long.']);
});

test('every own security event has a text, also one of a newer server', () => {
	const texts = en.account as Record<string, string>;
	for (const action of ['auth.signed_in', 'account.password_link_created', 'account.something_new'])
		expect(texts[eventKey(action).replace('account.', '')]).toBeTruthy();
});
