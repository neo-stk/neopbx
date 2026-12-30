<!--
  Add or change a contact of a company phonebook. A new one goes into the
  chosen department's book; numbers may be written as people dial them, the
  server keeps them in E.164. Delete is in the footer of an existing one.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { ApiError } from '#lib/api/client.ts';
	import type { Department } from '#lib/api/departments.ts';
	import {
		createPhonebookEntry,
		deletePhonebookEntry,
		NUMBER_KINDS,
		updatePhonebookEntry,
		type PhonebookEntry
	} from '#lib/api/phonebook.ts';
	import { formatPhone } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { startDepartments } from '#lib/people/start-department.ts';
	import Button from '#lib/ui/Button.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import { createForm } from '#lib/ui/form.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import { KIND_KEY } from '#lib/webcaller/contacts.ts';

	interface Props {
		/** null adds one */
		entry: PhonebookEntry | null;
		departments: readonly Department[];
		/** The department the list shows, for a new contact */
		department: string;
		onclose: () => void;
		onsaved: () => void;
	}
	let { entry, departments, department, onclose, onsaved }: Props = $props();

	const mine = $derived(startDepartments('phonebook.edit', departments));
	const startDepartment = $derived(
		department && mine.list.some((d) => d.id === department)
			? department
			: mine.start || mine.list[0]?.id || ''
	);

	const numberOf = (kind: string) => {
		const n = entry?.numbers.find((x) => x.kind === kind)?.number;
		return n ? formatPhone(n) : '';
	};
	const form = createForm({
		initial: untrack(() => ({
			department_id: '',
			first_name: entry?.first_name ?? '',
			last_name: entry?.last_name ?? '',
			company: entry?.company ?? '',
			email: entry?.email ?? '',
			work: numberOf('work'),
			mobile: numberOf('mobile'),
			home: numberOf('home'),
			fax: numberOf('fax'),
			other: numberOf('other')
		})),
		submit: async (v) => {
			const body = {
				first_name: v.first_name,
				last_name: v.last_name,
				company: v.company,
				email: v.email,
				numbers: NUMBER_KINDS.filter((k) => v[k].trim()).map((k) => ({ kind: k, number: v[k].trim() }))
			};
			const saved = entry
				? await updatePhonebookEntry(entry.id, body)
				: await createPhonebookEntry('company', body, v.department_id || startDepartment);
			toast.success(
				t(entry ? 'webcaller.contacts.saved' : 'webcaller.contacts.added', { name: saved.display_name })
			);
			onsaved();
			onclose();
		}
	});
	const effectiveDepartment = $derived(form.values.department_id || startDepartment);

	async function remove() {
		const e = entry;
		if (!e) return;
		const ok = await confirm({
			title: t('webcaller.contacts.delete_title', { name: e.display_name }),
			message: t('webcaller.contacts.delete_message'),
			confirmLabel: t('webcaller.contacts.delete'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		try {
			await deletePhonebookEntry(e.id);
			toast.success(t('webcaller.contacts.deleted', { name: e.display_name }));
			onsaved();
			onclose();
		} catch (err) {
			toast.error(
				err instanceof ApiError && err.message ? err.message : t('webcaller.contacts.delete_failed')
			);
		}
	}
</script>

<Sheet
	class="contact-sheet"
	title={entry ? t('webcaller.contacts.edit_title') : t('webcaller.contacts.add')}
	status={form.status.message}
	statusTone={form.status.state === 'error' ? 'error' : 'neutral'}
	beforeclose={() => !form.busy}
	{onclose}
>
	<form id={form.id} onsubmit={form.onsubmit} novalidate>
		{#if !entry && mine.list.length > 1}
			<Field label={t('users.department')}>
				{#snippet children(f)}<Select
						{...f}
						options={mine.list.map((d) => ({ value: d.id, label: d.name }))}
						bind:value={() => effectiveDepartment, (id) => (form.values.department_id = id)}
					/>{/snippet}
			</Field>
		{/if}
		<Field label={t('webcaller.contacts.first_name')}>
			{#snippet children(f)}<Input {...f} autocomplete="off" bind:value={form.values.first_name} />{/snippet}
		</Field>
		<Field label={t('webcaller.contacts.last_name')}>
			{#snippet children(f)}<Input {...f} autocomplete="off" bind:value={form.values.last_name} />{/snippet}
		</Field>
		<Field label={t('webcaller.contacts.company')}>
			{#snippet children(f)}<Input {...f} autocomplete="off" bind:value={form.values.company} />{/snippet}
		</Field>
		<Field label={t('webcaller.contacts.email')}>
			{#snippet children(f)}<Input
					{...f}
					type="email"
					autocomplete="off"
					bind:value={form.values.email}
				/>{/snippet}
		</Field>
		{#each NUMBER_KINDS as k (k)}
			<Field label={t(KIND_KEY[k])} width="medium">
				{#snippet children(f)}<Input
						{...f}
						type="tel"
						inputmode="tel"
						autocomplete="off"
						bind:value={form.values[k]}
					/>{/snippet}
			</Field>
		{/each}
	</form>
	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		{#if entry}
			<Button class="act-delete" icon={ICONS.delete} disabled={form.busy} onclick={() => void remove()}
				>{t('webcaller.contacts.delete_ask')}</Button
			>
		{/if}
		<Button variant="primary" type="submit" form={form.id} busy={form.busy}
			>{entry ? t('webcaller.contacts.save') : t('webcaller.contacts.add')}</Button
		>
	{/snippet}
</Sheet>
