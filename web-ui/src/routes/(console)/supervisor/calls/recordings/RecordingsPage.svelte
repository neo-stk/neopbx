<!--
  Recordings (/recordings): the recordings of calls one's own extension
  took part in, and with recording.view those of the departments it
  reaches, newest first. Search by number or name, filter by direction and
  state (in the address: ?number=&direction=&state=&page=). A click on a
  row opens the recording with its player; the row menu downloads it and,
  with recording.delete, deletes it. Ticked rows go into one ZIP file or are
  deleted together; with every row of a page ticked, everything the search
  and the filters match can be deleted.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { ApiError } from '#lib/api/client.ts';
	import { allExtensions, type ExtensionChoice } from '#lib/api/ringgroups.ts';
	import {
		deleteRecordings,
		downloadHref,
		downloadManyHref,
		getRecording,
		listRecordings,
		type Recording
	} from '#lib/api/recordings.ts';
	import { formatBytes, formatClock } from '#lib/i18n/format.ts';
	import { pluralKey, t, tn } from '#lib/i18n/i18n.svelte.ts';
	import { appPath, link } from '#lib/nav.ts';
	import SelectionBar from '#lib/shell/SelectionBar.svelte';
	import { ZIP_MAX_BYTES, deleteAll } from '#lib/recordings/bulk.ts';
	import CutText from '#lib/recordings/CutText.svelte';
	import { askAndDelete } from '#lib/recordings/delete.ts';
	import MissingSides from '#lib/recordings/MissingSides.svelte';
	import {
		DIRECTION_KEY,
		directionKey,
		LIST_DIRECTIONS,
		LIST_STATES,
		STATE_KEY,
		fileName,
		filtered,
		partyText,
		toText,
		playable,
		shownState,
		stateTone,
		viewFromParams,
		viewSearch,
		type ListView
	} from '#lib/recordings/recordings.ts';
	import { can, canWrite } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import CountLine from '#lib/ui/CountLine.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuDivider from '#lib/ui/MenuDivider.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Pagination from '#lib/ui/Pagination.svelte';
	import SearchField from '#lib/ui/SearchField.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Table from '#lib/ui/Table.svelte';
	import Time from '#lib/ui/Time.svelte';
	import Toolbar from '#lib/ui/Toolbar.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import type { Column } from '#lib/ui/table.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import RecordingSheet from './RecordingSheet.svelte';

	const PAGE_SIZE = 50;

	const canDelete = canWrite('recording.delete');

	const view = $derived(viewFromParams(page.url.searchParams));

	let rows = $state.raw<Recording[]>([]);
	let total = $state(0);
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let generation = 0;

	async function load() {
		const gen = ++generation;
		loading = true;
		try {
			const v = view;
			const result = await listRecordings({
				number: v.number,
				direction: v.direction,
				state: v.state,
				limit: PAGE_SIZE,
				offset: (v.page - 1) * PAGE_SIZE
			});
			if (gen !== generation) return;
			rows = result.items;
			total = result.total;
			if (!rows.length && total && v.page > 1) show({ ...v, page: Math.ceil(total / PAGE_SIZE) });
			selection = new Set();
			loadError = null;
		} catch (err) {
			if (gen !== generation) return;
			loadError = err instanceof ApiError && err.status === 403 ? err.message : t('recordings.list_failed');
		} finally {
			if (gen === generation) loading = false;
		}
	}

	$effect(() => {
		void view.number;
		void view.direction;
		void view.state;
		void view.page;
		untrack(() => void load());
	});

	/** Names of extensions, for who started an on-demand recording */
	let extensions = $state.raw<ExtensionChoice[]>([]);
	$effect(() => {
		if (!can('extension.view')) return;
		untrack(() => {
			allExtensions().then(
				(x) => (extensions = x),
				() => (extensions = [])
			);
		});
	});
	const extensionById = $derived(new Map(extensions.map((x) => [x.id, x])));
	function extensionName(id: string): string {
		const x = extensionById.get(id);
		return x ? `${x.number} ${x.name}`.trim() : id;
	}

	function show(next: ListView) {
		const base = appPath(page.url.pathname);
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(link(`${base}${viewSearch(next)}`), { replace: true, reset: false });
	}

	let searchInput = $state(untrack(() => view.number));
	let searchTimer: ReturnType<typeof setTimeout> | undefined;
	$effect(() => {
		const value = searchInput.trim();
		if (value === untrack(() => view.number)) return;
		clearTimeout(searchTimer);
		searchTimer = setTimeout(() => show({ ...untrack(() => view), number: value, page: 1 }), 250);
		return () => clearTimeout(searchTimer);
	});
	// Only a change of the search in the address may set the field: another
	// filter changing the address must not undo what is being typed.
	const viewSearched = $derived(view.number);
	$effect(() => {
		const value = viewSearched;
		untrack(() => {
			if (value !== searchInput.trim()) searchInput = value;
		});
	});

	const directionOptions = $derived([
		{ value: '', label: t('recordings.direction_any') },
		...LIST_DIRECTIONS.map((d) => ({ value: d, label: t(DIRECTION_KEY[d]) }))
	]);
	const stateOptions = $derived([
		{ value: '', label: t('recordings.state_any') },
		...LIST_STATES.map((s) => ({ value: s, label: t(STATE_KEY[s]) }))
	]);

	let opened = $state<Recording | null>(null);

	// ?id= opens one recording, as the mail about a new one links to it. The
	// server answers it only to who may see it.
	const wanted = $derived(page.url.searchParams.get('id') ?? '');
	$effect(() => {
		const id = wanted;
		if (!id) return;
		untrack(() => {
			getRecording(id).then(
				(r) => (opened = r),
				(err) => toast.error(err instanceof ApiError ? err.message : t('recordings.list_failed'))
			);
		});
	});

	async function remove(r: Recording) {
		try {
			if ((await askAndDelete(r.id)) !== 'cancelled') void load();
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('recordings.action_failed'));
			void load();
		}
	}

	/* ── Several at once ── */

	let selection = $state(new Set<string>());
	let deleting = $state(false);
	const selected = $derived(rows.filter((r) => selection.has(r.id)));
	const downloadable = $derived(selected.filter(playable));

	function downloadSelected() {
		const size = downloadable.reduce((sum, r) => sum + r.size_bytes, 0);
		if (size > ZIP_MAX_BYTES) {
			toast.error(
				t('api_errors.recordings_too_large', { size: formatBytes(size), max: formatBytes(ZIP_MAX_BYTES) })
			);
			return;
		}
		location.assign(downloadManyHref(downloadable.map((r) => r.id)));
	}

	/** Asks with the number that goes, deletes, and says how many went and how many did not */
	async function removeMany(ids: string[]) {
		const ok = await confirm({
			title: tn('recordings.delete_many_title_one', 'recordings.delete_many_title_other', ids.length),
			message: t('recordings.delete_many_confirm'),
			confirmLabel: t('recordings.delete'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		const r = await deleteAll(ids);
		if (r.stopped) {
			const why = r.stopped instanceof Error ? r.stopped.message : '';
			throw new Error(
				`${why || t('recordings.action_failed')} ${t('recordings.deleted_so_far', { count: r.deleted })}`,
				{
					cause: r.stopped
				}
			);
		}
		// One message for all: a second toast would wait behind the first
		const said = [
			r.deleted > 0 && tn('recordings.deleted_many_one', 'recordings.deleted_many_other', r.deleted),
			r.failed > 0 && t('recordings.not_deleted_copy', { count: r.failed }),
			r.left > 0 && t('recordings.not_deleted', { count: r.left })
		].filter(Boolean);
		if (r.left > 0 || r.failed > 0) toast.error(said.join(' '));
		else toast.success(said.join(' '));
		void load();
	}

	async function busy(work: () => Promise<void>) {
		if (deleting) return;
		deleting = true;
		try {
			await work();
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('recordings.action_failed'));
			void load();
		} finally {
			deleting = false;
		}
	}

	const removeSelected = () => busy(() => removeMany([...selection]));

	/** What the search and the filters match now; a recording made later stays */
	const removeMatching = () =>
		busy(async () => {
			const choice = {
				...(view.number && { number: view.number }),
				...(view.direction && { direction: view.direction }),
				...(view.state && { state: view.state }),
				to: new Date().toISOString()
			};
			const { items } = await deleteRecordings({ ...choice, dry_run: true });
			if (items.length > 0) await removeMany(items.map((x) => x.id));
			else toast.error(t('recordings.not_deleted', { count: total }));
		});

	const columns = $derived<Column<Recording>[]>([
		{ id: 'started', label: t('recordings.col_started'), cell: startedCell, class: 'col-nowrap' },
		{ id: 'from', label: t('recordings.col_from'), cell: fromCell, primary: true, minWidth: '10rem' },
		{ id: 'to', label: t('recordings.col_to'), cell: toCell, minWidth: '10rem' },
		{ id: 'direction', label: t('recordings.col_direction'), cell: directionCell, class: 'col-nowrap' },
		{
			id: 'duration',
			label: t('recordings.col_duration'),
			cell: durationCell,
			class: 'col-nowrap',
			align: 'num'
		},
		{ id: 'state', label: t('recordings.col_state'), cell: stateCell, class: 'col-nowrap' },
		{
			id: 'actions',
			label: t('recordings.actions'),
			labelHidden: true,
			cell: actionsCell,
			align: 'actions'
		}
	]);
</script>

{#snippet startedCell(r: Recording)}<Time value={r.started_at} kind="dateTime" />{/snippet}
{#snippet fromCell(r: Recording)}{partyText(r.from)}{/snippet}
{#snippet toCell(r: Recording)}{toText(r, t('callrules.kind_conference_room'))}{/snippet}
{#snippet directionCell(r: Recording)}{t(directionKey(r.direction))}{/snippet}
{#snippet durationCell(r: Recording)}{formatClock(r.duration_ms / 1000)}{/snippet}
{#snippet stateCell(r: Recording)}<Status
		tone={stateTone(shownState(r))}
		label={t(STATE_KEY[shownState(r)])}
	/>{#if r.cut}<span class="cut"><CutText cut={r.cut} why={false} /></span
		>{/if}{#if r.missing_sides.length}<span class="cut"><MissingSides recording={r} /></span>{/if}{/snippet}
{#snippet actionsCell(r: Recording)}
	<MenuButton
		kebab
		label={t('recordings.actions_for', {
			from: partyText(r.from),
			to: toText(r, t('callrules.kind_conference_room'))
		})}
	>
		<MenuItem class="act-open" icon={ICONS.start} onselect={() => (opened = r)}
			>{t('recordings.open_menu')}</MenuItem
		>
		{#if playable(r)}
			<MenuItem class="act-download" icon={ICONS.download} href={downloadHref(r.id)} download={fileName(r)}
				>{t('recordings.download')}</MenuItem
			>
		{/if}
		{#if canDelete}
			<MenuDivider />
			<MenuItem class="act-delete" icon={ICONS.delete} danger onselect={() => void remove(r)}
				>{t('recordings.delete_menu')}</MenuItem
			>
		{/if}
	</MenuButton>
{/snippet}

<div class="page page-wide recordings-page">
	<div class="page-head">
		<h1>{t('server.nav.recordings')}</h1>
	</div>

	<section class="section" aria-labelledby="recordings-title">
		<h2 id="recordings-title" class="sr-only">{t('server.nav.recordings')}</h2>
		<Toolbar class="recording-filters">
			{#snippet search()}<SearchField label={t('recordings.search')} bind:value={searchInput} />{/snippet}
			<Select
				class="direction-filter"
				aria-label={t('recordings.col_direction')}
				options={directionOptions}
				value={view.direction}
				onchange={(e) => show({ ...view, direction: e.currentTarget.value, page: 1 })}
			/>
			<Select
				class="state-filter"
				aria-label={t('recordings.col_state')}
				options={stateOptions}
				value={view.state}
				onchange={(e) => show({ ...view, state: e.currentTarget.value, page: 1 })}
			/>
		</Toolbar>
		{#if !loading && !loadError && (view.number || view.direction || view.state || total > PAGE_SIZE)}
			<div class="list-count" aria-live="polite">
				<CountLine
					text={t(pluralKey('recordings.count_one', 'recordings.count_other', total))}
					values={{ count: total }}
				/>
			</div>
		{/if}
		{#if selection.size > 0}
			<SelectionBar
				text={tn('recordings.selected_one', 'recordings.selected_other', selection.size)}
				count={selection.size}
				onclear={() => (selection = new Set())}
			>
				<Button
					class="act-download-many"
					icon={ICONS.download}
					disabled={downloadable.length === 0}
					onclick={downloadSelected}>{t('recordings.download')}</Button
				>
				{#if canDelete}
					<Button
						class="act-delete-many"
						icon={ICONS.delete}
						busy={deleting}
						onclick={() => void removeSelected()}>{t('recordings.delete_ask')}</Button
					>
					{#if selection.size === rows.length && total > rows.length}
						<Button
							class="act-delete-matching"
							size="sm"
							variant="ghost"
							disabled={deleting}
							onclick={() => void removeMatching()}>{t('recordings.delete_matching')}</Button
						>
					{/if}
				{/if}
			</SelectionBar>
		{/if}
		<Table
			{rows}
			{columns}
			selectable
			bind:selection
			selectLabel={(r) =>
				t('table.select_row', {
					name: t('recordings.player_label', {
						from: partyText(r.from),
						to: toText(r, t('callrules.kind_conference_room'))
					})
				})}
			key={(r) => r.id}
			label={t('server.nav.recordings')}
			onrowclick={(r) => (opened = r)}
			loading={loading && !rows.length}
			loadingText={t('recordings.loading')}
			error={loadError}
			onretry={() => void load()}
			emptyText={filtered(view) ? t('recordings.empty_filtered') : t('recordings.empty')}
		/>
		{#if total > PAGE_SIZE}
			<Pagination
				page={view.page}
				{total}
				pageSize={PAGE_SIZE}
				label={t('recordings.pages')}
				onchange={(p) => show({ ...view, page: p })}
			/>
		{/if}
	</section>
</div>

{#if opened}
	<RecordingSheet
		recording={opened}
		{extensionName}
		{canDelete}
		onclose={() => (opened = null)}
		onchanged={() => void load()}
	/>
{/if}

<style>
	.cut {
		display: block;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.list-count {
		margin: 0;
	}
	.recordings-page :global(td.col-nowrap) {
		white-space: nowrap;
	}
</style>
