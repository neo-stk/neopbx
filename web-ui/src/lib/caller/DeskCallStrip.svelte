<!--
  "In a call on your desk phone, take it here": one of your other devices
  has a call, and this one can take it over. A plain row with the
  device, the other party and one lime action. The several devices part
  fills it (docs/caller-design.md). A parked call the person may take
  back is the same row with its own title, glyph and action.
-->
<script lang="ts">
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Glyph from './Glyph.svelte';

	import type { GlyphName } from './Glyph.svelte';

	interface Props {
		device: string;
		/** The first line; "In a call on {device}" by default */
		title?: string;
		/** The action's word; "Take it here" by default */
		action?: string;
		glyph?: GlyphName;
		name: string;
		/** The call is being taken right now */
		busy?: boolean;
		/** This device cannot take the call yet (for example, not registered) */
		disabled?: boolean;
		/** Short status while taking, or why taking failed */
		status?: string;
		/** True when `status` reports an error */
		error?: boolean;
		ontake: () => void;
	}

	let {
		device,
		title,
		action,
		glyph = 'deskphone',
		name,
		busy = false,
		disabled = false,
		status = '',
		error = false,
		ontake
	}: Props = $props();
	const heading = $derived(title ?? t('caller.move.on_device', { device }));
</script>

<div class="np-desk-call" role="group" aria-label={heading}>
	<Glyph name={glyph} />
	<span class="copy">
		<strong>{heading}</strong>
		<span>{name}</span>
		{#if status}<span class={['status', error && 'err']} role="status">{status}</span>{/if}
	</span>
	<button type="button" class="take" disabled={busy || disabled} onclick={ontake}
		><Glyph name="call" size={20} /><span>{action ?? t('caller.move.take_here')}</span></button
	>
</div>

<style>
	.np-desk-call {
		display: grid;
		grid-template-columns: 24px minmax(0, 1fr) auto;
		align-items: center;
		gap: var(--np-space-3);
		min-height: 56px;
		padding: var(--np-space-2) var(--np-space-3) var(--np-space-2) var(--np-space-5);
		border-bottom: 1px solid var(--np-line);
		color: var(--np-ink);
	}
	.np-desk-call > :global(.np-glyph) {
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
		font-weight: 500;
	}
	.copy span {
		color: var(--np-ink-2);
	}
	.copy .err {
		color: var(--np-red);
	}
	.take {
		display: inline-flex;
		align-items: center;
		gap: var(--np-space-2);
		min-height: var(--np-touch);
		padding: 0 var(--np-space-4);
		border: 0;
		border-radius: var(--np-radius-round);
		background: var(--np-lime);
		color: var(--np-on-lime);
		font: inherit;
		font-weight: 600;
		cursor: pointer;
	}
	.take:disabled {
		background: var(--np-fill);
		color: var(--np-ink-3);
		cursor: default;
	}
	.take:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: 2px;
	}
</style>
