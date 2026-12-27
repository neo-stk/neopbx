<!--
  Add an account to a department, or change its role there
  (PUT /api/departments/{id}/members/{user_id}, department.members). The
  roles offered are the department roles below the person's own rank; the
  server decides per department.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { setMember, type Department } from '#lib/api/departments.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { assignableRoles, roleName } from '#lib/people/people.ts';
	import { roleList } from '#lib/people/roles-cache.svelte.ts';
	import { StepUpCancelled, withStepUp } from '#lib/people/step-up.svelte.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Select from '#lib/ui/Select.svelte';
	import { createForm } from '#lib/ui/form.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';

	interface Props {
		/** The account's name, for the title */
		name: string;
		userId: string;
		/** The departments to choose from; one when changing a role */
		departments: readonly Pick<Department, 'id' | 'name'>[];
		/** The role it has now, when changing */
		role?: string;
		onclose: () => void;
		onsaved: () => void;
	}

	let { name, userId, departments, role, onclose, onsaved }: Props = $props();

	const changing = untrack(() => role !== undefined);

	$effect(() => {
		untrack(() => void roleList.load());
	});

	const roleOptions = $derived(
		assignableRoles(roleList.list, { role: session.user?.role ?? '', isOwner: session.isOwner }).map((r) => ({
			value: r.key,
			label: roleName(r.key, roleList.list, t)
		}))
	);

	const form = createForm({
		initial: untrack(() => ({ department: departments[0]?.id ?? '', role: role ?? 'user' })),
		validate: (v) => ({ department: v.department ? undefined : t('users.department_required') }),
		submit: async (v) => {
			try {
				await withStepUp(() => setMember(v.department, userId, v.role));
			} catch (err) {
				if (err instanceof StepUpCancelled) return;
				throw err;
			}
			const dept = departments.find((d) => d.id === v.department)?.name ?? '';
			toast.success(
				t(changing ? 'users.role_changed' : 'users.member_added', {
					name,
					department: dept,
					role: roleName(v.role, roleList.list, t)
				})
			);
			onsaved();
			onclose();
		}
	});
</script>

<Dialog
	class="membership-dialog"
	title={changing
		? t('users.change_role_title', { department: departments[0]?.name ?? '' })
		: t('users.add_membership_title', { name })}
	beforeclose={() => !form.busy}
	{onclose}
>
	<form id={form.id} class="dialog-form" onsubmit={form.onsubmit} novalidate>
		{#if !changing}
			<Field label={t('users.department')} error={form.errors.department}>
				{#snippet children(f)}<Select
						{...f}
						options={departments.map((d) => ({ value: d.id, label: d.name }))}
						bind:value={form.values.department}
					/>{/snippet}
			</Field>
		{/if}
		<Field label={t('users.role')} hint={t('users.role_hint')}>
			{#snippet children(f)}<Select {...f} options={roleOptions} bind:value={form.values.role} />{/snippet}
		</Field>
		{#if form.status.state === 'error'}<FormStatus status={form.status} />{/if}
	</form>
	{#snippet footer()}
		<Button onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" type="submit" form={form.id} busy={form.busy}
			>{changing ? t('users.change_role') : t('users.add_membership')}</Button
		>
	{/snippet}
</Dialog>

<style>
	.dialog-form {
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
	}
</style>
