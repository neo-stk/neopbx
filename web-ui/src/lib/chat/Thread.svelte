<!--
  The open conversation's messages, oldest first, with a break for every
  day, Load older at the top, who types now, and the composer. New
  messages are announced to screen readers; the list keeps to the bottom
  while the reader is there. Reply, Edit and Delete work from each
  message's menu; Delete asks first.
-->
<script lang="ts">
	import { tick, untrack } from 'svelte';
	import { deleteMessage, editMessage, type ChatMessage, type ChatQuickReply } from '#lib/api/chat.ts';
	import { dayKey, formatDate } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { announce } from '#lib/ui/announce.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import Notice from '#lib/ui/Notice.svelte';
	import States from '#lib/ui/States.svelte';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import type { ChatState } from './chat.svelte.ts';
	import Composer from './Composer.svelte';
	import {
		canDelete,
		canEdit,
		compareIds,
		conversationTitle,
		dayBreaks,
		startsGroup,
		systemText,
		typingText
	} from './logic.ts';
	import MessageItem from './MessageItem.svelte';

	interface Props {
		chat: ChatState;
		me: string;
		accept?: string;
		quickReplies?: ChatQuickReply[];
	}

	let { chat, me, accept = '', quickReplies = [] }: Props = $props();

	let replyTo = $state.raw<ChatMessage | null>(null);
	let editing = $state.raw<ChatMessage | null>(null);
	let list = $state<HTMLElement | null>(null);
	let now = $state(Date.now());
	let olderBusy = $state(false);

	$effect(() => {
		const id = setInterval(() => (now = Date.now()), 1000);
		return () => clearInterval(id);
	});

	const c = $derived(chat.current);
	const breaks = $derived(dayBreaks(chat.messages, (iso) => dayKey(iso)));
	const moderator = $derived(
		!!c &&
			((c.kind === 'group' && (c.role === 'owner' || c.role === 'admin')) ||
				(c.kind === 'external' && c.can.delete))
	);
	const typing = $derived(typingText(chat.typing, now, t));
	const maxRunes = $derived(c?.channel === 'sms' ? 1530 : 4000);
	/** The newest of my messages the other person of a direct conversation read */
	const seenId = $derived.by(() => {
		if (c?.kind !== 'direct') return '';
		let best = '';
		for (const id of chat.readMarks.values()) if (!best || compareIds(id, best) > 0) best = id;
		if (!best) return '';
		let mine = '';
		for (const m of chat.messages)
			if (m.author.id === me && !m.id.startsWith('pending-') && compareIds(m.id, best) <= 0) mine = m.id;
		return mine;
	});

	// Stay at the bottom when new messages come while the reader is there
	let atBottom = true;
	let lastCount = 0;
	let lastConversation: string | null = null;
	$effect(() => {
		const n = chat.messages.length;
		const id = chat.selectedId;
		untrack(() => {
			const changed = id !== lastConversation;
			const grew = n > lastCount;
			const newest = chat.messages[n - 1];
			if (grew && !changed && newest && newest.author.id !== me) {
				announce(
					newest.system
						? systemText(newest.system, t)
						: t('chat.new_message_from', { name: newest.author.name || t('chat.someone') })
				);
			}
			lastCount = n;
			lastConversation = id;
			if (changed || (grew && atBottom)) void tick().then(() => list?.scrollTo({ top: list.scrollHeight }));
		});
	});

	function scrolled() {
		if (!list) return;
		atBottom = list.scrollHeight - list.scrollTop - list.clientHeight < 48;
	}

	async function older() {
		if (!list) return;
		olderBusy = true;
		const before = list.scrollHeight;
		await chat.loadOlder(t('chat.load_failed'));
		await tick();
		list.scrollTop += list.scrollHeight - before;
		olderBusy = false;
	}

	async function send(body: string, fileIds: string[]) {
		await chat.send({ body, reply_to_id: replyTo?.id, file_ids: fileIds.length ? fileIds : undefined });
		replyTo = null;
		atBottom = true;
	}

	async function saveEdit(m: ChatMessage, body: string) {
		chat.put(await editMessage(m.id, body));
		editing = null;
		toast.success(t('chat.message_changed'));
	}

	async function remove(m: ChatMessage) {
		const ok = await confirm({
			title: t('chat.delete_message_title'),
			message: t('chat.delete_message_text'),
			confirmLabel: t('chat.delete_message'),
			danger: true
		});
		if (!ok) return;
		try {
			chat.put(await deleteMessage(m.id));
			toast.success(t('chat.message_deleted_done'));
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('chat.action_failed'));
		}
	}
