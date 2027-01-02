<!--
  The web caller's chat (/phone/chat): the conversations, and beside them
  the open one (?c=). Whoever is on the other side opens on their page over
  it, and the conversation with what was typed waits behind.
-->
<script lang="ts">
	import { onMount, untrack } from 'svelte';
	import { page } from '$app/state';
	import type { Show } from '#lib/api/chat.ts';
	import CallerChatList from '#lib/caller/CallerChatList.svelte';
	import CallerChatThread from '#lib/caller/CallerChatThread.svelte';
	import { callerChat } from '#lib/caller/chat.svelte.ts';
	import PersonSide from '#lib/caller/PersonSide.svelte';
	import Split from '#lib/caller/Split.svelte';
	import { ui } from '#lib/caller/ui.svelte.ts';
	import { SHOW_KEY } from '#lib/chat/logic.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import NotAsThem from '#lib/shell/NotAsThem.svelte';
	import { session } from '#lib/state/session.svelte.ts';

	const chat = callerChat.state;
	const selected = $derived(page.url.searchParams.get('c'));
	const show = $derived((page.url.searchParams.get('show') ?? '') as Show);
	const person = $derived(ui.selected?.kind === 'party');

	$effect(() => {
		if (session.impersonation) return;
		const s = SHOW_KEY[show] !== undefined ? show : '';
		untrack(() => {
			if (s !== chat.show || chat.listLoading) {
				chat.show = s;
				void chat.loadList(t('chat.load_failed'));
			}
		});
	});

	$effect(() => {
		if (session.impersonation) return;
		const id = selected;
		untrack(() => {
			if (id !== chat.selectedId) void chat.select(id, t('chat.load_failed'));
		});
	});

	onMount(() => (session.impersonation ? undefined : callerChat.acquire()));
</script>

<h1 class="sr-only" tabindex="-1">{t('caller.tabs.chat')}</h1>
{#if session.impersonation}
	<div class="closed"><NotAsThem /></div>
{:else}
	<Split label={t('caller.tabs.chat')} open={!!selected || person} fixed={!person}>
		{#snippet list()}<CallerChatList />{/snippet}
		{#snippet side()}
			{#if selected}
				<div class="thread" hidden={person}>
					{#key chat.selectedId}<CallerChatThread />{/key}
				</div>
			{/if}
			{#if person}<PersonSide back />{/if}
		{/snippet}
	</Split>
{/if}

<style>
	/* In line with the field above */
	.closed {
		padding-inline: 28px;
	}
	@media (max-width: 1099px) {
		.closed {
			padding-inline: var(--np-space-4);
		}
	}
	.thread {
		height: 100%;
	}
	.thread[hidden] {
		display: none;
	}
</style>
