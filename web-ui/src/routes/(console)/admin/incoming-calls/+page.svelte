<!--
  Incoming calls, Numbers (/admin/incoming-calls, number.view): what
  happens when someone calls. Per number from outside (DID) its path as a
  readable line, for open office hours and outside them
  (GET /api/incoming-paths, docs/incoming-paths.md). A row opens the
  number's page, where the path is changed in place. Search, the
  department filter and the page are in the address (?q=&department=&page=).
  Add number (number.edit) opens the sheet for one number or a range.
  A number that takes faxes too has the fax mark; its row's menu turns
  that on or off at once (PUT/DELETE /api/fax/detection/{did}, the server
  picks the box).

  The page loads its list once and then follows the live events that change
  a path: a person's devices going on- or offline, a status, a line's state.
  Those reload the list once, after a short pause, never in a loop.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { ApiError } from '#lib/api/client.ts';
	import { allDepartments, type Department } from '#lib/api/departments.ts';
	import { removeDetection, setDetection } from '#lib/api/fax.ts';
	import { listIncomingPaths, type IncomingPath } from '#lib/api/incoming.ts';
	import { listTrunks, type Trunk } from '#lib/api/trunks.ts';
	import { pluralKey, t } from '#lib/i18n/i18n.svelte.ts';
	import { phoneText } from '#lib/i18n/phone.ts';
	import PathLine from '#lib/incoming/PathLine.svelte';
	import { relevantEvent } from '#lib/incoming/live.ts';
	import { link } from '#lib/nav.ts';
	import EntryTabs from '#lib/shell/EntryTabs.svelte';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { onConsoleEvents } from '#lib/shell/live-events.svelte.ts';
	import { entryTitle } from '#lib/shell/nav-model.ts';
	import { can, canWrite, session } from '#lib/state/session.svelte.ts';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import { numberViewFromParams, numberViewSearch, type NumberView } from '#lib/trunks/trunks.ts';
	import Button from '#lib/ui/Button.svelte';
	import CountLine from '#lib/ui/CountLine.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Pagination from '#lib/ui/Pagination.svelte';
	import ReadOnlyHint from '#lib/ui/ReadOnlyHint.svelte';
	import SearchField from '#lib/ui/SearchField.svelte';
	import Select from '#lib/ui/Select.svelte';
	import States from '#lib/ui/States.svelte';
	import Toolbar from '#lib/ui/Toolbar.svelte';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import DIDSheet from './DIDSheet.svelte';
	import ImportSheet from './ImportSheet.svelte';

	const PAGE_SIZE = 50;

	const allowed = can('number.view');
	const canEdit = canWrite('number.edit');

	const view = $derived(numberViewFromParams(page.url.searchParams));
	let searchInput = $state(untrack(() => view.q));

	function show(next: NumberView, push = true) {
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(link(`/admin/incoming-calls${numberViewSearch(next)}`), { replace: !push, reset: false });
	}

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

	let rows = $state.raw<IncomingPath[]>([]);
	let total = $state(0);
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let generation = 0;

	async function load() {
		const gen = ++generation;
		const v = view;
		if (!rows.length) loading = true;
		try {
			const result = await listIncomingPaths({
				q: v.q || undefined,
				trunk_id: v.trunk || undefined,
				department_id: v.department || undefined,
				limit: PAGE_SIZE,
				offset: (v.page - 1) * PAGE_SIZE
			});
			if (gen !== generation) return;
			rows = result.items;
			total = result.total;
			loadError = null;
		} catch (err) {
			if (gen !== generation) return;
			loadError = err instanceof ApiError && err.status === 403 ? err.message : t('incoming.list_failed');
		} finally {
			if (gen === generation) loading = false;
		}
	}

	$effect(() => {
		if (!allowed) return;
		void view;
		untrack(() => void load());
	});

	// A live event that changes a path shown here reloads the list once,
	// after the events of the moment have arrived.
	$effect(() => {
		if (!allowed) return;
		let timer: ReturnType<typeof setTimeout> | undefined;
		const off = onConsoleEvents((e) => {
			if (
				!relevantEvent(
					e,
					untrack(() => rows)
				)
			)
				return;
			clearTimeout(timer);
			timer = setTimeout(() => untrack(() => void load()), 800);
		});
		return () => {
			off();
			clearTimeout(timer);
		};
	});

	let trunks = $state.raw<Trunk[]>([]);
	let departments = $state.raw<Department[]>([]);
	$effect(() => {
		if (!allowed) return;
		const ctrl = new AbortController();
		untrack(() => {
			if (can('trunk.view'))
				listTrunks(ctrl.signal).then(
					(list) => (trunks = list),
					() => (trunks = [])
				);
			if (can('department.view'))
				allDepartments(ctrl.signal).then(
					(list) => (departments = list),
					() => (departments = [])
				);
		});
		return () => ctrl.abort();
	});

	const filtered = $derived(!!(view.q || view.trunk || view.department));
	let adding = $state(false);
	let importing = $state(false);

	async function setFax(p: IncomingPath, on: boolean) {
		const number = phoneText(p.number);
		try {
			if (on) {
				const d = await setDetection(p.did_id);
				toast.success(t('fax.switch_on_done', { number, box: d.box_name }));
			} else {
				await removeDetection(p.did_id);
				toast.success(t('fax.switch_off_done', { number }));
			}
			void load();
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('fax.action_failed'));
		}
	}

	function open(p: IncomingPath) {
		return link(`/admin/incoming-calls/numbers/${encodeURIComponent(p.did_id)}`);
	}
