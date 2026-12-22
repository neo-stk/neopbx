<!--
  Desk phones (/phones, device.view): tabs in the address (?tab=).
  Phones lists every desk phone the permission reaches, set up
  automatically (NeoPBX provisions it by its MAC address) or by hand (a
  desk phone device of an extension no provisioned phone uses): the phone,
  whose it is, how it is set up and whether it is registered now
  (GET /api/desk-phones). The search finds a MAC in any form, a number or
  a name; one filter narrows to a way of setting up or a vendor. A click
  opens the phone's page, or the by-hand values of a phone set up by hand.
  Found on the network lists the phones that asked over SIP PnP, for a
  system role alone, and adds one with its model and MAC filled in.
  Add phone (device.edit) opens the sheet, which adds any phone.
  Supported phones is the catalogue with each model's capabilities and
  what each vendor leaves unconfirmed. Fetch log is every request of a
  phone. Provisioning settings (server.config) is the form of the
  server's provisioning settings.
-->
<script lang="ts">
	import EntryTabs from '#lib/shell/EntryTabs.svelte';
	import { entryTitle } from '#lib/shell/nav-model.ts';
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { ApiError } from '#lib/api/client.ts';
	import type { DeviceSecret } from '#lib/api/extensions.ts';
	import {
		listDeskPhones,
		listModels,
		listVendors,
		type DeskPhone,
		type DiscoveredPhone,
		type Phone,
		type PhoneModel,
		type PhoneVendor
	} from '#lib/api/phones.ts';
	import { pluralKey, t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import FetchLog from '#lib/phones/FetchLog.svelte';
	import FoundPhones from '#lib/phones/FoundPhones.svelte';
	import ModelCatalogue from '#lib/phones/ModelCatalogue.svelte';
	import PhoneSheet from '#lib/phones/PhoneSheet.svelte';
	import ProvisioningSettingsForm from '#lib/phones/ProvisioningSettingsForm.svelte';
	import { handOver } from '#lib/phones/handover.ts';
	import {
		deskPhonePath,
		modelName,
		registrationState,
		phonesViewFromParams,
		phonesViewSearch,
		type PhonesTab,
		type PhonesView
	} from '#lib/phones/phones.ts';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { can, canWrite, session } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import CountLine from '#lib/ui/CountLine.svelte';
	import Empty from '#lib/ui/Empty.svelte';
	import Pagination from '#lib/ui/Pagination.svelte';
	import ReadOnlyHint from '#lib/ui/ReadOnlyHint.svelte';
	import SearchField from '#lib/ui/SearchField.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Table from '#lib/ui/Table.svelte';
	import Tabs from '#lib/ui/Tabs.svelte';
	import Toolbar from '#lib/ui/Toolbar.svelte';
	import type { Column } from '#lib/ui/table.ts';
	import { ICONS } from '#lib/util/display.ts';

	const PAGE_SIZE = 50;

	const allowed = can('device.view');
	const canEdit = canWrite('device.edit');
	const canSettings = can('server.config');
	/** Phones found on the network belong to no department: a system role alone sees them */
	const canFind = session.isOwner || session.grants.everywhere.includes('device.view');

	const view = $derived(phonesViewFromParams(page.url.searchParams));
	let searchInput = $state(untrack(() => view.search));

	function show(next: PhonesView, push = true) {
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(link(`/admin/devices${phonesViewSearch(next)}`), { replace: !push, reset: false });
	}

	$effect(() => {
		const q = searchInput.trim();
		if (q === untrack(() => view.search)) return;
		const timer = setTimeout(() => show({ ...untrack(() => view), search: q, page: 1 }, false), 250);
		return () => clearTimeout(timer);
	});
	$effect(() => {
		const q = view.search;
		untrack(() => {
			if (q !== searchInput.trim()) searchInput = q;
		});
	});

	const tabs = $derived([
		{ id: 'phones', label: t('phones.tab_phones') },
		...(canFind ? [{ id: 'found', label: t('phones.tab_found') }] : []),
		{ id: 'models', label: t('phones.tab_models') },
		{ id: 'log', label: t('phones.tab_log') },
		...(canSettings ? [{ id: 'settings', label: t('phones.tab_settings') }] : [])
	]);

	/* ── The catalogue, for model names and the sheet ── */

	let models = $state.raw<PhoneModel[]>([]);
	let vendors = $state.raw<PhoneVendor[]>([]);
	$effect(() => {
		if (!allowed) return;
		const ctrl = new AbortController();
		listModels(ctrl.signal).then(
			(m) => (models = m),
			() => (models = [])
		);
		listVendors(ctrl.signal).then(
			(v) => (vendors = v),
			() => (vendors = [])
		);
		return () => ctrl.abort();
	});

	/* ── The phones ── */

	let rows = $state.raw<DeskPhone[]>([]);
	let total = $state(0);
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let generation = 0;

	async function load() {
		const gen = ++generation;
		const v = view;
		loading = true;
		try {
			const result = await listDeskPhones({
				search: v.search || undefined,
				setup: v.setup || undefined,
				vendor: v.vendor || undefined,
				limit: PAGE_SIZE,
				offset: (v.page - 1) * PAGE_SIZE
			});
			if (gen !== generation) return;
			rows = result.items;
			total = result.total;
			loadError = null;
		} catch (err) {
			if (gen !== generation) return;
			loadError = err instanceof ApiError && err.status === 403 ? err.message : t('phones.list_failed');
		} finally {
			if (gen === generation) loading = false;
		}
	}

	$effect(() => {
		if (!allowed || view.tab !== 'phones') return;
		void view.search;
		void view.setup;
		void view.vendor;
		void view.page;
		untrack(() => void load());
	});

	const filtered = $derived(!!(view.search || view.setup || view.vendor));
	/** One filter: a way of setting up, or the provisioned phones of a vendor */
	const filterOptions = $derived([
		{ value: '', label: t('phones.filter_any') },
		{ value: 'setup:automatic', label: t('phones.setup_automatic') },
		{ value: 'setup:manual', label: t('phones.setup_manual') },
		...vendors.map((v) => ({ value: `vendor:${v.id}`, label: v.name }))
	]);
	const filterValue = $derived(
		view.setup ? `setup:${view.setup}` : view.vendor ? `vendor:${view.vendor}` : ''
	);
	function filterBy(value: string) {
		const [kind, id] = value.split(':');
		show({
			...view,
			setup: kind === 'setup' ? (id as typeof view.setup) : '',
			vendor: kind === 'vendor' ? (id ?? '') : '',
			page: 1
		});
	}

	let adding = $state(false);
	/** The found phone the add sheet starts from, null for an empty one */
	let found = $state.raw<DiscoveredPhone | null>(null);

	function go(path: string | null) {
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		if (path) void goto(link(path));
	}
	const openRow = (p: DeskPhone) => go(deskPhonePath(p));
	const openPhone = (p: Phone) => go(`/admin/devices/phones/${encodeURIComponent(p.id)}`);
	/** A phone added by hand: its page shows the password this once */
	function openByHand(secret: DeviceSecret) {
		handOver(secret);
		go(`/admin/devices/phones/by-hand/${encodeURIComponent(secret.id)}`);
	}

	const columns = $derived<Column<DeskPhone>[]>([
		{ id: 'phone', label: t('phones.col_phone'), cell: phoneCell, primary: true, minWidth: '12rem' },
		{ id: 'extension', label: t('phones.col_extension'), cell: extensionCell },
		{ id: 'setup', label: t('phones.col_setup'), cell: setupCell, class: 'col-nowrap' },
		{ id: 'registered', label: t('phones.col_registered'), cell: registeredCell, class: 'col-nowrap' }
	]);
</script>

{#snippet phoneCell(p: DeskPhone)}
	<span class="cell-line phone-model"
		>{p.setup === 'automatic' ? modelName(p.model, models) : p.device_name}</span
	>
	{#if p.mac}<span class="cell-sub mono" dir="ltr">{p.mac}</span>{/if}
	{#each p.warnings ?? [] as w (w.code)}<span class="cell-sub">{w.message}</span>{/each}
{/snippet}
{#snippet extensionCell(p: DeskPhone)}
	{#if p.device_id}{t('phones.extension_line', {
			number: p.extension_number,
			name: p.extension_name
		})}{:else}<Empty word={t('phones.no_device')} />{/if}
{/snippet}
{#snippet setupCell(p: DeskPhone)}{p.setup === 'automatic'
		? t('phones.setup_automatic')
		: t('phones.setup_manual')}{/snippet}
{#snippet registeredCell(p: DeskPhone)}{@const s = registrationState(p)}<Status
		tone={s.tone}
		label={t(s.key)}
	/>{/snippet}
{#snippet emptyAdd()}<Button class="empty-add" size="sm" icon={ICONS.add} onclick={() => (adding = true)}
		>{t('phones.add')}</Button
	>{/snippet}

{#if !allowed}
	<NoAccess />
{:else}
	<div class="page page-wide phones-page">
		<div class="page-head">
			<h1>{entryTitle(session.nav, 'admin', 'devices', t('server.nav.desk_phones'))}</h1>
			{#if canEdit && view.tab === 'phones'}
				<div class="page-actions">
					<Button class="add-phone" variant="primary" icon={ICONS.add} onclick={() => (adding = true)}
						>{t('phones.add')}</Button
					>
				</div>
			{/if}
		</div>
		<EntryTabs area="admin" entry="devices" />
		<ReadOnlyHint writes={['device.edit']} />

		<Tabs
			class="phones-tabs"
			{tabs}
			value={view.tab}
			label={t('phones.tabs')}
			onchange={(id) => show({ ...view, tab: id as PhonesTab, page: 1 })}
		/>

		{#if view.tab === 'phones'}
			<section class="section" aria-labelledby="phones-list-title">
				<h2 id="phones-list-title" class="sr-only">{t('phones.tab_phones')}</h2>
				<Toolbar class="phones-filters">
					{#snippet search()}<SearchField label={t('phones.search')} bind:value={searchInput} />{/snippet}
					<Select
						class="phones-filter"
						aria-label={t('phones.filter')}
						options={filterOptions}
						value={filterValue}
						onchange={(e) => filterBy(e.currentTarget.value)}
					/>
					{#if filtered}
						<Button
							class="clear-filters"
							size="sm"
							variant="ghost"
							onclick={() => {
								searchInput = '';
								show({ ...view, search: '', setup: '', vendor: '', page: 1 });
							}}>{t('phones.filters_clear')}</Button
						>
					{/if}
				</Toolbar>
				{#if !loading && !loadError && (filtered || total > PAGE_SIZE)}
					<div class="list-count" aria-live="polite">
						<CountLine
							text={t(pluralKey('phones.count_one', 'phones.count_other', total))}
							values={{ count: total }}
						/>
					</div>
				{/if}
				<div class="phones-table">
					<Table
						rows={loading && !rows.length ? [] : rows}
						{columns}
						key={(p) => (p.phone_id ? `p${p.phone_id}` : `d${p.device_id}`)}
						label={t('phones.tab_phones')}
						onrowclick={openRow}
						loading={loading && !rows.length}
						loadingText={t('phones.loading')}
						error={loadError}
						onretry={() => void load()}
						emptyText={filtered
							? t('phones.none_match')
							: canEdit
								? t('phones.empty_add')
								: t('phones.empty')}
						emptyActions={!filtered && canEdit ? emptyAdd : undefined}
					/>
				</div>
				{#if total > PAGE_SIZE}
					<Pagination
						page={view.page}
						{total}
						pageSize={PAGE_SIZE}
						label={t('phones.pages')}
						onchange={(p) => show({ ...view, page: p })}
					/>
				{/if}
			</section>
		{:else if view.tab === 'found' && canFind}
			<FoundPhones
				{models}
				page={view.page}
				onpage={(p) => show({ ...view, page: p })}
				onadd={(p) => {
					found = p;
					adding = true;
				}}
			/>
		{:else if view.tab === 'models'}
			<ModelCatalogue {vendors} {models} />
		{:else if view.tab === 'log'}
			<FetchLog />
		{:else if view.tab === 'settings' && canSettings}
			<ProvisioningSettingsForm />
		{/if}
	</div>

	{#if adding}
		<PhoneSheet
			phone={null}
			{found}
			{models}
			{vendors}
			onclose={() => {
				adding = false;
				found = null;
			}}
			onsaved={(p) => openPhone(p)}
			onbyhand={(secret) => openByHand(secret)}
		/>
	{/if}
	<StepUpHost />
{/if}

<style>
	.list-count {
		margin: 0;
	}
	.phones-table :global(.phone-model) {
		font-weight: 600;
	}
	.phones-table :global(.cell-line) {
		display: block;
	}
	.phones-table :global(.cell-sub) {
		display: block;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.phones-table :global(td.col-nowrap) {
		white-space: nowrap;
	}
	@media (max-width: 640px) {
		.phones-page :global(.phones-filters > .form-select) {
			flex: 1 1 100%;
			width: 100%;
		}
	}
</style>
