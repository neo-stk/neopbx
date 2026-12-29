<!--
  Add office hours or change their settings (officehours.edit): name,
  department, time zone, whether they are the department's own office
  hours, and the digits of their feature codes. A new schedule starts
  with Monday to Friday, 08:00 to 17:00, and the public holidays of
  Germany; the week grid and the holidays are on its page.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import type { Department } from '#lib/api/departments.ts';
	import {
		createSchedule,
		getSchedule,
		updateSchedule,
		type Schedule,
		type ScheduleRange
	} from '#lib/api/schedules.ts';
	import { timeZones } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { startDepartments } from '#lib/people/start-department.ts';
	import Button from '#lib/ui/Button.svelte';
	import Checkbox from '#lib/ui/Checkbox.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import { createForm, FormError } from '#lib/ui/form.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { changedFields, saveOnTop } from '#lib/util/edits.ts';

	interface Props {
		/** null adds one */
		schedule: Schedule | null;
		departments: readonly Department[];
		onclose: () => void;
		onsaved: (s: Schedule) => void;
	}

	let { schedule, departments, onclose, onsaved }: Props = $props();

	const adding = untrack(() => schedule === null);

	/** New office hours go where the person may add them */
	const mine = $derived(startDepartments('officehours.edit', departments));
	const start = $derived(adding ? mine.start : '');
	const departmentOptions = $derived([
		...(adding && !start ? [{ value: '', label: t('officehours.department_default') }] : []),
		...(adding ? mine.list : departments).map((d) => ({ value: d.id, label: d.name }))
	]);
	const zoneOptions = $derived(
		timeZones({ none: t('officehours.zone_default'), current: schedule?.time_zone })
	);

	const WEEK: ScheduleRange[] = (['monday', 'tuesday', 'wednesday', 'thursday', 'friday'] as const).map(
		(day) => ({
			day,
			start: '08:00',
			end: '17:00'
		})
	);

	const valuesOf = (s: Schedule | null) => ({
		name: s?.name ?? '',
		department_id: s?.department_id ?? '',
		time_zone: s?.time_zone ?? '',
		department_hours: s?.department_hours ?? false,
		code: s?.code ?? ''
	});
	type Values = ReturnType<typeof valuesOf>;
	const fieldsOf = (v: Values) => ({
		...v,
		name: v.name.trim(),
		department_id: v.department_id || start || undefined
	});
	/** The copy the form was filled from: a save sends what changed on it */
	let record = untrack(() => schedule);

	const form = createForm({
		initial: untrack(() => valuesOf(schedule)),
		validate: (v) => ({
			name: v.name.trim() ? undefined : t('officehours.name_required'),
			code: !v.code || /^[0-9]{1,4}$/.test(v.code) ? undefined : t('api_errors.schedule_code_invalid')
		}),
		submit: async (v) => {
			const saved = record ? await change(record, v) : await createSchedule({ ...fieldsOf(v), hours: WEEK });
			toast.success(t(adding ? 'officehours.added_done' : 'officehours.saved_done', { name: saved.name }));
			onsaved(saved);
			onclose();
		}
	});

	async function change(on: Schedule, mine: Values): Promise<Schedule> {
		const result = await saveOnTop({
			record: on,
			mine,
			valuesOf,
			send: (v, s) => updateSchedule(s.id, changedFields(fieldsOf(v), fieldsOf(valuesOf(s))), s.updated_at),
			read: () => getSchedule(on.id)
		});
		if ('saved' in result) return result.saved;
		record = result.fresh;
		form.reset(valuesOf(record));
		form.values = result.values;
		throw new FormError(t('errors.changed_meanwhile'));
	}
</script>

<Sheet
	class="schedule-sheet"
	title={adding ? t('officehours.add_title') : t('officehours.edit_title', { name: schedule?.name ?? '' })}
	status={form.status.message}
	statusTone={form.status.state === 'error' ? 'error' : 'neutral'}
	beforeclose={() => !form.busy}
	{onclose}
>
	<form id={form.id} onsubmit={form.onsubmit} novalidate>
		<Field label={t('officehours.name')} error={form.errors.name} required>
			{#snippet children(f)}<Input
					{...f}
					class="schedule-name"
					data-autofocus
					bind:value={form.values.name}
				/>{/snippet}
		</Field>
		{#if departmentOptions.length > 1}
			<Field label={t('officehours.department')} width="host">
				{#snippet children(f)}<Select
						{...f}
						options={departmentOptions}
						bind:value={() => form.values.department_id || start, (id) => (form.values.department_id = id)}
					/>{/snippet}
			</Field>
		{/if}
		<Field label={t('officehours.time_zone')} hint={t('officehours.time_zone_hint')} width="host">
			{#snippet children(f)}<Select
					{...f}
					options={zoneOptions}
					bind:value={form.values.time_zone}
				/>{/snippet}
		</Field>
		<Checkbox
			label={t('officehours.department_hours')}
			hint={t('officehours.department_hours_hint')}
			bind:checked={form.values.department_hours}
		/>
		<Field
			label={t('officehours.code')}
			hint={t('officehours.code_hint')}
			error={form.errors.code}
			width="short"
		>
			{#snippet children(f)}<Input
					{...f}
					class="schedule-code"
					inputmode="numeric"
					bind:value={form.values.code}
				/>{/snippet}
		</Field>
		{#if adding}<p class="note">{t('officehours.add_note')}</p>{/if}
	</form>
	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" type="submit" form={form.id} busy={form.busy}
			>{adding ? t('officehours.add') : t('officehours.save')}</Button
		>
	{/snippet}
</Sheet>

<style>
	.note {
		margin: var(--space-3) 0 0;
		color: var(--text-muted);
		font-size: var(--text-sm);
		max-width: var(--measure);
	}
</style>
