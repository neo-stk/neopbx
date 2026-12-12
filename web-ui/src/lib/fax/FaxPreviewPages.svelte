<!--
  The pages of a fax being written, as the recipient gets them (the
  server's preview, cover page included). `layout`: "grid" puts pages
  side by side, "column" one under the other at full width, "strip" a
  row that scrolls sideways. While a new preview loads the old pages stay,
  dimmed.
-->
<script lang="ts">
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import type { FaxSend } from './send.svelte.ts';

	interface Props {
		send: FaxSend;
		layout: 'grid' | 'column' | 'strip';
	}

	let { send, layout }: Props = $props();

	/** The width the large page will get: the sheet's, at the screen's density */
	function openWidth(el: HTMLElement): number {
		const sheet = el.closest('[role="dialog"]') as HTMLElement | null;
		return (sheet?.clientWidth ?? 800) * (typeof devicePixelRatio === 'number' ? devicePixelRatio : 1);
	}
	const uid = $props.id();
</script>

<section class={['np-fax-preview', layout]} aria-labelledby={`${uid}-h`} aria-busy={send.previewing}>
	<h3 id={`${uid}-h`} class="sr-only">{t('caller.fax.preview')}</h3>
	{#if send.preview}
		<ol class={['pages', send.previewing && 'stale']}>
			{#each send.preview.images as src, i (i)}
				<li>
					<!-- A page opens large enough to read before it goes -->
					<button
						type="button"
						class="open"
						onclick={(e) => send.openPage(i + 1, openWidth(e.currentTarget))}
					>
						<img {src} alt={t('caller.fax.page_of', { page: i + 1, pages: send.preview.pages })} />
					</button>
					{#if layout !== 'column'}<span class="n" aria-hidden="true">{i + 1}</span>{/if}
				</li>
			{/each}
		</ol>
	{:else if send.previewing && !send.problem}
		<!-- Empty, the preview says nothing: the fields beside it say what comes; only the wait for pages is told -->
		<p class="quiet">{t('caller.fax.preview_loading')}</p>
	{/if}
</section>

<style>
	.np-fax-preview {
		min-width: 0;
	}
	.pages {
		display: grid;
		gap: var(--np-space-4);
		margin: 0;
		padding: 0;
		list-style: none;
		transition: opacity 120ms;
	}
	.stale {
		opacity: 0.5;
	}
	.open {
		display: block;
		width: 100%;
		padding: 0;
		border: 0;
		background: none;
		cursor: zoom-in;
	}
	.open:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: 2px;
	}
	.grid .pages {
		grid-template-columns: repeat(auto-fill, minmax(150px, 1fr));
	}
	.strip .pages {
		grid-auto-columns: 112px;
		grid-auto-flow: column;
		gap: var(--np-space-3);
		padding-block-end: var(--np-space-2);
		overflow-x: auto;
		scrollbar-width: thin;
	}
	li {
		display: grid;
		gap: var(--np-space-1);
		justify-items: center;
	}
	img {
		display: block;
		width: 100%;
		height: auto;
		aspect-ratio: 1728 / 2386;
		border: 1px solid var(--np-line);
		background: #fff;
	}
	.n {
		color: var(--np-ink-2);
		font-size: var(--np-size-1);
		font-variant-numeric: tabular-nums;
	}
	.quiet {
		margin: 0;
		color: var(--np-ink-2);
	}
</style>
