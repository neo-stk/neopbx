<!--
  Chat (/phone/chat/manage, every signed-in person): team conversations
  with colleagues, groups and the department's conversation, and for people
  who take them (chat.view) the conversations with contacts through SMS.
  Keeps group management and read receipts alongside the web caller's
  lighter Quiet chat at /phone/chat.
-->
<script lang="ts">
	import ChatView from '#lib/chat/ChatView.svelte';
	import NotAsThem from '#lib/shell/NotAsThem.svelte';
	import { session } from '#lib/state/session.svelte.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
</script>

<div class="page page-wide chat-page">
	<div class="page-head">
		<h1>{t('server.nav.chat')}</h1>
	</div>
	{#if session.impersonation}
		<NotAsThem />
	{:else}
		<ChatView base="/phone/chat/manage" settingsHref="/admin/messaging" />
	{/if}
</div>

<style>
	.chat-page {
		gap: var(--space-3);
	}
</style>
