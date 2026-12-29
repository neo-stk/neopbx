<!--
  The head of a detail: Back on the phone (to the list), Close in the
  desktop's side column, then the title in Funnel Display and one line
  under it.
-->
<script lang="ts">
	import type { Snippet } from 'svelte';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Glyph from './Glyph.svelte';

	interface Props {
		title: string;
		/** Where Back goes, for its name ("Back to recent calls") */
		back: string;
		side: boolean;
		onclose: () => void;
		/** Opens the page of whoever the title names */
		onwho?: (() => void) | undefined;
		sub?: Snippet;
	}

	let { title, back, side, onclose, onwho, sub }: Props = $props();
</script>

<div class={['bar', side && 'end']}>
	<button type="button" class="icon" aria-label={side ? t('caller.close') : back} onclick={onclose}
		><Glyph name={side ? 'close' : 'back'} /></button
	>
</div>
<h2 class="title">
	{#if onwho}<button type="button" class="who" onclick={onwho}>{title}</button>{:else}{title}{/if}
</h2>
{#if sub}<p class="sub">{@render sub()}</p>{/if}

<style>
	.bar {
		display: flex;
		align-items: center;
		height: 48px;
		margin: 0 calc(var(--np-space-3) * -1);
	}
	.bar.end {
		justify-content: flex-end;
	}
	.icon {
		display: inline-grid;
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
	.icon:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: 2px;
	}
	.title {
		margin: 0;
		font: 500 var(--np-size-4) / var(--np-line-4) var(--np-font-display);
		letter-spacing: -0.015em;
		overflow-wrap: anywhere;
		unicode-bidi: plaintext;
	}
	.who {
		padding: 0;
		border: 0;
		background: none;
		color: inherit;
		font: inherit;
		letter-spacing: inherit;
		text-align: start;
		cursor: pointer;
	}
	.who:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: 2px;
	}
	.sub {
		margin: var(--np-space-1) 0 0;
		color: var(--np-ink-2);
	}
	@media (hover: hover) {
		.icon:hover {
			background: var(--np-hover);
		}
		.who:hover {
			text-decoration: underline;
			text-decoration-thickness: 1px;
			text-underline-offset: 4px;
		}
	}
</style>
