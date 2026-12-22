<!--
  One role (/roles/<key>, role.view), in two tabs (?tab=access for the
  second):

  - Permissions: the permissions the role may hold (its ceiling), grouped
    by area, each on or off. A built-in role starts from its defaults and
    keeps the difference as overrides; a custom role holds exactly what is
    on. Changed with role.edit by the owner or a system role that outranks
    the role; the owner role is fixed. One save for the tab (ChangesBar),
    with Undo in the toast.
  - Panel access: the level of each console section for the role
    (lib/people/PanelAccessEditor.svelte), its own save.

  A custom role can be renamed and, while no account holds it, deleted.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { ApiError } from '#lib/api/client.ts';
	import {
		deleteRole,
		getCatalog,
		getRole,
		getRolePanelAccess,
		listRoles,
		setRolePanelAccess,
		setRolePermissions,
		updateRole,
		type PermissionCatalog,
		type Role
	} from '#lib/api/roles.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import {
		NO_SECTION_KEY,
		PERMISSION_HINT_KEY,
		PERMISSION_KEY,
		ROLE_ABOUT_KEY,
		SECTION_KEY
	} from '#lib/people/labels.ts';
	import { groupPermissions, rankOf, roleName, undoPermissions } from '#lib/people/people.ts';
	import PanelAccessEditor from '#lib/people/PanelAccessEditor.svelte';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { setPageTitle } from '#lib/shell/page.svelte.ts';
	import { can, canWrite, session } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import DangerZone from '#lib/ui/DangerZone.svelte';
	import Facts from '#lib/ui/Facts.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import States from '#lib/ui/States.svelte';
	import Tabs from '#lib/ui/Tabs.svelte';
	import ChangesBar from '#lib/ui/settings/ChangesBar.svelte';
	import SettingRow from '#lib/ui/settings/SettingRow.svelte';
	import SettingsBody from '#lib/ui/settings/SettingsBody.svelte';
	import SettingsGroup from '#lib/ui/settings/SettingsGroup.svelte';
	import { SettingsDraft, saveAndConfirm } from '#lib/ui/settings/draft.svelte.ts';
	import { confirm, prompt } from '#lib/ui/dialogs.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';

	const allowed = can('role.view');
	const key = $derived(page.params.key ?? '');
	const tab = $derived(page.url.searchParams.get('tab') === 'access' ? 'access' : 'permissions');

	let role = $state.raw<Role | null>(null);
	let roles = $state.raw<Role[]>([]);
	let catalog = $state.raw<PermissionCatalog | null>(null);
	let loadError = $state<string | null>(null);
	let notFound = $state(false);

	const draft = new SettingsDraft<Record<string, boolean>>({});
	$effect(() => draft.track());

	function fill(r: Role) {
		role = r;
		draft.load(Object.fromEntries(r.ceiling.map((p) => [p, r.permissions.includes(p)])));
		draft.describe(Object.fromEntries(r.ceiling.map((p) => [p, { label: t(PERMISSION_KEY[p] ?? p) }])));
	}

	async function load() {
		try {
			const [r, c, all] = await Promise.all([getRole(key), getCatalog(), listRoles()]);
			catalog = c;
			roles = all;
			fill(r);
			loadError = null;
			notFound = false;
		} catch (err) {
			if (err instanceof ApiError && err.status === 404) notFound = true;
			else loadError = err instanceof Error && err.message ? err.message : t('roles.load_failed');
		}
	}

	$effect(() => {
		if (!allowed) return;
		void key;
		untrack(() => {
			role = null;
			void load();
		});
	});

	$effect(() => setPageTitle(role?.name ?? null));

	/** Changed only by the owner or a system role above it; the owner role never */
	const editable = $derived(
		!!role &&
			canWrite('role.edit') &&
			role.key !== 'owner' &&
			(session.isOwner || role.rank < rankOf(session.user?.role ?? '', roles))
	);

	const groups = $derived(catalog && role ? groupPermissions(catalog, role.ceiling) : []);

	function goTab(next: string) {
		const url = link(
			`/admin/people/roles/${encodeURIComponent(key)}${next === 'access' ? '?tab=access' : ''}`
		);
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(url, { replace: true, reset: false });
	}

	async function save() {
		if (!role) return;
		const target = role.key;
		await saveAndConfirm(
			draft,
			async () => {
				const list = Object.entries(draft.values)
					.filter(([, on]) => on)
					.map(([p]) => p);
				fill(await withStepUp(() => setRolePermissions(target, list)));
			},
			{
				undo: async (changes) => {
					fill(
						await withStepUp(() =>
							setRolePermissions(target, undoPermissions(role?.permissions ?? [], changes))
						)
					);
				}
			}
		);
	}

	async function rename() {
		if (!role) return;
		const name = await prompt({
			title: t('roles.rename_title'),
			label: t('roles.name'),
			value: role.name,
			required: true,
			confirmLabel: t('roles.rename')
		});
		if (name === null || !name.trim() || name.trim() === role.name) return;
		try {
			fill(await updateRole(role.key, { name: name.trim(), description: role.description }));
			toast.success(t('roles.renamed_done', { name: name.trim() }));
		} catch (err) {
			toast.error(failureText(err, t('roles.action_failed')) ?? '');
		}
	}

	async function remove() {
		if (!role) return;
		const ok = await confirm({
			title: t('roles.delete_title'),
			message: t('roles.delete_confirm', { name: role.name }),
			confirmLabel: t('roles.delete'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		try {
			await deleteRole(role.key);
			toast.success(t('roles.deleted_done', { name: role.name }));
			// eslint-disable-next-line svelte/no-navigation-without-resolve
			void goto(link('/admin/people/roles'));
		} catch (err) {
			toast.error(failureText(err, t('roles.action_failed')) ?? '');
		}
	}

	const facts = $derived(
		role
			? [
					{ label: t('roles.key'), value: role.key },
					{
						label: t('roles.kind'),
						value: role.scope === 'system' ? t('roles.kind_system') : t('roles.kind_department')
					},
					...(role.custom ? [{ label: t('roles.base'), value: roleName(role.base_role, roles, t) }] : []),
					{ label: t('roles.accounts'), value: role.accounts }
				]
			: []
	);
	const tabs = $derived([
		{ id: 'permissions', label: t('roles.tab_permissions') },
		{ id: 'access', label: t('roles.tab_access') }
	]);
</script>

{#if !allowed}
	<NoAccess />
{:else if notFound}
	<div class="page">
		<div class="page-head"><h1>{t('roles.not_found_title')}</h1></div>
		<p>{t('roles.not_found')}</p>
		<p><Button href={link('/admin/people/roles')} icon={ICONS.open}>{t('roles.back_to_list')}</Button></p>
	</div>
{:else if loadError}
	<div class="page"><States kind="error" message={loadError} onretry={() => void load()} /></div>
{:else if !role}
	<div class="page"><States kind="loading" message={t('roles.loading_one')} /></div>
{:else}
	<div class="page role-page">
		<div class="page-head">
			<h1>{role.name}</h1>
			{#if role.custom && editable}
				<div class="page-actions">
					<Button class="rename-role" icon={ICONS.rename} onclick={() => void rename()}
						>{t('roles.rename')}</Button
					>
				</div>
			{/if}
			<p class="page-description">
				{role.description || (ROLE_ABOUT_KEY[role.key] ? t(ROLE_ABOUT_KEY[role.key] ?? '') : '')}
			</p>
		</div>
		<Facts items={facts} />

		<Tabs {tabs} value={tab} label={t('roles.tabs_label')} onchange={goTab} />

		{#if tab === 'permissions'}
			<SettingsBody saveModel={editable ? 'draft' : 'none'}>
				{#snippet top()}
					{#if role?.key === 'owner'}
						<Notice message={t('roles.owner_fixed')} />
					{:else if !editable}
						<Notice message={t('roles.read_only')} />
					{:else}
						<p class="note">
							{role?.custom ? t('roles.custom_note') : t('roles.built_in_note')}
						</p>
					{/if}
				{/snippet}
				{#each groups as g (g.section)}
					<SettingsGroup
						id={`area-${g.section || 'other'}`}
						title={g.section ? t(SECTION_KEY[g.section] ?? g.section) : t(NO_SECTION_KEY)}
					>
						{#each g.permissions as p (p.name)}
							<SettingRow
								id={`perm-${p.name.replace('.', '-')}`}
								label={t(PERMISSION_KEY[p.name] ?? p.name)}
								help={p.system
									? t('roles.system_permission')
									: PERMISSION_HINT_KEY[p.name] && t(PERMISSION_HINT_KEY[p.name]!)}
								keyName={p.name}
								checked={draft.values[p.name] ?? false}
								disabled={!editable}
								changed={draft.isChanged(p.name)}
								onchange={(on) => draft.set(p.name, on)}
							/>
						{/each}
					</SettingsGroup>
				{/each}
				{#snippet bar()}{#if editable}<ChangesBar {draft} onsave={save} />{/if}{/snippet}
			</SettingsBody>
		{:else}
			<section class="section" aria-labelledby="role-access-title">
				<h2 id="role-access-title" class="sr-only">{t('access.title')}</h2>
				<p class="note">{t('access.role_note')}</p>
				{#if role.key === 'owner'}
					<Notice message={t('access.owner_never')} />
				{:else}
					<PanelAccessEditor
						id="role-access"
						load={() => getRolePanelAccess(key)}
						save={editable ? (rows) => withStepUp(() => setRolePanelAccess(key, rows)) : undefined}
					/>
				{/if}
			</section>
		{/if}

		{#if role.custom && editable}
			<DangerZone
				title={t('roles.danger_title')}
				rows={[
					{
						title: t('roles.delete'),
						consequence: role.accounts ? t('roles.delete_in_use') : t('roles.delete_consequence'),
						action: t('roles.delete_menu'),
						disabled: role.accounts > 0,
						onclick: () => void remove()
					}
				]}
			/>
		{/if}
	</div>
	<StepUpHost />
{/if}

<style>
	.note {
		margin: 0;
		color: var(--text-muted);
		max-width: var(--measure);
	}
	.page > p {
		margin: 0;
	}
</style>
