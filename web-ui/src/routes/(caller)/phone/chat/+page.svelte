<!--
  The web caller's chat (/phone/chat), in the caller's Quiet design.
  On wide screens without a live call, this page holds the conversation list
  in the middle column while SideDetail shows the open conversation on the
  right. On phones, split screens, or while a live call fills the right
  column, the list and the open conversation take turns here.
-->
<script lang="ts">
	import { onMount, untrack } from 'svelte';
	import { page } from '$app/state';
	import type { Show } from '#lib/api/chat.ts';
	import CallerChatList from '#lib/caller/CallerChatList.svelte';
	import CallerChatThread from '#lib/caller/CallerChatThread.svelte';
	import { callerChat } from '#lib/caller/chat.svelte.ts';
	import { ringingCalls, upCalls } from '#lib/caller/ui.svelte.ts';
	import { viewport } from '#lib/caller/viewport.svelte.ts';
	import { SHOW_KEY } from '#lib/chat/logic.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { caller } from '#lib/webcaller/caller.svelte.ts';

	const chat = callerChat.state;
	const selected = $derived(page.url.searchParams.get('c'));
	const show = $derived((page.url.searchParams.get('show') ?? '') as Show);
	const snap = $derived(caller.phone?.snapshot ?? null);
	const live = $derived(upCalls(snap).length > 0 || ringingCalls(snap).length > 0);
	const inlineThread = $derived(Boolean(selected) && (viewport.layout !== 'wide' || live));

	$effect(() => {
		const s = SHOW_KEY[show] !== undefined ? show : '';
		untrack(() => {
			if (s !== chat.show || chat.listLoading) {
				chat.show = s;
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

	onMount(() => callerChat.acquire());
</script>

<h1 class="sr-only" tabindex="-1">{t('caller.tabs.chat')}</h1>
{#if inlineThread}
	<div class="thread-wrap">
		{#key chat.selectedId}<CallerChatThread side={false} />{/key}
	</div>
{:else}
	<CallerChatList />
{/if}

<style>
	.thread-wrap {
		display: flex;
		flex: 1 1 0;
		flex-direction: column;
		height: 100%;
		min-height: 0;
	}
</style>
