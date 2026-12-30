<!--
  The dial pad's Call button: lime, 56 px high and as wide as the key grid,
  the one strong colour of the view. It scales to 0.97 while pressed.
  `label` is the accessible name ("Call Lea Brandt"), the word on it is
  always `text`.
-->
<script lang="ts">
	import Glyph from './Glyph.svelte';

	interface Props {
		text: string;
		label: string;
		disabled?: boolean;
		dense?: boolean;
		/** Beside the field: as wide as its word */
		inline?: boolean;
		onclick: () => void;
	}

	let { text, label, disabled = false, dense = false, inline = false, onclick }: Props = $props();
</script>

<button
	type="button"
	class={['np-call-button', dense && 'dense', inline && 'inline']}
	aria-label={label}
	aria-keyshortcuts="Enter"
	{disabled}
	{onclick}
>
	<Glyph name="call" /><span>{text}</span>
</button>

<style>
	.np-call-button {
		display: inline-flex;
		flex: none;
		align-self: center;
		align-items: center;
		justify-content: center;
		gap: var(--np-space-2);
		width: min(100%, calc(var(--np-key) * 3 + 64px));
		height: var(--np-call-button);
		margin-top: var(--np-space-3);
		border: 0;
		border-radius: var(--np-radius-round);
		background: var(--np-lime);
		color: var(--np-on-lime);
		font: inherit;
		font-size: var(--np-size-3);
		font-weight: 600;
		line-height: var(--np-line-3);
		cursor: pointer;
		transition:
			background-color var(--np-motion-press),
			transform var(--np-motion-press) var(--np-ease-out);
	}
	.np-call-button.dense {
		width: min(100%, calc(var(--np-key) * 3 + 36px));
	}
	.np-call-button.inline {
		width: auto;
		height: 48px;
		margin-top: 0;
		padding: 0 var(--np-space-5);
	}
	.np-call-button:active:not(:disabled) {
		background: var(--np-lime-pressed);
		transform: scale(var(--np-press-scale));
	}
	.np-call-button:disabled {
		background: var(--np-fill);
		color: var(--np-ink-3);
		cursor: default;
	}
	.np-call-button:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: 2px;
	}
	@media (hover: hover) {
		.np-call-button:not(:disabled):hover {
			background: var(--np-lime-hover);
		}
	}
	:global(:root[data-caller-layout='operator']) .np-call-button.inline {
		height: 38px;
		padding: 0 16px;
		border-radius: 5px;
		background: var(--rail-current-bg, var(--np-pressed));
		color: var(--rail-current-ink, var(--np-ink));
	}
	:global(:root[data-caller-layout='operator']) .np-call-button.inline:disabled {
		background: var(--search-bg, var(--np-fill));
		color: var(--search-ink, var(--np-ink-2));
	}
	:global(:root[data-caller-layout='operator']) .np-call-button.inline:focus-visible {
		outline-color: var(--theme-topbar-text, var(--np-ink));
	}
	@media (hover: hover) {
		:global(:root[data-caller-layout='operator']) .np-call-button.inline:not(:disabled):hover {
			background: color-mix(
				in srgb,
				var(--rail-current-bg, var(--np-pressed)) 90%,
				var(--rail-current-ink, var(--np-ink))
			);
		}
	}
</style>
