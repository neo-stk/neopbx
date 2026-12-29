<!-- A button that is only an icon, 44 px: its label is its name and its tooltip. -->
<script lang="ts">
	import Glyph, { type GlyphName } from './Glyph.svelte';

	interface Props {
		label: string;
		glyph: GlyphName;
		pressed?: boolean;
		expanded?: boolean;
		haspopup?: 'dialog' | 'menu';
		disabled?: boolean;
		element?: HTMLButtonElement | null;
		onclick: (e: MouseEvent & { currentTarget: HTMLButtonElement }) => void;
	}

	let {
		label,
		glyph,
		pressed,
		expanded,
		haspopup,
		disabled = false,
		element = $bindable(null),
		onclick
	}: Props = $props();
</script>

<button
	bind:this={element}
	type="button"
	class="np-icon-btn"
	aria-label={label}
	title={label}
	aria-pressed={pressed}
	aria-expanded={expanded}
	aria-haspopup={haspopup}
	{disabled}
	{onclick}><Glyph name={glyph} size={22} /></button
>

<style>
	.np-icon-btn {
		display: inline-grid;
		flex: none;
		place-items: center;
		width: var(--np-touch);
		height: var(--np-touch);
		padding: 0;
		border: 0;
		border-radius: var(--np-radius-m);
		background: none;
		color: var(--np-ink-2);
		cursor: pointer;
	}
	/* On by its icon (the filled star), not by a box around it */
	.np-icon-btn[aria-pressed='true'] {
		color: var(--np-ink);
	}
	.np-icon-btn[aria-expanded='true'] {
		background: var(--np-hover);
		color: var(--np-ink);
	}
	.np-icon-btn:disabled {
		opacity: 0.4;
		cursor: default;
	}
	.np-icon-btn:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: -2px;
	}
	@media (hover: hover) {
		.np-icon-btn:not(:disabled):hover {
			background: var(--np-hover);
			color: var(--np-ink);
		}
	}
</style>
