<!--
  A row of a caller list: a start (icon or initials), the title and one
  line under it, something small at the end (a time, an extension). The
  whole row is one button; `selected` marks the one that is open beside the
  list, `strong` a new message, `missed` a missed call. `action` is a
  second button at the end, Call or Transfer: it takes the place of `end`
  while the row is pointed at or has the focus, and stays beside it as an
  icon where there is no pointer.
-->
<script lang="ts">
	import type { Snippet } from 'svelte';
	import Glyph, { type GlyphName } from './Glyph.svelte';

	interface Props {
		title: string;
		detail?: string;
		label?: string;
		selected?: boolean;
		strong?: boolean;
		missed?: boolean;
		action?: {
			word: string;
			label: string;
			glyph: GlyphName;
			disabled?: boolean;
			onclick: () => void;
		} | null;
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
		missed = false,
		action = null,
		expanded,
		pressed,
		start,
		sub,
		end,
		onclick
	}: Props = $props();
</script>

<div class={['np-row-place', action && 'acts']}>
	<button
		type="button"
		class={['np-row', strong && 'strong', missed && 'missed']}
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
	{#if action}
		<button
			type="button"
			class="act"
			aria-label={action.label}
			disabled={action.disabled}
			onclick={action.onclick}><Glyph name={action.glyph} size={20} /><span>{action.word}</span></button
		>
	{/if}
</div>

<style>
	.np-row-place {
		position: relative;
	}
	.np-row {
		display: grid;
		grid-template-columns: var(--np-avatar-row) minmax(0, 1fr) auto;
		align-items: center;
		gap: 14px;
		width: 100%;
		min-height: 62px;
		padding: var(--np-space-2) var(--np-space-3);
		border: 0;
		border-radius: 10px;
		background: none;
		color: var(--np-ink);
		font: inherit;
		text-align: start;
		cursor: pointer;
	}
	.np-row[aria-current='true'] {
		background: var(--np-hover);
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
		text-align: var(--np-start);
		unicode-bidi: plaintext;
	}
	strong {
		font-size: 15px;
		font-weight: 500;
		line-height: 21px;
	}
	.strong strong {
		font-weight: 600;
	}
	.missed strong,
	.missed .start {
		color: var(--np-red-ink);
	}
	.copy span {
		color: var(--np-ink-2);
	}
	.end {
		color: var(--np-ink-2);
		font-variant-numeric: var(--np-numbers);
		white-space: nowrap;
	}
	.act {
		position: absolute;
		inset-block: 9px;
		inset-inline-end: var(--np-space-1);
		display: inline-flex;
		align-items: center;
		justify-content: center;
		gap: var(--np-space-2);
		min-width: var(--np-touch);
		padding: 0 14px;
		border: 0;
		border-radius: var(--np-radius-round);
		background: color-mix(in srgb, var(--np-ink) 8%, var(--np-bg));
		color: var(--np-ink);
		font: inherit;
		font-weight: 600;
		cursor: pointer;
	}
	.act:disabled {
		color: var(--np-ink-3);
		cursor: default;
	}
	.np-row:focus-visible,
	.act:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: -2px;
	}
	@media (hover: hover) {
		/* Kept in the tab order: a hidden button could not take the focus that shows it */
		.act {
			opacity: 0;
			pointer-events: none;
		}
		.np-row-place:hover .act,
		.np-row-place:focus-within .act {
			opacity: 1;
			pointer-events: auto;
		}
		.acts:hover .end,
		.acts:focus-within .end {
			visibility: hidden;
		}
		.np-row:hover,
		.np-row-place:hover .np-row {
			background: var(--np-hover);
		}
		.act:not(:disabled):hover {
			background: color-mix(in srgb, var(--np-ink) 14%, var(--np-bg));
		}
	}
	@media (hover: none) {
		.acts .np-row {
			padding-inline-end: 56px;
		}
		.act {
			padding: 0;
			background: none;
		}
		.act > span {
			display: none;
		}
	}
</style>
