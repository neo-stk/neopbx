<!--
  The meeting chat: the messages of this meeting, newest last, and a field
  to write one (Enter sends, Shift+Enter starts a new line) or to send a file,
  also dropped or pasted there. When the chat
  is off for participants, the field says so instead.
-->
<script lang="ts">
	import { formatBytes, formatTime } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { MAX_FILE, type File as MeetingFile } from '#lib/api/meetings.ts';
	import Button from '#lib/ui/Button.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import IconButton from '#lib/ui/IconButton.svelte';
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

	let picker = $state<HTMLInputElement | null>(null);
	let sending = $state('');

	async function sendFiles(files: Iterable<File> | null | undefined) {
		for (const file of files ?? []) {
			failed = '';
			if (file.size > MAX_FILE) {
				failed = t('api_errors.chat_file_too_large');
				return;
			}
			sending = file.name;
			const sent = await session.sendFile(file);
			sending = '';
			if (!sent) {
				failed = session.error ?? t('meet.chat_failed');
				return;
			}
		}
	}

	async function save(file: MeetingFile) {
		failed = '';
		if (!(await session.saveFile(file))) failed = session.error ?? t('meet.action_failed');
	}

	function drop(e: DragEvent) {
		if (!e.dataTransfer?.files.length) return;
		e.preventDefault();
		void sendFiles(e.dataTransfer.files);
	}

	function paste(e: ClipboardEvent) {
		if (!e.clipboardData?.files.length) return;
		e.preventDefault();
		void sendFiles(e.clipboardData.files);
	}

	function key(e: KeyboardEvent) {
		if (e.key === 'Enter' && !e.shiftKey) void send(e);
	}
</script>

<div class="chat">
	<ol class="messages" bind:this={list} aria-live="polite">
		{#each session.messages as m (m.id)}
			<li class:mine={m.participant_id === session.me?.id}>
				<span class="from">{m.name}</span>
				<time datetime={m.created_at}>{formatTime(m.created_at)}</time>
				{#if m.file}
					{@const file = m.file}
					<Button class="chat-file" size="sm" icon={ICONS.download} onclick={() => void save(file)}
						>{file.name}<span class="size">{formatBytes(file.size_bytes)}</span></Button
					>
				{:else}
					<p>{m.body}</p>
				{/if}
			</li>
		{:else}
			<li class="empty">{t('meet.chat_empty')}</li>
		{/each}
	</ol>
	{#if mayWrite}
		<form
			class="compose"
			onsubmit={send}
			ondrop={drop}
			ondragover={(e) => {
				if (e.dataTransfer?.types.includes('Files')) e.preventDefault();
			}}
		>
			<input
				bind:this={picker}
				class="chat-picker"
				type="file"
				multiple
				hidden
				aria-label={t('chat.attach')}
				onchange={(e) => {
					const files = [...(e.currentTarget.files ?? [])];
					e.currentTarget.value = '';
					void sendFiles(files);
				}}
			/>
			<IconButton
				class="chat-attach"
				icon="attach_file"
				label={t('chat.attach')}
				disabled={!!sending}
				onclick={() => picker?.click()}
			/>
			<label class="sr-only" for="chat-input">{t('meet.chat_message')}</label>
			<Textarea
				id="chat-input"
				class="chat-input"
				rows={2}
				maxlength={2000}
				bind:value={text}
				onkeydown={key}
				onpaste={paste}
			/>
			<Button class="chat-send" type="submit" icon={ICONS.send} busy={session.busy}>{t('meet.send')}</Button>
		</form>
		<FormStatus
			message={failed || (sending && t('meet.file_sending', { name: sending }))}
			tone={failed ? 'error' : 'neutral'}
		/>
	{:else}
		<p class="off">{t('meet.chat_off')}</p>
	{/if}
</div>

<style>
	.chat {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		min-height: 0;
		height: 100%;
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
	.messages :global(.chat-file) {
		max-width: 100%;
		overflow-wrap: anywhere;
		text-align: start;
	}
	.size {
		margin-inline-start: var(--space-2);
		color: var(--text-muted);
		font-weight: 400;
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
