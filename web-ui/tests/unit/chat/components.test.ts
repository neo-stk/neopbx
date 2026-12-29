/**
 * The chat's parts with the real English strings: a message (mentions,
 * deleted, delivery, a system line) and the composer (Enter sends,
 * Shift+Enter does not, a text too long is refused before it goes out).
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { beforeEach, describe, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import type { ChatFile } from '../../../src/lib/api/chat.ts';
import Composer from '../../../src/lib/chat/Composer.svelte';
import { ChatDraft } from '../../../src/lib/chat/draft.svelte.ts';
import MessageItem from '../../../src/lib/chat/MessageItem.svelte';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import { msg } from './fixtures.ts';

type Strings = Parameters<typeof setStrings>[2];

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
});

function item(
	props: Partial<Parameters<typeof render<typeof MessageItem>>[1]> & { message: ReturnType<typeof msg> }
) {
	return render(MessageItem, {
		me: '1',
		head: true,
		edit: false,
		remove: false,
		reply: false,
		...props
	} as never);
}

describe('MessageItem', () => {
	test('marks the names a message mentions, and only those', () => {
		const { container } = item({
			message: msg('1', { body: 'Hi @ben and @carl', mentions: [{ account_id: '2', username: 'ben' }] })
		});
		const marks = [...container.querySelectorAll('.mention')].map((e) => e.textContent);
		expect(marks).toEqual(['@ben']);
		expect(container.querySelector('.text')?.textContent).toBe('Hi @ben and @carl');
	});

	test('a message that names the reader stands out', () => {
		const { container } = item({ message: msg('1', { mentions: [{ account_id: '1', username: 'clara' }] }) });
		expect(container.querySelector('.msg')?.classList.contains('named')).toBe(true);
	});

	test('a deleted message keeps its place without text', () => {
		item({ message: msg('1', { body: '', deleted: true }) });
		expect(screen.getByText('This message was deleted.')).toBeTruthy();
	});

	test('a message to a customer says how far it got', () => {
		item({ message: msg('1', { direction: 'out', delivery: 'failed' }) });
		expect(screen.getByText('Not delivered')).toBeTruthy();
	});

	test('a system line is a sentence in the reader language', () => {
		item({
			message: msg('1', {
				author: { kind: 'system', id: '', name: '' },
				body: '',
				system: { code: 'taken', vars: { name: 'Ben Schulz' } }
			})
		});
		expect(screen.getByText('Ben Schulz took the conversation.')).toBeTruthy();
	});

	test('the menu offers only what the reader may do', async () => {
		item({ message: msg('1'), reply: true, edit: false, remove: true });
		await fireEvent.click(screen.getByRole('button', { name: 'Message actions' }));
		expect(screen.getByRole('menuitem', { name: /Reply/ })).toBeTruthy();
		expect(screen.getByRole('menuitem', { name: /Delete message/ })).toBeTruthy();
		expect(screen.queryByRole('menuitem', { name: /Edit/ })).toBeNull();
	});
});

describe('MessageItem avatars (#1102)', () => {
	test('the head of a group shows the author: an account by initials until its picture, a number by the person glyph', () => {
		const ben = item({
			message: msg('1', { author: { kind: 'account', id: '5', name: 'Ben Schulz' } }),
			avatar: true
		});
		expect(ben.container.querySelector('.avatar')?.textContent?.trim()).toBe('BS');
		ben.unmount();
		const number = item({
			message: msg('2', { author: { kind: 'contact', id: '9', name: '+49 30 23125 821' } }),
			avatar: true
		});
		const box = number.container.querySelector('.avatar');
		// The person glyph, no initials made from the number's digits
		expect(box?.querySelector('.material-icons')).not.toBeNull();
		expect(
			box?.textContent?.replace(box.querySelector('.material-icons')?.textContent ?? '', '').trim()
		).toBe('');
		number.unmount();
		const direct = item({ message: msg('3', { author: { kind: 'account', id: '5', name: 'Ben Schulz' } }) });
		expect(direct.container.querySelector('.avatar')).toBeNull();
	});
});

describe('Composer', () => {
	function composer(onsend = vi.fn().mockResolvedValue(undefined), maxRunes = 4000) {
		render(Composer, { label: 'Message to Ben Schulz', files: true, maxRunes, onsend });
		return {
			onsend,
			field: screen.getByRole('textbox', { name: 'Message to Ben Schulz' }) as HTMLTextAreaElement
		};
	}

	test('Enter sends the text and empties the field; Shift+Enter does not send', async () => {
		const { onsend, field } = composer();
		await fireEvent.input(field, { target: { value: 'Hello Ben' } });
		await fireEvent.keyDown(field, { key: 'Enter', shiftKey: true });
		expect(onsend).not.toHaveBeenCalled();
		await fireEvent.keyDown(field, { key: 'Enter' });
		await waitFor(() => expect(onsend).toHaveBeenCalledWith('Hello Ben', []));
		await waitFor(() => expect(field.value).toBe(''));
	});

	test('an empty text is not sent', async () => {
		const { onsend, field } = composer();
		await fireEvent.input(field, { target: { value: '   ' } });
		await fireEvent.keyDown(field, { key: 'Enter' });
		expect(onsend).not.toHaveBeenCalled();
		expect((screen.getByRole('button', { name: /Send/ }) as HTMLButtonElement).disabled).toBe(true);
	});

	test('a text too long says so and is not sent', async () => {
		const { onsend, field } = composer(undefined, 5);
		await fireEvent.input(field, { target: { value: 'Too long' } });
		expect(screen.getByText('The message is longer than 5 characters.')).toBeTruthy();
		await fireEvent.keyDown(field, { key: 'Enter' });
		expect(onsend).not.toHaveBeenCalled();
	});

	test('an edit leaves the attached files for the next message', async () => {
		const draft = new ChatDraft();
		draft.files = [
			{ id: 'f1', name: 'plan.pdf', media_type: 'application/pdf', size_bytes: 1024 } as ChatFile
		];
		draft.edit(msg('10', { body: 'Helo' }));
		const onedit = vi.fn().mockResolvedValue(undefined);
		render(Composer, { label: 'Message', files: true, maxRunes: 4000, onsend: vi.fn(), onedit, draft });
		await fireEvent.keyDown(screen.getByRole('textbox', { name: 'Message' }), { key: 'Enter' });
		await waitFor(() => expect(draft.editing).toBeNull());
		expect(onedit).toHaveBeenCalledOnce();
		expect(draft.text).toBe('');
		expect(screen.getByText('plan.pdf')).toBeInTheDocument();
	});

	test('a refused message keeps the text and says why', async () => {
		const { field } = composer(
			vi.fn().mockRejectedValue(new Error('The person asked for no more messages (STOP).'))
		);
		await fireEvent.input(field, { target: { value: 'Hello' } });
		await fireEvent.keyDown(field, { key: 'Enter' });
		expect(await screen.findByText('The person asked for no more messages (STOP).')).toBeTruthy();
		expect(field.value).toBe('Hello');
	});
});
