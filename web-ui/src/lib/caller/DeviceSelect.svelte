<!--
  A setting row with a select: the label at the start, the select at the
  end (speaker, microphone, ring tone). The first choice of a device list
  is the system's default.
-->
<script lang="ts">
	import type { Snippet } from 'svelte';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Glyph from './Glyph.svelte';

	interface Props {
		label: string;
		value: string;
		/** A device list: the system's default comes first */
		devices?: readonly { id: string; label: string }[];
		/** The key for a device without a name ("Speaker {n}") */
		unnamed?: string;
		/** Plain choices instead of devices */
		options?: readonly { value: string; label: string }[];
		onchange: (value: string) => void;
		/** Stands before the choice: a button that tries it */
		children?: Snippet;
	}

	let { label, value, devices, unnamed = '', options, onchange, children }: Props = $props();
	const uid = `np-select-${Math.random().toString(36).slice(2, 8)}`;

	const choices = $derived(
		options ?? [
			{ value: '', label: t('webcaller.settings.default_device') },
			...(devices ?? []).map((d, i) => ({
				value: d.id,
				label: d.label || t(unnamed, { n: formatNumber(i + 1) })
			}))
		]
	);
</script>

<div class="np-setting">
	<label for={uid}>{label}</label>
	{@render children?.()}
	<span class="select">
		<select id={uid} {value} onchange={(e) => onchange((e.currentTarget as HTMLSelectElement).value)}>
			{#each choices as c (c.value)}<option value={c.value}>{c.label}</option>{/each}
		</select>
		<Glyph name="down" size={18} />
	</span>
</div>

<style>
	.np-setting {
		display: flex;
		align-items: center;
		position: relative;
		gap: var(--np-space-1);
		min-height: 60px;
		border-bottom: 1px solid var(--np-line);
		font-size: 15px;
	}
	label {
		flex: 1;
		min-width: 0;
	}
	.select {
		position: relative;
		display: inline-flex;
		align-items: center;
		min-width: 0;
	}
	/* The value reads as text at the end of its row; the whole of it opens the choice */
	select {
		max-width: min(380px, 52vw);
		min-height: var(--np-touch);
		padding: 0 26px 0 var(--np-space-3);
		overflow: hidden;
		border: 0;
		border-radius: 10px;
		background: var(--np-bg);
		color: var(--np-ink-2);
		font: inherit;
		text-align: end;
		text-align-last: end;
		text-overflow: ellipsis;
		appearance: none;
		cursor: pointer;
	}
	:global([dir='rtl']) select {
		padding: 0 var(--np-space-3) 0 26px;
	}
	select:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: -2px;
	}
	.select > :global(.np-glyph) {
		position: absolute;
		/* The drawing of the arrow ends where the switches and the meter do */
		inset-inline-end: -4px;
		color: var(--np-ink-2);
		pointer-events: none;
	}
	@media (hover: hover) {
		select:hover {
			background: var(--np-hover);
			color: var(--np-ink);
		}
	}
</style>
