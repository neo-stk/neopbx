<!--
  Import people from a CSV file (account.create, POST /api/users/import):
  each row becomes an account with a one-time password link, mailed when
  the server can send mail and the switch is on. A file from 3CX's user export works too. After
  the import the page shows the links that were not mailed
  (ImportedLinksDialog).
-->
<script lang="ts">
	import type { Department } from '#lib/api/departments.ts';
	import { importUsers, type ImportedUser } from '#lib/api/imports.ts';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import ImportSheet from '#lib/imports/ImportSheet.svelte';
	import { MAX_IMPORT_ROWS } from '#lib/imports/imports.ts';
	import { startDepartments } from '#lib/people/start-department.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import Empty from '#lib/ui/Empty.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Switch from '#lib/ui/Switch.svelte';
	import type { Column } from '#lib/ui/table.ts';

	interface Props {
		departments: readonly Department[];
		onclose: () => void;
		onsaved: (people: ImportedUser[]) => void;
	}

	let { departments, onclose, onsaved }: Props = $props();

	const mine = $derived(startDepartments('account.create', departments));
	let picked = $state('');
	const department = $derived(picked || mine.start || mine.list[0]?.id || '');
	let mail = $state(true);

	const columns = $derived<Column<ImportedUser>[]>([
		{ id: 'name', label: t('extensions.col_name'), cell: nameCell, minWidth: '10rem' },
		{ id: 'username', label: t('users.username'), cell: usernameCell },
		{ id: 'department', label: t('users.department'), cell: departmentCell },
		{ id: 'role', label: t('users.role'), cell: roleCell }
	]);
</script>

{#snippet nameCell(r: ImportedUser)}
	{#if r.name}{r.name}{:else}<Empty />{/if}
	{#if r.email}<span class="sub">{r.email}</span>{/if}
{/snippet}
{#snippet usernameCell(r: ImportedUser)}{#if r.username}{r.username}{:else}<Empty />{/if}{/snippet}
{#snippet departmentCell(r: ImportedUser)}{#if r.department}{r.department}{:else}<Empty />{/if}{/snippet}
{#snippet roleCell(r: ImportedUser)}{#if r.role}{r.role}{:else}<Empty />{/if}{/snippet}

<ImportSheet
	title={t('people.import_title')}
	intro={t('people.import_intro', { max: formatNumber(MAX_IMPORT_ROWS) })}
	{columns}
	dependsOn={`${department} ${mail}`}
	send={(file, mode) =>
		importUsers(file, {
			...mode,
			department_id: department || undefined,
			...(mail ? {} : { send_mail: false })
		})}
	{onclose}
	onsaved={(answer) => onsaved(answer.rows)}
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
		{#if session.mailReady}
			<Switch label={t('people.import_mail')} hint={t('people.import_mail_hint')} bind:checked={mail} />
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
