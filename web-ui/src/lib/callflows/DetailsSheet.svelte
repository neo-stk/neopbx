<!--
  A flow's name, number, department and what it is for (callflow.edit),
  saved at once; the draft and the versions stay as they are.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { checkFlow, updateFlow, type CallFlowDetail } from '#lib/api/callflows.ts';
	import { ApiError } from '#lib/api/client.ts';
	import type { Department } from '#lib/api/departments.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import Textarea from '#lib/ui/Textarea.svelte';
	import { createForm } from '#lib/ui/form.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';

	interface Props {
		flow: CallFlowDetail;
		departments: readonly Department[];
		onclose: () => void;
		onsaved: (f: CallFlowDetail) => void;
	}

	let { flow, departments, onclose, onsaved }: Props = $props();

	const departmentOptions = $derived(departments.map((d) => ({ value: d.id, label: d.name })));
	let checking = $state(false);
	let moveError = $state('');

	const form = createForm({
		initial: untrack(() => ({
			number: flow.number,
			name: flow.name,
			department_id: flow.department_id,
			description: flow.description
		})),
		validate: (v) => ({
			number: /^[1-9][0-9]{1,7}$/.test(v.number.trim()) ? undefined : t('callflows.number_invalid'),
			name: v.name.trim() ? undefined : t('callflows.name_required')
		}),
		submit: async (v) => {
			if (checking || moveError) return;
			const saved = await updateFlow(flow.id, {
				number: v.number.trim(),
				name: v.name.trim(),
				description: v.description.trim(),
				department_id: departments.length > 1 ? v.department_id : undefined
			});
			toast.success(t('callflows.details_saved', { name: saved.name }));
			onsaved(saved);
			onclose();
		}
	});

	$effect(() => {
		const departmentId = form.values.department_id;
		moveError = '';
		checking = departmentId !== flow.department_id;
		if (departmentId === flow.department_id) return;
		const ctrl = new AbortController();
		checkFlow(flow.draft, { flowId: flow.id, departmentId }, ctrl.signal).then(
			(result) => {
				if (ctrl.signal.aborted) return;
				const department = result.sms_permission_required_in;
				if (department) moveError = t('callflows.sms_permission', { department });
				checking = false;
			},
			(error) => {
				if (ctrl.signal.aborted) return;
				moveError = error instanceof ApiError ? error.message : t('callflows.action_failed');
				checking = false;
			}
		);
		return () => ctrl.abort();
	});
</script>

<Sheet
	class="details-sheet"
	title={t('callflows.details_title')}
	status={form.status.message}
	statusTone={form.status.state === 'error' ? 'error' : 'neutral'}
	beforeclose={() => !form.busy}
	{onclose}
>
	<form id={form.id} onsubmit={form.onsubmit} novalidate>
		<Field label={t('callflows.name')} error={form.errors.name} required>
			{#snippet children(f)}<Input {...f} data-autofocus bind:value={form.values.name} />{/snippet}
		</Field>
		<Field
			label={t('callflows.number')}
			hint={t('callflows.number_hint')}
			error={form.errors.number}
			required
			width="short"
		>
			{#snippet children(f)}<Input {...f} inputmode="numeric" bind:value={form.values.number} />{/snippet}
		</Field>
		{#if departments.length > 1}
			<Field label={t('callflows.department')} width="host" error={moveError}>
				{#snippet children(f)}<Select
						{...f}
						options={departmentOptions}
						bind:value={form.values.department_id}
					/>{/snippet}
			</Field>
		{/if}
		<Field label={t('callflows.description_label')} hint={t('callflows.description_hint')}>
			{#snippet children(f)}<Textarea
					{...f}
					rows={3}
					maxlength={500}
					bind:value={form.values.description}
				/>{/snippet}
		</Field>
	</form>
	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" type="submit" form={form.id} busy={form.busy} disabled={checking || !!moveError}
			>{t('callflows.save_details')}</Button
		>
	{/snippet}
</Sheet>
