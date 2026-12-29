<!--
  The frame of a page: the list at a fixed width and what is picked from it
  at the side, which takes the rest of the window. With nothing picked the
  side is empty. Where the window has no room for both, they take turns;
  the list stays as it was behind the open side.
-->
<script lang="ts">
	import type { Snippet } from 'svelte';
	import { viewport } from './viewport.svelte.ts';

	interface Props {
		/** The list's name for a screen reader */
		label: string;
		/** Something is picked: without room for both it takes the list's place */
		open: boolean;
		/** A short list (the topics of the settings) */
		small?: boolean;
		/** The side scrolls by itself (a chat with its composer) */
		fixed?: boolean;
		list: Snippet;
		side: Snippet;
	}

	let { label, open, small = false, fixed = false, list, side }: Props = $props();
</script>

<div class={['np-split', viewport.panes && 'two', small && 'small']}>
	<section class="list" aria-label={label} hidden={open && !viewport.panes}>{@render list()}</section>
	{#if open || viewport.panes}
		<div class={['side', fixed && 'fixed']}>
			{#if open}{@render side()}{/if}
		</div>
	{/if}
</div>

<style>
	.np-split {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		grid-template-rows: minmax(0, 1fr);
		height: 100%;
		min-height: 0;
	}
	.two {
		grid-template-columns: var(--np-list) minmax(0, 1fr);
	}
	.two.small {
		grid-template-columns: min(300px, var(--np-list)) minmax(0, 1fr);
	}
	.list,
	.side {
		min-width: 0;
		min-height: 0;
		overflow: auto;
		scrollbar-width: thin;
	}
	.list {
		--np-state-inset: var(--np-space-3);
		padding: var(--np-space-2) var(--np-space-4) var(--np-space-5);
	}
	.list[hidden] {
		display: none;
	}
	.two .side {
		border-inline-start: 1px solid var(--np-line);
	}
	.side.fixed {
		overflow: hidden;
	}
	@media (max-width: 719px) {
		.list {
			padding-inline: var(--np-space-1);
		}
	}
</style>
