<!--
  Add a paging group or change one (ringgroup.edit): name, number,
  department, members, who may page, whether phones in a call are paged
  too, and the longest page.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import type { Department } from '#lib/api/departments.ts';
	import {
		SENDERS,
		createPagingGroup,
		updatePagingGroup,
		type ExtensionChoice,
		type PagingGroup,
		type PagingGroupFields,
		type Senders
	} from '#lib/api/ringgroups.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { startDepartments } from '#lib/people/start-department.ts';
	import MemberList from '#lib/ringgroups/MemberList.svelte';
	import {
		SENDERS_HINT_KEY,
		SENDERS_KEY,
		fromGroupMembers,
		sameIds,
		seconds
	} from '#lib/ringgroups/groups.ts';
	import Button from '#lib/ui/Button.svelte';
	import ChoiceList from '#lib/ui/ChoiceList.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormSection from '#lib/ui/FormSection.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import Switch from '#lib/ui/Switch.svelte';
	import { createForm } from '#lib/ui/form.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';

	interface Props {
		/** null adds one */
		group: PagingGroup | null;
		extensions: readonly ExtensionChoice[];
		departments: readonly Department[];
		onclose: () => void;
		onsaved: (g: PagingGroup) => void;
	}

	let { group, extensions, departments, onclose, onsaved }: Props = $props();

	const adding = untrack(() => group === null);

	const senderChoices = $derived(
		SENDERS.map((s) => ({ value: s, title: t(SENDERS_KEY[s]), description: t(SENDERS_HINT_KEY[s]) }))
	);
	/** A new group goes where the person may add one */
	const mine = $derived(startDepartments('ringgroup.edit', departments).list);
	const departmentOptions = $derived(
		(adding ? mine : departments).map((d) => ({ value: d.id, label: d.name }))
	);

	const form = createForm({
		initial: untrack(() => ({
			name: group?.name ?? '',
			number: group?.number ?? '',
			department_id: group?.department_id ?? '',
			senders: (group?.senders ?? 'department') as Senders,
			sender_list: fromGroupMembers(group?.sender_extensions ?? []),
			include_busy: group?.include_busy ?? false,
			max_seconds: String(group?.max_seconds ?? 300),
			members: fromGroupMembers(group?.members ?? [])
		})),
		validate: (v) => ({
			name: v.name.trim() ? undefined : t('ring_groups.name_required'),
			number: /^[1-9]\d{1,7}$/.test(v.number.trim()) ? undefined : t('api_errors.number_invalid'),
			max_seconds:
				seconds(v.max_seconds, 5, 3600, true) === null ? t('api_errors.max_seconds_invalid') : undefined,
			sender_list: v.senders === 'listed' && !v.sender_list.length ? t('paging.senders_required') : undefined
		}),
		submit: async (v) => {
			const body: PagingGroupFields = {
				name: v.name.trim(),
				number: v.number.trim(),
				senders: v.senders,
				sender_ids: v.senders === 'listed' ? v.sender_list.map((m) => m.id) : [],
				include_busy: v.include_busy,
				max_seconds: seconds(v.max_seconds, 5, 3600, true) ?? 300,
				member_ids: v.members.map((m) => m.id)
			};
			const department = v.department_id || mine[0]?.id;
			if (department) body.department_id = department;
			let saved: PagingGroup;
			if (group) {
				const changes: PagingGroupFields = {};
				if (body.name !== group.name) changes.name = body.name;
				if (body.number !== group.number) changes.number = body.number;
				if (body.department_id && body.department_id !== group.department_id)
					changes.department_id = body.department_id;
				if (body.senders !== group.senders) changes.senders = body.senders;
				if (
					!sameIds(
						body.sender_ids ?? [],
						group.sender_extensions.map((m) => m.extension_id)
					)
				)
					changes.sender_ids = body.sender_ids ?? [];
				if (body.include_busy !== group.include_busy) changes.include_busy = body.include_busy;
				if (body.max_seconds !== group.max_seconds) changes.max_seconds = body.max_seconds;
				if (
					!sameIds(
						body.member_ids ?? [],
						group.members.map((m) => m.extension_id)
					)
				)
					changes.member_ids = body.member_ids ?? [];
				saved = await updatePagingGroup(group.id, changes);
			} else {
				saved = await createPagingGroup({ ...body, name: body.name ?? '', number: body.number ?? '' });
			}
			toast.success(t(adding ? 'ring_groups.added_done' : 'ring_groups.saved_done', { name: saved.name }));
			onsaved(saved);
			onclose();
		}
	});
