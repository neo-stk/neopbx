<!--
  Office hours (/admin/incoming-calls/office-hours, officehours.view): the
  schedules the permission reaches, one row each with its state now and
  its week in one line. Add office hours
  (officehours.edit) opens the sheet and then the new schedule's page; a
  click on a row opens its page with the week grid, the holidays and what
  follows it.
-->
<script lang="ts">
	import EntryTabs from '#lib/shell/EntryTabs.svelte';
	import { entryTitle } from '#lib/shell/nav-model.ts';
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { ApiError } from '#lib/api/client.ts';
	import { allDepartments, type Department } from '#lib/api/departments.ts';
	import { listSchedules, type Schedule } from '#lib/api/schedules.ts';
	import { pluralKey, t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import HoursStatus from '#lib/officehours/HoursStatus.svelte';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { can, canWrite, session } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import CountLine from '#lib/ui/CountLine.svelte';
	import Pagination from '#lib/ui/Pagination.svelte';
	import ReadOnlyHint from '#lib/ui/ReadOnlyHint.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import States from '#lib/ui/States.svelte';
	import Tag from '#lib/ui/Tag.svelte';
	import { ICONS } from '#lib/util/display.ts';
	import { formatWeekday } from '#lib/i18n/format.ts';
	import { weekSummary } from '#lib/officehours/hours.ts';
	import ScheduleSheet from './ScheduleSheet.svelte';

	const PAGE_SIZE = 50;

	const allowed = can('officehours.view');
	const canCreate = canWrite('officehours.edit');

	const pageNo = $derived(Math.max(1, Number(page.url.searchParams.get('page')) || 1));

	let rows = $state.raw<Schedule[]>([]);
	let total = $state(0);
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let departments = $state.raw<Department[]>([]);
	let generation = 0;

	async function load() {
		const gen = ++generation;
		loading = true;
		try {
			const result = await listSchedules({ limit: PAGE_SIZE, offset: (pageNo - 1) * PAGE_SIZE });
			if (gen !== generation) return;
			rows = result.items;
			total = result.total;
			loadError = null;
		} catch (err) {
			if (gen !== generation) return;
			loadError = err instanceof ApiError && err.status === 403 ? err.message : t('officehours.list_failed');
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
		if (!allowed || !can('department.view')) return;
		const ctrl = new AbortController();
		allDepartments(ctrl.signal).then(
			(d) => (departments = d),
			() => (departments = [])
		);
		return () => ctrl.abort();
	});

	const departmentName = (id: string) => departments.find((d) => d.id === id)?.name ?? '';

	let adding = $state(false);

	function open(s: Schedule) {
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(link(`/admin/incoming-calls/office-hours/${encodeURIComponent(s.id)}`));
	}

	function goPage(p: number) {
		const dest = link(
			p > 1 ? `/admin/incoming-calls/office-hours?page=${p}` : '/admin/incoming-calls/office-hours'
		);
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(dest, { reset: false });
	}

	const week = (s: Schedule) =>
		weekSummary(s.hours, (i) => formatWeekday((i + 1) % 7, { short: true, words: true }), t);
</script>

{#if !allowed}
	<NoAccess />
{:else}
	<div class="page page-wide office-hours-page">
		<div class="page-head">
			<h1>{entryTitle(session.nav, 'admin', 'incoming-calls', t('server.nav.office_hours'))}</h1>
			{#if canCreate}
				<div class="page-actions">
					<Button class="add-schedule" variant="primary" icon={ICONS.add} onclick={() => (adding = true)}
						>{t('officehours.add')}</Button
					>
				</div>
			{/if}
		</div>
		<EntryTabs area="admin" entry="incoming-calls" />
		<ReadOnlyHint writes={['officehours.edit', 'officehours.override']} />

		<section class="section" aria-labelledby="schedules-title">
			<h2 id="schedules-title" class="sr-only">{t('server.nav.office_hours')}</h2>
			{#if !loading && !loadError && total > PAGE_SIZE}
				<div class="list-count" aria-live="polite">
					<CountLine
						text={t(pluralKey('officehours.count_one', 'officehours.count_other', total))}
						values={{ count: total }}
					/>
				</div>
			{/if}
			{#if loading && !rows.length}
				<States kind="loading" message={t('officehours.loading')} />
			{:else if loadError}
				<States kind="error" message={loadError} onretry={() => void load()} />
			{:else if !rows.length}
				<States kind="empty" message={t('officehours.empty')} />
			{:else}
				<ul class="schedule-list" aria-label={t('server.nav.office_hours')}>
					{#each rows as s (s.id)}
						<li>
							<a
								class="schedule-row"
								href={link(`/admin/incoming-calls/office-hours/${encodeURIComponent(s.id)}`)}
							>
								<span class="row-main">
									<span class="row-title"
										>{s.name}{#if s.department_hours}
											<Tag label={t('officehours.department_hours_tag')} />{/if}</span
									>
									<span class="row-sub">{week(s) || t('officehours.week_closed')}</span>
								</span>
								<span class="row-state"><HoursStatus value={s.state} compact /></span>
								<span class="row-meta"
									>{departmentName(s.department_id)}{#if s.code}{departmentName(s.department_id)
											? ' '
											: ''}{t('officehours.code_short', { code: s.code })}{/if}</span
								>
								<span class="row-chev" aria-hidden="true"><Icon name="chevron_right" /></span>
							</a>
						</li>
					{/each}
				</ul>
			{/if}
			{#if total > PAGE_SIZE}
				<Pagination
					page={pageNo}
					{total}
					pageSize={PAGE_SIZE}
					label={t('officehours.pages')}
					onchange={goPage}
				/>
			{/if}
		</section>
	</div>

	{#if adding}
		<ScheduleSheet schedule={null} {departments} onclose={() => (adding = false)} onsaved={(s) => open(s)} />
	{/if}
{/if}

<style>
	.list-count {
		margin: 0;
	}
	.schedule-list {
		margin: 0;
		padding: 0;
		list-style: none;
		border-top: 1px solid var(--np-line);
	}
	.schedule-row {
		display: grid;
		grid-template-columns: minmax(0, 1fr) minmax(10rem, auto) minmax(0, 12rem) 24px;
		align-items: center;
		gap: 16px;
		min-height: 62px;
		padding: 10px;
		border-bottom: 1px solid var(--np-line);
		color: inherit;
		text-decoration: none;
	}
	.schedule-row:hover {
		background: var(--np-hover);
	}
	.schedule-row:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: -2px;
	}
	.row-main {
		display: grid;
		gap: 2px;
		min-width: 0;
	}
	.row-title {
		font-size: 14px;
		font-weight: var(--strong);
	}
	.row-sub,
	.row-meta {
		color: var(--np-ink-2);
		font-size: 13px;
	}
	.row-chev {
		display: inline-flex;
		color: var(--np-ink-2);
	}
	@media (max-width: 720px) {
		.schedule-row {
			grid-template-columns: minmax(0, 1fr) 20px;
		}
		.row-state,
		.row-meta {
			grid-column: 1;
		}
		.row-chev {
			grid-column: 2;
			grid-row: 1;
		}
	}
</style>
