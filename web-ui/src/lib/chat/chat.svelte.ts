/**
 * The state of a chat page: the conversation list with its filter, the
 * open conversation and its messages, who types, and what the live events
 * change (chat.message, chat.conversation, chat.read, chat.typing and
 * resync, docs/chat.md). The console's Chat page and the web caller's chat
 * share it. A new instance per page; `onEvent` is handed to
 * onConsoleEvents.
 */

/* eslint-disable svelte/prefer-svelte-reactivity -- the maps live in $state.raw and are replaced whole, never changed in place; the set only guards reloads */
import {
	getConversation,
	listConversations,
	listMessages,
	markRead,
	sendMessage,
	sendTyping,
	type ChatConversation,
	type ChatMessage,
	type SendInput,
	type Show
} from '#lib/api/chat.ts';
import { ApiError } from '#lib/api/client.ts';
import type { ConsoleEvent } from '#lib/shell/live-events.svelte.ts';
import { newestId, prependPage, sortConversations, upsertMessage } from './logic.ts';

export const PAGE_SIZE = 50;
export const TYPING_SHOWS_MS = 6000;
export const TYPING_EVERY_MS = 3000;

export interface ChatOptions {
	/** The signed-in account's id */
	me: () => string;
	/** A message for the reader came while its conversation is not in front of them */
	onIncoming?: (m: ChatMessage, c: ChatConversation | null) => void;
	/** The open conversation went away (deleted, or the account lost it) */
	onLost?: (c: ChatConversation) => void;
	/** Whether the reader sees the open thread now (the tab is shown and focused) */
	looking?: () => boolean;
}

let clientSeq = 0;

function message(err: unknown, fallback: string): string {
	return err instanceof Error && err.message ? err.message : fallback;
}

export class ChatState {
	conversations = $state.raw<ChatConversation[]>([]);
	total = $state(0);
	show = $state<Show>('');
	search = $state('');
	/** Among the closed ones, only the missed live chats of blocked addresses (#1069) */
	blockedOnly = $state(false);
	/** How many of those there are */
	blockedMissed = $state(0);
	listLoading = $state(true);
	listError = $state<string | null>(null);

	selectedId = $state<string | null>(null);
	current = $state.raw<ChatConversation | null>(null);
	messages = $state.raw<ChatMessage[]>([]);
	hasMore = $state(false);
	threadLoading = $state(false);
	threadError = $state<string | null>(null);
	/** Who types in the open conversation, by account id */
	typing = $state.raw<Map<string, { name: string; until: number }>>(new Map());
	/** The newest message each other reader read in the open conversation */
	readMarks = $state.raw<Map<string, string>>(new Map());

	private listGen = 0;
	private threadGen = 0;
	private lastTyping = 0;
	private reloading = new Set<string>();

	constructor(private readonly o: ChatOptions) {}

	/** Loads the list for the filter and search. */
	async loadList(fallback: string): Promise<void> {
		const gen = ++this.listGen;
		try {
			const page = await listConversations({
				show: this.show,
				search: this.search || undefined,
				blocked: this.show !== 'closed' ? undefined : this.blockedOnly ? 'only' : 'hidden',
				limit: 200
			});
			if (gen !== this.listGen) return;
			this.conversations = page.items;
			this.total = page.total;
			this.blockedMissed = page.blocked_missed ?? 0;
			this.listError = null;
		} catch (err) {
			if (gen !== this.listGen) return;
			this.listError = message(err, fallback);
		} finally {
			if (gen === this.listGen) this.listLoading = false;
		}
	}

	/** Opens a conversation and loads its newest messages. */
	async select(id: string | null, fallback: string): Promise<void> {
		const gen = ++this.threadGen;
		this.selectedId = id;
		this.typing = new Map();
		this.readMarks = new Map();
		if (!id) {
			this.current = null;
			this.messages = [];
			return;
		}
		this.current = this.conversations.find((c) => c.id === id) ?? null;
		this.messages = [];
		this.threadLoading = true;
		this.threadError = null;
		try {
			const [c, page] = await Promise.all([getConversation(id), listMessages(id, { limit: PAGE_SIZE })]);
			if (gen !== this.threadGen) return;
			this.current = c;
			this.messages = page.items;
			this.hasMore = page.has_more;
			this.replace(c);
			void this.read();
		} catch (err) {
			if (gen !== this.threadGen) return;
			this.threadError = message(err, fallback);
		} finally {
			if (gen === this.threadGen) this.threadLoading = false;
		}
	}

