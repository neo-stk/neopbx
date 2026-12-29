<!--
  The caller's plain button: a word in ink by default, without a frame
  ("Flat"), `primary` filled with ink (the one primary action of a sheet or
  a page), `lime` for a call action where it is the only lime of the view,
  `text` a quieter word in ink 2, `plain` a filled shape without a frame for
  the actions of a call that are not the one lime action. `wide`
  takes the full width. With `href` it is a link that looks the same.
-->
<script lang="ts">
	import type { Snippet } from 'svelte';
	import Glyph, { type GlyphName } from './Glyph.svelte';

	interface Props {
		variant?: 'default' | 'primary' | 'lime' | 'text' | 'plain';
		glyph?: GlyphName;
		wide?: boolean;
		disabled?: boolean;
		href?: string;
		type?: 'button' | 'submit';
		form?: string;
		label?: string;
		haspopup?: boolean;
		element?: HTMLElement | null;
		onclick?: (e: MouseEvent) => void;
		children: Snippet;
	}

	let {
		variant = 'default',
		glyph,
		wide = false,
		disabled = false,
		href,
		type = 'button',
		form,
		label,
		haspopup = false,
		element = $bindable(null),
		onclick,
		children
	}: Props = $props();
</script>

{#if href && !disabled}
	<a bind:this={element} class={['np-btn', variant, wide && 'wide']} {href} aria-label={label} {onclick}
		>{#if glyph}<Glyph name={glyph} size={20} />{/if}<span>{@render children()}</span></a
	>
{:else}
	<button
		bind:this={element}
		{type}
		{form}
		class={['np-btn', variant, wide && 'wide']}
		aria-label={label}
		aria-haspopup={haspopup ? 'dialog' : undefined}
		{disabled}
		{onclick}
		>{#if glyph}<Glyph name={glyph} size={20} />{/if}<span>{@render children()}</span></button
	>
{/if}

<style>
	.np-btn {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		gap: var(--np-space-2);
		min-height: var(--np-touch);
		padding: 0 var(--np-space-4);
		border: 1px solid transparent;
		border-radius: var(--np-radius-m);
		background: none;
		color: var(--np-ink);
		font: inherit;
		font-weight: 500;
		text-decoration: none;
		white-space: nowrap;
		cursor: pointer;
		transition:
			background-color var(--np-motion-press),
			transform var(--np-motion-press) var(--np-ease-out);
	}
	.np-btn:active:not(:disabled) {
		transform: scale(var(--np-press-scale));
	}
	.primary {
		border-color: var(--np-ink);
		background: var(--np-ink);
		color: var(--np-inverse);
	}
	.lime {
		border-color: var(--np-lime);
		background: var(--np-lime);
		color: var(--np-on-lime);
		font-weight: 600;
	}
	/* An action of a call (call back, send now, move back): a filled shape a finger hits, no frame */
	.plain {
		border-radius: var(--np-radius-round);
		background: color-mix(in srgb, var(--np-ink) 8%, var(--np-bg));
		color: var(--np-ink);
	}
	.text {
		padding: 0 var(--np-space-3);
		border-color: transparent;
		color: var(--np-ink-2);
	}
	.wide {
		width: 100%;
	}
	.np-btn:disabled {
		border-color: transparent;
		background: none;
		color: var(--np-ink-3);
		cursor: default;
	}
	.lime:disabled,
	.plain:disabled {
		background: var(--np-fill);
	}
	.np-btn:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: 2px;
	}
	@media (hover: hover) {
		.default:not(:disabled):hover,
		.text:not(:disabled):hover {
			background: var(--np-hover);
		}
		.plain:not(:disabled):hover {
			background: color-mix(in srgb, var(--np-ink) 14%, var(--np-bg));
		}
		.lime:not(:disabled):hover {
			background: var(--np-lime-hover);
		}
	}
</style>
