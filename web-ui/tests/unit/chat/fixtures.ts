/** Messages and conversations as the server sends them, for the chat's tests. */
import type { ChatConversation, ChatMessage } from '../../../src/lib/api/chat.ts';

export function msg(id: string, fields: Partial<ChatMessage> = {}): ChatMessage {
	return {
		id,
		conversation_id: '7',
		author: { kind: 'account', id: '2', name: 'Ben Schulz' },
		body: 'Hello',
		reply_to: null,
		attachments: [],
		mentions: [],
		system: null,
		client_id: '',
		direction: '',
		delivery: '',
		delivery_error: '',
		created_at: '2026-12-06T09:00:00.000Z',
		edited_at: null,
		deleted: false,
		editable_until: '2026-12-06T10:00:00.000Z',
		...fields
	};
}

export function conv(fields: Partial<ChatConversation> = {}): ChatConversation {
	return {
		id: '7',
		kind: 'group',
		title: 'Project Elbe',
		department_id: null,
		state: 'open',
		channel: '',
		channel_address: '',
		contact: null,
		peer: null,
		assignee: null,
		offered_to: null,
		offered_to_me: false,
		destination: null,
		destination_name: '',
		member_count: 4,
		role: 'member',
		muted: false,
		last_message: null,
		last_message_at: null,
		unread_count: 0,
		last_read_id: '0',
		closed_at: null,
		can: {
			write: true,
			manage: false,
			take: false,
			decline: false,
			transfer: false,
			close: false,
			reopen: false,
			delete: false,
			leave: true
		},
		created_at: '2026-12-01T09:00:00.000Z',
		updated_at: '2026-12-01T09:00:00.000Z',
		...fields
	};
}
