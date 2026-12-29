<!--
  Departments (/departments, department.view): the departments the
  permission reaches, with their members, number range, language and time
  zone. Add department (department.create) opens the sheet; a click on a
  row opens the department's page with its members. In multi-company mode
  each department is a company; people with server.config see the mode
  and the link to switch it.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { getAccountSettings } from '#lib/api/accountSettings.ts';
	import { ApiError } from '#lib/api/client.ts';
	import { listDepartments, type Department } from '#lib/api/departments.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import MultiCompanyLine from '#lib/people/MultiCompanyLine.svelte';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { can, canWrite, session } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Empty from '#lib/ui/Empty.svelte';
	import Pagination from '#lib/ui/Pagination.svelte';
	import ReadOnlyHint from '#lib/ui/ReadOnlyHint.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Table from '#lib/ui/Table.svelte';
	import Tag from '#lib/ui/Tag.svelte';
	import type { Column } from '#lib/ui/table.ts';
	import { ICONS } from '#lib/util/display.ts';
	import DepartmentSheet from './DepartmentSheet.svelte';

	const PAGE_SIZE = 50;

	const allowed = can('department.view');
	const canCreate = canWrite('department.create');

	const pageNo = $derived(Math.max(1, Number(page.url.searchParams.get('page')) || 1));

	let rows = $state.raw<Department[]>([]);
	let total = $state(0);
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let generation = 0;

	async function load() {
		const gen = ++generation;
		loading = true;
		try {
			const result = await listDepartments({ limit: PAGE_SIZE, offset: (pageNo - 1) * PAGE_SIZE });
			if (gen !== generation) return;
			rows = result.items;
			total = result.total;
			loadError = null;
		} catch (err) {
			if (gen !== generation) return;
			loadError = err instanceof ApiError && err.status === 403 ? err.message : t('departments.list_failed');
		} finally {
			if (gen === generation) loading = false;
		}
	}

	$effect(() => {
		if (!allowed) return;
		void pageNo;
		untrack(() => void load());
	});

	let multiCompany = $state<boolean | null>(null);
	$effect(() => {
		if (!allowed || !can('server.config')) return;
		const ctrl = new AbortController();
		getAccountSettings(ctrl.signal).then(
			(s) => (multiCompany = s.multi_company),
			() => (multiCompany = null)
		);
		return () => ctrl.abort();
	});

	let adding = $state(false);

	function openRow(d: Department) {
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(link(`/admin/people/departments/${encodeURIComponent(d.id)}`));
	}

	function goPage(p: number) {
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(link(p > 1 ? `/admin/people/departments?page=${p}` : '/admin/people/departments'), {
			reset: false
		});
	}

	const columns = $derived<Column<Department>[]>([
		{ id: 'name', label: t('departments.name'), cell: nameCell, primary: true, minWidth: '12rem' },
		{ id: 'members', label: t('departments.members'), cell: membersCell, align: 'num' },
		{ id: 'range', label: t('departments.range_title'), cell: rangeCell, class: 'col-nowrap' },
		{ id: 'language', label: t('departments.language'), cell: languageCell },
		{ id: 'zone', label: t('departments.time_zone'), cell: zoneCell },
		{ id: 'published', label: t('departments.published_col'), cell: publishedCell, class: 'col-nowrap' }
	]);

	const languageName = (code: string) =>
		(session.raw?.lang.available ?? []).find((l) => l.code === code)?.native ?? code;
</script>

{#snippet nameCell(d: Department)}{d.name}{#if d.is_default}
		<Tag label={t('departments.default')} />{/if}{/snippet}
{#snippet membersCell(d: Department)}{d.members}{/snippet}
{#snippet rangeCell(d: Department)}{#if d.number_range_start}{t('departments.range_text', {
			start: d.number_range_start,
			end: d.number_range_end
		})}{:else}<Empty />{/if}{/snippet}
{#snippet languageCell(d: Department)}{#if d.language}{languageName(d.language)}{:else}<Empty
			word={t('departments.language_default')}
		/>{/if}{/snippet}
{#snippet zoneCell(d: Department)}{#if d.time_zone}{d.time_zone.replace(/_/g, ' ')}{:else}<Empty
			word={t('departments.zone_default')}
		/>{/if}{/snippet}
{#snippet publishedCell(d: Department)}<Status
		tone={d.published ? 'good' : 'neutral'}
		label={d.published ? t('departments.published_yes') : t('departments.published_no')}
	/>{/snippet}

{#if !allowed}
	<NoAccess />
{:else}
	<div class="page page-wide departments-page">
		<div class="page-head">
			<h1>{t('server.nav.departments')}</h1>
			{#if canCreate}
				<div class="page-actions">
					<Button class="add-department" variant="primary" icon={ICONS.add} onclick={() => (adding = true)}
						>{t('departments.add')}</Button
					>
				</div>
			{/if}
		</div>
		<ReadOnlyHint
			writes={['department.create', 'department.edit', 'department.delete', 'department.members']}
		/>
		{#if multiCompany !== null}<MultiCompanyLine on={multiCompany} />{/if}

		<section class="section" aria-labelledby="departments-title">
			<h2 id="departments-title" class="sr-only">{t('server.nav.departments')}</h2>
			<Table
				{rows}
				{columns}
				key={(d) => d.id}
				label={t('server.nav.departments')}
				onrowclick={openRow}
				loading={loading && !rows.length}
				loadingText={t('departments.loading')}
				error={loadError}
				onretry={() => void load()}
				emptyText={t('departments.empty')}
			/>
			{#if total > PAGE_SIZE}
				<Pagination
					page={pageNo}
					{total}
					pageSize={PAGE_SIZE}
					label={t('departments.pages')}
					onchange={goPage}
				/>
			{/if}
		</section>
	</div>

	{#if adding}
		<DepartmentSheet
			department={null}
			multiCompany={multiCompany ?? false}
			onclose={() => (adding = false)}
			onsaved={() => void load()}
		/>
	{/if}
{/if}

<style>
	.departments-page :global(td.col-nowrap) {
		white-space: nowrap;
	}
</style>
