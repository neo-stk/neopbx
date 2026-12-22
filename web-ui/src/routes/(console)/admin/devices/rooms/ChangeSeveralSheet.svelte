<!--
  Change the selected extensions at once (extension.edit,
  POST /api/extensions/bulk/update): the department, on or off, outside
  calls, showing the number and the ring time. A field left at No change
  stays as each extension has it. All or nothing: when one cannot take the
  change, the server names it and none is changed.
-->
<script lang="ts">
	import type { Department } from '#lib/api/departments.ts';
	import { OUTBOUND_CALLS, type OutboundCalls, type ShowNumber } from '#lib/api/extensions.ts';
	import { updateExtensions, type ExtensionsChange } from '#lib/api/imports.ts';
	import { OUTBOUND_KEY } from '#lib/extensions/labels.ts';
	import { t, tn } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import { createForm } from '#lib/ui/form.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';

	interface Props {
		ids: string[];
		departments: readonly Department[];
		onclose: () => void;
		onsaved: () => void;
	}

	let { ids, departments, onclose, onsaved }: Props = $props();

	const form = createForm({
		initial: {
			department_id: '',
			enabled: '',
			outbound_calls: '',
			show_number: '',
			hide_in_phonebook: '',
			ring_seconds: ''
		},
		validate: (v) => {
			const ring = v.ring_seconds.trim();
			return {
				ring_seconds:
					!ring || (/^\d+$/.test(ring) && Number(ring) <= 600) ? undefined : t('extensions.ring_invalid')
			};
		},
		submit: async (v) => {
			const change: ExtensionsChange = {};
			if (v.department_id) change.department_id = v.department_id;
			if (v.enabled) change.enabled = v.enabled === 'on';
			if (v.outbound_calls) change.outbound_calls = v.outbound_calls as OutboundCalls;
			if (v.show_number) change.show_number = v.show_number as ShowNumber;
			if (v.hide_in_phonebook) change.hide_in_phonebook = v.hide_in_phonebook === 'yes';
			if (v.ring_seconds.trim()) change.ring_seconds = Number(v.ring_seconds);
			const done = await updateExtensions(ids, change);
			toast.success(tn('extensions.changed_one', 'extensions.changed_other', done.changed));
			onsaved();
			onclose();
		}
	});

	const keep = $derived({ value: '', label: t('imports.no_change') });
	const touched = $derived(Object.values(form.values).some((x) => x.trim() !== ''));
</script>

<Sheet
	class="change-several-sheet"
	title={tn('extensions.change_title_one', 'extensions.change_title_other', ids.length)}
	status={form.status.message}
	statusTone={form.status.state === 'error' ? 'error' : 'neutral'}
	beforeclose={() => !form.busy}
	{onclose}
>
	<form id={form.id} onsubmit={form.onsubmit} novalidate>
		{#if departments.length > 1}
			<Field label={t('extensions.department')}>
				{#snippet children(f)}<Select
						{...f}
						options={[keep, ...departments.map((d) => ({ value: d.id, label: d.name }))]}
						bind:value={form.values.department_id}
					/>{/snippet}
			</Field>
		{/if}
		<Field label={t('extensions.filter_status')}>
			{#snippet children(f)}<Select
					{...f}
					options={[
						keep,
						{ value: 'on', label: t('extensions.status_on') },
						{ value: 'off', label: t('extensions.status_off') }
					]}
					bind:value={form.values.enabled}
				/>{/snippet}
		</Field>
		<Field label={t('extensions.outbound')} hint={t('extensions.outbound_hint')}>
			{#snippet children(f)}<Select
					{...f}
					options={[keep, ...OUTBOUND_CALLS.map((o) => ({ value: o, label: t(OUTBOUND_KEY[o]) }))]}
					bind:value={form.values.outbound_calls}
				/>{/snippet}
		</Field>
		<Field label={t('extensions.show_number')}>
			{#snippet children(f)}<Select
					{...f}
					options={[
						keep,
						{ value: 'department', label: t('extensions.show_number_department') },
						{ value: 'always', label: t('extensions.show_number_always') },
						{ value: 'never', label: t('extensions.show_number_never') }
					]}
					bind:value={form.values.show_number}
				/>{/snippet}
		</Field>
		<Field label={t('extensions.hide_in_phonebook')}>
			{#snippet children(f)}<Select
					{...f}
					options={[keep, { value: 'yes', label: t('phones.yes') }, { value: 'no', label: t('phones.no') }]}
					bind:value={form.values.hide_in_phonebook}
				/>{/snippet}
		</Field>
		<Field
			label={t('extensions.ring_seconds')}
			hint={t('extensions.ring_seconds_hint')}
			error={form.errors.ring_seconds}
		>
			{#snippet children(f)}<Input
					{...f}
					inputmode="numeric"
					placeholder={t('imports.no_change')}
					bind:value={form.values.ring_seconds}
				/>{/snippet}
		</Field>
	</form>
	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" type="submit" form={form.id} busy={form.busy} disabled={!touched}
			>{t('imports.change')}</Button
		>
	{/snippet}
</Sheet>
