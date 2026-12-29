<!--
  Add a shared mailbox (voicemail.edit): a number of its own in the
  number space, a name, the department, how its messages go out by mail,
  and the extensions that listen to it and see its lamp. The rest is set
  on the box's own page afterwards.
-->
<script lang="ts">
	import type { Department } from '#lib/api/departments.ts';
	import type { ExtensionChoice } from '#lib/api/ringgroups.ts';
	import { DELIVERIES, createSharedBox, type Box, type Delivery } from '#lib/api/voicemail.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { startDepartments } from '#lib/people/start-department.ts';
	import MemberList from '#lib/ringgroups/MemberList.svelte';
	import type { MemberItem } from '#lib/ringgroups/groups.ts';
	import Button from '#lib/ui/Button.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormSection from '#lib/ui/FormSection.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import { createForm } from '#lib/ui/form.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { DELIVERY_KEY } from '#lib/voicemail/voicemail.ts';

	interface Props {
		extensions: readonly ExtensionChoice[];
		departments: readonly Department[];
		onclose: () => void;
		onsaved: (b: Box) => void;
	}

	let { extensions, departments, onclose, onsaved }: Props = $props();

	const deliveryOptions = $derived(DELIVERIES.map((d) => ({ value: d, label: t(DELIVERY_KEY[d]) })));
	/** A new one goes where the person may add one */
	const mine = $derived(startDepartments('voicemail.edit', departments));
	const departmentOptions = $derived([
		...(mine.start ? [] : [{ value: '', label: t('voicemail.department_default') }]),
		...mine.list.map((d) => ({ value: d.id, label: d.name }))
	]);

	const form = createForm({
		initial: {
			name: '',
			number: '',
			department_id: '',
			delivery: 'notify' as Delivery,
			members: [] as MemberItem[]
		},
		validate: (v) => ({
			name: v.name.trim() ? undefined : t('api_errors.voicemail_name_invalid'),
			number: /^[1-9]\d{1,7}$/.test(v.number.trim()) ? undefined : t('api_errors.number_invalid')
		}),
		submit: async (v) => {
			const saved = await createSharedBox({
				name: v.name.trim(),
				number: v.number.trim(),
				delivery: v.delivery,
				members: v.members.map((m) => m.id),
				department_id: v.department_id || mine.start || undefined
			});
			toast.success(t('voicemail.box_added', { name: saved.name }));
			onsaved(saved);
			onclose();
		}
	});
</script>

<Sheet
	class="shared-box-sheet"
	title={t('voicemail.box_add_title')}
	status={form.status.message}
	statusTone={form.status.state === 'error' ? 'error' : 'neutral'}
	beforeclose={() => !form.busy}
	{onclose}
>
	<form id={form.id} onsubmit={form.onsubmit} novalidate>
		<Field label={t('voicemail.set_name')} error={form.errors.name} required>
			{#snippet children(f)}<Input
					{...f}
					class="sb-name"
					data-autofocus
					bind:value={form.values.name}
				/>{/snippet}
		</Field>
		<Field
			label={t('voicemail.set_number')}
			hint={t('voicemail.set_number_help')}
			error={form.errors.number}
			width="short"
			required
		>
			{#snippet children(f)}<Input
					{...f}
					class="sb-number"
					inputmode="numeric"
					bind:value={form.values.number}
				/>{/snippet}
		</Field>
		{#if mine.list.length > 1}
			<Field label={t('voicemail.set_department')} width="medium">
				{#snippet children(f)}<Select
						{...f}
						class="sb-department"
						options={departmentOptions}
						bind:value={
							() => form.values.department_id || mine.start, (id) => (form.values.department_id = id)
						}
					/>{/snippet}
			</Field>
		{/if}
		<Field label={t('voicemail.set_delivery')} hint={t('voicemail.set_delivery_help')} width="medium">
			{#snippet children(f)}<Select
					{...f}
					class="sb-delivery"
					options={deliveryOptions}
					bind:value={form.values.delivery}
				/>{/snippet}
		</Field>
		<FormSection title={t('voicemail.members_title')}>
			<MemberList
				class="sb-members"
				bind:items={form.values.members}
				{extensions}
				ordered={false}
				label={t('voicemail.members_title')}
				emptyText={t('voicemail.members_empty')}
				pickLabel={t('voicemail.member_pick')}
			/>
		</FormSection>
	</form>
	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" type="submit" form={form.id} busy={form.busy}>{t('voicemail.box_add')}</Button>
	{/snippet}
</Sheet>
