<!--
  One mail's texts in one language: each text with its default as the
  hint and the variables it may use. Save sends only what changed (a text
  equal to its default takes the change back); Preview lays the mail out
  with the draft and sample values and shows its subject and plain text;
  Take back all changes (confirmed) returns every text to its default.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { formatWords } from '#lib/i18n/format.ts';
	import {
		getMailTemplate,
		previewMailTemplate,
		resetMailTemplate,
		saveMailTemplate,
		type MailPreview,
		type MailTemplate
	} from '#lib/api/system.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import { canWrite } from '#lib/state/session.svelte.ts';
	import { changedTexts, textLabel, textName, unknownVariables } from '#lib/system/system.ts';
	import Button from '#lib/ui/Button.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import States from '#lib/ui/States.svelte';
	import Textarea from '#lib/ui/Textarea.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';

	let {
		name,
		title,
		lang,
		langName,
		onclose
	}: { name: string; title: string; lang: string; langName: string; onclose: () => void } = $props();

	let tpl = $state.raw<MailTemplate | null>(null);
	let error = $state<string | null>(null);
	let draft = $state<Record<string, string>>({});
	const writable = $derived(canWrite('server.config'));
	const formId = 'mail-template-form';

	function fill(m: MailTemplate) {
		tpl = m;
		draft = Object.fromEntries(m.texts.map((x) => [x.key, x.text || x.default]));
	}

	async function load() {
		try {
			fill(await getMailTemplate(name, lang));
			error = null;
		} catch (err) {
			error = failureText(err, t('system.load_failed'));
		}
	}
	$effect(() => {
		untrack(() => void load());
	});

	const changes = $derived(tpl ? changedTexts(tpl.texts, draft) : {});
	const dirty = $derived(Object.keys(changes).length > 0);
	const problems = $derived(
		tpl
			? Object.fromEntries(
					tpl.texts.map((x) => {
						const bad = unknownVariables(draft[x.key] ?? '', x.variables);
						return [
							x.key,
							bad.length
								? t('system.mail.variables_unknown', { names: formatWords(bad.map((b) => `{${b}}`)) })
								: ''
						];
					})
				)
			: {}
	);
	const blocked = $derived(Object.values(problems).some(Boolean));

	let busy = $state<'' | 'save' | 'preview' | 'reset'>('');
	let line = $state<{ message: string; tone: 'ok' | 'error' | 'neutral' }>({ message: '', tone: 'neutral' });
	let preview = $state.raw<MailPreview | null>(null);

	async function save(e: SubmitEvent) {
		e.preventDefault();
		if (!dirty || blocked) return;
		busy = 'save';
		line = { message: '', tone: 'neutral' };
		try {
			fill(await withStepUp(() => saveMailTemplate(name, lang, changes)));
			line = { message: t('system.saved'), tone: 'ok' };
		} catch (err) {
			const text = failureText(err, t('system.save_failed'));
			if (text) line = { message: text, tone: 'error' };
		} finally {
			busy = '';
		}
	}

	async function showPreview() {
		if (blocked) return;
		busy = 'preview';
		try {
			preview = await previewMailTemplate(name, lang, changes);
			line = { message: '', tone: 'neutral' };
		} catch (err) {
			line = { message: failureText(err, t('system.mail.preview_failed')) ?? '', tone: 'error' };
		} finally {
			busy = '';
		}
	}

	async function reset() {
		const ok = await confirm({
			title: t('system.mail.reset_title'),
			message: t('system.mail.reset_message', { mail: title }),
			confirmLabel: t('system.mail.reset_confirm'),
			danger: true
		});
		if (!ok) return;
		busy = 'reset';
		try {
			fill(await withStepUp(() => resetMailTemplate(name, lang)));
			preview = null;
			line = { message: t('system.mail.reset_done'), tone: 'ok' };
		} catch (err) {
			const text = failureText(err, t('system.save_failed'));
			if (text) line = { message: text, tone: 'error' };
		} finally {
			busy = '';
		}
	}

	const anyChanged = $derived(!!tpl?.texts.some((x) => x.text !== ''));
</script>

<Sheet
	{title}
	subtitle={t('system.mail.sheet_subtitle', { lang: langName })}
	wide
	status={line.message || undefined}
	statusTone={line.tone === 'error' ? 'error' : line.tone === 'ok' ? 'ok' : 'neutral'}
	beforeclose={() => !busy}
	{onclose}
>
	{#if error}
		<States kind="error" message={error} onretry={() => void load()} />
	{:else if !tpl}
		<States kind="loading" />
	{:else}
		<form id={formId} class="texts" onsubmit={save} novalidate>
			{#each tpl.texts as text (text.key)}
				<Field
					label={textLabel(text, tpl.texts, t)}
					hint={text.variables.length
						? t('system.mail.variables', { names: formatWords(text.variables.map((v) => `{${v}}`)) })
						: t('system.mail.no_variables')}
					error={problems[text.key] || undefined}
				>
					{#snippet children(f)}<Textarea
							id={f.id}
							describedby={f.describedby}
							rows={textName(text.key).startsWith('subject') ? 1 : 3}
							invalid={!!problems[text.key]}
							disabled={!writable}
							bind:value={draft[text.key]}
						/>{/snippet}
				</Field>
			{/each}
		</form>
		{#if preview}
			<section class="preview" aria-labelledby="mail-preview-title">
				<h3 id="mail-preview-title">{t('system.mail.preview_title')}</h3>
				<p class="subject">
					<strong>{t('system.mail.preview_subject')}</strong> <span dir="auto">{preview.subject}</span>
				</p>
				<pre class="body" dir="auto">{preview.text}</pre>
			</section>
		{/if}
		{#if anyChanged && writable}
			<div class="danger">
				<Button variant="danger-quiet" busy={busy === 'reset'} onclick={() => void reset()}
					>{t('system.mail.reset')}</Button
				>
			</div>
		{/if}
	{/if}

	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		<Button
			icon="visibility"
			busy={busy === 'preview'}
			disabled={!tpl || blocked}
			onclick={() => void showPreview()}>{t('system.mail.preview')}</Button
		>
		{#if writable}
			<Button
				variant="primary"
				type="submit"
				form={formId}
				busy={busy === 'save'}
				disabled={!dirty || blocked}>{t('system.save')}</Button
			>
		{/if}
	{/snippet}
</Sheet>

<style>
	.texts {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
	}
	.preview {
		margin-block-start: var(--space-4);
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
	}
	.preview h3 {
		margin: 0;
	}
	.subject {
		margin: 0;
	}
	.body {
		margin: 0;
		padding: var(--space-3);
		border: 1px solid var(--border);
		border-radius: var(--radius);
		white-space: pre-wrap;
		overflow-wrap: anywhere;
		font-family: var(--font);
		max-height: 24rem;
		overflow: auto;
	}
	.danger {
		margin-block-start: var(--space-4);
	}
</style>
