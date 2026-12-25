<!--
  Where a fax stands, under its heading: a live fax (waiting, dialling,
  the page going and its speed, a retry with its time) with a thin meter
  that moves with its pages and about how long it still takes, a failed or
  cancelled one with its reason. Nothing for a fax that went or arrived
  without trouble. Screen readers hear a new stage and a new page, not the
  time running down.
-->
<script lang="ts">
	import type { Fax } from '#lib/api/fax.ts';
	import { faxNow, useFaxClock } from './clock.svelte.ts';
	import FaxMeter from './FaxMeter.svelte';
	import { isFailed, isLive, startShare, stateText, timeLeft } from './faxes.ts';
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
	const meter = $derived(startShare(f, p));
	useFaxClock(() => !!p?.pace?.leftMs);
	const left = $derived(timeLeft(p, faxNow()));
</script>

{#if shown}
	<div class="np-fax-state">
		<p>
			<span role="status">{line}</span>{#if left}<span class="left">{left}</span>{/if}
		</p>
		{#if meter !== null}<FaxMeter pace={p?.pace ?? null} pages={p?.pages ?? 0} share={meter} />{/if}
	</div>
{/if}

<style>
	.np-fax-state {
		display: grid;
		gap: var(--np-space-2);
	}
	.np-fax-state p {
		display: flex;
		flex-wrap: wrap;
		justify-content: space-between;
		gap: 0 var(--np-space-4);
		margin: 0;
		font-weight: 500;
	}
	.left {
		color: var(--np-ink-2);
		font-weight: 400;
	}
</style>
