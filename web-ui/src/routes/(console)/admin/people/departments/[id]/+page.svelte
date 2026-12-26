<!--
  One department (/departments/<id>, department.view): its settings and its
  members with their role here.

  - Edit (department.edit): the sheet of the list page.
  - Presence (lib/presence/PresenceRules.svelte): who may pick up its
    calls and which departments also see its presence.
  - Members (department.members): add an account, change a member's role,
    remove a member. Roles below one's own rank only; nobody changes their
    own membership. The server decides and says why when it refuses.
  - Delete (department.delete): only an empty department that is not the
    default one, apart at the end.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { getAccountSettings } from '#lib/api/accountSettings.ts';
	import { ApiError } from '#lib/api/client.ts';
	import {
		deleteDepartment,
		getDepartment,
		listMembers,
		removeMember,
		setMember,
		type Department,
		type Member
	} from '#lib/api/departments.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import MultiCompanyLine from '#lib/people/MultiCompanyLine.svelte';
	import { assignableRoles, roleName } from '#lib/people/people.ts';
	import { roleList } from '#lib/people/roles-cache.svelte.ts';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { setPageTitle } from '#lib/shell/page.svelte.ts';
	import { can, canWrite, session } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import DangerZone from '#lib/ui/DangerZone.svelte';
	import Facts from '#lib/ui/Facts.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Pagination from '#lib/ui/Pagination.svelte';
	import Select from '#lib/ui/Select.svelte';
	import States from '#lib/ui/States.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Table from '#lib/ui/Table.svelte';
	import Time from '#lib/ui/Time.svelte';
	import User from '#lib/ui/User.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import type { Column } from '#lib/ui/table.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import DepartmentSheet from '../DepartmentSheet.svelte';
	import AddMemberDialog from './AddMemberDialog.svelte';
	import PresenceRules from '#lib/presence/PresenceRules.svelte';

	const PAGE_SIZE = 50;

	const allowed = can('department.view');
	const id = $derived(page.params.id ?? '');
	const meId = session.user?.id ?? '';
	const canEdit = canWrite('department.edit');
	const canMembers = canWrite('department.members');
	const canDelete = canWrite('department.delete');

	let department = $state.raw<Department | null>(null);
	let loadError = $state<string | null>(null);
	let notFound = $state(false);

	async function load() {
		try {
			department = await getDepartment(id);
			loadError = null;
			notFound = false;
		} catch (err) {
			if (err instanceof ApiError && err.status === 404) notFound = true;
			else loadError = err instanceof Error && err.message ? err.message : t('departments.load_failed');
		}
	}

	/* ── Members, a page at a time ── */

	let memberPage = $state(1);
	let members = $state.raw<Member[]>([]);
	let memberTotal = $state(0);
	let membersLoading = $state(true);
	let membersError = $state<string | null>(null);
	let line = $state<{ message: string; tone: 'ok' | 'error' | 'neutral' }>({ message: '', tone: 'neutral' });

	async function loadMembers() {
		membersLoading = true;
		try {
			const result = await listMembers(id, { limit: PAGE_SIZE, offset: (memberPage - 1) * PAGE_SIZE });
			members = result.items;
			memberTotal = result.total;
			membersError = null;
			if (!members.length && memberTotal && memberPage > 1) {
				memberPage = Math.ceil(memberTotal / PAGE_SIZE);
				void loadMembers();
			}
		} catch (err) {
			membersError = err instanceof Error && err.message ? err.message : t('departments.members_failed');
		} finally {
			membersLoading = false;
		}
	}

	$effect(() => {
		if (!allowed) return;
		void id;
		untrack(() => {
			department = null;
			memberPage = 1;
			void load();
			void loadMembers();
			void roleList.load();
		});
	});

	$effect(() => setPageTitle(department?.name ?? null));

	let multiCompany = $state<boolean | null>(null);
	$effect(() => {
		if (!allowed || !can('server.config')) return;
		getAccountSettings().then(
			(s) => (multiCompany = s.multi_company),
			() => (multiCompany = null)
		);
	});

	let editing = $state(false);
	let adding = $state(false);
	let busy = $state('');

	const roleOptions = $derived(
		assignableRoles(roleList.list, { role: session.user?.role ?? '', isOwner: session.isOwner }).map((r) => ({
			value: r.key,
			label: roleName(r.key, roleList.list, t)
		}))
	);

	async function changeRole(m: Member, role: string) {
		if (!department || role === m.role) return;
		const d = department;
		busy = m.user_id;
		try {
			await withStepUp(() => setMember(d.id, m.user_id, role));
			line = {
				message: t('departments.role_changed', {
					name: m.display_name,
					role: roleName(role, roleList.list, t)
				}),
				tone: 'ok'
			};
			await loadMembers();
		} catch (err) {
			line = { message: failureText(err, t('departments.action_failed')) ?? '', tone: 'error' };
			await loadMembers();
		} finally {
			busy = '';
		}
	}

	async function remove(m: Member) {
		if (!department) return;
		const d = department;
		const ok = await confirm({
			title: t('departments.remove_member_title'),
			message: t('departments.remove_member_confirm', { name: m.display_name, department: department.name }),
			confirmLabel: t('departments.remove_member'),
			danger: true
		});
		if (!ok) return;
		try {
			await withStepUp(() => removeMember(d.id, m.user_id));
			line = { message: t('departments.member_removed', { name: m.display_name }), tone: 'ok' };
			void load();
			void loadMembers();
		} catch (err) {
			line = { message: failureText(err, t('departments.action_failed')) ?? '', tone: 'error' };
		}
	}

	async function removeDepartment() {
		if (!department) return;
		const ok = await confirm({
			title: t('departments.delete_title'),
			message: t('departments.delete_confirm', { name: department.name }),
			confirmLabel: t('departments.delete'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		busy = 'delete';
		try {
			await deleteDepartment(department.id);
			toast.success(t('departments.deleted_done', { name: department.name }));
			// eslint-disable-next-line svelte/no-navigation-without-resolve
			void goto(link('/admin/people/departments'));
		} catch (err) {
			toast.error(failureText(err, t('departments.action_failed')) ?? '');
		} finally {
			busy = '';
		}
	}

	const languageName = (code: string) =>
		(session.raw?.lang.available ?? []).find((l) => l.code === code)?.native ?? code;

	const facts = $derived(
		department
			? [
					{
						label: t('departments.language'),
						value: languageName(department.language),
						empty: t('departments.language_default')
					},
					{
						label: t('departments.time_zone'),
						value: department.time_zone.replace(/_/g, ' '),
						empty: t('departments.zone_default')
					},
					{
						label: t('departments.range_title'),
						value: department.number_range_start
							? t('departments.range_text', {
									start: department.number_range_start,
									end: department.number_range_end
								})
							: ''
					},
					{ label: t('departments.published_col'), value: publishedFact },
					{ label: t('departments.created'), value: createdFact }
				]
			: []
	);

	const columns = $derived<Column<Member>[]>([
		{ id: 'name', label: t('departments.member'), cell: nameCell, primary: true, minWidth: '12rem' },
		{ id: 'role', label: t('users.role'), cell: roleCell, minWidth: '9rem' },
		{ id: 'since', label: t('departments.member_since'), cell: sinceCell, class: 'col-nowrap' },
		...(canMembers
			? [
					{
						id: 'actions',
						label: t('users.actions'),
						labelHidden: true,
						cell: actionsCell,
						align: 'actions' as const
					}
				]
			: [])
	]);
</script>

{#snippet publishedFact()}<Status
		tone={department?.published ? 'good' : 'neutral'}
		label={department?.published ? t('departments.published_yes') : t('departments.published_no')}
	/>{/snippet}
{#snippet createdFact()}<Time value={department?.created_at} relative={false} kind="date" />{/snippet}

{#snippet nameCell(m: Member)}<User user={m} avatar />{/snippet}
{#snippet roleCell(m: Member)}
	{#if canMembers && m.user_id !== meId && roleOptions.some((o) => o.value === m.role)}
		<Select
			small
			class="member-role"
			aria-label={t('departments.role_of', { name: m.display_name })}
			options={roleOptions}
			value={m.role}
			disabled={busy === m.user_id}
			onchange={(e) => void changeRole(m, e.currentTarget.value)}
		/>
	{:else}
		{roleName(m.role, roleList.list, t)}
	{/if}
{/snippet}
{#snippet sinceCell(m: Member)}<Time value={m.created_at} relative={false} kind="date" />{/snippet}
{#snippet actionsCell(m: Member)}
	{#if m.user_id !== meId}
		<MenuButton kebab label={t('departments.member_actions', { name: m.display_name })}>
			<MenuItem
				icon={ICONS.open}
				onselect={() => {
					// eslint-disable-next-line svelte/no-navigation-without-resolve
					void goto(link(`/admin/people/users/${encodeURIComponent(m.user_id)}`));
				}}>{t('departments.open_account')}</MenuItem
			>
			<MenuItem class="act-remove" icon={ICONS.unlink} danger onselect={() => void remove(m)}
				>{t('departments.remove_member_menu')}</MenuItem
			>
		</MenuButton>
	{/if}
{/snippet}

{#if !allowed}
	<NoAccess />
{:else if notFound}
	<div class="page">
		<div class="page-head"><h1>{t('departments.not_found_title')}</h1></div>
		<p>{t('departments.not_found')}</p>
		<p>
			<Button href={link('/admin/people/departments')} icon={ICONS.open}
				>{t('departments.back_to_list')}</Button
			>
		</p>
	</div>
{:else if loadError}
	<div class="page"><States kind="error" message={loadError} onretry={() => void load()} /></div>
{:else if !department}
	<div class="page"><States kind="loading" message={t('departments.loading_one')} /></div>
{:else}
	<div class="page department-page">
		<div class="page-head">
			<h1>{department.name}</h1>
			{#if canEdit}
				<div class="page-actions">
					<Button class="edit-department" variant="primary" icon={ICONS.edit} onclick={() => (editing = true)}
						>{t('departments.edit')}</Button
					>
				</div>
			{/if}
			{#if department.is_default}
				<p class="page-description">{t('departments.default_description')}</p>
			{/if}
		</div>
		{#if multiCompany !== null}<MultiCompanyLine on={multiCompany} />{/if}

		<section class="section" aria-labelledby="department-facts-title">
			<h2 id="department-facts-title">{t('departments.facts_title')}</h2>
			<Facts items={facts} />
		</section>

		<section class="section" id="members" aria-labelledby="department-members-title">
			<div class="section-head">
				<h2 id="department-members-title">{t('departments.members')}</h2>
				{#if canMembers}
					<Button class="add-member" size="sm" icon={ICONS.add} onclick={() => (adding = true)}
						>{t('departments.add_member_menu')}</Button
					>
				{/if}
			</div>
			<Table
				rows={members}
				{columns}
				key={(m) => m.user_id}
				label={t('departments.members')}
				loading={membersLoading && !members.length}
				loadingText={t('departments.members_loading')}
				error={membersError}
				onretry={() => void loadMembers()}
				emptyText={t('departments.members_empty')}
			/>
			{#if memberTotal > PAGE_SIZE}
				<Pagination
					bind:page={memberPage}
					total={memberTotal}
					pageSize={PAGE_SIZE}
					label={t('departments.member_pages')}
					onchange={() => void loadMembers()}
				/>
			{/if}
			<FormStatus message={line.message} tone={line.tone} />
		</section>

		<PresenceRules {department} multiCompany={multiCompany ?? false} />

		{#if canDelete && !department.is_default}
			<DangerZone
				title={t('departments.danger_title')}
				rows={[
					{
						title: t('departments.delete'),
						consequence: department.members
							? t('departments.delete_not_empty')
							: t('departments.delete_consequence'),
						action: t('departments.delete_menu'),
						disabled: department.members > 0,
						busy: busy === 'delete',
						onclick: () => void removeDepartment()
					}
				]}
			/>
		{/if}
	</div>

	{#if editing}
		<DepartmentSheet
			{department}
			multiCompany={multiCompany ?? false}
			onclose={() => (editing = false)}
			onsaved={(d) => (department = d)}
		/>
	{/if}
	{#if adding}
		<AddMemberDialog
			{department}
			onclose={() => (adding = false)}
			onsaved={() => {
				void load();
				void loadMembers();
			}}
		/>
	{/if}
	<StepUpHost />
{/if}

<style>
	.page > p {
		margin: 0;
	}
	.department-page :global(td.col-nowrap) {
		white-space: nowrap;
	}
</style>
