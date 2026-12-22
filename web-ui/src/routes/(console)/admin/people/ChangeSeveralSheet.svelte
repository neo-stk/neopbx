<!--
  Change the selected people at once (POST /api/users/bulk/update): sign-in
  on or off (account.edit), and the department and role they get there
  (department.members, role.assign), with a move out of their other
  departments when asked. All or nothing: when one cannot take the change,
  the server names them and nobody is changed.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import type { Department } from '#lib/api/departments.ts';
	import { updateUsers, type UsersChange } from '#lib/api/imports.ts';
	import { t, tn } from '#lib/i18n/i18n.svelte.ts';
	import { assignableRoles, roleName } from '#lib/people/people.ts';
	import { roleList } from '#lib/people/roles-cache.svelte.ts';
	import { canWrite, session } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Checkbox from '#lib/ui/Checkbox.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import { createForm } from '#lib/ui/form.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';

	interface Props {
		ids: string[];
		departments: readonly Department[];
		onclose: () => void;
		onsaved: () => void;
	}

	let { ids, departments, onclose, onsaved }: Props = $props();

	const canEdit = canWrite('account.edit');
	const canPlace = canWrite('department.members');

	$effect(() => {
		untrack(() => void roleList.load());
	});

	const form = createForm({
		initial: { enabled: '', department_id: '', role: '', move: false },
		submit: async (v) => {
			const change: UsersChange = {};
			if (v.enabled) change.enabled = v.enabled === 'on';
			if (v.department_id) {
				change.department_id = v.department_id;
				if (v.role) change.role = v.role;
				if (v.move) change.move = true;
			}
			const done = await updateUsers(ids, change);
			toast.success(tn('people.changed_one', 'people.changed_other', done.changed));
			onsaved();
			onclose();
		}
	});

	const keep = $derived({ value: '', label: t('imports.no_change') });
	const roleOptions = $derived([
		keep,
		...assignableRoles(roleList.list, { role: session.user?.role ?? '', isOwner: session.isOwner }).map(
			(r) => ({
				value: r.key,
				label: roleName(r.key, roleList.list, t)
			})
		)
	]);
</script>

<Sheet
	class="change-people-sheet"
	title={tn('people.change_title_one', 'people.change_title_other', ids.length)}
	status={form.status.message}
	statusTone={form.status.state === 'error' ? 'error' : 'neutral'}
	beforeclose={() => !form.busy}
	{onclose}
>
	<form id={form.id} onsubmit={form.onsubmit} novalidate>
		{#if canEdit}
			<Field
				label={t('people.change_sign_in')}
				hint={form.values.enabled === 'off' ? t('users.disable_consequence') : undefined}
			>
				{#snippet children(f)}<Select
						{...f}
						options={[
							keep,
							{ value: 'on', label: t('users.status_active') },
							{ value: 'off', label: t('users.status_disabled') }
						]}
						bind:value={form.values.enabled}
					/>{/snippet}
			</Field>
		{/if}
		{#if canPlace && departments.length}
			<Field label={t('users.department')}>
				{#snippet children(f)}<Select
						{...f}
						options={[keep, ...departments.map((d) => ({ value: d.id, label: d.name }))]}
						bind:value={form.values.department_id}
					/>{/snippet}
			</Field>
			{#if form.values.department_id}
				<Field label={t('users.role')} hint={t('users.role_hint')}>
					{#snippet children(f)}<Select
							{...f}
							options={roleOptions}
							bind:value={form.values.role}
						/>{/snippet}
				</Field>
				<Checkbox label={t('people.change_move')} bind:checked={form.values.move} />
			{/if}
		{/if}
	</form>
	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		<Button
			variant="primary"
			type="submit"
			form={form.id}
			busy={form.busy}
			disabled={!form.values.enabled && !form.values.department_id}>{t('imports.change')}</Button
		>
	{/snippet}
</Sheet>
