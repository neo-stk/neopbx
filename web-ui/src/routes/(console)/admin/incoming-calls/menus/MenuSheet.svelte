<!--
  Add an IVR menu (ivr.edit): its number from the number space (free
  numbers of the department are offered), its name, department and
  language. The new menu greets with ivr.welcome; its keys, greetings,
  behaviour and office hours are on its page.
-->
<script lang="ts">
	import type { Department } from '#lib/api/departments.ts';
	import { formatWords } from '#lib/i18n/format.ts';
	import { createMenu, freeNumbers, type IVRMenu } from '#lib/api/ivr.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { startDepartments } from '#lib/people/start-department.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import { createForm } from '#lib/ui/form.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';

	interface Props {
		departments: readonly Department[];
		onclose: () => void;
		onsaved: (m: IVRMenu) => void;
	}

	let { departments, onclose, onsaved }: Props = $props();

	/** A new one goes where the person may add one */
	const mine = $derived(startDepartments('ivr.edit', departments));
	const departmentOptions = $derived([
		...(mine.start ? [] : [{ value: '', label: t('ivr.department_default') }]),
		...mine.list.map((d) => ({ value: d.id, label: d.name }))
	]);
	const languageOptions = $derived([
		{ value: '', label: t('ivr.language_department') },
		...(session.raw?.lang.available ?? []).map((l) => ({ value: l.code, label: l.native }))
	]);

	const form = createForm({
		initial: { number: '', name: '', department_id: '', language: '' },
		validate: (v) => ({
			number: /^[1-9][0-9]{1,7}$/.test(v.number.trim()) ? undefined : t('ivr.number_invalid'),
			name: v.name.trim() ? undefined : t('ivr.name_required')
		}),
		submit: async (v) => {
			const saved = await createMenu({
				...v,
				number: v.number.trim(),
				name: v.name.trim(),
				department_id: v.department_id || mine.start || undefined
			});
			toast.success(t('ivr.added_done', { name: saved.name, number: saved.number }));
			onsaved(saved);
			onclose();
		}
	});

	let suggestions = $state<string[]>([]);
	$effect(() => {
		const dept = form.values.department_id || mine.start;
		const ctrl = new AbortController();
		freeNumbers(dept, ctrl.signal).then(
			(n) => (suggestions = n),
			() => (suggestions = [])
		);
		return () => ctrl.abort();
	});
</script>

<Sheet
	class="menu-sheet"
	title={t('ivr.add_title')}
	status={form.status.message}
	statusTone={form.status.state === 'error' ? 'error' : 'neutral'}
	beforeclose={() => !form.busy}
	{onclose}
>
	<form id={form.id} onsubmit={form.onsubmit} novalidate>
		<Field label={t('ivr.name')} error={form.errors.name} required>
			{#snippet children(f)}<Input
					{...f}
					class="menu-name"
					data-autofocus
					bind:value={form.values.name}
				/>{/snippet}
		</Field>
		{#if mine.list.length > 1}
			<Field label={t('ivr.department')} width="host">
				{#snippet children(f)}<Select
						{...f}
						options={departmentOptions}
						bind:value={
							() => form.values.department_id || mine.start, (id) => (form.values.department_id = id)
						}
					/>{/snippet}
			</Field>
		{/if}
		<Field
			label={t('ivr.number')}
			hint={suggestions.length
				? t('ivr.number_free', { numbers: formatWords(suggestions) })
				: t('ivr.number_hint')}
			error={form.errors.number}
			required
			width="short"
		>
			{#snippet children(f)}<Input
					{...f}
					class="menu-number"
					inputmode="numeric"
					bind:value={form.values.number}
				/>{/snippet}
		</Field>
		<Field label={t('ivr.language')} hint={t('ivr.language_hint')} width="medium">
			{#snippet children(f)}<Select
					{...f}
					options={languageOptions}
					bind:value={form.values.language}
				/>{/snippet}
		</Field>
	</form>
	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" type="submit" form={form.id} busy={form.busy}>{t('ivr.add')}</Button>
	{/snippet}
</Sheet>
