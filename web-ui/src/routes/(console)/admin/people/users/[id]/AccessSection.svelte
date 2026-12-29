<!--
  Sign-in and access of one person, the part of the person's page that the
  old account page held: how they sign in, the departments they belong to
  with their role in each (department.members), the system role (only the
  owner), panel access (role.view, role.edit to change) and the sessions
  (account.sessions). Each change here takes effect at once, as before:
  memberships, roles and sessions are not fields of the person's form.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { removeMember, type Department } from '#lib/api/departments.ts';
	import {
		endUserSession,
		endUserSessions,
		getUserPanelAccess,
		listUserSessions,
		setSystemRole,
		setUserPanelAccess,
		signInChanges,
		type Membership,
		type User
	} from '#lib/api/users.ts';
	import AppSessions from '#lib/app-sign-in/AppSessions.svelte';
	import { signInMethod } from '#lib/identity/identity.ts';
	import { formatDateTime, formatNumber } from '#lib/i18n/format.ts';
	import { t, tn } from '#lib/i18n/i18n.svelte.ts';
	import { roleName, systemRoleChoices } from '#lib/people/people.ts';
	import PanelAccessEditor from '#lib/people/PanelAccessEditor.svelte';
	import { roleList } from '#lib/people/roles-cache.svelte.ts';
	import SessionsList from '#lib/people/SessionsList.svelte';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import { can, canWrite, session } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Facts from '#lib/ui/Facts.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Table from '#lib/ui/Table.svelte';
	import Time from '#lib/ui/Time.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import type { Column } from '#lib/ui/table.ts';
	import { ICONS } from '#lib/util/display.ts';
	import MembershipDialog from './MembershipDialog.svelte';

	interface Props {
		user: User;
		departments: readonly Department[];
		self: boolean;
		/** The account changed (a role, a membership): the page loads it again */
		onchanged: () => void;
	}

	let { user, departments, self, onchanged }: Props = $props();

	const canMembers = $derived(canWrite('department.members') && !self);
	const canSessions = $derived(can('account.sessions') && !self);
	const canSystemRole = $derived(session.isOwner && !session.impersonation && !self);
	const canSeeAccess = can('role.view');
	const canEditAccess = $derived(canWrite('role.edit') && !self);

	let membership = $state<{ departments: Pick<Department, 'id' | 'name'>[]; role?: string } | null>(null);
	let membersLine = $state<{ message: string; tone: 'ok' | 'error' | 'neutral' }>({
		message: '',
		tone: 'neutral'
	});
	let systemLine = $state<{ message: string; tone: 'ok' | 'error' | 'neutral' }>({
		message: '',
		tone: 'neutral'
	});
	let systemRole = $state('');
	let busy = $state(false);
	let accessOpen = $state(false);
	let accessCapped = $state<number | null>(null);
	let accessFailed = $state(false);
	let appSessionsRevision = $state(0);

	$effect(() => {
		const role = user.system_role;
		untrack(() => (systemRole = role));
	});

	async function loadAccess() {
		accessFailed = false;
		try {
			accessCapped = Object.keys((await getUserPanelAccess(user.id)).sections).length;
		} catch {
			accessCapped = null;
			accessFailed = true;
		}
	}
	$effect(() => {
		if (!canSeeAccess) return;
		void user.id;
		untrack(() => void loadAccess());
	});

	const freeDepartments = $derived(
		departments.filter((d) => !user.memberships.some((m) => m.department_id === d.id))
	);

	async function leave(m: Membership) {
		const ok = await confirm({
			title: t('users.remove_membership_title'),
			message: t('users.remove_membership_confirm', {
				name: user.display_name,
				department: m.department_name
			}),
			confirmLabel: t('users.remove_membership'),
			danger: true
		});
		if (!ok) return;
		try {
			await withStepUp(() => removeMember(m.department_id, user.id));
			membersLine = {
				message: t('users.membership_removed', { name: user.display_name, department: m.department_name }),
				tone: 'ok'
			};
			onchanged();
		} catch (err) {
			membersLine = { message: failureText(err, t('users.action_failed')) ?? '', tone: 'error' };
		}
	}

	const changeKeys = {
		password_link: 'users.sign_in_change_password_link',
		password_set: 'users.sign_in_change_password_set',
		password_reset: 'users.sign_in_change_password_reset',
		email: 'users.sign_in_change_email',
		email_confirmed: 'users.sign_in_change_email_confirmed',
		app_invitation: 'users.sign_in_change_app_invitation',
		app_invitation_used: 'users.sign_in_change_app_invitation_used',
		app_setup_finished: 'users.sign_in_change_app_setup_finished',
		identity_linked: 'users.sign_in_change_identity_linked',
		second_factor_removed: 'users.sign_in_change_second_factor_removed',
		passkey_removed: 'users.sign_in_change_passkey_removed',
		account_created: 'users.sign_in_change_account_created'
	} as const;

	/**
	 * Before an account's first system role, the dialog names its address and
	 * what others changed about how it signs in lately (decision P151e)
	 */
	async function confirmFirstRole(): Promise<boolean> {
		const c = await signInChanges(user.id);
		const name = user.display_name;
		const items = c.changes.map((ch) => {
			const who = ch.via === 'token' ? t('users.sign_in_change_by_token', { username: ch.by }) : ch.by;
			const what = t(changeKeys[ch.what], { who });
			return `${formatDateTime(ch.at)}: ${ch.count > 1 ? `${what} ${t('users.sign_in_change_count', { count: formatNumber(ch.count) })}` : what}`;
		});
		const source =
			c.source === 'oidc'
				? t('users.first_role_source_provider', { name, provider: c.provider })
				: c.source === 'ldap'
					? t('users.first_role_source_directory', { name })
					: '';
		return confirm({
			title: t('users.first_role_title', { name }),
			message: [
				c.email
					? t('users.first_role_address', { name, email: c.email })
					: t('users.first_role_no_address', { name }),
				source,
				items.length ? t('users.first_role_changes', { name }) : t('users.first_role_no_changes', { name })
			]
				.filter(Boolean)
				.join(' '),
			items,
			after: `${t('users.first_role_after', { name })} ${t('users.first_role_apps', { name })}`,
			confirmLabel: t('users.first_role_confirm')
		});
	}

	async function saveSystemRole() {
		busy = true;
		try {
			if (!user.system_role && systemRole && !(await confirmFirstRole())) return;
			await withStepUp(() => setSystemRole(user.id, systemRole));
			systemLine = { message: t('users.system_role_saved'), tone: 'ok' };
			onchanged();
		} catch (err) {
			systemLine = { message: failureText(err, t('users.action_failed')) ?? '', tone: 'error' };
		} finally {
			busy = false;
		}
	}

	const facts = $derived([
		{ label: t('users.username'), value: user.username },
		{ label: t('identity.signs_in_with'), value: t(signInMethod(user).key, signInMethod(user).values) },
		{ label: t('users.col_second_factor'), value: factorFact },
		{
			label: t('users.password'),
			value: user.has_password
				? t('users.password_set', { date: formatDateTime(user.password_changed_at, { empty: '' }) })
				: t('users.password_none')
		},
		{ label: t('users.col_last_sign_in'), value: lastFact },
		{ label: t('users.created'), value: createdFact }
	]);

	const systemOptions = $derived(
		systemRoleChoices(roleList.list).map((r) => ({
			value: r,
			label: r ? roleName(r, roleList.list, t) : t('users.system_role_none')
		}))
	);

	const membershipColumns = $derived<Column<Membership>[]>([
		{ id: 'department', label: t('users.department'), cell: deptCell, primary: true },
		{ id: 'role', label: t('users.role'), cell: roleCell },
		...(canMembers
			? [
					{
						id: 'actions',
						label: t('users.actions'),
						labelHidden: true,
						cell: memberActions,
						align: 'actions' as const
					}
				]
			: [])
	]);
