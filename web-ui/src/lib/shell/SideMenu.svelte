<!--
  The sub-pages of a navigation entry as a side list beside the page: the
  entry's name on top, the list under it, the page in the pane. Settings
  uses it for its sections, Shell.svelte for every other entry with more
  than one tab.

  With less than `room` pixels for list and page together, the list is a
  native select beside the name, or under it on a phone. The space counts,
  not the window: the docked Help panel takes some of it too. The default
  leaves the widest tables their columns; it is reached in a window of
  about 1420 px. Forms need less (Settings).

  `heading`: the name on top is the page's h1 (Settings). Else the page in
  the pane brings the h1, with its actions beside it.

  Without items it draws the page alone. The page keeps its place in the
  tree either way, so it is never built a second time.
-->
<script lang="ts">
	import type { Snippet } from 'svelte';
	import { goto } from '$app/navigation';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { link } from '#lib/nav.ts';
	import type { SideItem } from './side-menu.ts';

	interface Props {
		title: string;
		items: readonly SideItem[];
		/** The id of the open item */
		current: string;
		/** What screen readers hear for the select; default the title */
		pickerLabel?: string;
		heading?: boolean;
		room?: number;
		children: Snippet;
	}

	let {
		title,
		items,
		current,
		pickerLabel = title,
		heading = false,
		room = 1060,
		children
	}: Props = $props();

	let root = $state<HTMLElement | null>(null);
	let head = $state<HTMLElement | null>(null);
	let width = $state(0);
	/** What the name and the select take of the row */
	let headWidth = $state(0);
	const shown = $derived(items.length > 0);
	const narrow = $derived(shown && width > 0 && width < room);
	const stacked = $derived(narrow && width < 640);
	/** Room beside the select for the page's actions */
	const beside = $derived(narrow && !stacked && headWidth > 0 && width - headWidth > 300);

	// At once, not only when the browser reports a new size: a page that
	// scrolls to one of its sections as it opens needs the layout that stays
	$effect(() => {
		if (!shown || !root) return;
		width = root.clientWidth;
		if (narrow && head) headWidth = head.offsetWidth;
	});

	function pick(e: Event & { currentTarget: HTMLSelectElement }) {
		const select = e.currentTarget;
		const item = items.find((i) => i.id === select.value);
		if (!item) return;
		if (item.external) {
			select.value = current;
			window.open(link(item.href), '_blank', 'noopener,noreferrer');
			return;
		}
		// eslint-disable-next-line svelte/no-navigation-without-resolve -- link() adds the base
		void goto(link(item.href)).finally(() => {
			// Unsaved changes kept the page: the select names it again
			select.value = current;
		});
	}
</script>

