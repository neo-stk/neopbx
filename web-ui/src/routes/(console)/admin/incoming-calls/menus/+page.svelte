<!--
  Digital receptionists (/receptionists, ivr.view): the IVR menus the
  permission reaches, by number, with their keys, whether callers may
  dial an extension, and the office hours they follow. Add menu (ivr.edit)
  opens the sheet and then the new menu's page with its key table.
-->
<script lang="ts">
	import EntryTabs from '#lib/shell/EntryTabs.svelte';
	import { entryTitle } from '#lib/shell/nav-model.ts';
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { ApiError } from '#lib/api/client.ts';
	import { allDepartments, type Department } from '#lib/api/departments.ts';
	import { listMenus, type IVRMenu } from '#lib/api/ivr.ts';
	import { allSchedules, type Schedule } from '#lib/api/schedules.ts';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { pluralKey, t, tn } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { can, canWrite, session } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import CountLine from '#lib/ui/CountLine.svelte';
	import Empty from '#lib/ui/Empty.svelte';
	import Pagination from '#lib/ui/Pagination.svelte';
	import ReadOnlyHint from '#lib/ui/ReadOnlyHint.svelte';
	import Table from '#lib/ui/Table.svelte';
	import type { Column } from '#lib/ui/table.ts';
	import { ICONS } from '#lib/util/display.ts';
	import MenuSheet from './MenuSheet.svelte';

	const PAGE_SIZE = 50;

	const allowed = can('ivr.view');
	const canCreate = canWrite('ivr.edit');

	const pageNo = $derived(Math.max(1, Number(page.url.searchParams.get('page')) || 1));

	let rows = $state.raw<IVRMenu[]>([]);
	let total = $state(0);
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let departments = $state.raw<Department[]>([]);
	let schedules = $state.raw<Schedule[]>([]);
	let generation = 0;

	async function load() {
		const gen = ++generation;
		loading = true;
		try {
			const result = await listMenus({ limit: PAGE_SIZE, offset: (pageNo - 1) * PAGE_SIZE });
			if (gen !== generation) return;
			rows = result.items;
			total = result.total;
			loadError = null;
		} catch (err) {
			if (gen !== generation) return;
			loadError = err instanceof ApiError && err.status === 403 ? err.message : t('ivr.list_failed');
		} finally {
			if (gen === generation) loading = false;
		}
	}

	$effect(() => {
		if (!allowed) return;
		void pageNo;
		untrack(() => void load());
	});

	$effect(() => {
		if (!allowed) return;
		const ctrl = new AbortController();
		if (can('department.view'))
			allDepartments(ctrl.signal).then(
				(d) => (departments = d),
				() => (departments = [])
			);
		if (can('officehours.view'))
			allSchedules(ctrl.signal).then(
				(s) => (schedules = s),
				() => (schedules = [])
			);
		return () => ctrl.abort();
	});

	let adding = $state(false);

	function open(m: IVRMenu) {
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(link(`/admin/incoming-calls/menus/${encodeURIComponent(m.id)}`));
	}

	function goPage(p: number) {
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(link(p > 1 ? `/admin/incoming-calls/menus?page=${p}` : '/admin/incoming-calls/menus'), {
			reset: false
		});
	}

	const scheduleName = (id: string) => schedules.find((s) => s.id === id)?.name ?? '';

	const columns = $derived<Column<IVRMenu>[]>([
		{ id: 'number', label: t('ivr.number'), cell: numberCell, class: 'col-nowrap' },
		{ id: 'name', label: t('ivr.name'), cell: nameCell, primary: true },
		{ id: 'keys', label: t('ivr.keys'), cell: keysCell, class: 'col-nowrap' },
		{ id: 'direct', label: t('ivr.direct_dial_col'), cell: directCell, class: 'col-more' },
		{ id: 'hours', label: t('ivr.hours_col'), cell: hoursCell, class: 'col-more' }
	]);
</script>

{#snippet numberCell(m: IVRMenu)}{m.number}{/snippet}
{#snippet nameCell(m: IVRMenu)}{m.name}{/snippet}
{#snippet keysCell(m: IVRMenu)}{#if m.options.length}{tn('ivr.keys_one', 'ivr.keys_other', m.options.length, {
			count: formatNumber(m.options.length)
		})}{:else}<Empty />{/if}{/snippet}
{#snippet directCell(m: IVRMenu)}{m.direct_dial ? t('ivr.yes') : t('ivr.no')}{/snippet}
{#snippet hoursCell(m: IVRMenu)}{#if m.schedule_id}{scheduleName(m.schedule_id) ||
			t('ivr.hours_some')}{:else}<Empty word={t('ivr.hours_always')} />{/if}{/snippet}

{#if !allowed}
	<NoAccess />
{:else}
	<div class="page page-wide receptionists-page">
		<div class="page-head">
			<h1>{entryTitle(session.nav, 'admin', 'incoming-calls', t('server.nav.menus'))}</h1>
			{#if canCreate}
				<div class="page-actions">
					<Button class="add-menu" variant="primary" icon={ICONS.add} onclick={() => (adding = true)}
						>{t('ivr.add')}</Button
					>
				</div>
			{/if}
		</div>
		<EntryTabs area="admin" entry="incoming-calls" />
		<ReadOnlyHint writes={['ivr.edit']} />

		<section class="section" aria-labelledby="menus-title">
			<h2 id="menus-title" class="sr-only">{t('server.nav.menus')}</h2>
			{#if !loading && !loadError && total > PAGE_SIZE}
				<div class="list-count" aria-live="polite">
					<CountLine
						text={t(pluralKey('ivr.count_one', 'ivr.count_other', total))}
						values={{ count: total }}
					/>
				</div>
			{/if}
			<Table
				{rows}
				{columns}
				key={(m) => m.id}
				label={t('server.nav.menus')}
				onrowclick={open}
				loading={loading && !rows.length}
				loadingText={t('ivr.loading')}
				error={loadError}
				onretry={() => void load()}
				emptyText={t('ivr.empty')}
			/>
			{#if total > PAGE_SIZE}
				<Pagination page={pageNo} {total} pageSize={PAGE_SIZE} label={t('ivr.pages')} onchange={goPage} />
			{/if}
		</section>
	</div>

	{#if adding}
		<MenuSheet {departments} onclose={() => (adding = false)} onsaved={(m) => open(m)} />
	{/if}
{/if}

<style>
	.list-count {
		margin: 0;
	}
	.receptionists-page :global(td.col-nowrap) {
		white-space: nowrap;
	}
	/* A phone shows which menu it is; the menu's page has the rest (#386) */
	@media (max-width: 720px) {
		.receptionists-page :global(.col-more) {
			display: none;
		}
	}
</style>
