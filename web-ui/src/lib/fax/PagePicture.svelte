<!--
  One page of a fax as the server draws it, held in memory while the fax
  is open (pictures.svelte.ts): white paper with a hairline edge, so it
  reads on the light and the dark background. The picture is asked at the
  width the page takes on the screen, at the screen's density, while the
  page is in view (or near it); a page that leaves the view before it is
  drawn leaves the line, so the page in view comes first. Until it is
  here the paper is blank; a page the server could not draw says so, with
  Try again (`compact`: the strip, a mark alone, as the strip's page is a
  button itself).
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Glyph from '#lib/caller/Glyph.svelte';
	import { PRIORITY, faxPictures } from './pictures.svelte.ts';

	interface Props {
		/** The fax whose document is drawn */
		id: string;
		page: number;
		alt: string;
		/** How soon it is asked for (pictures.svelte.ts PRIORITY) */
		priority?: number;
		/** In the strip: a failed page shows only a small Try again */
		compact?: boolean;
	}

	let { id, page, alt, priority = PRIORITY.shown, compact = false }: Props = $props();

	let shown = $state(0);
	let paper = $state<HTMLElement | null>(null);
	let inView = $state(typeof IntersectionObserver === 'undefined');
	const want = $derived(Math.round(shown * (typeof devicePixelRatio === 'number' ? devicePixelRatio : 1)));
	const src = $derived(want ? faxPictures.url(id, page, want) : undefined);
	const failed = $derived(!!want && !src && faxPictures.failed(id, page, want));

	$effect(() => {
		if (!paper || typeof IntersectionObserver === 'undefined') return;
		const watch = new IntersectionObserver((entries) => (inView = entries.some((e) => e.isIntersecting)), {
			rootMargin: '200px'
		});
		watch.observe(paper);
		return () => watch.disconnect();
	});

	// In view: asked at its turn; out of view or gone before it is drawn: out of the line
	$effect(() => {
		if (!want) return;
		const [i, p, w, at, near] = [id, page, want, priority, inView];
		// Untracked: another picture arriving must not start this again (the cleanup would stop this one)
		untrack(() => {
			if (near) void faxPictures.load(i, p, w, at);
			else faxPictures.drop(i, p, w);
		});
		return () => faxPictures.drop(i, p, w);
	});
</script>

<div class={['np-page', failed && 'failed']} bind:clientWidth={shown} bind:this={paper}>
	{#if src}
		<img {src} {alt} draggable="false" />
	{:else if failed}
		<span class="sr-only">{alt}</span>
		{#if compact}
			<!-- In the strip's button: a mark only; chosen, the large page offers Try again -->
			<span class="mark" aria-hidden="true"><Glyph name="redial" size={20} /></span>
		{:else}
			<p class="why">{t('caller.fax.page_failed')}</p>
			<button type="button" class="again" onclick={() => void faxPictures.retry(id, page, want)}
				>{t('errors.try_again')}</button
			>
		{/if}
	{:else}
		<span class="sr-only">{alt}</span>
	{/if}
</div>

<style>
	.np-page {
		display: block;
		width: 100%;
		aspect-ratio: 1728 / 2386;
		border: 1px solid var(--np-line);
		background: #fff;
	}
	.np-page.failed {
		display: grid;
		place-content: center;
		justify-items: center;
		gap: var(--np-space-3);
		padding: var(--np-space-4);
		text-align: center;
	}
	img {
		display: block;
		width: 100%;
		height: 100%;
		object-fit: contain;
	}
	/* The paper stays white in the dark theme: its words are dark */
	.why {
		margin: 0;
		color: #3d4441;
	}
	.again {
		min-height: var(--np-touch);
		padding: 0 var(--np-space-4);
		border: 1px solid #3d4441;
		border-radius: var(--np-radius-s);
		background: #fff;
		color: #1a1f1d;
		font: inherit;
		font-weight: 500;
		cursor: pointer;
	}
	.mark {
		color: #3d4441;
	}
	.again:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: 2px;
	}
</style>
