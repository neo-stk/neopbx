<!--
  The state of office hours now: a status word with its mark, the holiday's
  name on a holiday, and when the state changes ("until Fri 17:00"), or
  that it was set by hand.
-->
<script lang="ts">
	import type { ScheduleState } from '#lib/api/schedules.ts';
	import { formatDateTime } from '#lib/i18n/format.ts';
	import { joinParts } from '#lib/i18n/parts.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Status from '#lib/ui/Status.svelte';
	import { STATE_KEY, stateTone } from './hours.ts';

	let { value, compact = false }: { value: ScheduleState; compact?: boolean } = $props();

	const label = $derived(
		value.state === 'holiday' && value.holiday
			? t('officehours.state_holiday_named', { name: value.holiday })
			: t(STATE_KEY[value.state])
	);
	const detail = $derived.by(() => {
		const parts: string[] = [];
		if (value.reason === 'override') parts.push(t('officehours.by_hand'));
		if (value.until) parts.push(t('officehours.until', { time: formatDateTime(value.until) }));
		return joinParts(parts);
	});
</script>

<span class={['hours-status', compact && 'is-compact']}>
	<Status tone={stateTone(value.state)} {label} />
	{#if detail}<span class="detail">{detail}</span>{/if}
</span>

<style>
	.hours-status {
		display: inline-flex;
		flex-wrap: wrap;
		align-items: baseline;
		gap: 0 var(--space-2);
	}
	.detail {
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
</style>
