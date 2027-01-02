<!--
  A round-ended button in lime (picks up a call) or red (ends or declines
  one), or plain for every other action: the rows of calls under the field.
  44 px high.
-->
<script lang="ts">
	import Glyph, { type GlyphName } from './Glyph.svelte';

	interface Props {
		label: string;
		/** lime picks up a call, red ends or declines one, plain is every other action */
		tone: 'lime' | 'red' | 'plain';
		glyph: GlyphName;
		disabled?: boolean;
		/** For an action that stays on: whether it is */
		pressed?: boolean;
		onclick: () => void;
	}

	let { label, tone, glyph, disabled = false, pressed, onclick }: Props = $props();
</script>

<button type="button" class={['np-pill', tone]} aria-pressed={pressed} {disabled} {onclick}>
	<Glyph name={glyph} /><span>{label}</span>
</button>

<style>
	.np-pill {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		gap: var(--np-space-2);
		min-height: var(--np-touch);
		padding: 0 var(--np-space-4);
		border: 0;
		border-radius: var(--np-radius-round);
		font: inherit;
		font-weight: 600;
		white-space: nowrap;
		cursor: pointer;
		transition:
			transform var(--np-motion-press) var(--np-ease-out),
			background-color var(--np-motion-press);
	}
	.np-pill:disabled {
		color: var(--np-ink-3);
		cursor: default;
	}
	.np-pill:active:not(:disabled) {
		transform: scale(var(--np-press-scale));
	}
	.lime {
		background: var(--np-lime);
		color: var(--np-on-lime);
	}
	.red {
		background: var(--np-red);
		color: var(--np-on-red);
	}
	.plain {
		background: var(--np-face);
		color: var(--np-ink);
	}
	.plain[aria-pressed='true'] {
		background: var(--np-ink);
		color: var(--np-inverse);
	}
	.red:active {
		background: var(--np-red-pressed);
	}
	.np-pill:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: 2px;
	}
	@media (hover: hover) {
		.lime:hover {
			background: var(--np-lime-hover);
		}
		.plain:hover:not(:disabled, [aria-pressed='true']) {
			background: var(--np-face-hover);
		}
		.red:hover {
			background: var(--np-red-hover);
		}
	}
</style>
