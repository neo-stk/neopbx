<!--
  The list of conversations: a search, the filter (all, team, and the
  conversations with contacts for people who take them), and one row per
  conversation with its newest message, its time and what is unread. The
  open one is marked; a row opens its conversation.
-->
<script lang="ts">
	import type { Show } from '#lib/api/chat.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { joinParts } from '#lib/i18n/parts.ts';
	import ListRow from '#lib/ui/ListRow.svelte';
	import RowList from '#lib/ui/RowList.svelte';
	import SearchField from '#lib/ui/SearchField.svelte';
	import Select from '#lib/ui/Select.svelte';
	import States from '#lib/ui/States.svelte';
	import Time from '#lib/ui/Time.svelte';
	import type { ChatState } from './chat.svelte.ts';
	import { conversationSub, conversationTitle, previewText, SHOW_KEY, STATE_KEY } from './logic.ts';

	interface Props {
		chat: ChatState;
		/** The filters to offer: everyone has all and team; agents also the rest */
		shows: Show[];
		onselect: (id: string) => void;
		onshow: (show: Show) => void;
		onsearch: (search: string) => void;
		/** Opens or leaves the missed live chats of blocked addresses */
		onblocked: (only: boolean) => void;
	}

	let { chat, shows, onselect, onshow, onsearch, onblocked }: Props = $props();

	let search = $state('');
	let timer: ReturnType<typeof setTimeout> | undefined;
	function typed(value: string) {
		search = value;
		clearTimeout(timer);
		timer = setTimeout(() => onsearch(value.trim()), 300);
	}
	const options = $derived(shows.map((value) => ({ value, label: t(SHOW_KEY[value] ?? '') })));
	/** The row for the missed chats of blocked addresses, or the way back from them */
	const group = $derived(chat.show === 'closed' && (chat.blockedOnly || chat.blockedMissed > 0));
	const filtered = $derived(chat.search !== '' || chat.show !== '');

	function sub(c: (typeof chat.conversations)[number]): string {
		const preview = previewText(c, t);
		const line = conversationSub(c, t);
		const key = c.kind === 'external' ? STATE_KEY[c.state] : undefined;
		const state = key ? t(key) : '';
		return joinParts([state, line, preview]);
	}
</script>

<div class="conversation-list">
	<div class="tools">
		<SearchField
			label={t('chat.search_conversations')}
			value={search}
			small
			oninput={(e) => typed(e.currentTarget.value)}
		/>
		{#if options.length > 2}
			<Select
				aria-label={t('chat.show_label')}
				small
				{options}
				value={chat.show}
				onchange={(e) => onshow(e.currentTarget.value as Show)}
			/>
		{/if}
	</div>
	{#if chat.listLoading && !chat.conversations.length}
		<States kind="loading" message={t('chat.loading_conversations')} />
	{:else if chat.listError}
		<States kind="error" message={chat.listError} onretry={() => onshow(chat.show)} />
	{:else if !chat.conversations.length && !group}
		<States
			kind="empty"
			message={filtered ? t('chat.no_conversations_filtered') : t('chat.no_conversations')}
		/>
	{:else}
		<RowList label={t('chat.conversations')}>
			{#if group && chat.blockedOnly}
				<ListRow title={t('chat.blocked_missed_back')} onclick={() => onblocked(false)} />
			{:else if group}
				<ListRow
					title={t('live_chat.blocked_missed')}
					count={chat.blockedMissed}
					chevron
					onclick={() => onblocked(true)}
				/>
			{/if}
			{#each chat.conversations as c (c.id)}
				<ListRow
					title={conversationTitle(c)}
					sub={sub(c)}
					count={c.unread_count > 0 ? c.unread_count : undefined}
					mark={c.kind === 'external' && c.state === 'waiting' ? 'warning' : undefined}
					current={c.id === chat.selectedId}
					onclick={() => onselect(c.id)}
				>
					{#snippet end()}
						{#if c.last_message_at}<Time value={c.last_message_at} relative />{/if}
					{/snippet}
				</ListRow>
			{/each}
		</RowList>
	{/if}
</div>

<style>
	.conversation-list {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
		min-width: 0;
	}
	.tools {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
	}
	.conversation-list :global(.row-count) {
		font-weight: 600;
	}
	.conversation-list :global(.row-sub) {
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
</style>
