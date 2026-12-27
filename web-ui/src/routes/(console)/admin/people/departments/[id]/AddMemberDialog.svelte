<!--
  Add an account to the department (department.members): search accounts
  by name, username or email (GET /api/users?q=, the first ten), pick one,
  pick the role, Add (PUT /api/departments/{id}/members/{user_id}). Accounts
  already in the department are left out. In multi-company mode the server
  refuses an account that belongs to another company.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { setMember, type Department } from '#lib/api/departments.ts';
	import { listUsers, type User } from '#lib/api/users.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { assignableRoles, roleName } from '#lib/people/people.ts';
	import { roleList } from '#lib/people/roles-cache.svelte.ts';
	import { StepUpCancelled, withStepUp } from '#lib/people/step-up.svelte.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import ChoiceList from '#lib/ui/ChoiceList.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import SearchField from '#lib/ui/SearchField.svelte';
	import Select from '#lib/ui/Select.svelte';
	import States from '#lib/ui/States.svelte';
	import { createForm } from '#lib/ui/form.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';

	interface Props {
		department: Department;
		onclose: () => void;
		onsaved: () => void;
	}

	let { department, onclose, onsaved }: Props = $props();

	$effect(() => {
		untrack(() => void roleList.load());
	});

	let query = $state('');
	let found = $state.raw<User[] | null>(null);
	let searchError = $state<string | null>(null);

	$effect(() => {
		const q = query.trim();
		const timer = setTimeout(() => {
			listUsers({ q, limit: 10, offset: 0 }).then(
				(page) => {
					found = page.items.filter((u) => !u.memberships.some((m) => m.department_id === department.id));
					searchError = null;
				},
				(err) => (searchError = err instanceof Error ? err.message : t('departments.search_failed'))
			);
		}, 200);
		return () => clearTimeout(timer);
	});

	const roleOptions = $derived(
		assignableRoles(roleList.list, { role: session.user?.role ?? '', isOwner: session.isOwner }).map((r) => ({
			value: r.key,
			label: roleName(r.key, roleList.list, t)
		}))
	);

	const form = createForm({
		initial: { user: '', role: 'user' },
		validate: (v) => ({ user: v.user ? undefined : t('departments.pick_account') }),
		submit: async (v) => {
			try {
				await withStepUp(() => setMember(department.id, v.user, v.role));
			} catch (err) {
				if (err instanceof StepUpCancelled) return;
				throw err;
			}
			const name = found?.find((u) => u.id === v.user)?.display_name ?? '';
			toast.success(t('departments.member_added', { name, department: department.name }));
			onsaved();
			onclose();
		}
	});

	const choices = $derived(
		(found ?? []).map((u) => ({
			value: u.id,
			title: u.display_name,
			description: u.email || u.username
		}))
	);
</script>

<Dialog
	class="add-member-dialog"
	title={t('departments.add_member_title', { name: department.name })}
	beforeclose={() => !form.busy}
	{onclose}
>
	<form id={form.id} class="dialog-form" onsubmit={form.onsubmit} novalidate>
		<SearchField label={t('departments.search_accounts')} bind:value={query} data-autofocus />
		{#if searchError}
			<States kind="error" message={searchError} />
		{:else if found === null}
			<States kind="loading" lines={2} />
		{:else if !found.length}
			<p class="note">{t('departments.no_accounts_found')}</p>
		{:else}
			<ChoiceList
				type="radio"
				label={t('departments.account')}
				name="member-account"
				{choices}
				bind:value={form.values.user}
			/>
		{/if}
		{#if form.errors.user}<p class="error" role="alert">{form.errors.user}</p>{/if}
		<Field label={t('users.role')} hint={t('users.role_hint')}>
			{#snippet children(f)}<Select {...f} options={roleOptions} bind:value={form.values.role} />{/snippet}
		</Field>
		{#if form.status.state === 'error'}<FormStatus status={form.status} />{/if}
	</form>
	{#snippet footer()}
		<Button onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" type="submit" form={form.id} busy={form.busy}
			>{t('departments.add_member')}</Button
		>
	{/snippet}
</Dialog>

<style>
	.dialog-form {
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
	}
	.note {
		margin: 0;
		color: var(--text-muted);
	}
	.error {
		margin: 0;
		color: var(--danger);
	}
</style>
