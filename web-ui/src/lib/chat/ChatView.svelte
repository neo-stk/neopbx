<!--
  The chat: the list of conversations and the open one side by side, or
  in turn on narrow screens and in the web caller. The open conversation
  and the filter are in the address (?c=, ?show=), so Back works and a
  link opens the same conversation. Live events keep both up to date;
  a message for a conversation that is not in front of the reader gives a
  toast, a sound and, while the tab is hidden, a notification.
-->
<script lang="ts">
	import { onMount, untrack } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import {
		getPreferences,
		listQuickReplies,
		setPreferences,
		type ChatConversation,
		type ChatPreferences,
		type ChatQuickReply,
		type Show
	} from '#lib/api/chat.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import { onConsoleEvents } from '#lib/shell/live-events.svelte.ts';
	import { can, session } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuDivider from '#lib/ui/MenuDivider.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ChatState } from './chat.svelte.ts';
	import ConversationHeader from './ConversationHeader.svelte';
	import BusyWidgets from '#lib/livechat/BusyWidgets.svelte';
	import ConversationList from './ConversationList.svelte';
	import { ChatDraft } from './draft.svelte.ts';
	import { acceptOf, conversationTitle, SHOW_KEY } from './logic.ts';
	import MembersSheet from './MembersSheet.svelte';
	import NewConversationSheet from './NewConversationSheet.svelte';
	import { alertText, chatAlerts, playChime, showSystemNotification } from './notify.svelte.ts';
	import Thread from './Thread.svelte';
	import TransferDialog from './TransferDialog.svelte';

	interface Props {
		/** The page's address: /chat or /phone/chat */
		base: string;
		/** One column always (the web caller) */
		compact?: boolean;
		/** A link to the chat's settings for people who may change them */
		settingsHref?: string;
	}

	let { base, compact = false, settingsHref }: Props = $props();

	const me = $derived(session.raw?.user.id ?? '');
	const agent = $derived(can('chat.view'));
	const chat = new ChatState({
		me: () => session.raw?.user.id ?? '',
		looking: () => typeof document === 'undefined' || (!document.hidden && document.hasFocus()),
		onIncoming: (m, c) => {
			const { title, body } = alertText(m, c, t('chat.title'));
			toast.show({
				type: 'info',
				title,
				message: body
					? t('chat.toast_message', { name: m.author.name || title, text: body })
					: t('chat.new_message'),
				action: { label: t('chat.open'), onclick: () => open(m.conversation_id) }
			});
			if (chatAlerts.sound) playChime();
			showSystemNotification(title, body, () => open(m.conversation_id));
		},
		onLost: (c) => toast.warning(t('chat.lost', { title: conversationTitle(c) }))
	});

	let creating = $state(false);
	let membersOf = $state.raw<ChatConversation | null>(null);
	let transferOf = $state.raw<ChatConversation | null>(null);
	let quickReplies = $state.raw<ChatQuickReply[]>([]);
	let accept = $state('');
	let prefs = $state.raw<ChatPreferences | null>(null);

	// What is being written, by conversation. Only looked up, never drawn from
	// eslint-disable-next-line svelte/prefer-svelte-reactivity
	const drafts = new Map<string, ChatDraft>();
	function draftOf(id: string): ChatDraft {
		const d = drafts.get(id) ?? new ChatDraft();
		drafts.set(id, d);
		return d;
	}

	const shows = $derived<Show[]>(
		agent ? ['', 'team', 'external', 'waiting', 'mine', 'closed'] : ['', 'team']
	);
	const selected = $derived(page.url.searchParams.get('c'));
	const show = $derived((page.url.searchParams.get('show') ?? '') as Show);

	function address(params: { c?: string | null; show?: Show }): string {
		// A copy to build an address from, not state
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
		return link(base) + (s ? '?' + s : '');
	}

	function open(id: string | null) {
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(address({ c: id }), { reset: false });
	}

	// The address decides the filter and the open conversation
	$effect(() => {
		const s = SHOW_KEY[show] !== undefined ? show : '';
		untrack(() => {
			if (s !== chat.show || chat.listLoading) {
				chat.show = s;
				chat.blockedOnly = false;
				void chat.loadList(t('chat.load_failed'));
			}
		});
	});
	$effect(() => {
		const id = selected;
		untrack(() => {
			if (id !== chat.selectedId) void chat.select(id, t('chat.load_failed'));
		});
	});

	onMount(() => {
		const off = onConsoleEvents(chat.onEvent);
		const onFocus = () => void chat.read();
		window.addEventListener('focus', onFocus);
		document.addEventListener('visibilitychange', onFocus);
		void getPreferences()
			.then((p) => {
				prefs = p;
				accept = acceptOf(p.file_types);
			})
			.catch(() => {});
		if (agent)
			void listQuickReplies()
				.then((p) => (quickReplies = p.items))
				.catch(() => {});
		return () => {
			off();
			window.removeEventListener('focus', onFocus);
			document.removeEventListener('visibilitychange', onFocus);
		};
	});

	async function toggleDigest() {
		if (!prefs) return;
		try {
			prefs = await setPreferences({ digest_mail: !prefs.digest_mail });
			toast.success(prefs.digest_mail ? t('chat.digest_on') : t('chat.digest_off'));
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('chat.action_failed'));
		}
	}

	async function toggleNotify() {
		const on = await chatAlerts.setNotify(!chatAlerts.notify);
		if (
			!on &&
			!chatAlerts.notify &&
			typeof Notification !== 'undefined' &&
			Notification.permission === 'denied'
		)
			toast.warning(t('chat.notifications_blocked'));
		else toast.success(on ? t('chat.notifications_on') : t('chat.notifications_off'));
	}

	function started(c: ChatConversation) {
		creating = false;
		chat.replace(c);
		if (!chat.conversations.some((x) => x.id === c.id)) chat.conversations = [c, ...chat.conversations];
		open(c.id);
	}
