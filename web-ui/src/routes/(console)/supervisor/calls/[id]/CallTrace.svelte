<!--
  Why a call went where it went (GET /api/calls/{id}/trace): the rules, the
  office hours, the trunks tried and the destinations, oldest first. Nothing
  for a call from before the server kept it, and without the right to it.
-->
<script lang="ts">
	import { getCallTrace, type CallTraceStep } from '#lib/api/calls.ts';
	import { seconds } from '#lib/calls/calllog.ts';
	import { traceRows } from '#lib/calls/trace.ts';
	import { formatClock } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';

	interface Props {
		callId: string;
		startedAt: string;
	}

	let { callId, startedAt }: Props = $props();

	let steps = $state.raw<CallTraceStep[]>([]);

	$effect(() => {
		const id = callId;
		steps = [];
		getCallTrace(id)
			.then((list) => {
				if (id === callId) steps = list;
			})
			.catch(() => undefined);
	});

	const rows = $derived(traceRows(steps, startedAt, t));
</script>

{#if rows.length}
	<h3>{t('calls.trace_title')}</h3>
	<ol aria-label={t('calls.trace_title')}>
		{#each rows as row, i (i)}
			<li>
				<span class="when">{formatClock(seconds(row.at))}</span>
				<span class="what"
					>{row.what}
					{#if row.name}<bdi>{row.name}</bdi>{/if}</span
				>
				<span class="result">{row.result}</span>
			</li>
		{/each}
	</ol>
{/if}

<style>
	h3 {
		margin: 0;
		font-size: 13px;
		font-weight: 600;
		color: var(--np-ink-2);
	}
	ol {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: 6px;
		font-size: 13px;
		color: var(--np-ink);
	}
	li {
		display: grid;
		grid-template-columns: 5ch minmax(0, 1fr) minmax(0, 1fr);
		column-gap: 14px;
	}
	.when {
		color: var(--np-ink-2);
		font-variant-numeric: tabular-nums;
	}
	bdi {
		font-weight: 600;
	}
	@media (max-width: 40rem) {
		li {
			grid-template-columns: 5ch minmax(0, 1fr);
		}
		.result {
			grid-column: 2;
		}
	}
</style>
