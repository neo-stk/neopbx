<!--
  A holiday of the schedule's own: a name, the first day, the last day of
  a run of days, whether it comes back every year, and the announcement
  menus play on it. It joins the list
  and is saved with the week.
-->
<script lang="ts">
	import type { Announcement } from '#lib/api/announcements.ts';
	import type { ScheduleHoliday } from '#lib/api/schedules.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { holidayProblem } from '#lib/officehours/hours.ts';
	import Button from '#lib/ui/Button.svelte';
	import Checkbox from '#lib/ui/Checkbox.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';

	let {
		announcements,
		onclose,
		onadd
	}: {
		/** The announcements a menu can play on the holiday; without any the field is left out */
		announcements: readonly Announcement[];
		onclose: () => void;
		onadd: (h: ScheduleHoliday) => void;
	} = $props();

	let name = $state('');
	let date = $state('');
	let endDate = $state('');
	let yearly = $state(false);
	let prompt = $state('');
	let tried = $state(false);

	const problem = $derived(holidayProblem({ name, date, end_date: endDate }));

	function add() {
		tried = true;
		if (problem) return;
		onadd({ name: name.trim(), date, end_date: endDate === date ? '' : endDate, yearly, prompt });
		onclose();
	}
</script>

<Dialog class="holiday-dialog" title={t('officehours.add_holiday_title')} {onclose}>
	<Field
		label={t('officehours.holiday_name')}
		required
		error={tried && problem === 'name' ? t('officehours.holiday_name_required') : undefined}
	>
		{#snippet children(f)}<Input {...f} class="holiday-name" data-autofocus bind:value={name} />{/snippet}
	</Field>
	<Field
		label={t('officehours.holiday_first')}
		required
		error={tried && problem === 'date' ? t('officehours.holiday_date_required') : undefined}
		width="medium"
	>
		{#snippet children(f)}<Input {...f} class="holiday-date" type="date" bind:value={date} />{/snippet}
	</Field>
	<Field
		label={t('officehours.holiday_last')}
		hint={t('officehours.holiday_last_hint')}
		error={tried && problem === 'end' ? t('officehours.holiday_end_order') : undefined}
		width="medium"
	>
		{#snippet children(f)}<Input {...f} class="holiday-end" type="date" bind:value={endDate} />{/snippet}
	</Field>
	<Checkbox label={t('officehours.holiday_yearly_label')} class="holiday-yearly" bind:checked={yearly} />
	{#if announcements.length}
		<Field label={t('recording_rules.col_announcement')} hint={t('officehours.holiday_announcement_hint')}>
			{#snippet children(f)}<Select
					{...f}
					class="holiday-announcement"
					options={[
						{ value: '', label: t('ivr.prompt_none') },
						...announcements.map((a) => ({ value: a.key, label: a.name }))
					]}
					bind:value={prompt}
				/>{/snippet}
		</Field>
	{/if}
	{#snippet footer()}
		<Button onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" class="holiday-add" onclick={add}>{t('officehours.add_holiday')}</Button>
	{/snippet}
</Dialog>