{#snippet name()}<svelte:element this={heading ? 'h1' : 'p'} class="side-title">{title}</svelte:element
	>{/snippet}

<div
	class={[
		'side-page',
		shown && 'has-menu',
		narrow && 'is-narrow',
		stacked && 'is-stacked',
		beside && 'has-room-beside'
	]}
	style:--side-head={beside ? `${headWidth}px` : undefined}
	bind:this={root}
	bind:clientWidth={width}
>
	{#if shown}
		{#if narrow}
			<div class="side-head" bind:this={head} bind:offsetWidth={headWidth}>
				{@render name()}
				<!-- The field frame and chevron come from the kit's base styles -->
				<select class="side-picker" aria-label={pickerLabel} value={current} onchange={pick}>
					{#each items as item (item.id)}
						<option value={item.id}
							>{item.count ? `${item.text} (${formatNumber(item.count)})` : item.text}</option
						>
					{/each}
				</select>
			</div>
		{:else}
			{@render name()}
			<nav class="side-list" aria-label={title}>
				{#each items as item (item.id)}
					<a
						class="side-item"
						href={link(item.href)}
						aria-current={item.id === current ? 'page' : undefined}
						target={item.external ? '_blank' : undefined}
						rel={item.external ? 'noopener noreferrer' : undefined}
					>
						<span>{item.text}</span>
						{#if item.count}
							<span class="side-count" aria-hidden="true">{formatNumber(item.count)}</span>
							{#if item.countText}<span class="sr-only">, {item.countText}</span>{/if}
						{/if}
						{#if item.attention}<span class="side-dot" role="img" aria-label={item.attention}></span>{/if}
					</a>
				{/each}
			</nav>
		{/if}
	{/if}
	<div class="side-pane">{@render children()}</div>
</div>

<style>
	.side-page,
	.side-pane {
		display: contents;
	}
	.has-menu {
		display: grid;
		grid-template-columns: 212px minmax(0, 1fr);
		gap: var(--space-6) 44px;
		align-items: start;
	}
	.side-title {
		grid-column: 1 / -1;
		display: flex;
		align-items: center;
		min-height: 40px;
		margin: 0;
		color: var(--text);
		font-family: var(--font-display);
		font-weight: var(--title-weight);
		font-size: var(--title-size);
		line-height: var(--title-line);
		letter-spacing: var(--title-tracking);
	}
	.is-narrow {
		grid-template-columns: minmax(0, 1fr);
		row-gap: var(--side-gap);
		--side-gap: var(--space-6);
	}
	.is-stacked {
		--side-gap: var(--space-4);
	}
	.side-head {
		display: flex;
		align-items: center;
		gap: var(--space-3) var(--space-5);
		width: fit-content;
		max-width: 100%;
		height: 40px;
	}
	.side-picker {
		width: 360px;
		min-width: 0;
	}
	.is-stacked > .side-head {
		flex-direction: column;
		align-items: stretch;
		width: 100%;
		height: auto;
	}
	.is-stacked .side-picker {
		width: 100%;
		max-width: 360px;
		min-height: 44px;
	}
	.side-list {
		position: sticky;
		top: calc(var(--topbar-h) + 16px);
		display: flex;
		flex-direction: column;
		gap: 2px;
		margin-inline-start: -12px;
	}
	.side-item {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 8px;
		min-height: 36px;
		padding: 0 12px;
		border-radius: var(--nav-radius);
		color: var(--nav-ink);
		font-size: 14px;
		text-decoration: none;
		transition:
			background-color var(--np-motion-fill),
			color var(--np-motion-fill);
	}
	/* The open item like the open entry of the entry list */
	.side-item[aria-current='page'] {
		background: var(--nav-current-bg);
		color: var(--nav-current-ink);
		font-weight: var(--nav-current-weight);
	}
	.side-count {
		color: var(--count-ink);
		font-size: 12px;
		font-weight: 600;
		font-variant-numeric: var(--np-numbers);
	}
	.side-dot {
		flex: none;
		width: 7px;
		height: 7px;
		border-radius: 50%;
		background: var(--np-red);
	}
	.has-menu > .side-pane {
		display: block;
		min-width: 0;
	}
	/* The page's title is one step below the entry's name and stands level
	   with the first line of the list */
	.has-menu > .side-pane > :global(.page > .page-head) {
		min-height: 36px;
	}
	.has-menu > .side-pane > :global(.page > .page-head > h1) {
		font-size: 20px;
		line-height: 26px;
	}
	/* The page's actions stand at the end of the row of name and select
	   where that has room; many of them wrap into a second line there */
	.has-room-beside > .side-pane > :global(.page > .page-head) {
		justify-content: flex-end;
		align-self: flex-end;
		max-width: calc(100% - var(--side-head) - var(--space-5));
		min-height: 40px;
		margin-top: calc(-40px - var(--side-gap));
	}
	/* The select says the page's name already: its h1 is for screen readers,
	   and a head with nothing else in it takes no room */
	.is-narrow > .side-pane > :global(.page > .page-head > h1) {
		position: absolute;
		width: 1px;
		height: 1px;
		overflow: hidden;
		clip-path: inset(50%);
		white-space: nowrap;
	}
	.is-narrow > .side-pane > :global(.page > .page-head:not(:has(> :not(h1)))) {
		display: contents;
	}
	@media (forced-colors: active) {
		.side-item[aria-current='page'] {
			outline: 2px solid Highlight;
			outline-offset: -2px;
		}
	}
	@media (hover: hover) {
		/* Hover darkens the ink only, so it never looks like the open one */
		.side-item:not([aria-current='page']):hover {
			background: var(--nav-hover-bg);
			color: var(--np-ink);
		}
	}
</style>
