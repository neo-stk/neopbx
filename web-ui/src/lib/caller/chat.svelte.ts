/**
 * The caller's shared Quiet chat state, wrapping lib/chat/chat.svelte.ts
 * so /phone/chat (the conversation list in the middle column) and
 * SideDetail (the open conversation in the right column on wide screens)
 * stay in step without duplicating live-event subscriptions or fetches.
 */

import { goto } from '$app/navigation';
import { page } from '$app/state';
import {
	getPreferences,
	listQuickReplies,
	type ChatConversation,
	type ChatQuickReply,
	type Show
} from '#lib/api/chat.ts';
import { ChatState } from '#lib/chat/chat.svelte.ts';
import { acceptOf } from '#lib/chat/logic.ts';
import { alertText, chatAlerts, playChime, showSystemNotification } from '#lib/chat/notify.svelte.ts';
import { t } from '#lib/i18n/i18n.svelte.ts';
import { link } from '#lib/nav.ts';
import { onConsoleEvents } from '#lib/shell/live-events.svelte.ts';
import { can, session } from '#lib/state/session.svelte.ts';
import { ui } from './ui.svelte.ts';

class CallerChat {
	readonly state: ChatState;
	accept = $state('');
	quickReplies = $state.raw<ChatQuickReply[]>([]);

	private refs = 0;
	private stopEvents: (() => void) | null = null;
	private onFocus: (() => void) | null = null;
	private loadedMeta = false;

	constructor() {
		this.state = new ChatState({
			me: () => session.raw?.user.id ?? '',
			looking: () => typeof document === 'undefined' || (!document.hidden && document.hasFocus()),
			onIncoming: (m, c) => {
				const { title, body } = alertText(m, c, t('chat.title'));
				ui.say(body ? t('chat.toast_message', { name: m.author.name || title, text: body }) : title);
				if (chatAlerts.sound) playChime();
				showSystemNotification(title, body, () => this.open(m.conversation_id));
			},
			onLost: (c) => ui.say(t('chat.lost', { title: c.title }))
		});
	}

	/** Starts listening to live chat events while /phone/chat is mounted. */
	acquire(): () => void {
		this.refs++;
		if (this.refs === 1) {
			this.stopEvents = onConsoleEvents(this.state.onEvent);
			this.onFocus = () => {
				void this.state.read();
				this.loadMeta();
			};
			if (typeof window !== 'undefined') {
				window.addEventListener('focus', this.onFocus);
				document.addEventListener('visibilitychange', this.onFocus);
			}
			this.loadMeta();
		}
		return () => {
			this.refs = Math.max(0, this.refs - 1);
			if (this.refs === 0) {
				this.stopEvents?.();
				this.stopEvents = null;
				if (this.onFocus && typeof window !== 'undefined') {
					window.removeEventListener('focus', this.onFocus);
					document.removeEventListener('visibilitychange', this.onFocus);
				}
				this.onFocus = null;
			}
		};
	}

	/** The accepted files and the quick replies, once; after a failure the next look at the chat asks again */
	private loadMeta(): void {
		if (this.loadedMeta) return;
		this.loadedMeta = true;
		const failed = () => {
			this.loadedMeta = false;
		};
		getPreferences().then((p) => {
			this.accept = acceptOf(p.file_types);
		}, failed);
		if (can('chat.view')) {
			listQuickReplies().then((p) => {
				this.quickReplies = p.items;
			}, failed);
		}
	}

	address(params: { c?: string | null; show?: Show }): string {
		// eslint-disable-next-line svelte/prefer-svelte-reactivity
		const q = new URLSearchParams(page.url.searchParams.toString());
		if (params.c !== undefined) {
			if (params.c) q.set('c', params.c);
			else q.delete('c');
		}
		if (params.show !== undefined) {
			if (params.show) q.set('show', params.show);
			else q.delete('show');
		}
		const s = q.toString();
		return link('/phone/chat') + (s ? '?' + s : '');
	}

	open(id: string | null): void {
		// A person's page over the conversation gives way to it
		ui.selected = null;
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(this.address({ c: id }), { reset: false });
	}

	/** The reader no longer has this conversation; another one that is open by now stays */
	gone(id: string): void {
		void this.state.loadList(t('chat.load_failed'));
		if (page.url.searchParams.get('c') === id) this.open(null);
	}

	setShow(show: Show): void {
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(this.address({ show, c: null }), { reset: false, replace: true });
		if (show === this.state.show) void this.state.loadList(t('chat.load_failed'));
	}

	setSearch(q: string): void {
		this.state.search = q;
		void this.state.loadList(t('chat.load_failed'));
	}

	started(c: ChatConversation): void {
		this.state.replace(c);
		if (!this.state.conversations.some((x) => x.id === c.id)) {
			this.state.conversations = [c, ...this.state.conversations];
		}
		this.open(c.id);
	}
}

export const callerChat = new CallerChat();