</script>

<StepUpHost />
{#if !allowed}
	<NoAccess />
{:else}
	<div class="page page-wide numbers-page">
		<div class="page-head">
			<h1>{entryTitle(session.nav, 'admin', 'incoming-calls', t('server.nav.numbers'))}</h1>
			{#if canEdit && trunks.length}
				<div class="page-actions">
					<Button class="add-number" variant="primary" icon={ICONS.add} onclick={() => (adding = true)}
						>{t('numbers.add')}</Button
					>
					<MenuButton class="more-actions" label={t('extensions.more')}>
						<MenuItem
							class="act-import"
							icon={ICONS.import}
							haspopup="dialog"
							onselect={() => (importing = true)}>{t('extensions.import_menu')}</MenuItem
						>
					</MenuButton>
				</div>
			{/if}
		</div>
		<EntryTabs area="admin" entry="incoming-calls" />
		<ReadOnlyHint writes={['number.edit']} />

		<section class="section" aria-labelledby="numbers-title">
			<h2 id="numbers-title" class="sr-only">{t('incoming.paths_title')}</h2>
			{#if total > 8 || filtered || departments.length > 1 || trunks.length > 1}
				<Toolbar class="numbers-filters">
					{#snippet search()}<SearchField label={t('numbers.search')} bind:value={searchInput} />{/snippet}
					{#if departments.length > 1}
						<Select
							class="department-filter"
							aria-label={t('numbers.filter_department')}
							options={[
								{ value: '', label: t('numbers.filter_department_any') },
								...departments.map((x) => ({ value: x.id, label: x.name }))
							]}
							value={view.department}
							onchange={(e) => show({ ...view, department: e.currentTarget.value, page: 1 })}
						/>
					{/if}
					{#if trunks.length > 1}
						<Select
							class="trunk-filter"
							aria-label={t('numbers.filter_trunk')}
							options={[
								{ value: '', label: t('numbers.filter_trunk_any') },
								...trunks.map((x) => ({ value: x.id, label: x.name }))
							]}
							value={view.trunk}
							onchange={(e) => show({ ...view, trunk: e.currentTarget.value, page: 1 })}
						/>
					{/if}
					{#if filtered}
						<Button
							size="sm"
							variant="ghost"
							onclick={() => {
								searchInput = '';
								show({ q: '', trunk: '', department: '', page: 1 });
							}}>{t('numbers.filters_clear')}</Button
						>
					{/if}
				</Toolbar>
			{/if}

			{#if loading && !rows.length}
				<States kind="loading" message={t('incoming.loading')} />
			{:else if loadError}
				<States kind="error" message={loadError} onretry={() => void load()} />
			{:else if !rows.length}
				<div class="empty">
					<States kind="empty" message={filtered ? t('numbers.none_match') : t('incoming.empty')} />
					{#if !filtered && canEdit && trunks.length}
						<Button icon={ICONS.add} onclick={() => (adding = true)}>{t('numbers.add')}</Button>
					{/if}
				</div>
			{:else}
				{#if filtered || total > PAGE_SIZE}
					<div class="list-count" aria-live="polite">
						<CountLine
							text={t(pluralKey('numbers.count_one', 'numbers.count_other', total))}
							values={{ count: total }}
						/>
					</div>
				{/if}
				<ul class="number-list" aria-label={t('incoming.paths_title')}>
					{#each rows as p (p.did_id)}
						<li class={['number-item', canEdit && 'has-menu']}>
							<a class="number-row" href={open(p)}>
								<span class="number-id">
									<span class="number-digits"
										>{phoneText(p.number)}{#if p.fax_detect}<span
												class="fax-mark"
												title={t('fax.mark_takes_faxes')}
												><Icon name="fax" /><span class="sr-only">{t('fax.mark_takes_faxes')}</span></span
											>{/if}</span
									>
									{#if p.name}<span class="number-label">{p.name}</span>{/if}
								</span>
								<PathLine path={p} />
								<span class="row-chev" aria-hidden="true"><Icon name="chevron_right" /></span>
							</a>
							{#if canEdit}
								<span class="row-menu">
									<MenuButton kebab label={t('numbers.actions_for', { number: phoneText(p.number) })}>
										<MenuItem
											class="act-fax"
											type="checkbox"
											checked={p.fax_detect}
											hint={t('fax.switch_at_once')}
											onselect={() => void setFax(p, !p.fax_detect)}>{t('fax.switch_label')}</MenuItem
										>
									</MenuButton>
								</span>
							{/if}
						</li>
					{/each}
				</ul>
				{#if total > PAGE_SIZE}
					<Pagination
						page={view.page}
						{total}
						pageSize={PAGE_SIZE}
						label={t('numbers.pages')}
						onchange={(p) => show({ ...view, page: p })}
					/>
				{/if}
			{/if}
		</section>
	</div>

	{#if adding}
		<DIDSheet
			did={null}
			{trunks}
			{departments}
			trunkId={view.trunk}
			onclose={() => (adding = false)}
			onsaved={() => void load()}
		/>
	{:else if importing}
		<ImportSheet
			{trunks}
			{departments}
			trunkId={view.trunk}
			onclose={() => (importing = false)}
			onsaved={() => void load()}
		/>
	{/if}
{/if}

<style>
	.list-count {
		margin: 0;
	}
	.empty {
		display: grid;
		justify-items: start;
		gap: var(--space-3);
	}
	.number-list {
		margin: 0;
		padding: 0;
		list-style: none;
		border-top: 1px solid var(--np-line);
	}
	.number-item {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		align-items: start;
		border-bottom: 1px solid var(--np-line);
		transition: background-color var(--np-motion-fill);
	}
	.number-item.has-menu {
		grid-template-columns: minmax(0, 1fr) auto;
	}
	.number-item:hover {
		background: var(--np-hover);
	}
	.row-menu {
		display: inline-flex;
		padding: 10px 6px 0 0;
	}
	.number-row {
		display: grid;
		grid-template-columns: 224px minmax(0, 1fr) 24px;
		align-items: start;
		gap: 20px;
		padding: 18px 10px;
		color: inherit;
		text-decoration: none;
	}
	.fax-mark {
		display: inline-flex;
		margin-inline-start: 6px;
		color: var(--np-ink-2);
		vertical-align: -3px;
	}
	.fax-mark :global(.material-icons) {
		font-size: 16px;
	}
	.number-row:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: -2px;
	}
	.number-id {
		display: grid;
		gap: 2px;
	}
	.number-digits {
		color: var(--np-ink);
		font-size: 15px;
		font-weight: 600;
		font-variant-numeric: tabular-nums;
	}
	.number-label {
		color: var(--np-ink-2);
		font-size: 13px;
	}
	.row-chev {
		display: inline-flex;
		color: var(--np-ink-2);
	}
	@media (max-width: 720px) {
		.number-row {
			grid-template-columns: minmax(0, 1fr) 20px;
			gap: 8px 12px;
			padding: 14px 4px;
		}
		.row-menu {
			padding-top: 6px;
		}
		.number-row :global(.path-tracks) {
			grid-column: 1 / -1;
			grid-row: 2;
		}
	}
	@media (pointer: coarse) {
		.number-row {
			min-height: 44px;
		}
	}
</style>
