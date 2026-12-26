<!--
  The meeting chat: the messages of this meeting, newest last, and a field
  to write one (Enter sends, Shift+Enter starts a new line). When the chat
  is off for participants, the field says so instead.
-->
<script lang="ts">
	import { formatTime } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Textarea from '#lib/ui/Textarea.svelte';
	import { ICONS } from '#lib/util/display.ts';
	import type { MeetingSession } from './session.svelte.ts';

	let { session }: { session: MeetingSession } = $props();

	let text = $state('');
	let list = $state<HTMLElement | null>(null);
	let failed = $state('');

	const mayWrite = $derived(session.organises || (session.meeting?.rights.chat ?? true));

	$effect(() => {
		void session.messages.length;
		list?.scrollTo({ top: list.scrollHeight });
	});

	async function send(e?: Event) {
		e?.preventDefault();
		failed = '';
		const message = text;
		if (!message.trim()) return;
		// Emptied at once, so a second Enter does not send it again
		text = '';
		if (await session.send(message)) return;
		failed = session.error ?? t('meet.chat_failed');
		text = text ? `${message}\n${text}` : message;
	}

	function key(e: KeyboardEvent) {
		if (e.key === 'Enter' && !e.shiftKey) void send(e);
	}
</script>

<section class="chat" aria-labelledby="chat-title">
	<h2 id="chat-title">{t('meet.chat')}</h2>
	<ol class="messages" bind:this={list} aria-live="polite">
		{#each session.messages as m (m.id)}
			<li class:mine={m.participant_id === session.me?.id}>
				<span class="from">{m.name}</span>
				<time datetime={m.created_at}>{formatTime(m.created_at)}</time>
				<p>{m.body}</p>
			</li>
		{:else}
			<li class="empty">{t('meet.chat_empty')}</li>
		{/each}
	</ol>
	{#if mayWrite}
		<form class="compose" onsubmit={send}>
			<label class="sr-only" for="chat-input">{t('meet.chat_message')}</label>
			<Textarea
				id="chat-input"
				class="chat-input"
				rows={2}
				maxlength={2000}
				bind:value={text}
				onkeydown={key}
			/>
			<Button class="chat-send" type="submit" icon={ICONS.send} busy={session.busy}>{t('meet.send')}</Button>
		</form>
		<FormStatus message={failed} tone="error" />
	{:else}
		<p class="off">{t('meet.chat_off')}</p>
	{/if}
</section>

<style>
	.chat {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		min-height: 0;
		height: 100%;
	}
	h2 {
		margin: 0;
	}
	.messages {
		flex: 1;
		min-height: 8rem;
		overflow-y: auto;
		list-style: none;
		margin: 0;
		padding: 0;
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
	}
	.from {
		font-weight: 600;
		margin-inline-end: var(--space-2);
	}
	time,
	.empty,
	.off {
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	li p {
		margin: 0;
		white-space: pre-wrap;
		overflow-wrap: anywhere;
	}
	.compose {
		display: flex;
		gap: var(--space-2);
		align-items: flex-end;
	}
	.compose :global(.chat-input) {
		flex: 1;
	}
</style>
