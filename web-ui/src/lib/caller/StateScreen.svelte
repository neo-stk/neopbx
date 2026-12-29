<!--
  A whole screen or column that says one thing: no microphone, no calls
  yet, an error. A mark in a hairline circle, a title, one or two
  sentences and its action, with a way back where there is one (`children`).
-->
<script lang="ts">
	import type { Snippet } from 'svelte';
	import Glyph, { type GlyphName } from './Glyph.svelte';

	interface Props {
		glyph: GlyphName;
		title: string;
		text: string;
		/** The title's level: 1 when it is the page's own heading */
		level?: 1 | 2;
		children?: Snippet;
	}

	let { glyph, title, text, level = 2, children }: Props = $props();
</script>

<section class="np-state">
	<span class="mark"><Glyph name={glyph} size={30} /></span>
	{#if level === 1}<h1 class="title" tabindex="-1">{title}</h1>{:else}<h2 class="title">{title}</h2>{/if}
	<p>{text}</p>
	{#if children}<div class="action">{@render children()}</div>{/if}
</section>

<style>
	.np-state {
		display: flex;
		flex-direction: column;
		align-items: center;
		justify-content: center;
		gap: var(--np-space-3);
		padding: var(--np-space-7) var(--np-space-5);
		text-align: center;
	}
	.mark {
		display: grid;
		place-items: center;
		width: var(--np-avatar-call);
		height: var(--np-avatar-call);
		margin-bottom: var(--np-space-2);
		border: 0;
		border-radius: 50%;
		color: var(--np-ink-2);
	}
	.title {
		margin: 0;
		font: 500 var(--np-size-4) / var(--np-line-4) var(--np-font-display);
		letter-spacing: -0.015em;
		outline: none;
	}
	p {
		max-width: 300px;
		margin: 0;
		color: var(--np-ink-2);
	}
	.action {
		display: flex;
		flex-wrap: wrap;
		justify-content: center;
		gap: var(--np-space-2);
		margin-top: var(--np-space-3);
	}
</style>
