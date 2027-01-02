<!--
  A row under the field for a call beside the running one: a call that
  rings, one on hold, a parked one, one on another device of the person.
  Who and what at the start, its actions at the end.
-->
<script lang="ts">
	import type { Snippet } from 'svelte';
	import Avatar from './Avatar.svelte';
	import Glyph, { type GlyphName } from './Glyph.svelte';

	interface Props {
		/** The group's name for a screen reader */
		label: string;
		title: string;
		detail?: string;
		/** The other side's number, for a colleague's picture */
		number?: string;
		/** A glyph instead of the person */
		glyph?: GlyphName;
		/** How an action goes, or why it failed */
		status?: string;
		error?: boolean;
		/** The actions stand beside the name, not at the end, below the running call's Hang up */
		apart?: boolean;
		/** Opens the call large */
		onopen?: () => void;
		children: Snippet;
	}

	let {
		label,
		title,
		detail = '',
		number,
		glyph,
		status = '',
		error = false,
		apart = false,
		onopen,
		children
	}: Props = $props();
</script>

{#snippet who()}
	{#if glyph}<span class="mark"><Glyph name={glyph} /></span>{:else}<Avatar name={title} {number} />{/if}
	<span class="copy">
		<strong>{title}</strong>
		{#if detail}<span>{detail}</span>{/if}
		{#if status}<span class={['status', error && 'err']} role="status">{status}</span>{/if}
	</span>
{/snippet}

<div class={['np-call-row', apart && 'apart']} role="group" aria-label={label}>
	{#if onopen}
		<button type="button" class="who" onclick={onopen}>{@render who()}</button>
	{:else}
		<div class="who">{@render who()}</div>
	{/if}
	<div class="actions">{@render children()}</div>
</div>

<style>
	.np-call-row {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--np-space-2) var(--np-space-4);
		min-height: 72px;
		padding: var(--np-space-2) 28px;
		border-bottom: 1px solid var(--np-line);
		background: var(--np-raised);
	}
	.who {
		display: flex;
		flex: 1 1 200px;
		align-items: center;
		gap: var(--np-space-3);
		min-width: 0;
		min-height: var(--np-touch);
		padding: 0;
		border: 0;
		background: none;
		color: var(--np-ink);
		font: inherit;
		text-align: start;
	}
	.apart .who {
		flex: 0 1 auto;
	}
	button.who {
		border-radius: var(--np-radius-m);
		cursor: pointer;
	}
	button.who:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: 2px;
	}
	.mark {
		display: grid;
		flex: none;
		place-items: center;
		width: var(--np-avatar-row);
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
	}
	strong {
		font-family: var(--np-font-display);
		font-size: 17px;
		font-weight: 600;
		line-height: var(--np-line-3);
		text-align: var(--np-start);
		unicode-bidi: plaintext;
	}
	.copy > span {
		color: var(--np-ink-2);
		font-variant-numeric: var(--np-numbers);
	}
	.copy > .err {
		color: var(--np-red-ink);
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--np-space-2);
	}
	@media (max-width: 1099px) {
		.np-call-row {
			padding-inline: var(--np-space-4);
		}
	}
	@media (max-width: 719px) {
		.actions {
			flex: 1 1 100%;
		}
		.actions > :global(*) {
			flex: 1 1 0;
			min-width: max-content;
		}
	}
</style>
