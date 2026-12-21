<!--
  A department's own limits of outside calls
  (PUT /api/security/call-limits/departments/{id}). Each limit either
  follows the server's value or has the department's own; a switch per
  limit says which. Saving with every switch on the server's value
  removes the department's own limits.
-->
<script lang="ts">
	import {
		saveDepartmentLimits,
		type CallLimits,
		type CallLimitsAnswer,
		type Country,
		type DepartmentLimits
	} from '#lib/api/security.ts';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import Switch from '#lib/ui/Switch.svelte';
	import CountryPicker from './CountryPicker.svelte';
	import {
		toDepartmentLimits,
		toDepartmentValues,
		toLimitValues,
		type DepartmentValues
	} from './security.ts';

	let {
		departmentName,
		own,
		server,
		countries,
		onclose,
		onsaved
	}: {
		departmentName: string;
		own: DepartmentLimits;
		server: CallLimits;
		countries: readonly Country[];
		onclose: () => void;
		onsaved: (a: CallLimitsAnswer) => void;
	} = $props();

	type NumberField = Exclude<keyof DepartmentValues, 'allowed_countries'>;
	// svelte-ignore state_referenced_locally
	let values = $state<DepartmentValues>(toDepartmentValues(own));
	// svelte-ignore state_referenced_locally
	const serverValues = toLimitValues(server);
	let busy = $state(false);
	let message = $state('');

	const numberFields: { field: NumberField; label: string; hint: string }[] = [
		{ field: 'max_outbound_calls', label: 'security.max_outbound_calls', hint: 'security.zero_no_limit' },
		{ field: 'max_call_minutes', label: 'security.max_call_minutes', hint: 'security.zero_no_limit' },
		{
			field: 'max_internal_call_minutes',
			label: 'security.max_internal_call_minutes',
			hint: 'security.zero_no_limit'
		},
		{ field: 'daily_national_minutes', label: 'security.daily_national', hint: 'security.zero_no_limit' },
		{ field: 'daily_mobile_minutes', label: 'security.daily_mobile', hint: 'security.zero_no_limit' },
		{
			field: 'daily_international_minutes',
			label: 'security.daily_international',
			hint: 'security.zero_no_limit'
		}
	];

	function serverText(field: NumberField): string {
		return t('security.server_value', { value: formatNumber(Number(serverValues[field] ?? 0)) });
	}

	async function save() {
		busy = true;
		message = '';
		try {
			const id = own.department_id;
			const body = toDepartmentLimits(values);
			onsaved(await withStepUp(() => saveDepartmentLimits(id, body)));
		} catch (err) {
			message = failureText(err, t('security.dept_failed')) ?? '';
		} finally {
			busy = false;
		}
	}
</script>

<Sheet
	open
	title={t('security.dept_sheet_title', { name: departmentName })}
	{onclose}
	beforeclose={() => !busy}
>
	<div class="dept-form">
		<Switch
			label={t('security.dept_own_countries')}
			checked={values.allowed_countries !== null}
			onchange={(e) =>
				(values.allowed_countries = e.currentTarget.checked ? [...serverValues.allowed_countries] : null)}
		/>
		{#if values.allowed_countries !== null}
			<Field label={t('security.allowed_countries')} hint={t('security.allowed_countries_help')}>
				{#snippet children(f)}
					<CountryPicker
						id={f.id}
						describedby={f.describedby}
						{countries}
						selected={values.allowed_countries ?? []}
						onchange={(codes) => (values.allowed_countries = codes)}
					/>
				{/snippet}
			</Field>
		{/if}
		{#each numberFields as nf (nf.field)}
			<div class="limit">
				<Switch
					label={t(nf.label)}
					hint={values[nf.field] === null ? serverText(nf.field) : t('security.dept_own_value')}
					checked={values[nf.field] !== null}
					onchange={(e) =>
						(values[nf.field] = e.currentTarget.checked ? Number(serverValues[nf.field] ?? 0) : null)}
				/>
				{#if values[nf.field] !== null}
					<Field label={t(nf.label)} hint={t(nf.hint)}>
						{#snippet children(f)}
							<Input
								id={f.id}
								describedby={f.describedby}
								type="number"
								width="short"
								min={0}
								value={values[nf.field]}
								oninput={(e) => (values[nf.field] = Number(e.currentTarget.value))}
							/>
						{/snippet}
					</Field>
				{/if}
			</div>
		{/each}
		<FormStatus {message} tone="error" />
	</div>
	{#snippet footer()}
		<Button onclick={onclose} disabled={busy}>{t('common.cancel')}</Button>
		<Button variant="primary" {busy} onclick={() => void save()}>{t('security.save')}</Button>
	{/snippet}
</Sheet>

<style>
	.dept-form,
	.limit {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
	}
	.dept-form {
		gap: var(--space-4);
	}
</style>
