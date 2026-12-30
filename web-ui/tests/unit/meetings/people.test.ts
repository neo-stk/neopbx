/** The People list of a meeting, as an organiser has it. */
import { render, screen } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { expect, test } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import type { Participant } from '../../../src/lib/api/meetings.ts';
import PeoplePanel from '../../../src/lib/meetings/PeoplePanel.svelte';
import type { MeetingSession } from '../../../src/lib/meetings/session.svelte.ts';

test('offers only Remove for somebody removed whom the room still holds', async () => {
	setStrings('en', 'ltr', en as Parameters<typeof setStrings>[2]);
	const kai = { id: '2', name: 'Kai', role: 'participant', via: 'browser' };
	const show = (state: string) => {
		const present = [{ ...kai, state, in_room: true } as Participant];
		return render(PeoplePanel, {
			session: { organises: true, lobby: [], me: null, present, peers: [] } as unknown as MeetingSession
		});
	};
	const actions = async () => {
		await userEvent.click(screen.getByRole('button', { name: en.meet.actions_for.replace('{name}', 'Kai') }));
		return screen.getAllByRole('menuitem').map((item) => item.textContent?.trim());
	};

	const admitted = show('admitted');
	expect((await actions()).length).toBeGreaterThan(1);
	admitted.unmount();
	show('removed');
	expect((await actions()).join()).toContain(en.meet.remove_menu);
	expect(screen.getAllByRole('menuitem')).toHaveLength(1);
});
