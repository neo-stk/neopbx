<!--
  Phonebook (/admin/people/phonebook, phonebook.edit): the company
  phonebooks of the departments the permission reaches, with search and the
  department in the address. Add contact opens the sheet, a click on a row
  the person may change opens it for that entry; the selected rows are
  deleted together (POST /api/phonebook/delete). Import, export and, with
  server.config, the settings (how a caller is matched, how lists are
  sorted) are under More. People's own phonebooks are theirs and in no list
  here (docs/phonebook.md).
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { ApiError } from '#lib/api/client.ts';
	import { allDepartments, type Department } from '#lib/api/departments.ts';
	import {
		deletePhonebookEntries,
		exportAddress,
		listPhonebook,
		type PhonebookEntry
	} from '#lib/api/phonebook.ts';
	import { formatNumber, formatPhone } from '#lib/i18n/format.ts';
	import { t, tn } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import EntryTabs from '#lib/shell/EntryTabs.svelte';
	import SelectionBar from '#lib/shell/SelectionBar.svelte';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { entryTitle } from '#lib/shell/nav-model.ts';
	import { can, canWrite, session } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Empty from '#lib/ui/Empty.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuDivider from '#lib/ui/MenuDivider.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Pagination from '#lib/ui/Pagination.svelte';
	import SearchField from '#lib/ui/SearchField.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Table from '#lib/ui/Table.svelte';
	import Toolbar from '#lib/ui/Toolbar.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import type { Column } from '#lib/ui/table.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import { KIND_KEY } from '#lib/webcaller/contacts.ts';
	import EntrySheet from './EntrySheet.svelte';
	import ImportSheet from './ImportSheet.svelte';
	import SettingsSheet from './SettingsSheet.svelte';

	const PAGE_SIZE = 50;

	const allowed = canWrite('phonebook.edit');
	const canSettings = canWrite('server.config');

	interface View {
		q: string;
		department: string;
		page: number;
	}
	const view = $derived<View>({
		q: page.url.searchParams.get('q') ?? '',
		department: page.url.searchParams.get('department') ?? '',
		page: Math.max(1, Number(page.url.searchParams.get('page')) || 1)
	});

	function show(next: View, push = true) {
		const query = [
			next.q && `q=${encodeURIComponent(next.q)}`,
			next.department && `department=${encodeURIComponent(next.department)}`,
			next.page > 1 && `page=${next.page}`
		].filter(Boolean);
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(link('/admin/people/phonebook' + (query.length ? '?' + query.join('&') : '')), {
			replace: !push,
			reset: false
		});
	}

	let searchInput = $state(untrack(() => view.q));
	$effect(() => {
		const q = searchInput.trim();
		if (q === untrack(() => view.q)) return;
		const timer = setTimeout(() => show({ ...untrack(() => view), q, page: 1 }, false), 250);
		return () => clearTimeout(timer);
	});
	$effect(() => {
		const q = view.q;
		untrack(() => {
			if (q !== searchInput.trim()) searchInput = q;
		});
	});

	let rows = $state.raw<PhonebookEntry[]>([]);
	let total = $state(0);
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let selection = $state.raw(new Set<string>());
	let generation = 0;

	async function load() {
		const gen = ++generation;
		const v = view;
		loading = true;
		selection = new Set();
		try {
			const result = await listPhonebook({
				scope: 'company',
				search: v.q || undefined,
				department_id: v.department || undefined,
				limit: PAGE_SIZE,
				offset: (v.page - 1) * PAGE_SIZE
			});
			if (gen !== generation) return;
			rows = result.items;
			total = result.total;
			loadError = null;
			// The last entries of the last page were deleted
			if (!rows.length && total && v.page > 1) show({ ...v, page: Math.ceil(total / PAGE_SIZE) }, false);
		} catch (err) {
			if (gen !== generation) return;
			loadError = err instanceof ApiError && err.message ? err.message : t('webcaller.contacts.load_failed');
		} finally {
			if (gen === generation) loading = false;
		}
	}

	$effect(() => {
		if (!allowed) return;
		void view;
		untrack(() => void load());
	});

	let departments = $state.raw<Department[]>([]);
	$effect(() => {
		if (!allowed || !can('department.view')) return;
		const ctrl = new AbortController();
		allDepartments(ctrl.signal).then(
			(list) => (departments = list),
			() => (departments = [])
		);
		return () => ctrl.abort();
	});
	const departmentName = (id: string | null) => departments.find((d) => d.id === id)?.name ?? '';

	type Open = { kind: 'entry'; entry: PhonebookEntry | null } | { kind: 'import' } | { kind: 'settings' };
	let sheet = $state.raw<Open | null>(null);

	/** An entry of a published department the person may only see cannot be selected */
	const editable = (id: string) => rows.some((e) => e.id === id && e.can_edit);

	async function removeSelected() {
		const ids = [...selection];
		const ok = await confirm({
			title: tn('phonebook.delete_title_one', 'phonebook.delete_title_other', ids.length),
			message: t('phonebook.delete_message'),
			confirmLabel: t('webcaller.contacts.delete'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		try {
			const n = await deletePhonebookEntries(ids);
			toast.success(tn('phonebook.deleted_one', 'phonebook.deleted_other', n));
			void load();
		} catch (err) {
			toast.error(
				err instanceof ApiError && err.message ? err.message : t('webcaller.contacts.delete_failed')
			);
		}
	}

	const columns = $derived<Column<PhonebookEntry>[]>([
		{ id: 'name', label: t('extensions.name'), cell: nameCell, primary: true, minWidth: '11rem' },
		{ id: 'numbers', label: t('caller.search.numbers'), cell: numbersCell, minWidth: '15rem' },
		{ id: 'company', label: t('webcaller.contacts.company'), cell: companyCell },
		{ id: 'email', label: t('webcaller.contacts.email'), cell: emailCell },
		...(departments.length > 1
			? [{ id: 'department', label: t('users.department'), cell: departmentCell }]
			: [])
	]);
</script>

{#snippet nameCell(e: PhonebookEntry)}{e.display_name}{/snippet}
{#snippet companyCell(
	e: PhonebookEntry
)}{#if e.company && e.company !== e.display_name}{e.company}{:else}<Empty />{/if}{/snippet}
{#snippet numbersCell(e: PhonebookEntry)}
	<ul class="numbers">
		{#each e.numbers as n (n.kind)}
			<li>
				<span class="number">{formatPhone(n.number)}</span> <span class="kind">{t(KIND_KEY[n.kind])}</span>
			</li>
		{/each}
	</ul>
{/snippet}
{#snippet emailCell(e: PhonebookEntry)}{#if e.email}{e.email}{:else}<Empty />{/if}{/snippet}
{#snippet departmentCell(e: PhonebookEntry)}{departmentName(e.department_id)}{/snippet}

{#if !allowed}
	<NoAccess />
{:else}
	<div class="page page-wide phonebook-page">
		<div class="page-head">
			<h1>{entryTitle(session.nav, 'admin', 'people', t('server.nav.phonebook'))}</h1>
			<div class="page-actions">
				<Button
					class="add-contact"
					variant="primary"
					icon={ICONS.add}
					onclick={() => (sheet = { kind: 'entry', entry: null })}>{t('webcaller.contacts.add')}</Button
				>
				<MenuButton class="more-actions" label={t('extensions.more')}>
					<MenuItem
						class="act-import"
						icon={ICONS.import}
						haspopup="dialog"
						onselect={() => (sheet = { kind: 'import' })}>{t('webcaller.contacts.import')}</MenuItem
					>
					<MenuItem
						class="act-export-csv"
						icon={ICONS.export}
						href={exportAddress('company', 'csv', view.department)}
						download>{t('webcaller.contacts.export_csv')}</MenuItem
					>
					<MenuItem
						class="act-export-vcard"
						icon={ICONS.export}
						href={exportAddress('company', 'vcard', view.department)}
						download>{t('webcaller.contacts.export_vcard')}</MenuItem
					>
					{#if canSettings}
						<MenuDivider />
						<MenuItem
							class="act-settings"
							icon={ICONS.settings}
							haspopup="dialog"
							onselect={() => (sheet = { kind: 'settings' })}>{t('phonebook.settings')}</MenuItem
						>
					{/if}
				</MenuButton>
			</div>
		</div>
		<EntryTabs area="admin" entry="people" />

		<section class="section" aria-labelledby="phonebook-title">
			<h2 id="phonebook-title" class="sr-only">{t('server.nav.phonebook')}</h2>
			<Toolbar>
				{#snippet search()}<SearchField
						label={t('webcaller.contacts.search')}
						bind:value={searchInput}
					/>{/snippet}
				{#if departments.length > 1}
					<Select
						class="department-filter"
						width="medium"
						aria-label={t('users.department')}
						options={[
							{ value: '', label: t('users.filter_department_any') },
							...departments.map((d) => ({ value: d.id, label: d.name }))
						]}
						value={view.department}
						onchange={(e) => show({ ...view, department: e.currentTarget.value, page: 1 })}
					/>
				{/if}
			</Toolbar>
			{#if selection.size > 0}
				<SelectionBar
					text={tn('phonebook.selected_one', 'phonebook.selected_other', selection.size, {
						count: formatNumber(selection.size)
					})}
					count={selection.size}
					onclear={() => (selection = new Set())}
				>
					<Button class="act-delete-several" icon={ICONS.delete} onclick={() => void removeSelected()}
						>{t('webcaller.contacts.delete_ask')}</Button
					>
				</SelectionBar>
			{/if}
			<Table
				rows={loading && !rows.length ? [] : rows}
				{columns}
				key={(e) => e.id}
				label={t('server.nav.phonebook')}
				onrowclick={(e) => {
					if (e.can_edit) sheet = { kind: 'entry', entry: e };
				}}
				selectable
				bind:selection={() => selection, (s) => (selection = new Set([...(s ?? [])].filter(editable)))}
				selectLabel={(e) => t('extensions.select_row', { number: e.display_name })}
				selectAllLabel={t('extensions.select_all')}
				loading={loading && !rows.length}
				loadingText={t('common.loading')}
				error={loadError}
				onretry={() => void load()}
				emptyText={view.q || view.department
					? t('webcaller.contacts.no_match')
					: t('webcaller.contacts.empty_company')}
			/>
			{#if total > PAGE_SIZE}
				<Pagination
					page={view.page}
					{total}
					pageSize={PAGE_SIZE}
					label={t('extensions.pages')}
					onchange={(p) => show({ ...view, page: p })}
				/>
			{/if}
		</section>
	</div>

	{#if sheet?.kind === 'entry'}
		<EntrySheet
			entry={sheet.entry}
			{departments}
			department={view.department}
			onclose={() => (sheet = null)}
			onsaved={() => void load()}
		/>
	{:else if sheet?.kind === 'import'}
		<ImportSheet
			{departments}
			department={view.department}
			onclose={() => (sheet = null)}
			onsaved={() => void load()}
		/>
	{:else if sheet?.kind === 'settings'}
		<SettingsSheet onclose={() => (sheet = null)} onsaved={() => void load()} />
	{/if}
{/if}

<style>
	.numbers {
		margin: 0;
		padding: 0;
		list-style: none;
	}
	.number {
		font-variant-numeric: tabular-nums;
		white-space: nowrap;
	}
	.kind {
		color: var(--text-muted);
	}
</style>
