<!--
  The words above a list that choose what it shows ("All, Missed" or
  "Team, Contacts"): toggle buttons, or links where each has an address.
  What else the list offers stands at the end.
-->
<script lang="ts" generics="T extends string">
	import type { Snippet } from 'svelte';

	interface Props {
		label: string;
		options: { value: T; label: string; count?: string; href?: string }[];
		value: T;
		onchange?: (value: T) => void;
		end?: Snippet;
	}

	let { label, options, value, onchange, end }: Props = $props();
	const links = $derived(options.every((o) => o.href));
</script>

{#snippet word(o: (typeof options)[number])}{o.label}{#if o.count}<span class="count">{o.count}</span
		>{/if}{/snippet}

<div class="np-list-tabs">
	{#if links}
		<nav class="words" aria-label={label}>
			{#each options as o (o.value)}
				<a class="word" href={o.href} aria-current={o.value === value ? 'page' : undefined}
					>{@render word(o)}</a
				>
			{/each}
		</nav>
	{:else}
		<div class="words" role="group" aria-label={label}>
			{#each options as o (o.value)}
				<button
					type="button"
					class="word"
					aria-pressed={o.value === value}
					onclick={() => onchange?.(o.value)}>{@render word(o)}</button
				>
			{/each}
		</div>
	{/if}
	{#if end}<div class="end">{@render end()}</div>{/if}
</div>

<style>
	.np-list-tabs {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: var(--np-space-2);
		min-height: 48px;
		margin-bottom: var(--np-space-1);
	}
	.words {
		display: flex;
		flex-wrap: wrap;
		min-width: 0;
	}
	.word {
		display: inline-flex;
		align-items: center;
		gap: 6px;
		min-height: var(--np-touch);
		padding: 0 var(--np-space-3);
		border: 0;
		border-radius: 10px;
		background: none;
		color: var(--np-ink-2);
		font: inherit;
		font-size: 15px;
		font-weight: 500;
		text-decoration: none;
		cursor: pointer;
	}
	.word[aria-pressed='true'],
	.word[aria-current='page'] {
		color: var(--np-ink);
		font-weight: 600;
	}
	.count {
		font-weight: 600;
		font-variant-numeric: var(--np-numbers);
	}
	.end {
		display: flex;
		flex: none;
		align-items: center;
	}
	.word:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: -2px;
	}
	@media (hover: hover) {
		.word:hover {
			color: var(--np-ink);
		}
	}
	:global(:root[data-caller-layout='operator']) .np-list-tabs {
		border-bottom: 1px solid var(--np-line);
	}
	:global(:root[data-caller-layout='operator']) .word {
		border-radius: 0;
	}
	:global(:root[data-caller-layout='operator']) .word[aria-pressed='true'],
	:global(:root[data-caller-layout='operator']) .word[aria-current='page'] {
		color: var(--np-focus);
		box-shadow: inset 0 -2px 0 0 var(--np-focus);
	}
</style>
