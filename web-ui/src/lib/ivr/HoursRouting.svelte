<!--
  Where calls go by office hours: the office hours to follow, and where
  calls go while they are closed, on a break and on a holiday. A break or
  a holiday without its own destination takes the closed one. Used by the
  IVR menu page and the office hours page's dialog for numbers and rules.
-->
<script lang="ts">
	import type { Schedule } from '#lib/api/schedules.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Field from '#lib/ui/Field.svelte';
	import Select from '#lib/ui/Select.svelte';
	import DestinationPicker from './DestinationPicker.svelte';
	import type { Target } from './menu.ts';

	interface Props {
		schedule: string;
		closed: string;
		breakTo: string;
		holiday: string;
		schedules: readonly Schedule[];
		targets: readonly Target[];
		/** Hide the choice of office hours (the dialog of one schedule) */
		fixedSchedule?: boolean;
		/** Ask for a closed destination: a menu may leave it empty, a number not */
		closedRequired?: boolean;
		closedError?: string;
		disabled?: boolean;
		/** What happens without a closed destination; the menu's wording by default */
		closedNone?: string;
		/** The hint under the choice of office hours; the menu's by default */
		scheduleHint?: string;
	}

	let {
		schedule = $bindable(),
		closed = $bindable(),
		breakTo = $bindable(),
		holiday = $bindable(),
		schedules,
		targets,
		fixedSchedule = false,
		closedRequired = false,
		closedError,
		disabled = false,
		closedNone,
		scheduleHint
	}: Props = $props();

	const scheduleOptions = $derived([
		{ value: '', label: t('ivr.hours_none') },
		...schedules.map((s) => ({ value: s.id, label: s.name }))
	]);
</script>

{#if !fixedSchedule}
	<Field label={t('ivr.hours_schedule')} hint={scheduleHint ?? t('ivr.hours_schedule_hint')} width="host">
		{#snippet children(f)}<Select
				{...f}
				class="hours-schedule"
				options={scheduleOptions}
				bind:value={schedule}
				{disabled}
			/>{/snippet}
	</Field>
{/if}
{#if schedule}
	<Field
		label={t('ivr.hours_closed')}
		hint={t('ivr.hours_closed_hint')}
		width="host"
		required={closedRequired}
		error={closedError}
	>
		{#snippet children(f)}<DestinationPicker
				{...f}
				class="hours-closed"
				{targets}
				none={closedRequired ? '' : (closedNone ?? t('ivr.hours_closed_none'))}
				bind:value={closed}
				{disabled}
			/>{/snippet}
	</Field>
	<Field label={t('ivr.hours_break')} width="host">
		{#snippet children(f)}<DestinationPicker
				{...f}
				class="hours-break"
				{targets}
				none={t('ivr.hours_same_as_closed')}
				bind:value={breakTo}
				{disabled}
			/>{/snippet}
	</Field>
	<Field label={t('ivr.hours_holiday')} width="host">
		{#snippet children(f)}<DestinationPicker
				{...f}
				class="hours-holiday"
				{targets}
				none={t('ivr.hours_same_as_closed')}
				bind:value={holiday}
				{disabled}
			/>{/snippet}
	</Field>
{/if}
