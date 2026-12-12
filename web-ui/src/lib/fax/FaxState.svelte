<!--
  Where a fax stands, under its heading: a live fax (waiting, dialling,
  the page going and its speed, a retry with its time) with a thin meter
  of its pages, a failed or cancelled one with its reason. Nothing for a
  fax that went or arrived without trouble.
-->
<script lang="ts">
	import type { Fax } from '#lib/api/fax.ts';
	import { isFailed, isLive, share, stateText } from './faxes.ts';
	import type { FaxStore } from './store.svelte.ts';

	interface Props {
		fax: Fax;
		/** The list the fax is in: its live progress */
		store: FaxStore;
	}

	let { fax: f, store }: Props = $props();

	const p = $derived(store.progressFor(f));
	const line = $derived(stateText(f, p));
	const shown = $derived(!!line && (isLive(f, p) || isFailed(f, p) || f.status === 'cancelled' || !!f.error));
	const meter = $derived(share(f, p));
</script>

{#if shown}
	<div class="np-fax-state" role="status">
		<p>{line}</p>
		{#if meter !== null}<span class="meter" aria-hidden="true"
				><span style:inline-size={`${Math.round(meter * 100)}%`}></span></span
			>{/if}
	</div>
{/if}

<style>
	.np-fax-state {
		display: grid;
		gap: var(--np-space-2);
	}
	.np-fax-state p {
		margin: 0;
		font-weight: 500;
	}
	.meter {
		display: block;
		block-size: 2px;
		background: var(--np-line);
	}
	.meter > span {
		display: block;
		block-size: 100%;
		background: var(--np-ink);
		transition: inline-size 400ms var(--np-ease-out);
	}
</style>
