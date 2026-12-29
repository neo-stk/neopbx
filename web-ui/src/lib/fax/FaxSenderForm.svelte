<!--
  The few fields of a fax to send: To (a number, or a name that finds
  contacts, their fax numbers first), From when the person reads several boxes,
  the documents in order (drop them or choose them), the cover page with
  a subject and a note, and the sentence that says why the fax would be
  refused.
  `toFixed` leaves To out (the timeline of one number has it).
-->
<script lang="ts">
	import { formatBytes } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { phoneText } from '#lib/i18n/phone.ts';
	import Glyph from '#lib/caller/Glyph.svelte';
	import LineRow from '#lib/caller/LineRow.svelte';
	import { KIND_KEY } from '#lib/webcaller/contacts.ts';
	import type { FaxSend } from './send.svelte.ts';

	interface Props {
		send: FaxSend;
		toFixed?: boolean;
		/** Puts focus into To when the sender opens */
		autofocus?: boolean;
	}

	let { send, toFixed = false, autofocus = false }: Props = $props();

	const uid = $props.id();
	let picker = $state<HTMLInputElement | null>(null);
	let toInput = $state<HTMLInputElement | null>(null);

	$effect(() => {
		if (autofocus && toInput && !send.number) toInput.focus({ preventScroll: true });
	});
</script>

