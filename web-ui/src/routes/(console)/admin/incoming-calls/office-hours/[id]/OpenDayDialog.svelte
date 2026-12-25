<!--
  An open day of the schedule: a name, the first day, the last day of a run
  of days, its own hours, and whether it comes back every year. It starts
  with the next Saturday and the hours of a normal weekday, joins the list
  and is saved with the week.
-->
<script lang="ts">
	import type { ScheduleOpenDay, ScheduleRange } from '#lib/api/schedules.ts';
	import { dayKey } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import {
		dayRanges,
		holidayProblem,
		nextRange,
		nextSaturday,
		normalHours,
		overlaps,
		rangeProblem,
		shownEnd,
		takenEnd
	} from '#lib/officehours/hours.ts';
	import Button from '#lib/ui/Button.svelte';
	import Checkbox from '#lib/ui/Checkbox.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import Field from '#lib/ui/Field.svelte';
	import IconButton from '#lib/ui/IconButton.svelte';
	import Input from '#lib/ui/Input.svelte';
	import { ICONS } from '#lib/util/display.ts';

	let {
		hours,
		openDays,
		zone,
		onclose,
		onadd
	}: {
		/** The hours of the week, for the times it starts with */
		hours: readonly ScheduleRange[];
		openDays: readonly ScheduleOpenDay[];
		/** The schedule's zone, for the date it starts with */
		zone: string;
		onclose: () => void;
		onadd: (d: ScheduleOpenDay) => void;
	} = $props();

	let name = $state('');
	// svelte-ignore state_referenced_locally
	let date = $state(nextSaturday(dayKey(new Date(), { timeZone: zone }), openDays));
	let endDate = $state('');
	let yearly = $state(false);
	// The helpers of the week read ranges of a weekday; which one is nothing here
	// svelte-ignore state_referenced_locally
	let ranges = $state<ScheduleRange[]>(normalHours(hours).map((r) => ({ day: 'monday', ...r })));
	let tried = $state(false);

	const problem = $derived(holidayProblem({ name, date, end_date: endDate }));
	const overlapping = $derived(overlaps(ranges));

	function rangeText(r: ScheduleRange, i: number): string {
		const p = rangeProblem(r);
		if (p === 'format') return t('officehours.range_format');
		if (p === 'order') return t('officehours.range_order');
		return overlapping.has(i) ? t('officehours.range_overlap') : '';
	}

	function add() {
		tried = true;
		if (problem || ranges.some((r) => rangeProblem(r)) || overlapping.size) return;
		onadd({
			name: name.trim(),
			date,
			end_date: endDate === date ? '' : endDate,
			yearly,
			hours: dayRanges(ranges, 'monday').map(({ start, end }) => ({ start, end }))
		});
		onclose();
	}
</script>

<Dialog class="open-day-dialog" title={t('officehours.add_open_day_title')} {onclose}>
	<Field
		label={t('officehours.holiday_name')}
		required
		error={tried && problem === 'name' ? t('officehours.open_day_name_required') : undefined}
	>
		{#snippet children(f)}<Input {...f} class="open-day-name" data-autofocus bind:value={name} />{/snippet}
	</Field>
	<Field
		label={t('officehours.holiday_first')}
		required
		error={tried && problem === 'date' ? t('officehours.holiday_date_required') : undefined}
		width="medium"
	>
		{#snippet children(f)}<Input {...f} class="open-day-date" type="date" bind:value={date} />{/snippet}
	</Field>
	<Field
		label={t('officehours.holiday_last')}
		hint={t('officehours.holiday_last_hint')}
		error={tried && problem === 'end' ? t('officehours.holiday_end_order') : undefined}
		width="medium"
	>
		{#snippet children(f)}<Input {...f} class="open-day-end" type="date" bind:value={endDate} />{/snippet}
	</Field>
	<fieldset class="hours">
		<legend>{t('officehours.hours')}</legend>
		{#each ranges as r, i (i)}
			{@const why = rangeText(r, i)}
			<div class="range">
				<Input
					type="time"
					class="time"
					aria-label={t('officehours.open_day_from')}
					aria-invalid={why ? true : undefined}
					bind:value={r.start}
				/>
				<span class="dash">{t('officehours.range_to')}</span>
				<Input
					type="time"
					class="time"
					aria-label={t('officehours.open_day_until')}
					aria-invalid={why ? true : undefined}
					value={shownEnd(r.end)}
					onchange={(e) => (r.end = takenEnd(e.currentTarget.value))}
				/>
				{#if ranges.length > 1}
					<IconButton
						icon={ICONS.delete}
						class="remove-range"
						label={t('officehours.open_day_remove')}
						onclick={() => ranges.splice(i, 1)}
					/>
				{/if}
				{#if why}<span class="why" role="alert">{why}</span>{/if}
			</div>
		{/each}
		<div>
			<Button
				size="sm"
				variant="ghost"
				icon={ICONS.add}
				class="add-range"
				onclick={() => ranges.push(nextRange(ranges, 'monday', 'hours'))}>{t('officehours.add_range')}</Button
			>
		</div>
		<p class="hint">{t('officehours.open_day_hint')}</p>
	</fieldset>
	<Checkbox label={t('officehours.holiday_yearly_label')} class="open-day-yearly" bind:checked={yearly} />
	{#snippet footer()}
		<Button onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" class="open-day-add" onclick={add}>{t('officehours.add_open_day')}</Button>
	{/snippet}
</Dialog>

<style>
	.hours {
		display: grid;
		gap: var(--space-2);
		margin: 0 0 var(--space-4);
		padding: 0;
		border: 0;
	}
	legend {
		margin-block-end: var(--space-1);
		padding: 0;
		font-weight: var(--strong);
	}
	.range {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 8px;
	}
	.range :global(.time) {
		width: 7.5rem;
		font-variant-numeric: tabular-nums;
	}
	.dash {
		color: var(--np-ink-2);
		font-size: 13px;
	}
	.hint {
		margin: 0;
		color: var(--text-muted);
		font-size: var(--muted-size);
	}
	.why {
		flex-basis: 100%;
		color: var(--danger);
		font-size: var(--text-sm);
	}
</style>
