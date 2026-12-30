<!--
  The caller's conversations: above them New conversation, the search (a field that opens on demand, so the
  field on top stays the one people see), the pages that belong to the chat
  and an agent's filter; then a row for each with its preview and time.
-->
<script lang="ts">
	import { tick, untrack } from 'svelte';
	import type { ChatConversation, Show } from '#lib/api/chat.ts';
	import { SHOW_KEY } from '#lib/chat/logic.ts';
	import { dayKey, formatDate, formatNumber, formatTime } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import BusyWidgets from '#lib/livechat/BusyWidgets.svelte';
	import { can } from '#lib/state/session.svelte.ts';
	import { caller } from '#lib/webcaller/caller.svelte.ts';
	import Avatar from './Avatar.svelte';
	import { callerChatPreview, callerChatTitle } from './chat-peer.ts';
	import Btn from './Btn.svelte';
	import Chips from './Chips.svelte';
	import IconBtn from './IconBtn.svelte';
	import Glyph from './Glyph.svelte';
	import ListState from './ListState.svelte';
	import ListHead from './ListHead.svelte';
	import MorePages from './MorePages.svelte';
	import NewChatSheet from './NewChatSheet.svelte';
	import { initials } from './people.ts';
	import Row from './Row.svelte';
	import SearchField from './SearchField.svelte';
	import { callerChat } from './chat.svelte.ts';

	const chat = callerChat.state;
	const agent = $derived(can('chat.view'));
	const shows = $derived<Show[]>(agent ? ['', 'team', 'external', 'waiting', 'mine', 'closed'] : []);
	const showOptions = $derived(
		shows.map((value) => ({ value, label: t(SHOW_KEY[value] ?? 'chat.show.all') }))
	);

	let query = $state(untrack(() => chat.search));
	let searching = $state(untrack(() => chat.search !== ''));
	let searchField = $state<HTMLInputElement | null>(null);
	let timer: ReturnType<typeof setTimeout> | null = null;
	let newOpen = $state(false);
	let newAnchor = $state<HTMLElement | null>(null);

	$effect(() => {
		const word = chat.search;
		untrack(() => {
			if (word !== query.trim()) query = word;
		});
	});
	$effect(() => () => {
		if (timer) clearTimeout(timer);
	});

	function onSearchInput(val: string) {
		query = val;
		if (timer) clearTimeout(timer);
		timer = setTimeout(() => callerChat.setSearch(val.trim()), 200);
	}

	async function toggleSearch() {
		searching = !searching;
		if (searching) {
			await tick();
			searchField?.focus();
		} else if (query) onSearchInput('');
	}

	function timeLabel(iso: string): string {
		if (dayKey(iso) === dayKey(new Date())) return formatTime(iso);
		return formatDate(iso);
	}

	function onStarted(c: ChatConversation) {
		newOpen = false;
		callerChat.started(c);
	}
</script>

<div class="np-chat-col">
	<ListHead>
		<Btn
			variant="plain"
			glyph="plus"
			haspopup
			onclick={(e) => {
				newAnchor = e.currentTarget as HTMLElement;
				newOpen = true;
			}}>{t('chat.new')}</Btn
		>
		{#snippet end()}
			<IconBtn
				label={t('chat.search_conversations')}
				glyph="search"
				expanded={searching}
				onclick={() => void toggleSearch()}
			/>
			<MorePages ids={['phone-chat', 'phone-meetings']} />
		{/snippet}
	</ListHead>
	{#if searching}
		<SearchField
			bind:element={searchField}
			value={query}
			label={t('chat.search_conversations')}
			placeholder={t('chat.search_conversations')}
			oninput={onSearchInput}
		/>
	{/if}
	{#if showOptions.length}
		<Chips
			label={t('chat.show_label')}
			options={showOptions}
			value={chat.show}
			onchange={(v) => callerChat.setShow(v)}
		/>
	{/if}
	{#if agent}<BusyWidgets class="caller-busy" version={chat.conversations} />{/if}

	{#if chat.listLoading && chat.conversations.length === 0}
		<ListState state="loading" />
	{:else if chat.listError && chat.conversations.length === 0}
		<ListState
			state="error"
			message={chat.listError}
			onretry={() => void chat.loadList(t('chat.load_failed'))}
		/>
	{:else if chat.conversations.length === 0}
		<p class="quiet">
			{chat.search || chat.show ? t('chat.no_conversations_filtered') : t('chat.no_conversations')}
		</p>
	{:else}
		<ul class="np-chat-list" aria-label={t('chat.conversations')}>
			{#each chat.conversations as c (c.id)}
				{@const title = callerChatTitle(c, (n) => caller.nameOf(n))}
				<li>
					<Row
						{title}
						detail={callerChatPreview(c, t)}
						strong={c.unread_count > 0}
						selected={chat.selectedId === c.id}
						onclick={() => callerChat.open(c.id)}
					>
						{#snippet start()}
							{#if initials(title)}
								<Avatar name={title} id={c.kind === 'direct' ? c.peer?.id : null} />
							{:else}
								<span class="avatar-glyph" aria-hidden="true"><Glyph name="chat" size={18} /></span>
							{/if}
						{/snippet}
						{#snippet end()}
							<span class="meta-end">
								<span class="time">{timeLabel(c.last_message_at ?? c.created_at)}</span>
								{#if c.unread_count > 0}
									<span class="unread" aria-hidden="true">{formatNumber(c.unread_count)}</span>
									<span class="sr-only"
										>, {t('caller.system.unread', { count: formatNumber(c.unread_count) })}</span
									>
								{/if}
							</span>
						{/snippet}
					</Row>
				</li>
			{/each}
		</ul>
	{/if}
</div>

<NewChatSheet open={newOpen} anchor={newAnchor} onclose={() => (newOpen = false)} onstarted={onStarted} />

<style>
	.np-chat-list {
		margin: var(--np-space-2) 0 0;
		padding: 0;
		list-style: none;
	}
	.np-chat-list li {
		margin: 0;
		padding: 0;
	}
	.avatar-glyph {
		display: grid;
		flex: none;
		place-items: center;
		width: var(--np-avatar-row);
		height: var(--np-avatar-row);
		border: 1px solid var(--np-line-strong);
		border-radius: 50%;
		color: var(--np-ink-2);
	}
	.meta-end {
		display: inline-flex;
		flex-direction: column;
		align-items: flex-end;
		gap: 2px;
	}
	.time {
		font-variant-numeric: var(--np-numbers);
	}
	.unread {
		display: inline-grid;
		place-items: center;
		min-width: 20px;
		height: 20px;
		padding: 0 6px;
		border-radius: var(--np-radius-round);
		background: var(--np-ink);
		color: var(--np-inverse);
		font-size: var(--np-size-1);
		font-weight: 600;
		line-height: var(--np-line-1);
		font-variant-numeric: var(--np-numbers);
	}
	.quiet {
		margin: 0;
		padding: var(--np-space-4) var(--np-space-3);
		color: var(--np-ink-2);
	}
	:global(.caller-busy) {
		color: var(--np-ink-2);
	}
</style>
