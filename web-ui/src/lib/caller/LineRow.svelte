<!--
  A quiet row under the call controls or in a detail: an icon, a label,
  and at the end a switch (`checked`, role switch) or a chevron (opens
  something). 48 px high, a hairline under it.
-->
<script lang="ts">
	import Glyph, { type GlyphName } from './Glyph.svelte';

	interface Props {
		label: string;
		/** Without one the row is a setting: the words at the start, as wide as the rows with a choice */
		glyph?: GlyphName;
		/** A switch: on or off */
		checked?: boolean;
		haspopup?: boolean;
		/** A few words before the chevron, in ink 2 */
		note?: string;
		/** A count before the chevron */
		count?: string;
		disabled?: boolean;
		href?: string;
		target?: '_blank' | undefined;
		onclick?: (e: MouseEvent) => void;
	}

	let {
		label,
		glyph,
		checked,
		haspopup = false,
		note = '',
		count = '',
		disabled = false,
		href,
		target,
		onclick
	}: Props = $props();
</script>

{#if href}
	<a class={['np-line-row', !glyph && 'setting']} {href} {target} rel={target && 'noopener'}
		>{#if glyph}<Glyph name={glyph} />{/if}<span class="label">{label}</span><Glyph name="next" /></a
	>
{:else}
	<button
		type="button"
		class={['np-line-row', !glyph && 'setting']}
		role={checked === undefined ? undefined : 'switch'}
		aria-checked={checked}
		aria-haspopup={haspopup ? 'dialog' : undefined}
		{disabled}
		{onclick}
	>
		{#if glyph}<Glyph name={glyph} />{/if}<span class="label">{label}</span>
		{#if checked === undefined}<span class="tail"
				>{#if note}<span>{note}</span>{/if}{#if count}<b>{count}</b>{/if}<Glyph name="next" /></span
			>{:else}<span class="switch" aria-hidden="true"></span>{/if}
	</button>
{/if}

<style>
	.np-line-row {
		display: grid;
		grid-template-columns: 24px minmax(0, 1fr) auto;
		align-items: center;
		gap: var(--np-space-3);
		width: 100%;
		min-height: 48px;
		padding: 0 var(--np-space-1);
		border: 0;
		border-bottom: 1px solid var(--np-line);
		background: none;
		color: var(--np-ink);
		font: inherit;
		text-align: start;
		text-decoration: none;
		cursor: pointer;
	}
	.np-line-row > :global(.np-glyph) {
		color: var(--np-ink-2);
	}
	.tail {
		display: inline-flex;
		align-items: center;
		gap: var(--np-space-2);
		color: var(--np-ink-2);
	}
	b {
		color: var(--np-ink);
		font-weight: 600;
		font-variant-numeric: var(--np-numbers);
	}
	.setting {
		grid-template-columns: minmax(0, 1fr) auto;
		min-height: 60px;
		padding: 0;
		font-size: 15px;
	}
	.np-line-row:disabled {
		opacity: 0.38;
		cursor: default;
	}
	.np-line-row:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: -2px;
	}
	.switch {
		display: flex;
		flex: none;
		width: 40px;
		height: 24px;
		padding: 2px;
		border: 1px solid var(--np-line-strong);
		border-radius: var(--np-radius-round);
		transition: background-color var(--np-motion-fill);
	}
	.switch::before {
		width: 18px;
		height: 18px;
		border-radius: 50%;
		background: var(--np-ink-2);
		content: '';
		transition:
			transform var(--np-motion-fill) var(--np-ease-out),
			background-color var(--np-motion-fill);
	}
	[aria-checked='true'] > .switch {
		border-color: var(--np-ink);
		background: var(--np-ink);
	}
	[aria-checked='true'] > .switch::before {
		background: var(--np-inverse);
		transform: translateX(16px);
	}
	:global([dir='rtl']) [aria-checked='true'] > .switch::before {
		transform: translateX(-16px);
	}
	@media (hover: hover) {
		.np-line-row:not(:disabled):hover {
			background: var(--np-hover);
		}
	}
</style>
