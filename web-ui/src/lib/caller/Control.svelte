<!--
  A control of the call screen: a 64 px filled round key with its word
  under it, or only the key (`bare`) for an icon everyone reads.
  A toggle (mute, hold, record) passes `pressed`; its on-state fills the
  key with ink and reverses the icon (120 ms). `recording` replaces the
  label with a red dot and the recording's own timer. `tip` adds the
  desktop's tooltip with the control's key.
-->
<script lang="ts">
	import Glyph, { type GlyphName } from './Glyph.svelte';
	import KeyTip from './KeyTip.svelte';

	interface Props {
		label: string;
		glyph: GlyphName;
		pressed?: boolean;
		disabled?: boolean;
		/** The recording's timer, shown with a red dot instead of the label */
		recording?: string;
		tip?: { id: string; key: string } | null;
		haspopup?: boolean;
		/** Only the icon: for icons everyone reads (mute, hold, keypad); the label stays its name and tooltip */
		bare?: boolean;
		onclick: (e: MouseEvent) => void;
	}

	let {
		label,
		glyph,
		pressed,
		disabled = false,
		recording = '',
		tip = null,
		haspopup = false,
		bare = false,
		onclick
	}: Props = $props();
</script>

<button
	type="button"
	class={['np-control', tip && 'np-has-tip']}
	aria-pressed={pressed === undefined ? undefined : pressed}
	aria-haspopup={haspopup ? 'dialog' : undefined}
	aria-describedby={tip?.id}
	aria-keyshortcuts={tip?.key}
	aria-label={label}
	{disabled}
	{onclick}
>
	<span class="face"><Glyph name={glyph} /></span>
	{#if recording}
		<span class="label rec" data-theme-protected
			><span class="dot" aria-hidden="true"></span><span role="timer">{recording}</span></span
		>
	{:else if !bare}
		<span class="label">{label}</span>
	{/if}
	{#if tip}<KeyTip id={tip.id} {label} keys={[tip.key]} below />{/if}
</button>

<style>
	.np-control {
		position: relative;
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: var(--np-space-2);
		min-width: var(--np-control);
		padding: 0;
		border: 0;
		background: none;
		color: var(--np-ink);
		font: inherit;
		cursor: pointer;
		-webkit-tap-highlight-color: transparent;
	}
	.np-control:focus-visible {
		outline: none;
	}
	.np-control:focus-visible .face {
		outline: 2px solid var(--np-focus);
		outline-offset: 2px;
	}
	.face {
		display: grid;
		place-items: center;
		width: var(--np-control);
		height: var(--np-control);
		/* A filled disc, no frame ("Flat"): the shape a finger aims at */
		border: 0;
		border-radius: 50%;
		background: var(--np-face);
		color: var(--np-ink);
		transition:
			background-color var(--np-motion-fill) var(--np-ease-out),
			color var(--np-motion-fill),
			border-color var(--np-motion-fill),
			transform var(--np-motion-press) var(--np-ease-out);
	}
	.np-control:active:not(:disabled) .face {
		transform: scale(0.95);
	}
	.np-control[aria-pressed='true'] .face {
		background: var(--np-ink);
		color: var(--np-inverse);
	}
	.label {
		color: var(--np-ink-2);
		font-size: var(--np-size-1);
		line-height: var(--np-line-1);
		/* Long labels (German) wrap under the circle instead of running into the next one */
		max-width: 100%;
		text-align: center;
		hyphens: auto;
	}
	.np-control[aria-pressed='true'] .label,
	.label.rec {
		color: var(--np-ink);
		font-weight: 500;
	}
	.label.rec {
		display: inline-flex;
		align-items: center;
		gap: 6px;
		font-variant-numeric: var(--np-numbers);
	}
	.dot {
		width: 8px;
		height: 8px;
		border-radius: 50%;
		background: var(--np-red);
	}
	.np-control:disabled {
		opacity: 0.38;
		cursor: default;
	}
	@media (hover: hover) {
		.np-control:not(:disabled):not([aria-pressed='true']):hover .face {
			background: var(--np-face-hover);
		}
	}
</style>