</script>

<Sheet
	class="paging-group-sheet"
	title={adding ? t('paging.add_title') : t('ring_groups.edit_title', { name: group?.name ?? '' })}
	status={form.status.message}
	statusTone={form.status.state === 'error' ? 'error' : 'neutral'}
	beforeclose={() => !form.busy}
	{onclose}
>
	<form id={form.id} onsubmit={form.onsubmit} novalidate>
		<Field label={t('ring_groups.field_name')} error={form.errors.name} required>
			{#snippet children(f)}<Input
					{...f}
					class="pg-name"
					data-autofocus
					bind:value={form.values.name}
				/>{/snippet}
		</Field>
		<Field
			label={t('ring_groups.field_number')}
			hint={t('ring_groups.field_number_hint')}
			error={form.errors.number}
			width="short"
			required
		>
			{#snippet children(f)}<Input
					{...f}
					class="pg-number"
					inputmode="numeric"
					bind:value={form.values.number}
				/>{/snippet}
		</Field>
		{#if departmentOptions.length > 1}
			<Field label={t('ring_groups.field_department')} width="medium">
				{#snippet children(f)}<Select
						{...f}
						class="pg-department"
						options={departmentOptions}
						bind:value={
							() => form.values.department_id || mine[0]?.id || '', (id) => (form.values.department_id = id)
						}
					/>{/snippet}
			</Field>
		{/if}
		<FormSection title={t('ring_groups.members_title')}>
			<p class="note">{t('paging.members_hint')}</p>
			<MemberList
				class="pg-members"
				ordered={false}
				bind:items={form.values.members}
				{extensions}
				label={t('ring_groups.members_title')}
				emptyText={t('paging.members_empty')}
				pickLabel={t('ring_groups.member_pick')}
			/>
		</FormSection>
		<FormSection title={t('paging.col_senders')}>
			<ChoiceList
				class="pg-senders"
				label={t('paging.col_senders')}
				name="senders"
				choices={senderChoices}
				bind:value={form.values.senders}
			/>
			{#if form.values.senders === 'listed'}
				<MemberList
					class="pg-sender-list"
					ordered={false}
					bind:items={form.values.sender_list}
					{extensions}
					label={t('paging.col_senders')}
					emptyText={t('paging.senders_empty')}
					pickLabel={t('paging.senders_pick')}
				/>
				{#if form.errors.sender_list}<p class="error" role="alert">{form.errors.sender_list}</p>{/if}
			{/if}
		</FormSection>
		<FormSection title={t('paging.section_paging')}>
			<Switch
				class="pg-include-busy"
				label={t('paging.include_busy')}
				hint={t('paging.include_busy_hint')}
				bind:checked={form.values.include_busy}
			/>
			<Field
				label={t('paging.max_seconds')}
				hint={t('paging.max_seconds_hint')}
				error={form.errors.max_seconds}
				width="short"
			>
				{#snippet children(f)}<Input
						{...f}
						class="pg-max-seconds"
						inputmode="numeric"
						bind:value={form.values.max_seconds}
					/>{/snippet}
			</Field>
		</FormSection>
	</form>
	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" type="submit" form={form.id} busy={form.busy}
			>{adding ? t('paging.add') : t('ring_groups.save')}</Button
		>
	{/snippet}
</Sheet>

<style>
	.note {
		margin: 0 0 var(--space-3);
		color: var(--text-muted);
		font-size: var(--text-sm);
		max-width: var(--measure);
	}
	.error {
		margin: var(--space-2) 0 0;
		color: var(--danger);
		font-size: var(--text-sm);
	}
</style>
