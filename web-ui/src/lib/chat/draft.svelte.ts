/**
 * What the reader is writing in one conversation: the text, the files, the
 * message it answers or changes, and what sending it says. The chat page
 * keeps one per conversation, so each has its own when the reader goes
 * back and forth, and a file that arrives late lands where it was picked.
 */

import type { ChatFile, ChatMessage } from '#lib/api/chat.ts';

export class ChatDraft {
	text = $state('');
	files = $state.raw<ChatFile[]>([]);
	replyTo = $state.raw<ChatMessage | null>(null);
	editing = $state.raw<ChatMessage | null>(null);
	busy = $state(false);
	uploading = $state(false);
	error = $state('');

	reply(m: ChatMessage): void {
		this.editing = null;
		this.replyTo = m;
	}

	/** An edit starts with the message's text */
	edit(m: ChatMessage): void {
		this.replyTo = null;
		this.editing = m;
		this.text = m.body;
	}

	/** Ends a reply or an edit */
	cancel(): void {
		if (this.editing) this.text = '';
		this.replyTo = null;
		this.editing = null;
	}

	/** The message went out */
	sent(): void {
		this.text = '';
		this.files = [];
		this.replyTo = null;
		this.editing = null;
	}
}
