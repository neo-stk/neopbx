<!--
  People (/admin/people, account.view): every person the permission
  reaches, one row each that says whether a call reaches them now
  (GET /api/people, docs/people.md). Search, department and the filters
  Cannot be reached and No device live in the address
  (lib/people/reach.ts peopleViewFromParams), so Back undoes a filter and
  a link shows the same list. The server filters, counts and pages.

  The page loads once per view and then follows the console events:
  a device that registers or drops, an extension's line and status change
  the row in place; a lost link to the phone engine or a resync loads the
  list again. The counts cover more people than the page holds, so a
  device of someone not on the page, or a reach that changes under the
  reach filter, loads the view again, at most once a second
  (lib/people/reach.ts applyListEvent). It never asks the server in a loop.

  A row opens the person's page (/admin/people/users/<id>), which holds the
  account, the extension, the devices, forwarding and voicemail. The row
  menu makes a password link for a local account (account.edit) and
  deletes an account (account.delete), as the person's page does (#1244).
  Add a person (account.create) opens the sheet; Import CSV and Export CSV
  are under More. People the caller may change (account.edit or
  department.members), without themselves and accounts with a system role,
  can be selected and changed together (ChangeSeveralSheet).
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import { beforeNavigate, goto } from '$app/navigation';
	import { ApiError } from '#lib/api/client.ts';
	import { allDepartments, type Department } from '#lib/api/departments.ts';
	import {
		FLAGS,
		listPeople,
		type Engine,
		type PeopleFlag,
		type Person,
		type ReachCounts
	} from '#lib/api/people.ts';
	import { confirmEmails, createPasswordLink, deleteUser, type PasswordLink } from '#lib/api/users.ts';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { t, tn } from '#lib/i18n/i18n.svelte.ts';
	import type { ImportedUser } from '#lib/api/imports.ts';
	import { link } from '#lib/nav.ts';
	import PasswordLinkView from '#lib/people/PasswordLinkView.svelte';
	import PersonRow from '#lib/people/PersonRow.svelte';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import { skipReasons } from '#lib/people/confirm-skips.ts';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import {
		applyListEvent,
		peopleViewFromParams,
		peopleViewSearch,
		type PeopleSort,
		type PeopleView,
		type ReachFilter
	} from '#lib/people/reach.ts';
	import SelectionBar from '#lib/shell/SelectionBar.svelte';
	import { boardSync } from '#lib/supervisor/live-board.ts';
	import { takeIntent } from '#lib/shell/intent.svelte.ts';
	import { onConsoleEvents } from '#lib/shell/live-events.svelte.ts';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { can, canWrite, session } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuDivider from '#lib/ui/MenuDivider.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Pagination from '#lib/ui/Pagination.svelte';
	import SearchField from '#lib/ui/SearchField.svelte';
	import SegmentedFilter from '#lib/ui/SegmentedFilter.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Skeleton from '#lib/ui/Skeleton.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import States from '#lib/ui/States.svelte';
	import { ICONS } from '#lib/util/display.ts';
	import AddPersonSheet from './AddPersonSheet.svelte';
	import ChangeSeveralSheet from './ChangeSeveralSheet.svelte';
	import ImportedLinksDialog from './ImportedLinksDialog.svelte';
	import ImportSheet from './ImportSheet.svelte';

	const PAGE_SIZE = 50;

	const allowed = can('account.view');
	const canCreate = canWrite('account.create');
	const canEdit = canWrite('account.edit');
	const canDelete = canWrite('account.delete');
	const canChange = canEdit || canWrite('department.members');

	/* ── The view, from the address ── */

	const view = $derived(peopleViewFromParams(page.url.searchParams));
	let searchInput = $state(untrack(() => view.q));

	function show(next: PeopleView, push = true) {
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(link(`/admin/people${peopleViewSearch(next)}`), { replace: !push, reset: false });
	}

	let adding = $state(false);
	$effect(() => {
		if (canCreate && takeIntent('add-person')) untrack(() => (adding = true));
	});

	// Typing stays instant; the list follows a moment later, on page 1.
	// Leaving the list (a row opened right after typing) drops the pending
	// search, so it cannot take the person back to the list
	let searchTimer: ReturnType<typeof setTimeout> | undefined;
	$effect(() => {
		const q = searchInput.trim();
		if (q === untrack(() => view.q)) return;
		searchTimer = setTimeout(() => show({ ...untrack(() => view), q, page: 1 }, false), 250);
		return () => clearTimeout(searchTimer);
	});
	beforeNavigate((nav) => {
		if (nav.to?.url.pathname !== page.url.pathname) clearTimeout(searchTimer);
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

	/* ── Data: loaded once per view, then kept current by the events ── */

	let rows = $state.raw<Person[]>([]);
	let total = $state(0);
	let counts = $state.raw<ReachCounts>({ everyone: 0, reachable: 0, unreachable: 0, no_device: 0 });
	let engine = $state<Engine>('off');
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let generation = 0;

	async function load(silent = false) {
		const gen = ++generation;
		const v = view;
		if (!silent) {
			loading = true;
			selection = new Set();
		}
		try {
			const result = await listPeople({
				q: v.q,
				department_id: v.department,
				reach: v.reach,
				flag: v.flag,
				sort: v.sort || undefined,
				limit: PAGE_SIZE,
				offset: (v.page - 1) * PAGE_SIZE
			});
			if (gen !== generation) return;
			rows = result.items;
			total = result.total;
			if (!rows.length && total && v.page > 1) show({ ...v, page: Math.ceil(total / PAGE_SIZE) }, false);
			counts = result.counts;
			engine = result.engine;
			loadError = null;
		} catch (err) {
			if (gen !== generation) return;
			loadError = err instanceof ApiError && err.status === 403 ? err.message : t('users.list_failed');
		} finally {
			if (gen === generation) loading = false;
		}
	}

	$effect(() => {
		if (!allowed) return;
		void view;
		untrack(() => void load());
	});

	// The counts cover people the page does not hold: when an event may
	// have changed one of them, the list asks the server again, at most
	// once a second however many devices register
	const recountSoon = boardSync(() => load(true), 1000);
	$effect(() => () => recountSoon.cancel());

	$effect(() => {
		if (!allowed) return;
		return onConsoleEvents((event) => {
			if (event.type === 'resync') return void load();
			if (event.type === 'pbx.link') {
				const connected = (event.link as { connected?: boolean } | undefined)?.connected;
				if ((connected ? 'connected' : 'disconnected') !== engine) void load();
				return;
			}
			const update = applyListEvent(rows, counts, event, engine, view.reach);
			if (update.changed) {
				rows = update.rows;
				counts = update.counts;
			}
			if (update.reload) recountSoon.schedule();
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

	const filtered = $derived(!!(view.q || view.department || view.reach || view.flag));
	const departmentOptions = $derived([
		{ value: '', label: t('users.filter_department_any') },
		...departments.map((d) => ({ value: d.id, label: d.name }))
	]);
	const reachOptions = $derived([
		{ value: '' as ReachFilter, label: t('people.filter_everyone', { count: String(counts.everyone) }) },
		{
			value: 'unreachable' as ReachFilter,
			label: t('people.filter_unreachable', { count: String(counts.unreachable) })
		},
		{
			value: 'no_device' as ReachFilter,
			label: t('people.filter_no_device', { count: String(counts.no_device) })
		}
	]);

	// The flags the Admin home's rows open; shown to those who may change accounts, or when a link set one
	const FLAG_KEY: Readonly<Record<PeopleFlag, string>> = {
		email_unconfirmed: 'people.flag_email_unconfirmed',
		email_duplicate: 'people.flag_email_duplicate',
		directory_entry_gone: 'people.flag_directory_entry_gone',
		directory_unchecked: 'people.flag_directory_unchecked'
	};
	const flagOptions = $derived([
		{ value: '', label: t('people.flag_any') },
		...FLAGS.map((f) => ({ value: f, label: t(FLAG_KEY[f]) }))
	]);

	function clearFilters() {
		searchInput = '';
		show({ q: '', department: '', reach: '', flag: '', sort: view.sort, page: 1 });
	}

	/** The admin checked that the addresses on this page are their people's: one step-up, each audited */
	let confirming = $state(false);
	async function confirmAddresses() {
		const ids = rows.map((p) => p.user.id);
		if (!ids.length) return;
		const ok = await confirm({
			title: tn('people.confirm_addresses_title_one', 'people.confirm_addresses_title_other', ids.length),
			message: t('people.confirm_addresses_body'),
			confirmLabel: t('users.email_mark_confirmed')
		});
		if (!ok) return;
		confirming = true;
		try {
			const done = await withStepUp(() => confirmEmails(ids));
			if (done.confirmed_ids.length)
				toast.success(
					tn(
						'people.confirm_addresses_done_one',
						'people.confirm_addresses_done_other',
						done.confirmed_ids.length
					)
				);
			if (done.skipped.length)
				toast.warning(
					skipReasons(done.skipped)
						.map((r) => t('people.skipped_reason', { reason: t(r.key), count: formatNumber(r.count) }))
						.join(' '),
					t('people.confirm_addresses_skipped', { count: formatNumber(done.skipped.length) })
				);
			void load();
		} catch (err) {
			const text = failureText(err, t('users.action_failed'));
			if (text) toast.error(text);
		} finally {
			confirming = false;
		}
	}

	const personHref = (p: Person) => link(`/admin/people/users/${encodeURIComponent(p.user.id)}`);

	/* ── Several people at once, and the CSV import and export ── */

	let selection = $state(new Set<string>());
	let changing = $state.raw<string[] | null>(null);
	let importing = $state(false);
	let links = $state.raw<ImportedUser[]>([]);

	const selectable = (p: Person) => canChange && !isSelf(p) && !p.user.system_role;
	const selectableHere = $derived(rows.filter(selectable).map((p) => p.user.id));
	const allSelected = $derived(selectableHere.length > 0 && selectableHere.every((id) => selection.has(id)));

	function select(id: string, on: boolean) {
		const others = [...selection].filter((x) => x !== id);
		selection = new Set(on ? [...others, id] : others);
	}

	const exportHref = $derived(
		link(
			`/api/users/export?q=${encodeURIComponent(view.q)}&department_id=${encodeURIComponent(view.department)}`
		)
	);

	/* ── The row menu (#1244) ── */

	let linkFor = $state.raw<{ person: Person; link: PasswordLink } | null>(null);
	const isSelf = (p: Person) => p.user.id === (session.user?.id ?? '');
	const mayLink = (p: Person) => canEdit && p.user.identity_source === 'local';
	const mayDelete = (p: Person) => canDelete && !isSelf(p);

	async function makeLink(p: Person) {
		try {
			linkFor = { person: p, link: await withStepUp(() => createPasswordLink(p.user.id, !!p.user.email)) };
		} catch (err) {
			const text = failureText(err, t('users.action_failed'));
			if (text) toast.error(text);
		}
	}

	async function remove(p: Person) {
		const ok = await confirm({
			title: t('users.delete_title'),
			message: t('users.delete_confirm', { name: p.user.display_name }),
			confirmLabel: t('users.delete'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		try {
			await withStepUp(() => deleteUser(p.user.id));
			toast.success(t('users.deleted_done', { name: p.user.display_name }));
			void load();
		} catch (err) {
			const text = failureText(err, t('users.action_failed'));
			if (text) toast.error(text);
		}
	}
</script>

{#snippet rowSelect(person: Person)}
	{#if selectable(person)}
		<input
			type="checkbox"
			class="form-check-input"
			aria-label={t('extensions.select_row', { number: person.user.display_name })}
			checked={selection.has(person.user.id)}
			onchange={(e) => select(person.user.id, e.currentTarget.checked)}
		/>
	{/if}
{/snippet}

{#snippet rowMenu(person: Person)}
	<MenuButton kebab label={t('people.actions_for', { name: person.user.display_name })}>
		{#if mayLink(person)}
			<MenuItem class="act-link" icon={ICONS.link} haspopup="dialog" onselect={() => void makeLink(person)}
				>{t('users.password_link_menu')}</MenuItem
			>
		{/if}
		{#if mayLink(person) && mayDelete(person)}<MenuDivider />{/if}
		{#if mayDelete(person)}
			<MenuItem class="act-delete" icon={ICONS.delete} danger onselect={() => void remove(person)}
				>{t('users.delete_menu')}</MenuItem
			>
		{/if}
	</MenuButton>
{/snippet}

{#if !allowed}
	<NoAccess />
{:else}
	<div class="page page-wide people-page">
		<div class="page-head">
			<h1>{t('server.nav.entry_people')}</h1>
			<div class="page-actions">
				{#if canCreate}
					<Button class="add-person" variant="primary" icon={ICONS.add} onclick={() => (adding = true)}
						>{t('people.add')}</Button
					>
				{/if}
				<MenuButton class="more-actions" label={t('extensions.more')}>
					{#if canCreate}
						<MenuItem
							class="act-import"
							icon={ICONS.import}
							haspopup="dialog"
							onselect={() => (importing = true)}>{t('extensions.import_menu')}</MenuItem
						>
					{/if}
					<MenuItem class="act-export" icon={ICONS.export} href={exportHref} download
						>{t('extensions.export_menu')}</MenuItem
					>
				</MenuButton>
			</div>
		</div>

		<section class="section people-list" aria-labelledby="people-list-title">
			<h2 id="people-list-title" class="sr-only">{t('server.nav.entry_people')}</h2>
			<div class="toolbar">
				<div class="search"><SearchField label={t('people.search')} bind:value={searchInput} /></div>
				{#if departments.length > 1}
					<Select
						class="department-filter"
						width="medium"
						aria-label={t('users.department')}
						options={departmentOptions}
						value={view.department}
						onchange={(e) => show({ ...view, department: e.currentTarget.value, page: 1 })}
					/>
				{/if}
				<SegmentedFilter
					class="reach-filter"
					label={t('people.filter_label')}
					options={reachOptions}
					value={view.reach}
					onchange={(reach) => show({ ...view, reach, page: 1 })}
				/>
				{#if canEdit || view.flag}
					<Select
						class="flag-filter"
						width="medium"
						aria-label={t('people.flag_label')}
						options={flagOptions}
						value={view.flag}
						onchange={(e) => show({ ...view, flag: e.currentTarget.value as PeopleFlag | '', page: 1 })}
					/>
				{/if}
				<Select
					class="sort-people"
					width="medium"
					aria-label={t('people.sort')}
					options={[
						{ value: '', label: t('people.sort_name') },
						{ value: 'extension', label: t('people.sort_extension') },
						{ value: '-last_sign_in', label: t('people.sort_last_sign_in') }
					]}
					value={view.sort}
					onchange={(e) => show({ ...view, sort: e.currentTarget.value as PeopleSort, page: 1 })}
				/>
				{#if canEdit && view.flag === 'email_unconfirmed' && rows.length}
					<Button class="confirm-addresses" busy={confirming} onclick={() => void confirmAddresses()}
						>{t('people.confirm_addresses')}</Button
					>
				{/if}
			</div>

			{#if engine !== 'connected' && !loading && !loadError && rows.length}
				<Notice tone="info" message={t(engine === 'off' ? 'people.engine_off' : 'people.engine_lost')} />
			{/if}

			{#if loadError}
				<States kind="error" message={loadError} onretry={() => void load()} />
			{:else if loading && !rows.length}
				<div class="skeleton" role="status" aria-label={t('people.loading')}>
					{#each [0, 1, 2, 3, 4, 5] as i (i)}
						<div class="skeleton-row">
							<span class="skeleton-mark"></span>
							<Skeleton lines={2} widths={[34 + (i % 3) * 12, 48 + (i % 2) * 16]} />
						</div>
					{/each}
				</div>
			{:else if !rows.length}
				<div class="empty">
					{#if filtered}
						<p>{t('people.none_match')}</p>
						<Button onclick={clearFilters}>{t('users.filters_clear')}</Button>
					{:else}
						<p>{t('people.empty')}</p>
						{#if canCreate}
							<Button variant="primary" icon={ICONS.add} onclick={() => (adding = true)}
								>{t('people.add')}</Button
							>
						{/if}
					{/if}
				</div>
			{:else}
				{#if selection.size > 0}
					<SelectionBar
						text={tn('people.selected_one', 'people.selected_other', selection.size)}
						count={selection.size}
						onclear={() => (selection = new Set())}
					>
						<Button class="act-change-several" icon={ICONS.edit} onclick={() => (changing = [...selection])}
							>{t('imports.change_menu')}</Button
						>
						{#if !allSelected}
							<Button size="sm" variant="ghost" onclick={() => (selection = new Set(selectableHere))}
								>{t('extensions.select_all')}</Button
							>
						{/if}
					</SelectionBar>
				{/if}
				<ul class="rows" aria-label={t('server.nav.entry_people')} aria-busy={loading || undefined}>
					{#each rows as person (person.user.id)}
						<PersonRow
							{person}
							href={personHref(person)}
							actions={mayLink(person) || mayDelete(person) ? rowMenu : undefined}
							select={canChange ? rowSelect : undefined}
						/>
					{/each}
				</ul>
			{/if}
			{#if total > PAGE_SIZE}
				<Pagination
					page={view.page}
					{total}
					pageSize={PAGE_SIZE}
					label={t('users.pages')}
					onchange={(p) => show({ ...view, page: p })}
				/>
			{/if}
		</section>
	</div>

	{#if linkFor}
		<Dialog
			class="password-link-dialog"
			title={t('users.password_link_title')}
			onclose={() => (linkFor = null)}
		>
			<PasswordLinkView
				link={linkFor.link}
				name={linkFor.person.user.display_name}
				email={linkFor.person.user.email}
			/>
			{#snippet footer()}
				<Button variant="primary" onclick={() => (linkFor = null)}>{t('users.done')}</Button>
			{/snippet}
		</Dialog>
	{/if}
	{#if changing}
		<ChangeSeveralSheet
			ids={changing}
			{departments}
			onclose={() => (changing = null)}
			onsaved={() => void load()}
		/>
	{/if}
	{#if importing}
		<ImportSheet
			{departments}
			onclose={() => (importing = false)}
			onsaved={(people) => {
				links = people.filter((p) => p.password_link && !p.password_link.mail_queued);
				void load();
			}}
		/>
	{/if}
	{#if links.length}
		<ImportedLinksDialog people={links} onclose={() => (links = [])} />
	{/if}
	{#if adding}
		<AddPersonSheet {departments} onclose={() => (adding = false)} onsaved={() => void load()} />
	{:else}
		<!-- One step-up dialog per page: the sheet brings its own -->
		<StepUpHost />
	{/if}
{/if}

<style>
	.toolbar {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 10px 12px;
		margin-bottom: 16px;
	}
	.search {
		flex: 0 1 296px;
		min-width: 12rem;
	}
	.toolbar :global(.reach-filter) {
		margin-inline-start: auto;
	}
	.rows {
		margin: 0;
		padding: 0;
		border-top: 1px solid var(--np-line);
		list-style: none;
	}
	.skeleton {
		border-top: 1px solid var(--np-line);
	}
	.skeleton-row {
		display: grid;
		grid-template-columns: auto minmax(0, 1fr);
		align-items: center;
		gap: 14px;
		min-height: 64px;
		padding: 12px 10px;
		border-bottom: 1px solid var(--np-line);
	}
	.skeleton-mark {
		width: 36px;
		height: 36px;
		border: 1px solid var(--np-line);
		border-radius: 50%;
	}
	.empty {
		display: grid;
		justify-items: center;
		gap: 8px;
		padding: 48px 16px;
		border-top: 1px solid var(--np-line);
		text-align: center;
	}
	.empty p {
		max-width: 28rem;
		margin: 0;
	}
	@media (max-width: 640px) {
		.search {
			flex: 1 1 100%;
		}
		.toolbar :global(.department-filter) {
			flex: 1 1 100%;
		}
		.toolbar :global(.reach-filter) {
			width: 100%;
			margin-inline-start: 0;
			overflow-x: auto;
		}
	}
</style>
