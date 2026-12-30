<!--
  Import extensions from a CSV file (extension.edit) in the column layout
  of 3CX's user export: a file from 3CX or from Export CSV here
  (POST /api/extensions/import, lib/imports/ImportSheet.svelte).
-->
<script lang="ts">
	import type { Department } from '#lib/api/departments.ts';
	import { importExtensions, type ImportedExtension } from '#lib/api/imports.ts';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import ImportSheet from '#lib/imports/ImportSheet.svelte';
	import { MAX_IMPORT_ROWS } from '#lib/imports/imports.ts';
	import { startDepartments } from '#lib/people/start-department.ts';
	import Empty from '#lib/ui/Empty.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Select from '#lib/ui/Select.svelte';
	import type { Column } from '#lib/ui/table.ts';

	interface Props {
		departments: readonly Department[];
		onclose: () => void;
		onsaved: () => void;
	}

	let { departments, onclose, onsaved }: Props = $props();

	const mine = $derived(startDepartments('extension.edit', departments));
	let picked = $state('');
	const department = $derived(picked || mine.start || mine.list[0]?.id || '');

	const columns = $derived<Column<ImportedExtension>[]>([
		{ id: 'number', label: t('extensions.col_number'), cell: numberCell, class: 'col-nowrap' },
		{ id: 'name', label: t('extensions.col_name'), cell: nameCell, minWidth: '10rem' },
		{ id: 'department', label: t('extensions.col_department'), cell: departmentCell },
		{ id: 'dids', label: t('extensions.col_dids'), cell: didsCell }
	]);
</script>

{#snippet numberCell(r: ImportedExtension)}{#if r.number}{r.number}{:else}<Empty />{/if}{/snippet}
{#snippet nameCell(r: ImportedExtension)}
	{#if r.name}{r.name}{:else}<Empty />{/if}
	{#if r.person && r.person !== r.name}<span class="sub">{r.person}</span>{/if}
{/snippet}
{#snippet departmentCell(r: ImportedExtension)}{r.department}{/snippet}
{#snippet didsCell(r: ImportedExtension)}{#if r.dids.length}<bdi dir="ltr">{r.dids.join(', ')}</bdi
		>{:else}<Empty />{/if}{/snippet}

<ImportSheet
	title={t('extensions.import_title')}
	intro={t('extensions.import_intro', { max: formatNumber(MAX_IMPORT_ROWS) })}
	{columns}
	dependsOn={department}
	send={(file, mode) => importExtensions(file, { ...mode, department_id: department || undefined })}
	{onclose}
	{onsaved}
>
	{#snippet controls()}
		{#if mine.list.length > 1}
			<Field label={t('extensions.import_department')} hint={t('extensions.import_department_hint')}>
				{#snippet children(f)}<Select
						{...f}
						options={mine.list.map((d) => ({ value: d.id, label: d.name }))}
						bind:value={() => department, (id) => (picked = id)}
					/>{/snippet}
			</Field>
		{/if}
	{/snippet}
</ImportSheet>

<style>
	.sub {
		display: block;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
</style>
