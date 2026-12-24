<!--
  The pages of a fax: one page large and the strip of all pages beside it
  (above it on a phone). A page of the strip shows that page; arrow keys
  and Page Up, Page Down move through the pages while the reader has the
  focus. It reads an opened fax (fax, store: the pictures come from the
  server and are held while it is open), or pictures handed in (images:
  a fax being written, its small pages for the strip and large ones for
  the page in view). A tap on the large page zooms it when zoom is on.
  While a fax runs, the strip shows which pages are over and moves with
  the one going; a fax coming in shows each page once it arrived whole,
  and the paper of the one on its way.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import type { Fax } from '#lib/api/fax.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { joinParts } from '#lib/i18n/parts.ts';
	import Glyph from '#lib/caller/Glyph.svelte';
	import FaxMeter from './FaxMeter.svelte';
	import { PRIORITY, faxPictures } from './pictures.svelte.ts';
	import type { FaxStore } from './store.svelte.ts';
	import PagePicture from './PagePicture.svelte';

	/** Pictures of pages that are handed in: small for the strip, large (once they are here) for the page in view */
	export interface ReaderImages {
		small: readonly string[];
		large: readonly string[] | null;
	}

	interface Props {
		/** An opened fax */
		fax?: Fax;
		/** The list the fax is in: whether the server draws pages */
		store?: FaxStore;
		/** Or the pages as pictures */
		images?: ReaderImages;
		/** Beside the list on a wide screen: the strip at the side */
		side: boolean;
		/** The page in view first */
		start?: number;
		/** A tap on the large page zooms it */
		zoom?: boolean;
		/** Puts the focus into the reader when it opens */
		autofocus?: boolean;
	}

	let { fax: f, store, images, side, start = 1, zoom = false, autofocus = false }: Props = $props();

	const uid = $props.id();
	const progress = $derived(f && store ? store.progressFor(f) : undefined);
	/** Where the page going over stands, while the fax runs */
	const pace = $derived(progress?.pace ?? null);
	const arriving = $derived(f?.status === 'receiving');
	// A fax coming in has the pictures of the pages that are over, before its document is written
	const count = $derived(
		images ? images.small.length : f?.has_document ? f.pages : arriving ? (f?.pages_done ?? 0) : 0
	);
	/** The page of a fax coming in that is on its way: its paper stands in the strip */
	const coming = $derived(arriving && count > 0 && pace && pace.page > count ? pace.page : 0);
	// The pages of a fax coming in need no PDF tools on the server
	const draws = $derived(images || arriving ? true : (store?.drawsPages ?? true));
	// svelte-ignore state_referenced_locally
	let current = $state(Math.min(Math.max(start, 1), Math.max(count, 1)));
	let zoomed = $state(false);
	const pages = $derived(Array.from({ length: count }, (_, i) => i + 1));
	let bigWidth = $state(0);
	let region = $state<HTMLElement | null>(null);

	$effect(() => {
		if (autofocus && region) region.focus({ preventScroll: true });
	});

	// The pages next to the one in view are there before the arrow key asks for them
	$effect(() => {
		if (!f) return;
		const w = Math.round(bigWidth * (typeof devicePixelRatio === 'number' ? devicePixelRatio : 1));
		if (!w || !draws) return;
		const id = f.id;
		const ahead = [current + 1, current - 1].filter((n) => n >= 1 && n <= count);
		// Untracked: a picture that arrives must not start this again (its cleanup would stop the one running)
		untrack(() => {
			for (const n of ahead) void faxPictures.load(id, n, w, PRIORITY.ahead);
		});
		// Moved on before they were drawn: they leave the line (a page now in view asks again at its own turn)
		return () => {
			for (const n of ahead) faxPictures.drop(id, n, w, true);
		};
	});

	function go(to: number) {
		current = Math.min(Math.max(to, 1), count);
		zoomed = false;
		document.getElementById(`${uid}-p${current}`)?.scrollIntoView({ block: 'nearest', inline: 'nearest' });
	}

	function onkeydown(e: KeyboardEvent) {
		if ((e.target as HTMLElement).closest('input, textarea, select')) return;
		const by = { ArrowDown: 1, PageDown: 1, ArrowRight: 1, ArrowUp: -1, PageUp: -1, ArrowLeft: -1 }[e.key];
		if (by === undefined) return;
		const to = Math.min(Math.max(current + by, 1), count);
		if (to === current) return;
		e.preventDefault();
		go(to);
	}

	const pageLabel = $derived(t('caller.fax.page_of', { page: current, pages: count }));
</script>

