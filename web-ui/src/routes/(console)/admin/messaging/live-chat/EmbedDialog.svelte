<!--
  The embed code of a widget: the one script tag a website puts into its
  pages, with a Copy button. It warns when the widget lists no site yet,
  because it then answers no page.
-->
<script lang="ts">
	import { getEmbed, type Embed, type Widget } from '#lib/api/livechat.ts';
	import { formatWords } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import CodeBlock from '#lib/ui/CodeBlock.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import Notice from '#lib/ui/Notice.svelte';

	let { widget, onclose }: { widget: Widget; onclose: () => void } = $props();

	let embed = $state<Embed | null>(null);
	let failed = $state(false);

	$effect(() => {
		const ctrl = new AbortController();
		getEmbed(widget.id, ctrl.signal).then(
			(e) => (embed = e),
			(err: unknown) => {
				if (!(err instanceof DOMException)) failed = true;
			}
		);
		return () => ctrl.abort();
	});
</script>

<Dialog
	class="embed-dialog"
	size="large"
	title={t('live_chat.embed_title', { name: widget.name })}
	message={t('live_chat.embed_message')}
	{onclose}
>
	{#if !widget.allowed_origins.length}
		<Notice tone="warning" message={t('live_chat.embed_no_sites')} />
	{/if}
	{#if embed}
		<CodeBlock code={embed.snippet} title={t('live_chat.embed_code')} />
		<p class="embed-sites">
			{t('live_chat.embed_sites', { sites: formatWords(widget.allowed_origins) || '-' })}
		</p>
	{:else if failed}
		<p role="alert">{t('live_chat.embed_failed')}</p>
	{:else}
		<p aria-live="polite">{t('live_chat.embed_loading')}</p>
	{/if}
	{#snippet footer()}
		<Button onclick={onclose}>{t('common.close')}</Button>
	{/snippet}
</Dialog>

<style>
	.embed-sites {
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
</style>
