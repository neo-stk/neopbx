<!--
  Lines › Sites and links (/admin/lines/sites, trunk.view). Remote sites:
  offices whose phones reach the server
  through a gateway on their network (docs/sbc.md). A row names the site,
  its department, the gateway's state and version, and its devices. Add
  site (trunk.edit from a system role) opens a sheet; the site's page pairs
  the gateway and chooses the devices. Below, the links to other phone
  systems (LinksSection, once Bridges at /admin/lines/links).
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { goto } from '$app/navigation';
	import { ApiError } from '#lib/api/client.ts';
	import { allDepartments } from '#lib/api/departments.ts';
	import { deleteSite, listSites, type Site } from '#lib/api/sites.ts';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { pluralKey, t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { STATE_KEY, STATE_TONE, TRANSPORT_KEY } from '#lib/sites/sites.ts';
	import { can, canWrite } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import CountLine from '#lib/ui/CountLine.svelte';
	import Empty from '#lib/ui/Empty.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Table from '#lib/ui/Table.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import type { Column } from '#lib/ui/table.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import LinksSection from './LinksSection.svelte';
	import SiteSheet from './SiteSheet.svelte';

	const allowed = can('trunk.view');
	const canEdit = canWrite('trunk.edit');

	let rows = $state.raw<Site[]>([]);
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let generation = 0;

	async function load() {
		const gen = ++generation;
		loading = true;
		try {
			const list = await listSites();
			if (gen !== generation) return;
			rows = list;
			loadError = null;
		} catch (err) {
			if (gen !== generation) return;
			loadError = err instanceof ApiError && err.status === 403 ? err.message : t('sites.list_failed');
		} finally {
			if (gen === generation) loading = false;
		}
	}

	$effect(() => {
		if (!allowed) return;
		untrack(() => void load());
	});

	let departmentNames = $state.raw<Record<string, string>>({});
	$effect(() => {
		if (!allowed || !can('department.view')) return;
		const ctrl = new AbortController();
		allDepartments(ctrl.signal).then(
			(list) => (departmentNames = Object.fromEntries(list.map((d) => [d.id, d.name]))),
			() => {}
		);
		return () => ctrl.abort();
	});

	let adding = $state(false);

	async function remove(s: Site) {
		const ok = await confirm({
			title: t('sites.delete_title'),
			message: t('sites.delete_confirm', { name: s.name }),
			confirmLabel: t('sites.delete_title'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		try {
			await deleteSite(s.id);
			toast.success(t('sites.deleted', { name: s.name }));
			void load();
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('sites.action_failed'));
		}
	}

	const href = (s: Site) => link(`/admin/lines/sites/${encodeURIComponent(s.id)}`);
	function open(s: Site) {
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(href(s));
	}

	const columns = $derived<Column<Site>[]>([
		{ id: 'name', label: t('sites.name'), cell: nameCell, primary: true, minWidth: '12rem' },
		{ id: 'department', label: t('sites.department'), cell: departmentCell },
		{ id: 'gateway', label: t('sites.col_gateway'), cell: gatewayCell, class: 'col-nowrap' },
		{ id: 'devices', label: t('sites.devices_title'), cell: devicesCell, class: 'col-nowrap' },
		{
			id: 'actions',
			label: t('search.group_actions'),
			labelHidden: true,
			cell: actionsCell,
			align: 'actions' as const
		}
	]);
</script>

{#snippet nameCell(s: Site)}<a href={href(s)}>{s.name}</a>{/snippet}
{#snippet departmentCell(s: Site)}{#if s.department_id}{departmentNames[s.department_id] ??
			t('sites.department_one')}{:else}{t('sites.department_all')}{/if}{/snippet}
{#snippet gatewayCell(s: Site)}
	<Status tone={STATE_TONE[s.state]} label={t(STATE_KEY[s.state])} />
	{#if s.state === 'connected' && s.transport}<span class="cell-sub">{t(TRANSPORT_KEY[s.transport])}</span
		>{/if}
	{#if s.gateway_version}<span class="cell-sub">{t('sites.version', { version: s.gateway_version })}</span
		>{/if}
{/snippet}
{#snippet devicesCell(s: Site)}{#if s.device_count}<CountLine
			text={t(pluralKey('sites.devices_one', 'sites.devices_other', s.device_count))}
			values={{ count: formatNumber(s.device_count) }}
		/>{:else}<Empty word={t('sites.no_devices')} />{/if}{/snippet}
{#snippet actionsCell(s: Site)}
	<MenuButton kebab label={t('sites.actions_for', { name: s.name })}>
		<MenuItem class="act-open" icon={ICONS.open} onselect={() => open(s)}>{t('sites.open')}</MenuItem>
		{#if canEdit}
			<MenuItem class="act-delete" icon={ICONS.delete} danger onselect={() => void remove(s)}
				>{t('sites.delete_menu')}</MenuItem
			>
		{/if}
	</MenuButton>
{/snippet}

{#if !allowed}
	<NoAccess />
{:else}
	<div class="page page-wide sites-page">
		<div class="page-head">
			<h1>{t('server.nav.sites_links')}</h1>
			{#if canEdit}
				<div class="page-actions">
					<Button class="add-site" variant="primary" icon={ICONS.add} onclick={() => (adding = true)}
						>{t('sites.add')}</Button
					>
				</div>
			{/if}
		</div>

		<section class="section" aria-labelledby="sites-title">
			<h2 id="sites-title">{t('server.nav.sites')}</h2>
			<div class="sites-table">
				<Table
					{rows}
					{columns}
					key={(s) => s.id}
					label={t('server.nav.sites')}
					loading={loading && !rows.length}
					loadingText={t('sites.loading')}
					error={loadError}
					onretry={() => void load()}
					emptyText={t('sites.empty')}
				/>
			</div>
			<p class="section-note">{t('sites.how_note')}</p>
		</section>

		<LinksSection />
	</div>

	{#if adding}
		<SiteSheet
			site={null}
			onclose={() => (adding = false)}
			onsaved={(s) => {
				adding = false;
				toast.success(t('sites.created', { name: s.name }));
				open(s);
			}}
		/>
	{/if}
{/if}

<style>
	.sites-table :global(.cell-sub) {
		display: block;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.sites-table :global(td.col-nowrap) {
		white-space: nowrap;
	}
</style>
