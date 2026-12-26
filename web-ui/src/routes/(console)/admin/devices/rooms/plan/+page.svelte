<!--
  The number plan (/admin/devices/rooms/plan, extension.view): a department's space
  of internal numbers (its number range, or 100 to 999 when it has none)
  with how much is taken and free and the free numbers in runs
  (GET /api/numbers/space), and every taken number with what owns it
  (GET /api/numbers, searched and paged by the server). In multi-company
  mode each company keeps to its range; the range is set on the
  department's page. The department and the search live in the address
  (?department=&q=&page=).
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { ApiError } from '#lib/api/client.ts';
	import { allDepartments, type Department } from '#lib/api/departments.ts';
	import {
		listNumbers,
		numberSpace,
		type FreeRange,
		type NumberEntry,
		type NumberSpace
	} from '#lib/api/extensions.ts';
	import { NUMBER_KIND_KEY } from '#lib/extensions/labels.ts';
	import { planViewFromParams, planViewSearch, type PlanView } from '#lib/extensions/view.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { setPageTitle } from '#lib/shell/page.svelte.ts';
	import { can } from '#lib/state/session.svelte.ts';
	import CountLine from '#lib/ui/CountLine.svelte';
	import Pagination from '#lib/ui/Pagination.svelte';
	import SearchField from '#lib/ui/SearchField.svelte';
	import Select from '#lib/ui/Select.svelte';
	import States from '#lib/ui/States.svelte';
	import Table from '#lib/ui/Table.svelte';
	import Toolbar from '#lib/ui/Toolbar.svelte';
	import type { Column } from '#lib/ui/table.ts';

	const PAGE_SIZE = 100;

	const allowed = can('extension.view');

	$effect(() => setPageTitle(t('extensions.plan_title')));

	const view = $derived(planViewFromParams(page.url.searchParams));
	let searchInput = $state(untrack(() => view.q));

	function show(next: PlanView, push = true) {
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(link(`/admin/devices/rooms/plan${planViewSearch(next)}`), { replace: !push, reset: false });
	}

	$effect(() => {
		const q = searchInput.trim();
		if (q === untrack(() => view.q)) return;
		const timer = setTimeout(() => show({ ...untrack(() => view), q, page: 1 }, false), 250);
		return () => clearTimeout(timer);
	});
	// Only a change of the search in the address may set the field: another
	// filter changing the address must not undo what is being typed.
	const viewSearched = $derived(view.q);
	$effect(() => {
		const q = viewSearched;
		untrack(() => {
			if (q !== searchInput.trim()) searchInput = q;
		});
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

	/* ── The space ── */

	let space = $state.raw<NumberSpace | null>(null);
	let spaceError = $state<string | null>(null);
	let spaceGen = 0;
	// The free runs come a page at a time: a large range has many (#373)
	const RUN_PAGE = 100;
	let runPage = $state(1);

	async function loadSpace() {
		const gen = ++spaceGen;
		try {
			const s = await numberSpace(view.department, RUN_PAGE, (runPage - 1) * RUN_PAGE);
			if (gen !== spaceGen) return;
			space = s;
			spaceError = null;
		} catch (err) {
			if (gen !== spaceGen) return;
			spaceError = err instanceof ApiError && err.message ? err.message : t('extensions.plan_failed');
		}
	}

	let runsOf = '';
	$effect(() => {
		if (!allowed) return;
		const department = view.department;
		const p = runPage;
		untrack(() => {
			// Another department starts at its first runs
			if (department !== runsOf) {
				runsOf = department;
				if (p !== 1) {
					runPage = 1;
					return;
				}
			}
			void loadSpace();
		});
	});

	/* ── The taken numbers ── */

	let rows = $state.raw<NumberEntry[]>([]);
	let total = $state(0);
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let generation = 0;

	async function load() {
		const gen = ++generation;
		const v = view;
		loading = true;
		try {
			const result = await listNumbers({
				q: v.q,
				department_id: v.department,
				limit: PAGE_SIZE,
				offset: (v.page - 1) * PAGE_SIZE
			});
			if (gen !== generation) return;
			rows = result.items;
			total = result.total;
			loadError = null;
		} catch (err) {
			if (gen !== generation) return;
			loadError = err instanceof ApiError && err.status === 403 ? err.message : t('extensions.plan_failed');
		} finally {
			if (gen === generation) loading = false;
		}
	}

	$effect(() => {
		if (!allowed) return;
		void view;
		untrack(() => void load());
	});

	const departmentOptions = $derived(departments.map((d) => ({ value: d.id, label: d.name })));

	const takenColumns = $derived<Column<NumberEntry>[]>([
		{ id: 'number', label: t('extensions.col_number'), cell: takenNumber, class: 'col-nowrap' },
		{ id: 'kind', label: t('extensions.col_kind'), cell: takenKind },
		{ id: 'owner', label: t('extensions.col_owner'), cell: takenOwner, minWidth: '12rem' },
		...(departments.length > 1
			? [{ id: 'department', label: t('extensions.col_department'), cell: takenDepartment }]
			: [])
	]);
	const freeColumns = $derived<Column<FreeRange>[]>([
		{ id: 'from', label: t('extensions.col_from'), cell: freeFrom, class: 'col-nowrap' },
		{ id: 'to', label: t('extensions.col_to'), cell: freeTo, class: 'col-nowrap' },
		{ id: 'count', label: t('extensions.col_count'), cell: freeCount, align: 'num' }
	]);
</script>

{#snippet takenNumber(n: NumberEntry)}<span class="num">{n.number}</span>{/snippet}
{#snippet takenKind(n: NumberEntry)}{@const key = NUMBER_KIND_KEY[n.kind]}{key ? t(key) : n.kind}{/snippet}
{#snippet takenOwner(n: NumberEntry)}
	{#if n.kind === 'extension'}
		<a href={link(`/admin/devices/rooms/${encodeURIComponent(n.owner_id)}`)}>{n.name || n.number}</a>
	{:else}{n.name}{/if}
{/snippet}
{#snippet takenDepartment(n: NumberEntry)}{departmentName(n.department_id)}{/snippet}
{#snippet freeFrom(r: FreeRange)}<span class="num">{r.start}</span>{/snippet}
{#snippet freeTo(r: FreeRange)}<span class="num">{r.end}</span>{/snippet}
{#snippet freeCount(r: FreeRange)}{r.count}{/snippet}

{#if !allowed}
	<NoAccess />
{:else}
	<div class="page page-wide plan-page">
		<div class="page-head">
			<h1>{t('extensions.plan_title')}</h1>
		</div>

		{#if departments.length > 1}
			<Toolbar class="plan-department">
				<Select
					class="department-filter"
					aria-label={t('extensions.filter_department')}
					options={departmentOptions}
					value={view.department || space?.department_id || ''}
					onchange={(e) => show({ ...view, department: e.currentTarget.value, page: 1 })}
				/>
			</Toolbar>
		{/if}

		<div class="page-cols">
			<div class="page-main">
				<section class="section" aria-labelledby="plan-taken-title">
					<h2 id="plan-taken-title">{t('extensions.plan_taken_title')}</h2>
					<Toolbar class="plan-filters">
						{#snippet search()}<SearchField
								label={t('extensions.plan_search')}
								bind:value={searchInput}
							/>{/snippet}
					</Toolbar>
					<div class="plan-table">
						<Table
							rows={loading && !rows.length ? [] : rows}
							columns={takenColumns}
							key={(n) => n.number}
							label={t('extensions.plan_taken_title')}
							loading={loading && !rows.length}
							loadingText={t('extensions.plan_loading')}
							error={loadError}
							onretry={() => void load()}
							emptyText={view.q ? t('extensions.plan_none_match') : t('extensions.plan_empty')}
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
			<aside class="page-side" aria-labelledby="plan-space-title">
				<section class="section">
					<h2 id="plan-space-title">{t('extensions.plan_space_title')}</h2>
					{#if spaceError}
						<States kind="error" message={spaceError} onretry={() => void loadSpace()} />
					{:else if !space}
						<States kind="loading" message={t('extensions.plan_loading')} />
					{:else}
						<p class="space-line">
							{space.own_range
								? t('extensions.plan_own_range', {
										start: space.start,
										end: space.end,
										department: departmentName(space.department_id)
									})
								: t('extensions.plan_default_range', { start: space.start, end: space.end })}
						</p>
						<CountLine
							text={t('extensions.plan_counts')}
							values={{ free: space.free, taken: space.taken, reserved: space.reserved }}
						/>
						{#if !space.own_range}<p class="space-note">{t('extensions.plan_range_hint')}</p>{/if}
						<div class="plan-table">
							<Table
								rows={space.ranges}
								columns={freeColumns}
								key={(r) => r.start}
								label={t('extensions.plan_free_title')}
								labelVisible
								height="28rem"
								emptyText={t('extensions.plan_full')}
							/>
						</div>
						{#if space.ranges_total > RUN_PAGE}
							<Pagination
								page={runPage}
								total={space.ranges_total}
								pageSize={RUN_PAGE}
								label={t('extensions.plan_free_title')}
								onchange={(p) => (runPage = p)}
							/>
						{/if}
					{/if}
				</section>
			</aside>
		</div>
	</div>
{/if}

<style>
	.space-line,
	.space-note {
		margin: 0 0 var(--space-2);
		max-width: var(--measure);
	}
	.space-note {
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.plan-table :global(.num) {
		font-variant-numeric: tabular-nums;
	}
	.plan-table :global(td.col-nowrap) {
		white-space: nowrap;
	}
</style>
