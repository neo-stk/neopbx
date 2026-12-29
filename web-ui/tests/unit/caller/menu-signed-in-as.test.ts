import { afterEach, expect, it, vi } from 'vitest';

const { getUnread, listMyBoxes } = vi.hoisted(() => ({ getUnread: vi.fn(), listMyBoxes: vi.fn() }));
vi.mock('#lib/api/chat.ts', async (original) => ({ ...(await original<object>()), getUnread }));
vi.mock('#lib/api/voicemail.ts', async (original) => ({ ...(await original<object>()), listMyBoxes }));

import { counts } from '#lib/caller/counts.svelte.ts';
import { menuPlaces } from '#lib/caller/menu.svelte.ts';
import { session } from '#lib/state/session.svelte.ts';

afterEach(() => {
	session.impersonation = null;
});

// #3206: neither the places nor their counts while an admin is signed in as the person
it('the menu has chat and voicemail for the person, not for an admin signed in as them', async () => {
	getUnread.mockResolvedValue({ messages: 3 });
	listMyBoxes.mockResolvedValue({ items: [{ id: '1', new_messages: 2 }] });
	const places = () => menuPlaces().map((p) => p.id);

	await counts.load();
	expect(places()).toEqual(expect.arrayContaining(['chat', 'voicemail']));
	expect([counts.chats, counts.voicemails]).toEqual([3, 2]);

	session.impersonation = { admin_username: 'adam' } as NonNullable<typeof session.impersonation>;
	getUnread.mockClear();
	listMyBoxes.mockClear();
	await counts.load();
	expect(places()).not.toContain('chat');
	expect(places()).not.toContain('voicemail');
	expect([counts.chats, counts.voicemails]).toEqual([0, 0]);
	expect(getUnread).not.toHaveBeenCalled();
	expect(listMyBoxes).not.toHaveBeenCalled();
});
