/** Writing in a meeting's chat. */
import { render, screen } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { expect, test } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import ChatPanel from '../../../src/lib/meetings/ChatPanel.svelte';
import type { MeetingSession } from '../../../src/lib/meetings/session.svelte.ts';

test('sends a message once when Enter is pressed twice, and gives it back when it did not go out', async () => {
	setStrings('en', 'ltr', en as Parameters<typeof setStrings>[2]);
	Element.prototype.scrollTo = () => undefined;
	const sent: string[] = [];
	let answer!: (ok: boolean) => void;
	const session = {
		organises: true,
		messages: [],
		me: null,
		meeting: null,
		busy: false,
		error: null,
		send: (text: string) => {
			sent.push(text);
			return new Promise<boolean>((resolve) => (answer = resolve));
		}
	};
	render(ChatPanel, { session: session as unknown as MeetingSession });
	const field = screen.getByRole<HTMLTextAreaElement>('textbox');
	await userEvent.type(field, 'Hello{Enter}{Enter}');
	expect(sent).toEqual(['Hello']);
	answer(false);
	await screen.findByText(en.meet.chat_failed);
	expect(field.value).toBe('Hello');
});