	/** Loads the page before the oldest message shown. */
	async loadOlder(fallback: string): Promise<void> {
		const id = this.selectedId;
		if (!id || !this.hasMore) return;
		const gen = this.threadGen;
		try {
			const known = this.messages.filter((m) => !m.id.startsWith('pending-')).length;
			const page = await listMessages(id, { limit: PAGE_SIZE, offset: known });
			if (gen !== this.threadGen) return;
			this.messages = prependPage(this.messages, page.items);
			this.hasMore = page.has_more;
		} catch (err) {
			if (gen === this.threadGen) this.threadError = message(err, fallback);
		}
	}

	/** Moves the reader's read mark to the newest message, when they look at it. */
	async read(): Promise<void> {
		const c = this.current;
		if (!c || (this.o.looking && !this.o.looking())) return;
		const newest = newestId(this.messages);
		if (!newest || (c.unread_count === 0 && c.last_read_id === newest)) return;
		try {
			const mark = await markRead(c.id, newest);
			this.patch(c.id, { unread_count: 0, last_read_id: mark });
		} catch {
			// The next message tries again
		}
	}

	/**
	 * Sends a message. It shows at once as pending and is replaced by the
	 * server's copy (or its live event) when that comes.
	 */
	async send(input: SendInput): Promise<ChatMessage> {
		const c = this.current;
		if (!c) throw new Error('no conversation');
		const client_id = `c-${Date.now()}-${++clientSeq}`;
		const pending: ChatMessage = {
			id: `pending-${client_id}`,
			conversation_id: c.id,
			author: { kind: 'account', id: this.o.me(), name: '' },
			body: input.body,
			reply_to: null,
			attachments: [],
			mentions: [],
			system: null,
			client_id,
			direction: c.kind === 'external' ? 'out' : '',
			delivery: c.kind === 'external' ? 'queued' : '',
			delivery_error: '',
			created_at: new Date().toISOString(),
			edited_at: null,
			deleted: false,
			editable_until: null
		};
		this.messages = [...this.messages, pending];
		try {
			const m = await sendMessage(c.id, { ...input, client_id });
			// A live event that came before this answer is newer: it may say already that it went out
			if (this.selectedId === c.id && !this.messages.some((x) => x.id === m.id))
				this.messages = upsertMessage(this.messages, m);
			this.patch(c.id, { last_read_id: m.id, unread_count: 0, last_message_at: m.created_at });
			return m;
		} catch (err) {
			this.messages = this.messages.filter((x) => x.id !== pending.id);
			throw err;
		}
	}

	/** Puts a changed message (edit, delete) into the thread. */
	put(m: ChatMessage): void {
		if (m.conversation_id === this.selectedId) this.messages = upsertMessage(this.messages, m);
	}

	/** Says that the reader types, at most every few seconds. */
	typed(): void {
		const c = this.current;
		const now = Date.now();
		if (!c || !c.can.write || now - this.lastTyping < TYPING_EVERY_MS) return;
		this.lastTyping = now;
		void sendTyping(c.id).catch(() => {});
	}

	/** Replaces a conversation in the list and as the open one. */
	replace(c: ChatConversation): void {
		const i = this.conversations.findIndex((x) => x.id === c.id);
		if (i >= 0) {
			const next = [...this.conversations];
			next[i] = c;
			this.conversations = sortConversations(next);
		}
		if (this.selectedId === c.id) this.current = c;
	}

	private patch(id: string, fields: Partial<ChatConversation>): void {
		const c = this.conversations.find((x) => x.id === id);
		if (c) this.replace({ ...c, ...fields });
		else if (this.current?.id === id) this.current = { ...this.current, ...fields };
	}

	/** Loads one conversation again after a change; a 404 takes it away. */
	async reload(id: string): Promise<void> {
		if (this.reloading.has(id)) return;
		this.reloading.add(id);
		try {
			const c = await getConversation(id);
			const known = this.conversations.some((x) => x.id === id);
			if (known) this.replace(c);
			else if (this.fits(c)) {
				this.conversations = sortConversations([c, ...this.conversations]);
				this.total++;
			} else if (this.selectedId === id) this.current = c;
		} catch (err) {
			if (err instanceof ApiError && err.status === 404) this.drop(id);
		} finally {
			this.reloading.delete(id);
		}
	}

