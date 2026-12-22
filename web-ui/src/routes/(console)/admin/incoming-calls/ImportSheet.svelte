<!--
  Import numbers from a CSV file (number.edit, POST /api/dids/import):
  number, name, trunk, department and destination, the last three by name
  or internal number. Rows without a line or department take the ones
  chosen here (lib/imports/ImportSheet.svelte).
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import type { Department } from '#lib/api/departments.ts';
	import { importDIDs, type ImportedDID } from '#lib/api/imports.ts';
	import type { Trunk } from '#lib/api/trunks.ts';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import ImportSheet from '#lib/imports/ImportSheet.svelte';
	import { MAX_IMPORT_ROWS } from '#lib/imports/imports.ts';
	import Empty from '#lib/ui/Empty.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Select from '#lib/ui/Select.svelte';
	import type { Column } from '#lib/ui/table.ts';

	interface Props {
		trunks: Trunk[];
		departments: Department[];
		/** The trunk the list shows, if one */
		trunkId?: string;
		onclose: () => void;
		onsaved: () => void;
	}

	let { trunks, departments, trunkId = '', onclose, onsaved }: Props = $props();

	let trunk = $state(untrack(() => trunkId || trunks[0]?.id || ''));
	let department = $state('');

	const columns = $derived<Column<ImportedDID>[]>([
		{ id: 'number', label: t('numbers.number'), cell: numberCell, class: 'col-nowrap' },
		{ id: 'name', label: t('numbers.name'), cell: nameCell },
		{ id: 'trunk', label: t('numbers.trunk'), cell: trunkCell },
		...(departments.length > 1
			? [{ id: 'department', label: t('numbers.department'), cell: departmentCell }]
			: []),
		{ id: 'destination', label: t('numbers.destination'), cell: destinationCell }
	]);
</script>

{#snippet numberCell(r: ImportedDID)}{#if r.number}<bdi dir="ltr">{r.number}</bdi>{:else}<Empty
		/>{/if}{/snippet}
{#snippet nameCell(r: ImportedDID)}{#if r.name}{r.name}{:else}<Empty />{/if}{/snippet}
{#snippet trunkCell(r: ImportedDID)}{#if r.trunk}{r.trunk}{:else}<Empty />{/if}{/snippet}
{#snippet departmentCell(r: ImportedDID)}{#if r.department}{r.department}{:else}<Empty />{/if}{/snippet}
{#snippet destinationCell(r: ImportedDID)}{#if r.destination}{r.destination}{:else}<Empty />{/if}{/snippet}

<ImportSheet
	title={t('numbers.import_title')}
	intro={t('numbers.import_intro', { max: formatNumber(MAX_IMPORT_ROWS) })}
	{columns}
	dependsOn={`${trunk} ${department}`}
	send={(file, mode) =>
		importDIDs(file, { ...mode, trunk_id: trunk || undefined, department_id: department || undefined })}
	{onclose}
	{onsaved}
>
	{#snippet controls()}
		{#if trunks.length}
			<Field label={t('numbers.import_trunk')}>
				{#snippet children(f)}<Select
						{...f}
						options={trunks.map((x) => ({ value: x.id, label: x.name }))}
						bind:value={trunk}
					/>{/snippet}
			</Field>
		{/if}
		{#if departments.length > 1}
			<Field label={t('extensions.import_department')}>
				{#snippet children(f)}<Select
						{...f}
						options={[
							{ value: '', label: t('numbers.department_default') },
							...departments.map((d) => ({ value: d.id, label: d.name }))
						]}
						bind:value={department}
					/>{/snippet}
			</Field>
		{/if}
	{/snippet}
</ImportSheet>
