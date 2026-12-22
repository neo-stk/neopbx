<!--
  The password links of imported people that did not go out by mail, each
  with Copy. The server keeps only their hash: closing the dialog forgets
  them, and Password link in a person's row makes a new one.
-->
<script lang="ts">
	import type { ImportedUser } from '#lib/api/imports.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Table from '#lib/ui/Table.svelte';
	import ValueCopy from '#lib/ui/ValueCopy.svelte';
	import type { Column } from '#lib/ui/table.ts';

	let { people, onclose }: { people: ImportedUser[]; onclose: () => void } = $props();

	const columns = $derived<Column<ImportedUser>[]>([
		{ id: 'name', label: t('extensions.col_name'), cell: nameCell },
		{ id: 'username', label: t('users.username'), cell: usernameCell },
		{ id: 'link', label: t('users.link_label'), cell: linkCell }
	]);
</script>

{#snippet nameCell(p: ImportedUser)}{p.name || p.username}{/snippet}
{#snippet usernameCell(p: ImportedUser)}{p.username}{/snippet}
{#snippet linkCell(p: ImportedUser)}<ValueCopy
		value={p.password_link?.url ?? ''}
		mono
		label={t('users.link_label')}
	/>{/snippet}

<Dialog class="imported-links-dialog" size="large" title={t('people.links_title')} {onclose}>
	<Notice tone="warning" message={t('people.links_once')} />
	<Table rows={people} {columns} key={(p) => p.id} label={t('people.links_title')} />
	{#snippet footer()}
		<Button variant="primary" onclick={onclose}>{t('users.done')}</Button>
	{/snippet}
</Dialog>
