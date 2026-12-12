<!--
  A row of a caller list: 56 px, a hairline under it, a start (icon or
  initials), the title and one line under it, something small at the end
  (a time, a presence). The whole row is one button; `selected` marks the
  one shown in the side column, `strong` a missed call or a new message.
-->
<script lang="ts">
	import type { Snippet } from 'svelte';

	interface Props {
		title: string;
		detail?: string;
		label?: string;
		selected?: boolean;
		strong?: boolean;
		expanded?: boolean;
		/** A row picked in a list where several can be picked (aria-pressed) */
		pressed?: boolean;
		start?: Snippet;
		sub?: Snippet;
		end?: Snippet;
		onclick: () => void;
	}

	let {
		title,
		detail = '',
		label,
		selected = false,
		strong = false,
		expanded,
		pressed,
		start,
		sub,
		end,
		onclick
	}: Props = $props();
</script>

<button
	type="button"
	class={['np-row', strong && 'strong']}
	aria-current={selected ? 'true' : undefined}
	aria-expanded={expanded}
	aria-pressed={pressed}
	aria-label={label}
	{onclick}
>
	<span class="start"
		>{#if start}{@render start()}{/if}</span
	>
	<span class="copy">
		<strong>{title}</strong>
		{#if sub}<span>{@render sub()}</span>{:else if detail}<span>{detail}</span>{/if}
	</span>
	<span class="end"
		>{#if end}{@render end()}{/if}</span
	>
</button>

<style>
	.np-row {
		display: grid;
		grid-template-columns: var(--np-avatar-row) minmax(0, 1fr) auto;
		align-items: center;
		gap: var(--np-space-3);
		width: 100%;
		min-height: var(--np-row);
		padding: var(--np-space-2) var(--np-space-2) var(--np-space-2) var(--np-space-1);
		border: 0;
		border-bottom: 1px solid var(--np-line);
		background: none;
		color: var(--np-ink);
		font: inherit;
		text-align: start;
		cursor: pointer;
	}
	.np-row[aria-current='true'] {
		background: var(--np-fill);
	}
	.start {
		display: grid;
		place-items: center;
		color: var(--np-ink-2);
	}
	.copy {
		display: grid;
		min-width: 0;
	}
	.copy > * {
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
		unicode-bidi: plaintext;
	}
	strong {
		font-size: var(--np-size-3);
		font-weight: 500;
		line-height: var(--np-line-3);
	}
	.strong strong {
		font-weight: 600;
	}
	.copy span {
		color: var(--np-ink-2);
	}
	.end {
		color: var(--np-ink-2);
		font-size: var(--np-size-1);
		white-space: nowrap;
	}
	.np-row:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: -2px;
	}
	@media (hover: hover) {
		.np-row:hover {
			background: var(--np-hover);
		}
	}
</style>