</script>

{#snippet factorFact()}<Status
		tone={user.second_factor ? 'good' : 'neutral'}
		label={user.second_factor ? t('users.factor_on') : t('users.factor_off')}
	/>{/snippet}
{#snippet lastFact()}<Time value={user.last_sign_in_at} empty={t('users.never')} />{/snippet}
{#snippet createdFact()}<Time value={user.created_at} relative={false} kind="date" />{/snippet}
{#snippet deptCell(m: Membership)}{m.department_name}{/snippet}
{#snippet roleCell(m: Membership)}{m.role_label}{/snippet}
{#snippet memberActions(m: Membership)}
	<MenuButton kebab label={t('users.membership_actions', { department: m.department_name })}>
		<MenuItem
			icon={ICONS.edit}
			onselect={() =>
				(membership = { departments: [{ id: m.department_id, name: m.department_name }], role: m.role })}
			>{t('users.change_role_menu')}</MenuItem
		>
		<MenuItem icon={ICONS.unlink} danger onselect={() => void leave(m)}
			>{t('users.remove_membership_menu')}</MenuItem
		>
	</MenuButton>
{/snippet}

<section class="section" id="sign-in" aria-labelledby="person-sign-in-title">
	<h2 id="person-sign-in-title" class="section-title">{t('people.section_sign_in')}</h2>
	<Facts items={facts} />
</section>

<section class="section" id="departments" aria-labelledby="person-departments-title">
	<div class="section-head">
		<h2 id="person-departments-title" class="section-title">{t('users.departments_title')}</h2>
		{#if canMembers && freeDepartments.length}
			<Button
				class="add-membership"
				size="sm"
				variant="ghost"
				onclick={() => (membership = { departments: freeDepartments })}
				>{t('users.add_membership_menu')}</Button
			>
		{/if}
	</div>
	<Table
		rows={user.memberships}
		columns={membershipColumns}
		key={(m) => m.department_id}
		label={t('users.departments_title')}
		emptyText={t('users.no_department')}
	/>
	<FormStatus message={membersLine.message} tone={membersLine.tone} />
	<div class="inline-controls" id="system-role">
		<span class="label">{t('users.system_role')}</span>
		{#if canSystemRole}
			<Select
				class="system-role-select"
				width="medium"
				aria-label={t('users.system_role')}
				options={systemOptions}
				bind:value={systemRole}
			/>
			<Button
				class="save-system-role"
				{busy}
				disabled={systemRole === user.system_role}
				onclick={() => void saveSystemRole()}>{t('users.system_role_save')}</Button
			>
			{#if systemRole === 'owner' && user.system_role && user.system_role !== 'owner'}
				<span class="note">{t('users.owner_ends_tokens', { name: user.display_name })}</span>
			{/if}
			<FormStatus message={systemLine.message} tone={systemLine.tone} />
		{:else}
			<span>{user.system_role ? user.system_role_label : t('users.system_role_none')}</span>
		{/if}
	</div>
	{#if canSeeAccess}
		<div class="inline-controls" id="panel-access">
			<span class="label">{t('access.title')}</span>
			<span class="access-summary">
				{accessFailed
					? t('access.load_failed')
					: accessCapped === null
						? t('common.loading')
						: accessCapped
							? tn('access.capped_one', 'access.capped_other', accessCapped)
							: t('access.none_capped')}
			</span>
			{#if accessFailed}
				<Button size="sm" icon={ICONS.refresh} onclick={() => void loadAccess()}
					>{t('errors.try_again')}</Button
				>
			{/if}
			<Button class="open-access" size="sm" variant="ghost" onclick={() => (accessOpen = true)}
				>{canEditAccess ? t('access.change_menu') : t('access.show_menu')}</Button
			>
		</div>
	{/if}
</section>

{#if canSessions}
	<section class="section" id="sessions" aria-labelledby="person-sessions-title">
		<h2 id="person-sessions-title" class="section-title">{t('sessions.title')}</h2>
		<SessionsList
			label={t('sessions.title')}
			load={() => listUserSessions(user.id)}
			end={canWrite('account.sessions') ? (sid) => endUserSession(user.id, sid) : undefined}
			endAll={canWrite('account.sessions')
				? async () => {
						const n = await endUserSessions(user.id);
						appSessionsRevision++;
						return n;
					}
				: undefined}
			endAllConfirm={t('sessions.end_all_confirm_other', { name: user.display_name })}
		/>
		<AppSessions account={user.id} canRemove={canWrite('account.sessions')} revision={appSessionsRevision} />
	</section>
{/if}

{#if membership}
	<MembershipDialog
		name={user.display_name}
		userId={user.id}
		departments={membership.departments}
		role={membership.role}
		onclose={() => (membership = null)}
		onsaved={onchanged}
	/>
{/if}
{#if accessOpen}
	<Sheet
		class="access-sheet"
		title={t('access.title')}
		subtitle={user.display_name}
		onclose={() => {
			accessOpen = false;
			void loadAccess();
		}}
	>
		<p class="section-note">{t('access.account_note')}</p>
		<PanelAccessEditor
			id="user-access"
			load={() => getUserPanelAccess(user.id)}
			save={canEditAccess ? (rows) => withStepUp(() => setUserPanelAccess(user.id, rows)) : undefined}
		/>
	</Sheet>
{/if}

<style>
	.note {
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.inline-controls {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2) var(--space-3);
		margin-inline: calc(-1 * var(--row-pad-x));
		padding: 12px var(--row-pad-x);
		border-bottom: 1px solid var(--np-line);
	}
	.label {
		min-width: 12rem;
		font-weight: 500;
	}
	.access-summary {
		color: var(--np-ink-2);
	}
	.section-note {
		margin: 0 0 var(--space-3);
	}
</style>
