<!--
  Contacts: the people outside the company who wrote by SMS, in the
  departments where the person supervises conversations. A person who
  sent STOP gets no messages until they send START or a supervisor lifts
  the opt-out here, after asking.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { listContacts, updateContact, type ChatContact } from '#lib/api/chat.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Checkbox from '#lib/ui/Checkbox.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Pagination from '#lib/ui/Pagination.svelte';
	import SearchField from '#lib/ui/SearchField.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Table from '#lib/ui/Table.svelte';
	import type { Column } from '#lib/ui/table.ts';
	import Time from '#lib/ui/Time.svelte';
	import { toast } from '#lib/ui/toasts.svelte.ts';

	const LIMIT = 50;
	let rows = $state.raw<ChatContact[]>([]);
	let total = $state(0);
	let offset = $state(0);
	let loading = $state(true);
	let error = $state<string | null>(null);
	let search = $state('');
	let optedOut = $state(false);
	let gen = 0;

	async function load() {
		const mine = ++gen;
		try {
			const page = await listContacts({
				search: search.trim() || undefined,
				opted_out: optedOut || undefined,
				limit: LIMIT,
				offset
			});
			if (mine !== gen) return;
			rows = page.items;
			total = page.total;
			error = null;
		} catch (err) {
			if (mine === gen)
				error = err instanceof Error && err.message ? err.message : t('chat.contacts.load_failed');
		} finally {
			if (mine === gen) loading = false;
		}
	}
	$effect(() => {
		void search;
		void optedOut;
		void offset;
		const id = setTimeout(() => untrack(() => void load()), 250);
		return () => clearTimeout(id);
	});

	async function setOptOut(c: ChatContact, on: boolean) {
		if (!on) {
			const ok = await confirm({
				title: t('chat.contacts.lift_title', { name: c.name || c.address }),
				message: t('chat.contacts.lift_text'),
				confirmLabel: t('chat.contacts.lift')
			});
			if (!ok) return;
		}
		try {
			const out = await updateContact(c.id, { opted_out: on });
			rows = rows.map((x) => (x.id === out.id ? out : x));
			toast.success(
				t(on ? 'chat.contacts.opted_out_done' : 'chat.contacts.lifted', { name: c.name || c.address })
			);
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('chat.action_failed'));
		}
	}

	const columns = $derived<Column<ChatContact>[]>([
		{ id: 'contact', label: t('chat.contacts.contact'), cell: contactCell, primary: true },
		{ id: 'state', label: t('chat.contacts.messages'), cell: stateCell },
		{ id: 'updated', label: t('chat.contacts.last_change'), cell: updatedCell },
		{
			id: 'actions',
			label: t('chat.contacts.actions'),
			labelHidden: true,
			cell: actionsCell,
			align: 'actions' as const
		}
	]);
</script>

{#snippet contactCell(c: ChatContact)}{c.name || c.address}{#if c.name}<span class="cell-sub"
			>{c.address}</span
		>{/if}{/snippet}
{#snippet stateCell(c: ChatContact)}<Status
		tone={c.opted_out ? 'warning' : 'good'}
		label={c.opted_out ? t('chat.contacts.state_opted_out') : t('chat.contacts.state_allowed')}
	/>{/snippet}
{#snippet updatedCell(c: ChatContact)}<Time value={c.updated_at} relative />{/snippet}
{#snippet actionsCell(c: ChatContact)}<MenuButton
		label={t('chat.contacts.contact_actions', { name: c.name || c.address })}
		kebab
		align="end"
	>
		{#if c.opted_out}
			<MenuItem icon="lock_open" haspopup="dialog" onselect={() => void setOptOut(c, false)}
				>{t('chat.contacts.lift_ellipsis')}</MenuItem
			>
		{:else}
			<MenuItem icon="block" onselect={() => void setOptOut(c, true)}>{t('chat.contacts.opt_out')}</MenuItem>
		{/if}
	</MenuButton>{/snippet}

<div class="contacts-tab">
	<p class="section-text">{t('chat.contacts.text')}</p>
	<div class="tools">
		<SearchField
			label={t('chat.contacts.search')}
			bind:value={
				() => search,
				(v) => {
					search = v;
					offset = 0;
				}
			}
			small
		/>
		<Checkbox
			label={t('chat.contacts.only_opted_out')}
			bind:checked={
				() => optedOut,
				(v) => {
					optedOut = v;
					offset = 0;
				}
			}
			inline
		/>
	</div>
	<Table
		label={t('chat.settings.tab_contacts')}
		{columns}
		{rows}
		key={(c) => c.id}
		{loading}
		{error}
		onretry={() => void load()}
		emptyText={search || optedOut ? t('chat.contacts.none_found') : t('chat.contacts.none')}
	/>
	{#if total > LIMIT}
		<Pagination
			{total}
			pageSize={LIMIT}
			page={Math.floor(offset / LIMIT) + 1}
			onchange={(p: number) => (offset = (p - 1) * LIMIT)}
		/>
	{/if}
</div>

<style>
	.contacts-tab {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
	}
	.tools {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-3);
	}
	.section-text {
		margin: 0;
		max-width: var(--measure);
		color: var(--text-muted);
	}
</style>