</script>

<div class={['chat-view', compact && 'compact', selected && 'has-selection']}>
	<section class="side" aria-label={t('chat.conversations')}>
		<div class="side-head">
			<!-- One primary at a time (#556): New conversation while no conversation is open -->
			<Button variant={chat.current ? 'secondary' : 'primary'} icon="add" onclick={() => (creating = true)}
				>{t('chat.new')}</Button
			>
			<MenuButton label={t('chat.chat_settings')} icon="notifications" variant="ghost" align="end">
				<MenuItem
					type="checkbox"
					checked={chatAlerts.sound}
					onselect={() => chatAlerts.setSound(!chatAlerts.sound)}>{t('chat.sound')}</MenuItem
				>
				<MenuItem type="checkbox" checked={chatAlerts.notify} onselect={() => void toggleNotify()}
					>{t('chat.browser_notifications')}</MenuItem
				>
				{#if prefs}
					<MenuItem
						type="checkbox"
						checked={prefs.digest_mail}
						hint={prefs.digest_minutes ? undefined : t('chat.digest_off_server')}
						onselect={() => void toggleDigest()}>{t('chat.digest_mail')}</MenuItem
					>
				{/if}
				{#if settingsHref && can('chat.edit')}
					<MenuDivider />
					<MenuItem icon="settings" href={link(settingsHref)}>{t('server.nav.team_chat')}</MenuItem>
				{/if}
			</MenuButton>
		</div>
		{#if agent}<BusyWidgets version={chat.conversations} />{/if}
		<ConversationList
			{chat}
			{shows}
			onselect={(id) => open(id)}
			onshow={(s) => {
				// eslint-disable-next-line svelte/no-navigation-without-resolve
				void goto(address({ show: s, c: null }), { reset: false, replace: true });
				if (s === chat.show) void chat.loadList(t('chat.load_failed'));
			}}
			onsearch={(q) => {
				chat.search = q;
				void chat.loadList(t('chat.load_failed'));
			}}
			onblocked={(only) => {
				chat.blockedOnly = only;
				void chat.loadList(t('chat.load_failed'));
			}}
		/>
	</section>
	<section
		class="main"
		aria-labelledby={chat.current ? 'conversation-title' : undefined}
		aria-label={chat.current ? undefined : t('chat.no_conversation')}
	>
		{#if chat.current}
			<!-- Nothing begun in one conversation goes on in the next -->
			{#key chat.current.id}
				<ConversationHeader
					conversation={chat.current}
					{me}
					back={() => open(null)}
					onchange={(c) => chat.replace(c)}
					ongone={(id) => {
						void chat.loadList(t('chat.load_failed'));
						if (selected === id) open(null);
					}}
					onmembers={() => (membersOf = chat.current)}
					ontransfer={() => (transferOf = chat.current)}
					archived={prefs?.team_chats_archived ?? false}
				/>
				<Thread {chat} {me} {accept} {quickReplies} draft={draftOf(chat.current.id)} />
			{/key}
		{:else if selected && chat.threadError}
			<Notice tone="danger" class="pick" message={chat.threadError} />
		{:else}
			<p class="pick">{t('chat.pick')}</p>
		{/if}
	</section>
</div>

{#if creating}
	<NewConversationSheet sms={agent} onclose={() => (creating = false)} onstarted={started} />
{/if}
{#if membersOf}
	<MembersSheet conversation={membersOf} {me} onclose={() => (membersOf = null)} />
{/if}
{#if transferOf}
	<TransferDialog
		conversation={transferOf}
		{me}
		onclose={() => (transferOf = null)}
		ondone={(c) => {
			transferOf = null;
			toast.success(t('chat.transferred'));
			chat.replace(c);
			void chat.reload(c.id);
		}}
	/>
{/if}

<style>
	.chat-view {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		/* The page's height less the top bar, the page's head and its padding */
		height: calc(100dvh - var(--topbar-h) - var(--bottom-nav-h) - 10rem);
		min-height: 420px;
		border-block: 1px solid var(--rule);
	}
	/* Names and texts may run either way: each line takes its own direction */
	.chat-view :global(.row-title),
	.chat-view :global(.row-sub),
	.chat-view :global(.msg .text) {
		unicode-bidi: plaintext;
	}
	.side {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
		min-height: 0;
		overflow-y: auto;
		padding: var(--space-3);
	}
	.side-head {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: var(--space-2);
	}
	.main {
		display: none;
		flex-direction: column;
		min-width: 0;
		min-height: 0;
	}
	.has-selection .side {
		display: none;
	}
	.has-selection .main {
		display: flex;
	}
	.pick,
	.main :global(.pick) {
		margin: auto;
		padding: var(--space-5);
		color: var(--text-muted);
		text-align: center;
	}
	@media (min-width: 900px) {
		.chat-view:not(.compact) {
			grid-template-columns: 340px minmax(0, 1fr);
		}
		.chat-view:not(.compact) .side {
			display: flex;
			border-inline-end: 1px solid var(--rule);
		}
		.chat-view:not(.compact) .main {
			display: flex;
		}
		.chat-view:not(.compact) :global(.conversation-head > .icon-btn:first-child) {
			display: none;
		}
	}
	.compact {
		/* The web caller: its bar, the places at the bottom and its padding */
		height: calc(100dvh - var(--topbar-h) - 56px - 5rem);
		/* The caller keeps its own design (docs/caller-design.md) */
		border: 1px solid var(--rule);
		border-radius: var(--radius);
	}
	@media (min-width: 900px) {
		.chat-view {
			height: calc(100dvh - var(--topbar-h) - 10rem);
		}
		.compact {
			height: calc(100dvh - var(--topbar-h) - 5rem);
		}
	}
</style>
