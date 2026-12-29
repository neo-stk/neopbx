<!--
  Roles (/roles, role.view): the built-in roles and the custom roles, with
  their kind (system or department), how many permissions they hold and
  how many accounts have them. A click opens the role's page with its
  permissions and panel access. New role (role.edit) makes a custom role
  from a base role. The side column says what each built-in role is for.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { goto } from '$app/navigation';
	import { ApiError } from '#lib/api/client.ts';
	import { listRoles, type Role } from '#lib/api/roles.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import { ROLE_ABOUT_KEY } from '#lib/people/labels.ts';
	import { sortRoles } from '#lib/people/people.ts';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { can, canWrite } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Empty from '#lib/ui/Empty.svelte';
	import ReadOnlyHint from '#lib/ui/ReadOnlyHint.svelte';
	import Table from '#lib/ui/Table.svelte';
	import Tag from '#lib/ui/Tag.svelte';
	import type { Column } from '#lib/ui/table.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import CreateRoleDialog from './CreateRoleDialog.svelte';

	const allowed = can('role.view');
	const canEdit = canWrite('role.edit');

	let roles = $state.raw<Role[]>([]);
	let loading = $state(true);
	let loadError = $state<string | null>(null);

	async function load() {
		loading = true;
		try {
			roles = sortRoles(await listRoles());
			loadError = null;
		} catch (err) {
			loadError = err instanceof ApiError && err.status === 403 ? err.message : t('roles.list_failed');
		} finally {
			loading = false;
		}
	}

	$effect(() => {
		if (!allowed) return;
		untrack(() => void load());
	});

	let creating = $state(false);

	function openRow(r: Role) {
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(link(`/admin/people/roles/${encodeURIComponent(r.key)}`));
	}

	const columns = $derived<Column<Role>[]>([
		{ id: 'name', label: t('roles.name'), cell: nameCell, primary: true, minWidth: '12rem' },
		{ id: 'kind', label: t('roles.kind'), cell: kindCell },
		{ id: 'permissions', label: t('roles.permissions'), cell: permissionsCell, align: 'num' },
		{ id: 'accounts', label: t('roles.accounts'), cell: accountsCell, align: 'num' },
		{ id: 'description', label: t('roles.description'), cell: descriptionCell }
	]);
</script>

{#snippet nameCell(r: Role)}{r.name}{#if r.custom}
		<Tag label={t('roles.custom')} />{/if}{/snippet}
{#snippet kindCell(r: Role)}{r.scope === 'system'
		? t('roles.kind_system')
		: t('roles.kind_department')}{/snippet}
{#snippet permissionsCell(r: Role)}{r.permissions.length}{/snippet}
{#snippet accountsCell(r: Role)}{r.accounts}{/snippet}
{#snippet descriptionCell(r: Role)}{#if r.description}{r.description}{:else if ROLE_ABOUT_KEY[r.key]}{t(
			ROLE_ABOUT_KEY[r.key] ?? ''
		)}{:else}<Empty />{/if}{/snippet}

{#if !allowed}
	<NoAccess />
{:else}
	<div class="page page-wide roles-page">
		<div class="page-head">
			<h1>{t('server.nav.roles')}</h1>
			{#if canEdit}
				<div class="page-actions">
					<Button class="add-role" variant="primary" icon={ICONS.add} onclick={() => (creating = true)}
						>{t('roles.create_menu')}</Button
					>
				</div>
			{/if}
		</div>
		<ReadOnlyHint writes={['role.edit']} />

		<section class="section" aria-labelledby="roles-title">
			<h2 id="roles-title" class="sr-only">{t('server.nav.roles')}</h2>
			<Table
				rows={roles}
				{columns}
				key={(r) => r.key}
				label={t('server.nav.roles')}
				onrowclick={openRow}
				loading={loading && !roles.length}
				loadingText={t('roles.loading')}
				error={loadError}
				onretry={() => void load()}
				emptyText={t('roles.empty')}
			/>
			<p class="section-note">{t('roles.rank_note')}</p>
		</section>
	</div>

	{#if creating}
		<CreateRoleDialog
			{roles}
			onclose={() => (creating = false)}
			oncreated={(r) => {
				creating = false;
				toast.success(t('roles.created_done', { name: r.name }));
				openRow(r);
			}}
		/>
	{/if}
{/if}
