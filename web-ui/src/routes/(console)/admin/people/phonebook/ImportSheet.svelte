<!--
  Import a CSV or vCard file into a department's company phonebook
  (POST /api/phonebook/import). What was left out, and why, stays in the
  sheet until it is closed.
-->
<script lang="ts">
	import type { Department } from '#lib/api/departments.ts';
	import { importPhonebook, type PhonebookImport } from '#lib/api/phonebook.ts';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { t, tn } from '#lib/i18n/i18n.svelte.ts';
	import { startDepartments } from '#lib/people/start-department.ts';
	import Button from '#lib/ui/Button.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FilePicker from '#lib/ui/FilePicker.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import { createForm, FormError } from '#lib/ui/form.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';

	interface Props {
		departments: readonly Department[];
		department: string;
		onclose: () => void;
		onsaved: () => void;
	}
	let { departments, department, onclose, onsaved }: Props = $props();

	let files = $state<FileList | null>(null);
	let done = $state.raw<PhonebookImport | null>(null);

	const imported = (n: number) =>
		tn('webcaller.contacts.imported_one', 'webcaller.contacts.imported_other', n, { count: formatNumber(n) });

	const mine = $derived(startDepartments('phonebook.edit', departments));
	const startDepartment = $derived(
		department && mine.list.some((d) => d.id === department)
			? department
			: mine.start || mine.list[0]?.id || ''
	);

	const form = createForm({
		initial: { department_id: '' },
		submit: async (v) => {
			const file = files?.[0];
			if (!file) throw new FormError(t('webcaller.contacts.import_choose'));
			const result = await importPhonebook('company', file, v.department_id || startDepartment);
			onsaved();
			if (result.skipped.length) {
				done = result;
				return;
			}
			toast.success(imported(result.created));
			onclose();
		}
	});
	const effectiveDepartment = $derived(form.values.department_id || startDepartment);
</script>

<Sheet
	class="phonebook-import-sheet"
	title={t('webcaller.contacts.import_company')}
	status={form.status.state === 'error' ? form.status.message : ''}
	statusTone="error"
	beforeclose={() => !form.busy}
	{onclose}
>
	{#if done}
		<p>{imported(done.created)}</p>
		<p>
			{tn('webcaller.contacts.skipped_one', 'webcaller.contacts.skipped_other', done.skipped.length, {
				count: formatNumber(done.skipped.length),
				line: done.skipped[0]?.line ?? 0,
				reason: done.skipped[0]?.message ?? ''
			})}
		</p>
	{:else}
		<form id={form.id} onsubmit={form.onsubmit} novalidate>
			{#if mine.list.length > 1}
				<Field label={t('users.department')}>
					{#snippet children(f)}<Select
							{...f}
							options={mine.list.map((d) => ({ value: d.id, label: d.name }))}
							bind:value={() => effectiveDepartment, (id) => (form.values.department_id = id)}
						/>{/snippet}
				</Field>
			{/if}
			<Field label={t('webcaller.contacts.import_file')} hint={t('webcaller.contacts.import_hint')}>
				{#snippet children(f)}<FilePicker
						{...f}
						accept=".csv,.vcf,text/csv,text/vcard"
						bind:files
					/>{/snippet}
			</Field>
		</form>
	{/if}
	{#snippet footer()}
		{#if done}
			<Button variant="primary" onclick={onclose}>{t('common.close')}</Button>
		{:else}
			<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
			<Button variant="primary" type="submit" form={form.id} busy={form.busy} disabled={!files?.length}
				>{t('webcaller.contacts.import_run')}</Button
			>
		{/if}
	{/snippet}
</Sheet>