	/** Whether a conversation belongs in the list of the current filter. */
	fits(c: ChatConversation): boolean {
		if (this.search) return false;
		switch (this.show) {
			case 'team':
				return c.kind !== 'external';
			case 'external':
				return c.kind === 'external' && c.state !== 'closed';
			case 'waiting':
				return c.kind === 'external' && c.state === 'waiting' && !c.assignee;
			case 'mine':
				return c.kind === 'external' && c.state !== 'closed' && c.assignee?.id === this.o.me();
			case 'closed':
				return !this.blockedOnly && c.kind === 'external' && c.state === 'closed';
		}
		return c.kind !== 'external' || c.state !== 'closed';
	}

	private drop(id: string): void {
		const gone =
			this.conversations.find((x) => x.id === id) ?? (this.current?.id === id ? this.current : null);
		if (this.conversations.some((x) => x.id === id)) {
			this.conversations = this.conversations.filter((x) => x.id !== id);
			this.total = Math.max(0, this.total - 1);
		}
		if (this.selectedId === id) {
			this.selectedId = null;
			this.current = null;
			this.messages = [];
			if (gone) this.o.onLost?.(gone);
		}
	}

	/** Takes one live event of the console's socket. */
	onEvent = (e: ConsoleEvent): void => {
		if (e.type === 'resync') {
			void this.loadList('');
			if (this.selectedId) void this.catchUp();
			return;
		}
		if (!e.type.startsWith('chat.')) return;
		const chat = e.chat as
			| {
					conversation_id: string;
					message_id?: string;
					account_id?: string;
					name?: string;
					last_read_id?: string;
					message?: ChatMessage;
					gone?: boolean;
			  }
			| undefined;
		if (!chat?.conversation_id) return;
		const id = chat.conversation_id;
		const open = id === this.selectedId;
		switch (e.type) {
			case 'chat.message': {
				const m = chat.message;
				if (!m) return;
				const mine = m.author.kind === 'account' && m.author.id === this.o.me();
				if (open) {
					this.messages = upsertMessage(this.messages, m);
					if (m.author.kind !== 'system' && m.author.id) {
						const next = new Map(this.typing);
						next.delete(m.author.id);
						this.typing = next;
					}
				}
				const c = this.conversations.find((x) => x.id === id) ?? null;
				const incoming = !mine && !m.system && !m.deleted && !m.edited_at && !(open && this.lookingNow());
				if (c) {
					const fresh = !c.last_message || Number(m.id) >= Number(c.last_message.id);
					this.replace({
						...c,
						last_message: fresh
							? {
									id: m.id,
									author_name: m.author.name,
									text: m.body.slice(0, 140),
									system: m.system,
									files: m.attachments.length,
									deleted: m.deleted,
									created_at: m.created_at
								}
							: c.last_message,
						last_message_at: fresh ? m.created_at : c.last_message_at,
						unread_count: c.unread_count + (incoming && fresh ? 1 : 0)
					});
				} else {
					void this.reload(id);
				}
				if (open && this.lookingNow()) void this.read();
				if (incoming) {
					this.o.onIncoming?.(m, c);
				}
				return;
			}
			case 'chat.conversation':
				// A conversation the reader lost goes without asking the server
				if (chat.gone) this.drop(id);
				else void this.reload(id);
				return;
			case 'chat.read':
				if (open && chat.account_id && chat.last_read_id) {
					const next = new Map(this.readMarks);
					next.set(chat.account_id, chat.last_read_id);
					this.readMarks = next;
				}
				return;
			case 'chat.typing':
				if (open && chat.account_id && chat.account_id !== this.o.me()) {
					const next = new Map(this.typing);
					next.set(chat.account_id, { name: chat.name ?? '', until: Date.now() + TYPING_SHOWS_MS });
					this.typing = next;
				}
				return;
		}
	};

	private lookingNow(): boolean {
		return this.o.looking ? this.o.looking() : true;
	}

	/** After a lost socket: the messages after the newest one shown. */
	private async catchUp(): Promise<void> {
		const id = this.selectedId;
		let after = newestId(this.messages);
		if (!id) return;
		try {
			const limit = after ? 200 : PAGE_SIZE;
			for (;;) {
				const page = await listMessages(id, after ? { after_id: after, limit } : { limit });
				if (id !== this.selectedId) return;
				for (const m of page.items) this.messages = upsertMessage(this.messages, m);
				// After an id the server answers the oldest first, and never says that there are more
				const last = newestId(page.items);
				if (!after || page.items.length < limit || last === after) break;
				after = last;
			}
			void this.reload(id);
		} catch {
			// The next event or reload tries again
		}
	}
}