{#snippet picture(n: number, alt: string, big: boolean)}
	{#if images}
		{@const src = big ? (images.large?.[n - 1] ?? images.small[n - 1]) : images.small[n - 1]}
		<div class="np-page"><img {src} {alt} draggable="false" /></div>
	{:else if f}
		<PagePicture id={f.id} page={n} {alt} priority={big ? PRIORITY.big : PRIORITY.shown} compact={!big} />
	{/if}
{/snippet}

{#if count > 0 && !draws}
	<p class="quiet">{t('caller.fax.no_pictures')}</p>
{:else if count > 0}
	<!-- The reader takes the keys that move through the pages -->
	<!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
	<div
		class={['np-fax-reader', side && (count > 1 || coming > 0) && 'side']}
		role="region"
		tabindex="0"
		aria-label={pageLabel}
		bind:this={region}
		{onkeydown}
	>
		{#if count > 1 || coming}
			<ol class="strip" aria-label={t('caller.fax.pages_strip')}>
				{#each pages as n (n)}
					<li>
						<button
							type="button"
							id={`${uid}-p${n}`}
							aria-current={n === current ? 'true' : undefined}
							aria-label={pace && !arriving && n <= pace.pagesDone
								? joinParts([t('caller.fax.page', { page: n }), t('fax.stage.done')])
								: t('caller.fax.page', { page: n })}
							onclick={() => go(n)}
						>
							{@render picture(n, '', false)}
							<span class="n" aria-hidden="true"
								>{n}{#if pace && !arriving && n <= pace.pagesDone}<Glyph name="check" size={16} />{/if}</span
							>
							{#if pace && !arriving && n === pace.page && n > pace.pagesDone}<span class="going"
									><FaxMeter {pace} /></span
								>{/if}
						</button>
					</li>
				{/each}
				{#if coming && pace}
					<li class="coming">
						<span class="np-page"></span>
						<span class="n">{coming}</span>
						<span class="going"><FaxMeter {pace} /></span>
					</li>
				{/if}
			</ol>
		{/if}
		<div class={['big', zoomed && 'zoomed']} bind:clientWidth={bigWidth}>
			{#if zoom}
				<button
					type="button"
					class="zoom"
					aria-pressed={zoomed}
					aria-label={t(zoomed ? 'caller.fax.page_fit' : 'caller.fax.page_zoom')}
					onclick={() => (zoomed = !zoomed)}
				>
					{#key current}{@render picture(current, pageLabel, true)}{/key}
				</button>
			{:else}
				{#key current}{@render picture(current, pageLabel, true)}{/key}
			{/if}
		</div>
	</div>
{/if}

<style>
	.np-fax-reader {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: var(--np-space-4);
		outline: none;
	}
	.np-fax-reader:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: 4px;
	}
	.np-fax-reader.side {
		grid-template-columns: 96px minmax(0, 1fr);
		align-items: start;
	}
	.strip {
		display: flex;
		gap: var(--np-space-2);
		margin: 0;
		padding: 0 0 var(--np-space-1);
		overflow: auto;
		list-style: none;
		scrollbar-width: thin;
	}
	.side .strip {
		position: sticky;
		top: 0;
		flex-direction: column;
		max-height: calc(100vh - 200px);
		padding: 0 var(--np-space-2) 0 0;
	}
	/* The paper of the page on its way: as wide as the others', not to be chosen yet */
	.coming {
		display: grid;
		justify-items: center;
		align-content: start;
		gap: var(--np-space-1);
		width: 72px;
		padding: 4px;
		color: var(--np-ink-2);
		font-size: var(--np-size-1);
		font-variant-numeric: tabular-nums;
	}
	.side .coming {
		width: 88px;
	}
	.n {
		display: inline-flex;
		align-items: center;
		gap: 2px;
	}
	.going {
		display: block;
		width: 100%;
	}
	.strip button {
		display: grid;
		justify-items: center;
		gap: var(--np-space-1);
		width: 72px;
		padding: 4px;
		border: 0;
		border-radius: var(--np-radius-s);
		background: none;
		color: var(--np-ink-2);
		font: inherit;
		font-size: var(--np-size-1);
		font-variant-numeric: tabular-nums;
		cursor: pointer;
	}
	.side .strip button {
		width: 88px;
	}
	.strip button[aria-current='true'] {
		background: var(--np-fill);
		color: var(--np-ink);
		font-weight: 600;
	}
	.strip button:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: 2px;
	}
	.big {
		min-width: 0;
	}
	/* A handed-in page: white paper with a hairline edge, as PagePicture draws a fax's */
	.np-page {
		display: block;
		width: 100%;
		aspect-ratio: 1728 / 2386;
		border: 1px solid var(--np-line);
		background: #fff;
	}
	.np-page img {
		display: block;
		width: 100%;
		height: 100%;
		object-fit: contain;
	}
	.zoom {
		display: block;
		width: 100%;
		padding: 0;
		border: 0;
		background: none;
		cursor: zoom-in;
	}
	.zoom:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: 2px;
	}
	/* Zoomed, the page is twice as wide and the column scrolls to show it */
	.big.zoomed {
		overflow: auto;
	}
	.big.zoomed .zoom {
		width: 200%;
		cursor: zoom-out;
	}
	.quiet {
		margin: 0;
		color: var(--np-ink-2);
	}
	@media (hover: hover) {
		.strip button:hover {
			background: var(--np-hover);
		}
	}
</style>
