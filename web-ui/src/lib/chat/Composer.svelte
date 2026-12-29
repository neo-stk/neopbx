<!--
  The composer under a thread: the text (Enter sends, Shift+Enter makes a
  new line, Escape ends a reply or an edit), files to attach in team chat,
  quick replies in a conversation with a contact, and Send. Emoji come from
  the system's own picker, which every text field takes; the hint under
  the field says how to open it. It says near the field why a message did
  not go out.
-->
<script lang="ts">
	import { uploadFile, type ChatMessage, type ChatQuickReply } from '#lib/api/chat.ts';
	import { formatBytes } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import IconButton from '#lib/ui/IconButton.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Textarea from '#lib/ui/Textarea.svelte';
	import { ChatDraft } from './draft.svelte.ts';

	interface Props {
		/** The field's name for screen readers: "Message to Ben Schulz" */
		label: string;
		/** Files may be attached (team chat; channels carry text only) */
		files: boolean;
		/** The file extensions the server takes, for the picker */
		accept?: string;
		maxRunes: number;
		quickReplies?: ChatQuickReply[];
		/** What is being written; a new one when the caller keeps none */
		draft?: ChatDraft;
		disabled?: boolean;
		onsend: (body: string, fileIds: string[]) => Promise<void>;
		onedit?: (m: ChatMessage, body: string) => Promise<void>;
		ontype?: () => void;
	}

	let {
		label,
		files: allowFiles,
		accept = '',
		maxRunes,
		quickReplies = [],
		draft = new ChatDraft(),
		disabled = false,
		onsend,
		onedit,
		ontype
	}: Props = $props();

	const hintId = `composer-hint-${Math.random().toString(36).slice(2, 8)}`;
	let field = $state<HTMLTextAreaElement | null>(null);
	let picker = $state<HTMLInputElement | null>(null);

	$effect(() => {
		if (draft.replyTo || draft.editing) field?.focus();
	});

	const runes = $derived([...draft.text].length);
	const tooLong = $derived(runes > maxRunes);
	const empty = $derived(draft.text.trim() === '' && draft.files.length === 0);

	async function submit() {
		if (draft.busy || disabled || empty || tooLong) return;
		// The reader may open another conversation while this waits
		const d = draft;
		d.busy = true;
		d.error = '';
		try {
			if (d.editing && onedit) {
				await onedit(d.editing, d.text);
				// An edit sends no files: those attached stay for the next message
				d.cancel();
			} else {
				await onsend(
					d.text,
					d.files.map((f) => f.id)
				);
				d.sent();
			}
		} catch (err) {
			d.error = err instanceof Error && err.message ? err.message : t('chat.send_failed');
		} finally {
			d.busy = false;
			field?.focus();
		}
	}

	function keydown(e: KeyboardEvent) {
		if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) {
			e.preventDefault();
			void submit();
		} else if (e.key === 'Escape' && (draft.replyTo || draft.editing)) {
			e.preventDefault();
			draft.cancel();
		}
	}

	async function pick() {
		const list = picker?.files;
		if (!list?.length) return;
		const d = draft;
		d.uploading = true;
		d.error = '';
		try {
			for (const f of Array.from(list)) {
				const file = await uploadFile(f);
				d.files = [...d.files, file];
			}
		} catch (err) {
			d.error = err instanceof Error && err.message ? err.message : t('chat.upload_failed');
		} finally {
			d.uploading = false;
			if (picker) picker.value = '';
		}
	}

	function insert(q: ChatQuickReply) {
		draft.text = draft.text ? draft.text.replace(/\s*$/, '\n') + q.body : q.body;
		field?.focus();
	}
</script>

<form
	class="composer"
	onsubmit={(e) => {
		e.preventDefault();
		void submit();
	}}
>
	{#if draft.replyTo || draft.editing}
		<div class="context">
			<span class="context-text">
				{#if draft.editing}{t('chat.editing')}{:else if draft.replyTo}{t('chat.replying_to', {
						name: draft.replyTo.author.name || t('chat.someone')
					})}{/if}
			</span>
			<IconButton
				icon="close"
				label={draft.editing ? t('chat.cancel_edit') : t('chat.cancel_reply')}
				onclick={() => draft.cancel()}
			/>
		</div>
	{/if}
	{#if draft.files.length}
		<ul class="attached" aria-label={t('chat.attached_files')}>
			{#each draft.files as f (f.id)}
				<li>
					<span>{f.name}</span>
					<span class="size">{formatBytes(f.size_bytes)}</span>
					<IconButton
						icon="close"
						label={t('chat.remove_file', { name: f.name })}
						onclick={() => (draft.files = draft.files.filter((x) => x.id !== f.id))}
					/>
				</li>
			{/each}
		</ul>
	{/if}
	<div class="row">
		<Textarea
			bind:element={field}
			bind:value={draft.text}
			class="composer-input"
			rows={2}
			aria-label={label}
			describedby={hintId}
			invalid={tooLong}
			{disabled}
			onkeydown={keydown}
			oninput={() => ontype?.()}
		/>
		<div class="tools">
			{#if allowFiles && !draft.editing}
				<input
					bind:this={picker}
					type="file"
					class="sr-only"
					tabindex="-1"
					aria-label={t('chat.attach')}
					multiple
					{accept}
					onchange={() => void pick()}
				/>
				<IconButton
					icon="attach_file"
					label={t('chat.attach')}
					disabled={disabled || draft.uploading}
					onclick={() => picker?.click()}
				/>
			{/if}
			{#if quickReplies.length && !draft.editing}
				<MenuButton label={t('chat.quick_replies')} icon="quickreply" variant="ghost" align="end" {disabled}>
					{#each quickReplies as q (q.id)}
						<MenuItem hint={q.category} onselect={() => insert(q)}>{q.title}</MenuItem>
					{/each}
				</MenuButton>
			{/if}
			<Button
				type="submit"
				variant="primary"
				icon="send"
				busy={draft.busy || draft.uploading}
				disabled={disabled || empty || tooLong}>{draft.editing ? t('chat.save_edit') : t('chat.send')}</Button
			>
		</div>
	</div>
	<p class="hint" id={hintId}>
		{#if tooLong}{t('chat.too_long', { max: maxRunes })}{:else}{t('chat.composer_hint')}{/if}
	</p>
	{#if draft.error}<FormStatus tone="error" message={draft.error} />{/if}
</form>

<style>
	.composer {
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
		padding: var(--space-3);
		border-top: 1px solid var(--rule);
		background: var(--bg);
	}
	.row {
		display: flex;
		align-items: flex-end;
		gap: var(--space-2);
	}
	.row :global(.composer-input) {
		flex: 1;
		min-width: 0;
		min-height: 44px;
		max-height: 12rem;
	}
	.tools {
		display: flex;
		align-items: center;
		gap: var(--space-1);
	}
	.hint {
		margin: 0;
		font-size: var(--text-xs);
		color: var(--text-muted);
	}
	.context {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: var(--space-2);
		font-size: var(--text-sm);
		color: var(--text-muted);
	}
	.attached {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
		margin: 0;
		padding: 0;
		list-style: none;
		font-size: var(--text-sm);
	}
	.attached li {
		display: inline-flex;
		align-items: center;
		gap: var(--space-2);
		padding-inline-start: var(--space-2);
		border: 1px solid var(--rule);
		border-radius: var(--radius);
	}
	.size {
		color: var(--text-muted);
	}
	@media (max-width: 599px) {
		.row {
			flex-direction: column;
			align-items: stretch;
		}
		.tools {
			justify-content: flex-end;
		}
	}
</style>
