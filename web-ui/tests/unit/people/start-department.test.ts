import { afterEach, describe, expect, test } from 'vitest';

import type { Department } from '#lib/api/departments.ts';
import { startDepartments } from '#lib/people/start-department.ts';
import { session } from '#lib/state/session.svelte.ts';

const dept = (id: string, isDefault = false) => ({ id, name: `D${id}`, is_default: isDefault }) as Department;
const all = [dept('1'), dept('2', true), dept('3')];

/** A person who may edit queues in these departments, or everywhere */
function may(...ids: string[]) {
	session.grants = {
		everywhere: ids.length ? [] : ['queue.edit'],
		departments: ids.map((id) => ({ id, name: `D${id}`, permissions: ['queue.edit'] }))
	};
}
const pick = (from: readonly Department[]) => {
	const { list, start, first } = startDepartments('queue.edit', from);
	return { list: list.map((d) => d.id), start, first };
};

describe('startDepartments', () => {
	afterEach(() => (session.grants = { everywhere: [], departments: [] }));

	test('leaves the default department to the server and offers it first', () => {
		may('1', '2');
		expect(pick(all)).toEqual({ list: ['2', '1'], start: '', first: '2' });
	});

	test('starts in a department the person may edit when the default is not one', () => {
		may('3');
		expect(pick(all)).toEqual({ list: ['3'], start: '3', first: '3' });
		may('1', '3');
		expect(pick(all)).toEqual({ list: ['1', '3'], start: '1', first: '1' });
	});

	test('goes by the rights of a person who may not list the departments', () => {
		may('3');
		expect(pick([])).toEqual({ list: ['3'], start: '3', first: '3' });
		may();
		expect(pick([])).toEqual({ list: [], start: '', first: '' });
	});
});
