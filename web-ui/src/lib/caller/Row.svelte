<!--
  A row of a caller list: a start (icon or initials), the title and one
  line under it, something small at the end (a time, an extension). The
  whole row is one button; `selected` marks the one that is open beside the
  list, `strong` a new message, `missed` a missed call. `action` is a
  second button at the end, Call or Pick up: it takes the place of `end`
  while the row is pointed at or has the keyboard's focus, stands beside
  it on the row that is open, and stays there as an icon where there is no
  pointer. `transfer` is there instead while a call runs. It stands beside
  the place of Call, which stays empty: when the caller hangs up a moment
  before the click, nobody is called by it.
-->
<script lang="ts">
	import type { ComponentProps, Snippet } from 'svelte';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Glyph, { type GlyphName } from './Glyph.svelte';
	import TransferButton from './TransferButton.svelte';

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
		transfer?: Omit<ComponentProps<typeof TransferButton>, 'row'> | null;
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
		transfer = null,
		expanded,
		pressed,
		start,
		sub,
		end,
		onclick
	}: Props = $props();
</script>

<div class={['np-row-place', selected && 'picked', transfer ? 'hands' : action && 'acts']}>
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
	{#if transfer}
		<div class="hand">
			<TransferButton {...transfer} row />
			<span class="act ghost" aria-hidden="true"
				><Glyph name="call" size={20} /><span>{t('caller.dial.call')}</span></span
			>
		</div>
	{:else if action}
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
		display: flex;
		align-items: center;
		border-radius: 10px;
	}
	.picked {
		background: var(--np-hover);
	}
	.np-row {
		display: grid;
		flex: 1;
		grid-template-columns: var(--np-avatar-row) minmax(0, 1fr) auto;
		align-items: center;
		gap: 14px;
		min-width: 0;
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
		display: inline-flex;
		flex: none;
		align-items: center;
		justify-content: center;
		gap: var(--np-space-2);
		min-width: var(--np-touch);
		min-height: var(--np-touch);
		margin-inline-end: var(--np-space-1);
		padding: 0 14px;
		border: 0;
		border-radius: var(--np-radius-round);
		background: var(--np-face-hover);
		color: var(--np-ink);
		font: inherit;
		font-weight: 600;
		white-space: nowrap;
		cursor: pointer;
	}
	.act:disabled {
		color: var(--np-ink-3);
		cursor: default;
	}
	.hand {
		position: absolute;
		inset-block: 0;
		inset-inline-end: 0;
		display: flex;
		align-items: center;
		gap: var(--np-space-2);
		pointer-events: none;
	}
	.hand > :global(:not(.ghost)) {
		pointer-events: auto;
	}
	/* Keeps the place of Call free, in every language's width */
	.ghost {
		visibility: hidden;
	}
	.np-row:focus-visible,
	.act:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: -2px;
	}
	@media (hover: hover) {
		/* Kept in the tab order: a hidden button could not take the focus that shows it */
		.acts:not(.picked) .act {
			position: absolute;
			inset-inline-end: 0;
			opacity: 0;
			pointer-events: none;
		}
		.acts:not(.picked):is(:hover, :has(:focus-visible)) .act {
			opacity: 1;
			pointer-events: auto;
		}
		.acts:not(.picked):is(:hover, :has(:focus-visible)) .end {
			visibility: hidden;
		}
		.hands:not(.picked, :hover, :has(:focus-visible, [aria-expanded='true'])) .hand {
			opacity: 0;
		}
		.hands:is(.picked, :hover, :has(:focus-visible, [aria-expanded='true'])) .copy {
			padding-inline-end: 116px;
		}
		.np-row-place:hover {
			background: var(--np-hover);
		}
		.act:not(:disabled):hover {
			background: color-mix(in srgb, var(--np-ink) 22%, var(--np-bg));
		}
	}
	/* The wide list has room for the word (TransferButton) */
	@media (min-width: 1500px) {
		.hands:is(.picked, :hover, :has(:focus-visible, [aria-expanded='true'])) .copy {
			padding-inline-end: 210px;
		}
	}
	/* Without a pointer the button is always there, as its icon */
	@media (hover: none) {
		.act {
			padding: 0;
			background: none;
		}
		.act > span {
			display: none;
		}
		.hands .copy {
			padding-inline-end: 60px;
		}
		.hands .end {
			min-width: var(--np-touch);
			text-align: end;
		}
	}
	:global(:root[data-caller-layout='operator']) .np-row-place {
		border-radius: 5px;
		border-bottom: 1px solid var(--np-line);
	}
	:global(:root[data-caller-layout='operator']) .np-row {
		min-height: 54px;
		border-radius: 5px;
	}
	:global(:root[data-caller-layout='operator']) .picked {
		background: var(--np-tint);
	}
	:global(:root[data-caller-layout='operator']) .act {
		border-radius: 5px;
	}
</style>
