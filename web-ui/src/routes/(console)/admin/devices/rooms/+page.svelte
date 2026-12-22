<!--
  Rooms and doors (/admin/devices/rooms, extension.view): the extensions of
  the departments the permission reaches; it opens on those of no person
  (a meeting room, a door station), and the filter shows the others too.
  Search, the department, whether an extension is on and whether it
  belongs to a person live in the address (lib/extensions/view.ts), so a
  reload or a shared link shows the same list. The server filters and pages
  (GET /api/extensions).

  A click on a row opens the person's page for an extension of a person
  the caller may see, else the extension's page with its devices
  (/admin/devices/rooms/<id>). Add extension (extension.edit) opens the
  sheet; Add several and Import CSV open their sheets, which check every
  row with the server before anything is made; Export CSV writes the list
  as it is filtered, in 3CX's column layout. The row menu edits, switches
  on or off and deletes. The rows can be selected: Change several
  (extension.edit) opens the sheet that changes all of them, and New SIP
  passwords (device.edit) gives every device of the selected extensions a new one
  (POST /api/devices/passwords) and shows each login once. The number plan (/admin/devices/rooms/plan) shows
  what is free.
-->
<script lang="ts">
	import EntryTabs from '#lib/shell/EntryTabs.svelte';
	import SelectionBar from '#lib/shell/SelectionBar.svelte';
	import { entryTitle } from '#lib/shell/nav-model.ts';
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { ApiError } from '#lib/api/client.ts';
	import { allDepartments, type Department } from '#lib/api/departments.ts';
	import {
		allDIDs,
		allExtensions,
		deleteExtension,
		listExtensions,
		newDevicePasswords,
		updateExtension,
		type DeviceSecret,
		type DID,
		type Extension
	} from '#lib/api/extensions.ts';
	import NewPasswordsDialog from '#lib/extensions/NewPasswordsDialog.svelte';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import { allUsers } from '#lib/extensions/accounts.ts';
	import { extensionsCsv } from '#lib/extensions/csv.ts';
	import { OUTBOUND_KEY } from '#lib/extensions/labels.ts';
	import {
		extensionQuery,
		roomsViewFromParams,
		roomsViewSearch,
		filtered as isFiltered,
		type ExtensionListView
	} from '#lib/extensions/view.ts';
	import { fileStamp, formatNumber } from '#lib/i18n/format.ts';
	import { pluralKey, t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { can, canWrite, session } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import CountLine from '#lib/ui/CountLine.svelte';
	import Empty from '#lib/ui/Empty.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuDivider from '#lib/ui/MenuDivider.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Pagination from '#lib/ui/Pagination.svelte';
	import ReadOnlyHint from '#lib/ui/ReadOnlyHint.svelte';
	import SearchField from '#lib/ui/SearchField.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Table from '#lib/ui/Table.svelte';
	import Toolbar from '#lib/ui/Toolbar.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import type { Column } from '#lib/ui/table.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import ChangeSeveralSheet from './ChangeSeveralSheet.svelte';
	import AddSeveralSheet from './AddSeveralSheet.svelte';
	import ExtensionSheet from '#lib/extensions/ExtensionSheet.svelte';
	import ImportSheet from './ImportSheet.svelte';

	const PAGE_SIZE = 50;

	const allowed = can('extension.view');
	const canEdit = canWrite('extension.edit');
	const canDelete = canWrite('extension.delete');
	const canDevices = canWrite('device.edit');

	/* ── The view, from the address ── */

	const view = $derived(roomsViewFromParams(page.url.searchParams));
	let searchInput = $state(untrack(() => view.q));

	function show(next: ExtensionListView, push = true) {
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(link(`/admin/devices/rooms${roomsViewSearch(next)}`), { replace: !push, reset: false });
	}

	$effect(() => {
		const q = searchInput.trim();
		if (q === untrack(() => view.q)) return;
		const timer = setTimeout(() => show({ ...untrack(() => view), q, page: 1 }, false), 250);
		return () => clearTimeout(timer);
	});
	// Only a change of q in the address may set the field: another filter
	// changing the address must not undo what is being typed.
	const viewQ = $derived(view.q);
	$effect(() => {
		const q = viewQ;
		untrack(() => {
			if (q !== searchInput.trim()) searchInput = q;
		});
	});

	/* ── Data ── */

	let rows = $state.raw<Extension[]>([]);
	let total = $state(0);
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let generation = 0;

	async function load() {
		const gen = ++generation;
		loading = true;
		selection = new Set();
		try {
			const result = await listExtensions(extensionQuery(view, PAGE_SIZE));
			if (gen !== generation) return;
			rows = result.items;
			total = result.total;
			loadError = null;
		} catch (err) {
			if (gen !== generation) return;
			loadError = err instanceof ApiError && err.status === 403 ? err.message : t('extensions.list_failed');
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
	const departmentName = (id: string) => departments.find((d) => d.id === id)?.name ?? '';

	const filtered = $derived(isFiltered({ ...view, link: view.link === 'none' ? '' : view.link || 'none' }));
	const departmentOptions = $derived([
		{ value: '', label: t('extensions.filter_department_any') },
		...departments.map((d) => ({ value: d.id, label: d.name }))
	]);
	const statusOptions = $derived([
		{ value: '', label: t('extensions.filter_status_any') },
		{ value: 'on', label: t('extensions.status_on') },
		{ value: 'off', label: t('extensions.status_off') }
	]);
	const linkOptions = $derived([
		{ value: '', label: t('extensions.filter_link_any') },
		{ value: 'person', label: t('extensions.filter_link_person') },
		{ value: 'none', label: t('extensions.filter_link_none') }
	]);

	/* ── Actions ── */

	let sheet = $state<
		| { kind: 'edit'; extension: Extension | null }
		| { kind: 'several' }
		| { kind: 'import' }
		| { kind: 'change'; ids: string[] }
		| null
	>(null);

	/** A person's extension opens the person's page, where their account, devices and forwarding are */
	function openRow(x: Extension) {
		const href =
			x.account_id && can('account.view')
				? `/admin/people/users/${encodeURIComponent(x.account_id)}`
				: `/admin/devices/rooms/${encodeURIComponent(x.id)}`;
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(link(href));
	}

	const failed = (err: unknown) =>
		toast.error(err instanceof Error && err.message ? err.message : t('extensions.action_failed'));

	async function setEnabled(x: Extension, enabled: boolean) {
		if (!enabled) {
			const ok = await confirm({
				title: t('extensions.disable_title'),
				message: t('extensions.disable_confirm', { number: x.number, name: x.name }),
				confirmLabel: t('extensions.disable'),
				confirmIcon: ICONS.disable,
				danger: true
			});
			if (!ok) return;
		}
		try {
			await updateExtension(x.id, { enabled });
			toast.success(
				t(enabled ? 'extensions.enabled_done' : 'extensions.disabled_done', { number: x.number })
			);
			void load();
		} catch (err) {
			failed(err);
		}
	}

	async function remove(x: Extension) {
		const ok = await confirm({
			title: t('extensions.delete_title'),
			message: t('extensions.delete_confirm', { number: x.number, name: x.name }),
			confirmLabel: t('extensions.delete'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		try {
			await deleteExtension(x.id);
			toast.success(t('extensions.deleted_done', { number: x.number }));
			void load();
		} catch (err) {
			failed(err);
		}
	}

	/* ── New SIP passwords for the selected extensions (#331) ── */

	let selection = $state(new Set<string>());
	let passwords = $state.raw<{ secrets: DeviceSecret[]; numbers: Map<string, string> } | null>(null);

	async function newPasswords() {
		const ids = [...selection];
		const count = ids.length;
		const ok = await confirm({
			title: t('extensions.passwords_title'),
			message: t(pluralKey('extensions.passwords_confirm_one', 'extensions.passwords_confirm_other', count), {
				count: formatNumber(count)
			}),
			confirmLabel: t('extensions.passwords_make'),
			confirmIcon: ICONS.password,
			danger: true
		});
		if (!ok) return;
		const numbers = new Map(rows.filter((x) => selection.has(x.id)).map((x) => [x.id, x.number]));
		try {
			const result = await withStepUp(() => newDevicePasswords(ids));
			selection = new Set();
			if (result.items.length === 0) {
				toast.success(t('extensions.passwords_none'));
				return;
			}
			passwords = { secrets: result.items, numbers };
			toast.success(
				t(
					pluralKey('extensions.passwords_done_one', 'extensions.passwords_done_other', result.items.length),
					{
						count: formatNumber(result.items.length)
					}
				)
			);
		} catch (err) {
			const text = failureText(err, t('extensions.action_failed'));
			if (text) toast.error(text);
		}
	}

	let exporting = $state(false);

	/** The list as it is filtered, as a CSV file in 3CX's layout */
	async function exportCsv() {
		exporting = true;
		try {
			const { limit: _l, offset: _o, ...query } = extensionQuery(view, PAGE_SIZE);
			const [list, dids, people] = await Promise.all([
				allExtensions(query),
				can('number.view') ? allDIDs().catch(() => [] as DID[]) : Promise.resolve([] as DID[]),
				can('account.view') ? allUsers().catch(() => []) : Promise.resolve([])
			]);
			const emails = new Map(people.map((u) => [u.id, u.email]));
			const csv = extensionsCsv(list, {
				departmentName,
				email: (id) => emails.get(id) ?? '',
				dids: (id) =>
					dids
						.filter((d) => d.destination?.kind === 'extension' && d.destination.id === id)
						.map((d) => d.number)
			});
			const url = URL.createObjectURL(new Blob([csv], { type: 'text/csv;charset=utf-8' }));
			const a = document.createElement('a');
			a.href = url;
			a.download = `extensions-${fileStamp()}.csv`;
			a.click();
			setTimeout(() => URL.revokeObjectURL(url), 1000);
			toast.success(
				t(pluralKey('extensions.exported_one', 'extensions.exported_other', list.length), {
					count: formatNumber(list.length)
				})
			);
		} catch (err) {
			failed(err);
		} finally {
			exporting = false;
		}
	}

	/* ── Columns ── */

	const columns = $derived<Column<Extension>[]>([
		{ id: 'number', label: t('extensions.col_number'), cell: numberCell, primary: true, class: 'col-nowrap' },
		{ id: 'name', label: t('extensions.col_name'), cell: nameCell, minWidth: '14rem' },
		...(departments.length > 1
			? [{ id: 'department', label: t('extensions.col_department'), cell: departmentCell }]
			: []),
		{ id: 'caller_id', label: t('extensions.col_caller_id'), cell: callerCell, class: 'col-nowrap' },
		{ id: 'outbound', label: t('extensions.col_outbound'), cell: outboundCell, class: 'col-nowrap' },
		{ id: 'devices', label: t('extensions.col_devices'), cell: devicesCell, align: 'num' },
		{ id: 'status', label: t('extensions.col_status'), cell: statusCell, class: 'col-nowrap' },
		{ id: 'actions', label: t('extensions.actions'), labelHidden: true, cell: actionsCell, align: 'actions' }
	]);
</script>

{#snippet numberCell(x: Extension)}<span class="ext-number">{x.number}</span>{/snippet}

{#snippet nameCell(x: Extension)}
	<span class="cell-line">{x.name}</span>
	{#if x.account_name && x.account_name !== x.name}<span class="cell-sub">{x.account_name}</span>{/if}
	{#if !x.account_id}<span class="cell-sub">{t('extensions.no_person')}</span>{/if}
{/snippet}

{#snippet departmentCell(x: Extension)}{departmentName(x.department_id)}{/snippet}

{#snippet callerCell(x: Extension)}{#if x.outbound_caller_id}<bdi dir="ltr">{x.outbound_caller_id}</bdi
		>{:else}<Empty />{/if}{/snippet}

{#snippet outboundCell(x: Extension)}{t(OUTBOUND_KEY[x.outbound_calls])}{/snippet}

{#snippet devicesCell(x: Extension)}{x.devices}{/snippet}

{#snippet statusCell(x: Extension)}<Status
		tone={x.enabled ? 'good' : 'neutral'}
		label={x.enabled ? t('extensions.status_on') : t('extensions.status_off')}
	/>{/snippet}

{#snippet actionsCell(x: Extension)}
	<MenuButton kebab label={t('extensions.actions_for', { number: x.number })}>
		<MenuItem icon={ICONS.open} onselect={() => openRow(x)}>{t('extensions.open')}</MenuItem>
		{#if canEdit}
			<MenuItem
				class="act-edit"
				icon={ICONS.edit}
				haspopup="dialog"
				onselect={() => (sheet = { kind: 'edit', extension: x })}>{t('extensions.edit_menu')}</MenuItem
			>
			{#if x.enabled}
				<MenuItem class="act-disable" icon={ICONS.disable} onselect={() => void setEnabled(x, false)}
					>{t('extensions.disable_menu')}</MenuItem
				>
			{:else}
				<MenuItem class="act-enable" icon={ICONS.enable} onselect={() => void setEnabled(x, true)}
					>{t('extensions.enable')}</MenuItem
				>
			{/if}
		{/if}
		{#if canDelete}
			<MenuDivider />
			<MenuItem class="act-delete" icon={ICONS.delete} danger onselect={() => void remove(x)}
				>{t('extensions.delete_menu')}</MenuItem
			>
		{/if}
	</MenuButton>
{/snippet}

{#if !allowed}
	<NoAccess />
{:else}
	<div class="page page-wide extensions-page">
		<div class="page-head">
			<h1>{entryTitle(session.nav, 'admin', 'devices', t('server.nav.rooms_and_doors'))}</h1>
			<div class="page-actions">
				{#if canEdit}
					<Button
						class="add-extension"
						variant="primary"
						icon={ICONS.add}
						onclick={() => (sheet = { kind: 'edit', extension: null })}>{t('extensions.add')}</Button
					>
				{/if}
				<MenuButton class="more-actions" label={t('extensions.more')}>
					{#if canEdit}
						<MenuItem
							class="act-several"
							icon={ICONS.duplicate}
							haspopup="dialog"
							onselect={() => (sheet = { kind: 'several' })}>{t('extensions.several_menu')}</MenuItem
						>
						<MenuItem
							class="act-import"
							icon={ICONS.import}
							haspopup="dialog"
							onselect={() => (sheet = { kind: 'import' })}>{t('extensions.import_menu')}</MenuItem
						>
					{/if}
					<MenuItem class="act-export" icon={ICONS.export} onselect={() => void exportCsv()}
						>{exporting ? t('extensions.exporting') : t('extensions.export_menu')}</MenuItem
					>
					<MenuItem class="act-plan" icon={ICONS.details} href={link('/admin/devices/rooms/plan')}
						>{t('extensions.plan_menu')}</MenuItem
					>
				</MenuButton>
			</div>
		</div>
		<EntryTabs area="admin" entry="devices" />
		<ReadOnlyHint writes={['extension.edit', 'extension.delete']} />

		<section class="section" aria-labelledby="extensions-list-title">
			<h2 id="extensions-list-title" class="sr-only">{t('server.nav.extensions')}</h2>
			<Toolbar class="extensions-filters">
				{#snippet search()}<SearchField label={t('extensions.search')} bind:value={searchInput} />{/snippet}
				{#if departments.length > 1}
					<Select
						class="department-filter"
						aria-label={t('extensions.filter_department')}
						options={departmentOptions}
						value={view.department}
						onchange={(e) => show({ ...view, department: e.currentTarget.value, page: 1 })}
					/>
				{/if}
				<Select
					class="status-filter"
					aria-label={t('extensions.filter_status')}
					options={statusOptions}
					value={view.status}
					onchange={(e) =>
						show({ ...view, status: e.currentTarget.value as ExtensionListView['status'], page: 1 })}
				/>
				<Select
					class="link-filter"
					aria-label={t('extensions.filter_link')}
					options={linkOptions}
					value={view.link}
					onchange={(e) =>
						show({ ...view, link: e.currentTarget.value as ExtensionListView['link'], page: 1 })}
				/>
				{#if filtered}
					<Button
						class="clear-filters"
						size="sm"
						variant="ghost"
						onclick={() => {
							searchInput = '';
							show({ q: '', department: '', status: '', link: 'none', page: 1 });
						}}>{t('extensions.filters_clear')}</Button
					>
				{/if}
			</Toolbar>
			{#if selection.size > 0}
				<SelectionBar
					text={t(pluralKey('extensions.selected_one', 'extensions.selected_other', selection.size))}
					count={selection.size}
					onclear={() => (selection = new Set())}
				>
					{#if canEdit}
						<Button
							class="act-change-several"
							icon={ICONS.edit}
							onclick={() => (sheet = { kind: 'change', ids: [...selection] })}
							>{t('imports.change_menu')}</Button
						>
					{/if}
					{#if canDevices}
						<Button class="act-new-passwords" icon={ICONS.password} onclick={() => void newPasswords()}
							>{t('extensions.passwords_menu')}</Button
						>
					{/if}
				</SelectionBar>
			{:else if !loading && !loadError && (filtered || total > PAGE_SIZE)}
				<div class="list-count" aria-live="polite">
					<CountLine
						text={t(pluralKey('extensions.count_one', 'extensions.count_other', total))}
						values={{ count: total }}
					/>
				</div>
			{/if}
			<div class="extensions-table">
				<Table
					rows={loading && !rows.length ? [] : rows}
					{columns}
					key={(x) => x.id}
					label={t('server.nav.extensions')}
					onrowclick={openRow}
					selectable={canDevices || canEdit}
					bind:selection
					selectLabel={(x) => t('extensions.select_row', { number: x.number })}
					selectAllLabel={t('extensions.select_all')}
					loading={loading && !rows.length}
					loadingText={t('extensions.loading')}
					error={loadError}
					onretry={() => void load()}
					emptyText={filtered ? t('extensions.none_match') : t('extensions.empty')}
				/>
			</div>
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

	{#if sheet?.kind === 'edit'}
		<ExtensionSheet
			extension={sheet.extension}
			{departments}
			onclose={() => (sheet = null)}
			onsaved={() => void load()}
		/>
	{:else if sheet?.kind === 'several'}
		<AddSeveralSheet {departments} onclose={() => (sheet = null)} onsaved={() => void load()} />
	{:else if sheet?.kind === 'change'}
		<ChangeSeveralSheet
			ids={sheet.ids}
			{departments}
			onclose={() => (sheet = null)}
			onsaved={() => void load()}
		/>
	{:else if sheet?.kind === 'import'}
		<ImportSheet {departments} onclose={() => (sheet = null)} onsaved={() => void load()} />
	{/if}
	<StepUpHost />
	{#if passwords}
		{@const numbers = passwords.numbers}
		<NewPasswordsDialog
			secrets={passwords.secrets}
			number={(id) => numbers.get(id) ?? ''}
			onclose={() => (passwords = null)}
		/>
	{/if}
{/if}

<style>
	.list-count {
		margin: 0;
	}
	.extensions-table :global(.ext-number) {
		font-weight: 600;
		font-variant-numeric: tabular-nums;
	}
	.extensions-table :global(.cell-line) {
		display: block;
	}
	.extensions-table :global(.cell-sub) {
		display: block;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.extensions-table :global(td.col-nowrap) {
		white-space: nowrap;
	}
	@media (max-width: 640px) {
		.extensions-page :global(.extensions-filters > .form-select) {
			flex: 1 1 100%;
			width: 100%;
		}
	}
	@media (pointer: coarse) {
		.extensions-table :global(.row-open) {
			display: inline-flex;
			flex-direction: column;
			justify-content: center;
			min-height: 44px;
		}
	}
</style>