</script>

<div class="thread">
	<ol
		class="messages"
		bind:this={list}
		onscroll={scrolled}
		aria-label={t('chat.messages_label', { title: c ? conversationTitle(c) : '' })}
		aria-busy={chat.threadLoading || undefined}
		tabindex="-1"
	>
		{#if chat.hasMore}
			<li class="older">
				<Button size="sm" variant="ghost" busy={olderBusy} onclick={() => void older()}
					>{t('chat.load_older')}</Button
				>
			</li>
		{/if}
		{#if chat.threadLoading && !chat.messages.length}
			<li class="state"><States kind="loading" message={t('chat.loading_messages')} /></li>
		{:else if chat.threadError}
			<li class="state">
				<States
					kind="error"
					message={chat.threadError}
					onretry={() => void chat.select(chat.selectedId, t('chat.load_failed'))}
				/>
			</li>
		{:else if !chat.messages.length}
			<li class="state"><States kind="empty" message={t('chat.no_messages')} /></li>
		{/if}
		{#each chat.messages as m, i (m.id)}
			{#if breaks.has(m.id)}
				<li class="day">
					<span>{formatDate(m.created_at)}</span>
				</li>
			{/if}
			<MessageItem
				message={m}
				{me}
				head={breaks.has(m.id) || startsGroup(chat.messages[i - 1], m)}
				avatar={c?.kind !== 'direct'}
				reply={!!c?.can.write}
				edit={!!c?.can.write && canEdit(m, me, now)}
				remove={canDelete(m, me, moderator)}
				seen={m.id === seenId}
				onreply={() => {
					editing = null;
					replyTo = m;
				}}
				onedit={() => {
					replyTo = null;
					editing = m;
				}}
				ondelete={() => void remove(m)}
			/>
		{/each}
	</ol>
	<p class="typing" aria-live="polite">{typing}</p>
	{#if c && c.can.write}
		<Composer
			label={t('chat.message_to', { title: conversationTitle(c) })}
			files={c.kind !== 'external'}
			{accept}
			{maxRunes}
			quickReplies={c.kind === 'external' ? quickReplies : []}
			{replyTo}
			{editing}
			onsend={send}
			onedit={saveEdit}
			oncancel={() => {
				replyTo = null;
				editing = null;
			}}
			ontype={() => chat.typed()}
		/>
	{:else if c && c.kind === 'external' && c.state === 'closed'}
		<Notice class="closed" message={t('chat.closed_notice')} />
	{:else if c && c.kind === 'external'}
		<Notice class="closed" message={t('chat.read_only_notice')} />
	{/if}
</div>

<style>
	.thread {
		display: flex;
		flex-direction: column;
		min-height: 0;
		flex: 1;
	}
	.messages {
		flex: 1;
		min-height: 0;
		overflow-y: auto;
		margin: 0;
		padding: var(--space-2) 0 var(--space-4);
		list-style: none;
		outline: none;
	}
	.older,
	.state {
		display: flex;
		justify-content: center;
		padding: var(--space-3);
		list-style: none;
	}
	.day {
		display: flex;
		align-items: center;
		gap: var(--space-3);
		margin: var(--space-4) var(--space-3) var(--space-2);
		font-size: var(--text-sm);
		color: var(--text-muted);
		list-style: none;
	}
	.day::before,
	.day::after {
		content: '';
		flex: 1;
		border-top: 1px solid var(--rule);
	}
	.typing {
		min-height: 1.5em;
		margin: 0;
		padding: 0 var(--space-3);
		font-size: var(--text-sm);
		color: var(--text-muted);
	}
	.thread :global(.closed) {
		margin: var(--space-3);
	}
</style>