<div class="np-fax-form">
	{#if !toFixed}
		<div class="field">
			<label for={`${uid}-to`}>{t('caller.fax.to')}</label>
			{#if send.contact}
				<div class="picked">
					<span class="who"
						><strong>{send.contact.name}</strong><span>{phoneText(send.contact.number)}</span></span
					>
					<button
						type="button"
						class="icon"
						aria-label={t('caller.fax.to_change')}
						onclick={() => {
							send.pick(null);
							queueMicrotask(() => toInput?.focus());
						}}><Glyph name="close" size={20} /></button
					>
				</div>
			{:else}
				<input
					bind:this={toInput}
					id={`${uid}-to`}
					type="text"
					autocomplete="off"
					spellcheck="false"
					placeholder={t('caller.fax.to_placeholder')}
					aria-describedby={send.problem ? `${uid}-problem` : undefined}
					bind:value={send.to}
					oninput={() => send.typed()}
				/>
				{#if send.matches.length}
					<ul class="matches" aria-label={t('webcaller.nav.contacts')}>
						{#each send.matches as m, i (i)}
							<li>
								<button type="button" onclick={() => send.pick(m)}
									><strong>{m.name}</strong><span
										>{m.kind ? `${t(KIND_KEY[m.kind])} ` : ''}{phoneText(m.number)}</span
									></button
								>
							</li>
						{/each}
					</ul>
				{:else if send.nobody}
					<p class="nobody" role="status">{t('webcaller.contacts.no_match')}</p>
				{/if}
			{/if}
		</div>
	{/if}

	{#if send.store.sendable.length > 1}
		<div class="field">
			<label for={`${uid}-from`}>{t('caller.fax.from')}</label>
			<select id={`${uid}-from`} bind:value={send.boxId} onchange={() => send.schedule(0)}>
				{#each send.store.sendable as b (b.id)}
					<option value={b.id}
						>{b.fax_number
							? `${send.store.boxName(b)}, ${phoneText(b.fax_number)}`
							: send.store.boxName(b)}</option
					>
				{/each}
			</select>
		</div>
	{/if}

	<div class="field">
		<span class="label" id={`${uid}-docs`}>{t('caller.fax.documents')}</span>
		{#if send.files.length}
			<ol class="files" aria-labelledby={`${uid}-docs`}>
				{#each send.files as f, i (f.name + i)}
					<li>
						<Glyph name="description" size={20} />
						<span class="file"><span class="fname">{f.name}</span><span>{formatBytes(f.size)}</span></span>
						{#if send.files.length > 1 && i > 0}
							<button
								type="button"
								class="icon up"
								aria-label={t('caller.fax.file_up', { name: f.name })}
								onclick={() => send.moveFile(i, -1)}><Glyph name="down" size={20} /></button
							>
						{/if}
						<button
							type="button"
							class="icon"
							aria-label={t('caller.fax.file_remove', { name: f.name })}
							onclick={() => send.removeFile(i)}><Glyph name="close" size={20} /></button
						>
					</li>
				{/each}
			</ol>
		{/if}
		<button type="button" class="add" onclick={() => picker?.click()}>
			<Glyph name="attach" size={20} /><span
				>{t(send.files.length ? 'caller.fax.add_more' : 'caller.fax.add_files')}</span
			>
		</button>
		<input
			bind:this={picker}
			class="sr-only"
			type="file"
			multiple
			tabindex="-1"
			aria-hidden="true"
			accept=".pdf,.png,.jpg,.jpeg,.gif,.webp,.bmp,.tif,.tiff,application/pdf,image/*"
			onchange={(e) => {
				send.addFiles(e.currentTarget.files);
				e.currentTarget.value = '';
			}}
		/>
	</div>

	<div class="cover">
		<LineRow
			glyph="description"
			label={t('caller.fax.cover')}
			checked={send.cover}
			onclick={() => {
				send.cover = !send.cover;
				send.schedule(0);
			}}
		/>
		{#if send.cover}
			<label class="sr-only" for={`${uid}-subject`}>{t('caller.fax.subject')}</label>
			<input
				id={`${uid}-subject`}
				type="text"
				maxlength="200"
				placeholder={t('caller.fax.subject')}
				bind:value={send.subject}
				oninput={() => send.schedule()}
			/>
			<label class="sr-only" for={`${uid}-note`}>{t('caller.fax.note')}</label>
			<textarea
				id={`${uid}-note`}
				rows="3"
				maxlength="2000"
				placeholder={t('caller.fax.note_placeholder')}
				bind:value={send.note}
				oninput={() => send.schedule()}></textarea>
		{/if}
	</div>

	{#if send.problem}
		<p class="problem" id={`${uid}-problem`} role="alert">
			<span class="mark" aria-hidden="true">!</span><span>{send.problem}</span>
		</p>
	{/if}
</div>

<style>
	.np-fax-form {
		display: grid;
		gap: var(--np-space-4);
	}
	.field {
		position: relative;
		display: grid;
		gap: var(--np-space-2);
	}
	label,
	.label {
		font-weight: 500;
	}
	input[type='text'],
	select,
	textarea {
		min-height: var(--np-touch);
		padding: 0 var(--np-space-3);
		border: 1px solid var(--np-line-strong);
		border-radius: var(--np-radius-s);
		background-color: var(--np-bg);
		color: var(--np-ink);
		font: inherit;
	}
	textarea {
		padding-block: var(--np-space-2);
		resize: vertical;
	}
	input::placeholder,
	textarea::placeholder {
		color: var(--np-ink-2);
		opacity: 1;
	}
	input:focus-visible,
	select:focus-visible,
	textarea:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: 1px;
	}
	.picked {
		display: flex;
		align-items: center;
		gap: var(--np-space-2);
		min-height: var(--np-touch);
		border-bottom: 1px solid var(--np-line);
	}
	.who {
		display: grid;
		flex: 1;
		min-width: 0;
	}
	.who span,
	.matches span,
	.file span:last-child {
		color: var(--np-ink-2);
	}
	strong {
		font-weight: 500;
	}
	.nobody {
		margin: 0;
		color: var(--np-ink-2);
	}
	.matches {
		max-height: 260px;
		overflow: auto;
		margin: 0;
		padding: 0;
		border-top: 1px solid var(--np-line);
		list-style: none;
	}
	.matches button {
		display: grid;
		width: 100%;
		min-height: var(--np-row);
		padding: var(--np-space-2) var(--np-space-1);
		border: 0;
		border-bottom: 1px solid var(--np-line);
		background: none;
		color: var(--np-ink);
		font: inherit;
		text-align: start;
		cursor: pointer;
	}
	.files {
		margin: 0;
		padding: 0;
		border-top: 1px solid var(--np-line);
		list-style: none;
	}
	.files li {
		display: flex;
		align-items: center;
		gap: var(--np-space-3);
		min-height: var(--np-row);
		padding-inline-start: var(--np-space-1);
		border-bottom: 1px solid var(--np-line);
		color: var(--np-ink-2);
	}
	.file {
		display: grid;
		flex: 1;
		min-width: 0;
	}
	.fname {
		overflow: hidden;
		color: var(--np-ink);
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.icon {
		display: inline-grid;
		flex: none;
		place-items: center;
		width: var(--np-touch);
		height: var(--np-touch);
		padding: 0;
		border: 0;
		border-radius: var(--np-radius-m);
		background: none;
		color: var(--np-ink);
		cursor: pointer;
	}
	.up :global(.np-glyph) {
		transform: rotate(180deg);
	}
	.add {
		display: inline-flex;
		align-items: center;
		justify-self: start;
		gap: var(--np-space-2);
		min-height: var(--np-touch);
		margin-inline-start: calc(var(--np-space-3) * -1);
		padding: 0 var(--np-space-3);
		border: 0;
		border-radius: var(--np-radius-m);
		background: none;
		color: var(--np-ink);
		font: inherit;
		font-weight: 500;
		cursor: pointer;
	}
	.cover {
		display: grid;
		gap: var(--np-space-2);
	}
	.cover :global(.np-line-row) {
		border-top: 1px solid var(--np-line);
	}
	.problem {
		display: flex;
		align-items: flex-start;
		gap: var(--np-space-2);
		margin: 0;
	}
	.mark {
		display: inline-grid;
		flex: none;
		place-items: center;
		width: 20px;
		height: 20px;
		margin-top: 2px;
		border-radius: 50%;
		background: var(--np-red);
		color: #fff;
		font-size: 13px;
		font-weight: 700;
	}
	.icon:focus-visible,
	.add:focus-visible,
	.matches button:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: -2px;
	}
	@media (hover: hover) {
		.icon:hover,
		.add:hover,
		.matches button:hover {
			background: var(--np-hover);
		}
	}
</style>
