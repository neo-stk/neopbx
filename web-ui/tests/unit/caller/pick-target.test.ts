/**
 * Whom Transfer and Add person offer: a colleague in do not disturb can be
 * picked only for a call the emergency service may be on (#2690), and then
 * only for the call itself: a call from here would not ring them.
 */
import { fireEvent, render, screen } from '@testing-library/svelte';
import { beforeEach, describe, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import type { PresenceEntry } from '../../../src/lib/api/presence.ts';
import PickTarget from '../../../src/lib/caller/PickTarget.svelte';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';

beforeEach(() => setStrings('en', 'ltr', en as unknown as Parameters<typeof setStrings>[2]));

const person = (id: string, number: string, name: string, status: string) =>
	({
		extension_id: id,
		number,
		name,
		status,
		status_message: '',
		line: 'idle',
		ringing: false,
		devices_online: 1
	}) as unknown as PresenceEntry;
const colleagues = [person('2', '202', 'Lea Brandt', 'dnd'), person('3', '203', 'Lukas Meyer', 'available')];

describe('PickTarget', () => {
	test('a colleague in do not disturb cannot be picked for an ordinary call', async () => {
		const onpick = vi.fn();
		render(PickTarget, { colleagues, picked: null, onpick });
		const lea = screen.getByRole('radio', { name: /Lea Brandt/ });
		expect(lea.getAttribute('aria-disabled')).toBe('true');
		await fireEvent.click(lea);
		expect(onpick).not.toHaveBeenCalled();
	});

	test('when the emergency service may be calling back they can, with their status shown', async () => {
		const onpick = vi.fn();
		render(PickTarget, { colleagues, picked: null, callBack: true, onpick });
		const lea = screen.getByRole('radio', { name: /Lea Brandt/ });
		expect(lea.getAttribute('aria-disabled')).toBeNull();
		expect(lea.textContent).toContain('Do not disturb');
		await fireEvent.click(lea);
		expect(onpick).toHaveBeenCalledWith({ number: '202', name: 'Lea Brandt', quiet: true });
		await fireEvent.click(screen.getByRole('radio', { name: /Lukas Meyer/ }));
		expect(onpick).toHaveBeenLastCalledWith({ number: '203', name: 'Lukas Meyer', quiet: false });
	});
});
