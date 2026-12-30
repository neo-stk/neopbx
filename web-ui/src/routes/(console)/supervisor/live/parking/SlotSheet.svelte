<!--
  Add a parking slot (parking.edit) or change one: number, name, department,
  how long a call waits before it comes back, how many calls it holds, the
  music on hold class and where a call goes when its time is up.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import type { Department } from '#lib/api/departments.ts';
	import type { ExtensionChoice } from '#lib/api/hotdesk.ts';
	import { createSlot, updateSlot, type ParkSlot } from '#lib/api/parking.ts';
	import { slotForm, slotInput, slotProblems, type SlotProblem } from '#lib/callfeatures/parking.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import MusicClassPicker from '#lib/media/MusicClassPicker.svelte';
	import { startDepartments } from '#lib/people/start-department.ts';
	import Button from '#lib/ui/Button.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import { createForm } from '#lib/ui/form.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';

	interface Props {
		/** null adds one */
		slot: ParkSlot | null;
		departments: readonly Department[];
		extensions: ExtensionChoice[];
		onclose: () => void;
		onsaved: (s: ParkSlot) => void;
	}

	let { slot, departments, extensions, onclose, onsaved }: Props = $props();
	const adding = untrack(() => slot === null);
	const mine = $derived(startDepartments('parking.edit', departments));
	const departmentOptions = $derived(
		(adding ? mine.list : departments).map((d) => ({ value: d.id, label: d.name }))
	);

	const PROBLEM_KEY: Record<SlotProblem, string> = {
		name: 'parking.problem_name',
		number: 'parking.problem_number',
		timeout: 'api_errors.park_timeout_invalid',
		capacity: 'api_errors.park_capacity_invalid',
		music: 'api_errors.music_class_invalid'
	};

	const form = createForm({
		initial: untrack(() => slotForm(slot, '')),
		validate: (v) => {
			const p = slotProblems(v);
			return Object.fromEntries(Object.entries(p).map(([k, problem]) => [k, t(PROBLEM_KEY[problem])]));
		},
		submit: async (v) => {
			const next = { ...v, department_id: v.department_id || (adding ? mine.start || mine.list[0]?.id || '' : '') };
			const saved = slot
				? await updateSlot(slot.id, slotInput(next, slot))
				: await createSlot(slotInput(next, null));
			toast.success(t(adding ? 'parking.added_done' : 'parking.saved_done', { name: saved.name }));
			onsaved(saved);
			onclose();
		}
	});
	const effectiveDepartment = $derived(
		form.values.department_id || (adding ? mine.start || mine.list[0]?.id || '' : '')
	);

	const returnOptions = $derived([
		{ value: '', label: t('parking.return_parker') },
		...extensions.map((x) => ({
			value: x.id,
			label: t('parking.extension_option', { number: x.number, name: x.name })
		}))
	]);
</script>

<Sheet
	class="slot-sheet"
	title={adding ? t('parking.add_title') : t('parking.edit_title', { name: slot?.name ?? '' })}
	status={form.status.message}
	statusTone={form.status.state === 'error' ? 'error' : 'neutral'}
	beforeclose={() => !form.busy}
	{onclose}
>
	<form id={form.id} onsubmit={form.onsubmit} novalidate>
		<Field
			label={t('parking.number')}
			hint={t('parking.number_hint')}
			error={form.errors.number}
			width="short"
			required
		>
			{#snippet children(f)}<Input
					{...f}
					data-autofocus
					inputmode="numeric"
					bind:value={form.values.number}
				/>{/snippet}
		</Field>
		<Field label={t('parking.name')} error={form.errors.name} required>
			{#snippet children(f)}<Input {...f} bind:value={form.values.name} />{/snippet}
		</Field>
		{#if departmentOptions.length > 1}
			<Field label={t('parking.department')} hint={t('parking.department_hint')} width="medium">
				{#snippet children(f)}<Select
						{...f}
						options={departmentOptions}
						bind:value={() => effectiveDepartment, (id) => (form.values.department_id = id)}
					/>{/snippet}
			</Field>
		{/if}
		<Field
			label={t('parking.timeout')}
			hint={t('parking.timeout_hint')}
			error={form.errors.timeout_seconds}
			width="short"
		>
			{#snippet children(f)}<Input
					{...f}
					type="number"
					min="10"
					max="3600"
					bind:value={form.values.timeout_seconds}
				/>{/snippet}
		</Field>
		<Field
			label={t('parking.capacity')}
			hint={t('parking.capacity_hint')}
			error={form.errors.capacity}
			width="short"
		>
			{#snippet children(f)}<Input
					{...f}
					type="number"
					min="1"
					max="20"
					bind:value={form.values.capacity}
				/>{/snippet}
		</Field>
		<Field label={t('parking.returns_to')} hint={t('parking.returns_to_hint')} width="medium">
			{#snippet children(f)}<Select
					{...f}
					options={returnOptions}
					bind:value={form.values.return_to}
				/>{/snippet}
		</Field>
		<Field
			label={t('parking.music_class')}
			hint={t('parking.music_class_hint')}
			error={form.errors.music_class}
			width="medium"
		>
			{#snippet children(f)}<MusicClassPicker {...f} bind:value={form.values.music_class} />{/snippet}
		</Field>
	</form>
	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" type="submit" form={form.id} busy={form.busy}
			>{adding ? t('parking.add') : t('parking.save')}</Button
		>
	{/snippet}
</Sheet>
