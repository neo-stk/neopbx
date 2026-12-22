/**
 * The transfer sheet of Supervisor > Live with the real English strings: a
 * whole row sends the call, and the sheet says when the people list was
 * cut before everyone loaded (#889).
 */
import { fireEvent, render, screen } from '@testing-library/svelte';
import { beforeEach, describe, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import type { SupervisorLivePerson } from '../../../src/lib/api/supervisor.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import TransferSheet from '../../../src/lib/supervisor/TransferSheet.svelte';

type Strings = Parameters<typeof setStrings>[2];

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
});

const person = (id: string, number: string, name: string): SupervisorLivePerson =>
	({
		extension_id: id,
		number,
		name,
		department_name: 'Support',
		status: 'available',
		status_message: '',
		line: 'idle',
		calls: [],
		may_open_status: false,
		may_set_status: false
	}) as unknown as SupervisorLivePerson;

const people = [person('3', '202', 'Lea Brandt'), person('4', '203', 'Lukas Meyer')];

describe('TransferSheet', () => {
	test('a row sends the call to that person', async () => {
		const onselect = vi.fn();
		render(TransferSheet, { callerLabel: 'Jonas Weber', people, onselect, onclose: () => undefined });
		await fireEvent.click(screen.getByRole('button', { name: /Lea Brandt/ }));
		expect(onselect).toHaveBeenCalledWith('202', 'Lea Brandt');
	});

	test('says how many people are listed when the list was cut', () => {
		render(TransferSheet, {
			callerLabel: 'Jonas Weber',
			people,
			listedOf: 12_000,
			onselect: () => undefined,
			onclose: () => undefined
		});
		expect(
			screen.getByText(/2 of 12,000 people are listed\. Type a number to reach the others\./)
		).toBeTruthy();
	});

	test('says nothing about it when everyone loaded', () => {
		render(TransferSheet, {
			callerLabel: 'Jonas Weber',
			people,
			listedOf: 2,
			onselect: () => undefined,
			onclose: () => undefined
		});
		expect(screen.queryByText(/people are listed/)).toBeNull();
	});
});
