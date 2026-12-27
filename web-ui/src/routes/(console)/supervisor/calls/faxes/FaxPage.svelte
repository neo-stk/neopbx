<!--
  Faxes (Supervisor > Calls > Faxes, fax.view or fax.edit): the faxes of
  the boxes in reach (docs/fax.md, "Who reaches a box") and the boxes.

  Faxes is the web caller's Fax tab in the console's frame: the same
  store, list row, reader, progress and sender (lib/fax), with the scope
  of the boxes in reach instead of one's own (mine=false). Received and
  sent are one list, newest first, with a search and the box filter; on
  a wide screen the opened fax is beside the list, on a phone it takes
  the list's place with Back. fax.changed on the console's socket moves a
  live fax's meter and brings new faxes in. Send a fax opens the shared
  sender with the boxes the server lets one send from. Select picks
  several faxes the boxes' `allowed` lets one delete, to delete at once.

  Boxes lists the boxes with the numbers and lines whose faxes arrive in
  each (with number.view); with fax.edit a box is added and changed there.
  A number takes faxes by its own switch on its page; the fax settings
  are under Settings > Mail and fax. The view is in the address
  (?tab=boxes&box=).
-->
<script lang="ts">
	// The shared parts' sizes inside .np-shared; the colours stay the console's
	import '#lib/caller/tokens.css';
	import { onMount, untrack } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { allDepartments, type Department } from '#lib/api/departments.ts';
	import { getFax, listDetection, listLineDetection, type Fax, type FaxBox } from '#lib/api/fax.ts';
	import { allItems } from '#lib/api/pages.ts';
	import { allExtensions, type ExtensionChoice } from '#lib/api/ringgroups.ts';
	import { listUsers, type User } from '#lib/api/users.ts';
	import FaxReader from '#lib/fax/FaxReader.svelte';
	import FaxRow from '#lib/fax/FaxRow.svelte';
	import { boxGroups } from '#lib/fax/fax.ts';
	import { isLive } from '#lib/fax/faxes.ts';
	import { boxKindKey, deliveriesByBox, type Deliveries } from '#lib/fax/listen.ts';
	import { faxPictures } from '#lib/fax/pictures.svelte.ts';
	import { FaxStore, type FaxEvent } from '#lib/fax/store.svelte.ts';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { t, tn } from '#lib/i18n/i18n.svelte.ts';
	import { phoneText } from '#lib/i18n/phone.ts';
	import { appPath, link } from '#lib/nav.ts';
	import EntryTabs from '#lib/shell/EntryTabs.svelte';
	import { onConsoleEvents } from '#lib/shell/live-events.svelte.ts';
	import { entryTitle } from '#lib/shell/nav-model.ts';
	import { can, canWrite, session } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import Empty from '#lib/ui/Empty.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import SearchField from '#lib/ui/SearchField.svelte';
	import Select from '#lib/ui/Select.svelte';
	import States from '#lib/ui/States.svelte';
	import Table from '#lib/ui/Table.svelte';
	import Toolbar from '#lib/ui/Toolbar.svelte';
	import type { Column } from '#lib/ui/table.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import BoxSheet from './BoxSheet.svelte';
	import ComposeSheet from './ComposeSheet.svelte';
	import FaxDetail from './FaxDetail.svelte';

	let { area, entry }: { area?: string; entry?: string } = $props();

	const canEditBoxes = canWrite('fax.edit');
	const canSeeNumbers = can('number.view');

	const store = new FaxStore({
		mine: false,
		onArrived: (f) =>
			toast.info(tn('caller.fax.arrived_one', 'caller.fax.arrived_other', f.pages, { name: store.nameOf(f) }))
	});

	/** The tab and the box from the address; the lists of before (received, sent) are the faxes */
	const tab = $derived(page.url.searchParams.get('tab') === 'boxes' ? 'boxes' : 'faxes');

	function show(next: { tab?: string; box?: string }) {
		// A one-off to build the address, not state
		// eslint-disable-next-line svelte/prefer-svelte-reactivity
		const params = new URLSearchParams();
		const nextTab = next.tab ?? tab;
		if (nextTab === 'boxes') params.set('tab', 'boxes');
		const box = next.box ?? store.box;
		if (nextTab !== 'boxes' && box) params.set('box', box);
		const q = params.toString();
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(link(`${appPath(page.url.pathname)}${q ? `?${q}` : ''}`), { replace: true, reset: false });
	}

	// The box filter follows the address, so a link to one box's faxes works
	$effect(() => {
		const b = page.url.searchParams.get('box') ?? '';
		untrack(() => {
			if (/^\d*$/.test(b) && b !== store.box) store.box = b;
		});
	});

	/** A link to one fax, as Home has: it opens, also when it is not among the newest */
	async function openLinked(id: string) {
		const f = store.items.find((x) => x.id === id) ?? (await getFax(id).catch(() => null));
		if (!f) return;
		if (!store.items.includes(f)) store.add(f);
		store.open(f);
	}

	onMount(() => {
		const linked = page.url.searchParams.get('fax') ?? '';
		const box = page.url.searchParams.get('edit') ?? '';
		void store.load().then(() => {
			// Home's link to a box that needs another printer opens the box
			if (box && canEditBoxes) editing = store.boxes.find((b) => b.id === box);
			if (/^\d+$/.test(linked)) return openLinked(linked);
		});
		const off = onConsoleEvents((e) => {
			if (e.type === 'fax.changed' && e.fax && typeof e.fax === 'object')
				void store.changed(e.fax as FaxEvent);
			// The socket was away (a lost line, a restart of the server): what changed meanwhile sent no message
			else if (e.type === 'resync') void store.loadBoxes().then(() => store.load());
		});
		return () => {
			off();
			faxPictures.forget();
		};
	});

	// Another fax, or none: the pictures of the one before go
	$effect(() => {
		const id = store.openId ?? '';
		untrack(() => faxPictures.forget(id));
	});

	let wide = $state(false);
	$effect(() => {
		const mq = window.matchMedia('(min-width: 1100px)');
		wide = mq.matches;
		const on = () => (wide = mq.matches);
		mq.addEventListener('change', on);
		return () => mq.removeEventListener('change', on);
	});

	const shown = $derived(store.shown);
	const opened = $derived(store.opened);

	// Picking several faxes to delete them at once, as the web caller's Fax tab does
	let picking = $state(false);
	let picked = $state<string[]>([]);
	const pickable = (f: Fax) => store.allows(f, 'delete');
	function togglePick(f: Fax) {
		if (!pickable(f)) return;
		picked = picked.includes(f.id) ? picked.filter((x) => x !== f.id) : [...picked, f.id];
	}
	function stopPicking() {
		picking = false;
		picked = [];
	}
	async function deletePicked() {
		const n = picked.length;
		const yes = await confirm({
			title: tn('caller.fax.delete_many_title_one', 'caller.fax.delete_many_title_other', n),
			message: t('caller.fax.delete_message'),
			confirmLabel: t('caller.fax.delete'),
			danger: true
		});
		if (!yes) return;
		try {
			const gone = await store.removeMany(picked);
			toast.success(tn('caller.fax.deleted_many_one', 'caller.fax.deleted_many_other', gone));
			stopPicking();
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('fax.action_failed'));
		}
	}

	// Side by side, the newest fax that is not on its way is open from the start, unread still
	$effect(() => {
		if (!wide || tab !== 'faxes' || store.openId || store.state !== 'ready') return;
		const first = shown.find((f) => !isLive(f, store.progressFor(f))) ?? shown[0];
		if (first) untrack(() => store.open(first, false));
	});

	// The numbers and lines whose faxes arrive in each box, on the Boxes tab
	let deliveries = $state.raw(new Map<string, Deliveries>());

	async function loadDeliveries() {
		if (!canSeeNumbers) return;
		try {
			const [numbers, onLines] = await Promise.all([listDetection(), listLineDetection()]);
			deliveries = deliveriesByBox(numbers, onLines);
		} catch {
			// The list of boxes stands without them
			deliveries = new Map();
		}
	}

	// What the box sheet picks from
	let departments = $state.raw<Department[]>([]);
	let extensions = $state.raw<ExtensionChoice[]>([]);
	let people = $state.raw<User[]>([]);
	let extrasLoaded = false;

	async function loadExtras() {
		if (extrasLoaded) return;
		extrasLoaded = true;
		const [d, x, p] = await Promise.allSettled([
			allDepartments(),
			allExtensions(),
			allItems((limit, offset) => listUsers({ status: 'active', limit, offset }))
		]);
		departments = d.status === 'fulfilled' ? d.value : [];
		extensions = x.status === 'fulfilled' ? x.value : [];
		people = p.status === 'fulfilled' ? p.value : [];
	}

	$effect(() => {
		if (tab !== 'boxes') return;
		untrack(() => {
			void loadDeliveries();
			if (canEditBoxes) void loadExtras();
		});
	});

	let editing = $state<FaxBox | null | undefined>(undefined);

	// Department and team boxes first; the people's own boxes, one per
	// person, behind one row, and found by a person's name
	let boxQuery = $state('');
	let peopleOpen = $state(false);
	const grouped = $derived(boxGroups(store.boxes, boxQuery));
	const boxRows = $derived(
		boxQuery.trim() || peopleOpen ? [...grouped.shared, ...grouped.people] : grouped.shared
	);

	async function reloadBoxes() {
		await store.loadBoxes();
		void loadDeliveries();
	}

	const boxOptions = $derived.by(() => {
		const { shared, people } = boxGroups(store.boxes);
		return [
			{ value: '', label: t('fax.all_boxes') },
			...[...shared, ...people].map((b) => ({ value: b.id, label: store.boxName(b) }))
		];
	});

	const boxColumns = $derived<Column<FaxBox>[]>([
		{ id: 'name', label: t('fax.col_name'), cell: boxNameCell, primary: true, minWidth: '10rem' },
		// On a phone the name, the unread count and the menu: who reads it goes under the name
		{ id: 'kind', label: t('fax.col_kind'), cell: kindCell, class: 'wide-only' },
		...(canSeeNumbers
			? [
					{
						id: 'arrives',
						label: t('fax.col_arrives'),
						cell: arrivesCell,
						minWidth: '10rem',
						class: 'wide-only'
					}
				]
			: []),
		{ id: 'unread', label: t('fax.col_unread'), cell: unreadCell, align: 'num' as const },
		{
			id: 'actions',
			label: t('fax.col_actions'),
			labelHidden: true,
			cell: boxActionsCell,
			align: 'actions' as const
		}
	]);

	const loadError = $derived(store.state === 'error' ? store.error : null);
</script>

{#snippet boxNameCell(b: FaxBox)}{#if b.allowed?.edit ?? canEditBoxes}<button
			type="button"
			class="link-button fax-box-open"
			onclick={() => (editing = b)}>{b.name}</button
		>{:else}{b.name}{/if}<span class="phone-only">{t(boxKindKey(b))}</span>{/snippet}
{#snippet kindCell(b: FaxBox)}{t(boxKindKey(b))}{/snippet}
{#snippet arrivesCell(b: FaxBox)}{@const d = deliveries.get(
		b.id
	)}{#if d?.numbers.length || d?.lines.length || b.number}{#each d?.numbers ?? [] as n (n)}<span
				class="arrives">{phoneText(n)}</span
			>{/each}{#each d?.lines ?? [] as l (l)}<span class="arrives">{t('fax.arrives_line', { line: l })}</span
			>{/each}{#if b.number}<span class="arrives">{t('fax.arrives_internal', { number: b.number })}</span
			>{/if}{:else}<Empty word={t('common.none')} />{/if}{/snippet}
{#snippet unreadCell(b: FaxBox)}{#if b.unread}<a href={link(`${appPath(page.url.pathname)}?box=${b.id}`)}
			>{formatNumber(b.unread)}</a
		>{:else}{formatNumber(0)}{/if}{/snippet}
{#snippet boxActionsCell(b: FaxBox)}
	<MenuButton kebab label={t('fax.box_actions_for', { name: b.name })}>
		{#if b.allowed?.edit ?? canEditBoxes}
			<MenuItem class="act-edit" icon={ICONS.edit} onselect={() => (editing = b)}
				>{t('fax.edit_menu')}</MenuItem
			>
		{/if}
		<MenuItem icon={ICONS.view} href={link(`${appPath(page.url.pathname)}?box=${b.id}`)}
			>{t('fax.box_faxes_menu')}</MenuItem
		>
	</MenuButton>
{/snippet}

<div class="page page-wide fax-page">
	<div class="page-head">
		<h1>
			{area && entry ? entryTitle(session.nav, area, entry, t('server.nav.faxes')) : t('server.nav.faxes')}
		</h1>
		{#if store.canSend && store.sendable.length}
			<div class="page-actions">
				<Button
					class="fax-send"
					variant="primary"
					icon={ICONS.send}
					onclick={() => store.compose({ boxId: store.box })}>{t('fax.send_menu')}</Button
				>
			</div>
		{/if}
	</div>
	{#if area && entry}<EntryTabs {area} {entry} />{/if}

	{#if tab === 'faxes'}
		{#if store.state === 'loading'}
			<States kind="loading" message={t('fax.loading')} />
		{:else if loadError}
			<States kind="error" message={loadError} onretry={() => void store.load()} />
		{:else if store.state === 'none'}
			<States kind="empty" message={t('fax.boxes_empty')} />
		{:else}
			<div class={['fax-split', 'np-shared', wide && 'wide']}>
				{#if wide || !opened}
					<section class="fax-list" aria-labelledby="fax-list-title">
						<h2 id="fax-list-title" class="sr-only">{t('server.nav.faxes')}</h2>
						<Toolbar>
							{#snippet search()}<SearchField
									label={t('caller.fax.search')}
									placeholder={t('caller.fax.search_placeholder')}
									bind:value={store.query}
								/>{/snippet}
							{#if store.boxes.length > 1}
								<Select
									class="fax-filter-box"
									aria-label={t('fax.filter_box')}
									options={boxOptions}
									value={store.box}
									onchange={(e) => show({ box: e.currentTarget.value })}
								/>
							{/if}
							<!-- Select sits in the toolbar's row, so the list starts right under it -->
							{#snippet end()}{#if !picking && shown.some(pickable)}<Button
										class="fax-pick"
										variant="ghost"
										onclick={() => (picking = true)}>{t('caller.fax.select')}</Button
									>{/if}{/snippet}
						</Toolbar>
						{#if picking}
							<div class="pick-line">
								<span role="status"
									>{tn('caller.fax.picked_one', 'caller.fax.picked_other', picked.length)}</span
								>
								<Button
									class="fax-delete-picked"
									variant="link"
									icon={ICONS.delete}
									disabled={!picked.length}
									onclick={() => void deletePicked()}>{t('caller.fax.delete_some')}</Button
								>
								<Button variant="link" onclick={stopPicking}>{t('caller.fax.done')}</Button>
							</div>
						{/if}
						<div class="rows">
							{#each shown as f (f.id)}
								<FaxRow
									{store}
									fax={f}
									showBox={store.boxes.length > 1 && !store.box}
									selected={!picking && wide && store.openId === f.id}
									checked={picking && pickable(f) ? picked.includes(f.id) : undefined}
									onclick={() => (picking ? togglePick(f) : store.open(f))}
								/>
							{:else}
								<p class="quiet">
									{store.query || store.box ? t('fax.empty_filtered') : t('fax.empty_received')}
								</p>
							{/each}
						</div>
					</section>
				{/if}
				{#if opened}
					<div class="fax-open">
						{#key opened.id}
							<FaxDetail fax={opened} {store} side={wide}
								><FaxReader fax={opened} {store} side={wide} /></FaxDetail
							>
						{/key}
					</div>
				{/if}
			</div>
		{/if}
	{:else}
		<!-- The entry's tab "Fax boxes" names the view: its heading is for screen readers (#1548) -->
		<section class="section" aria-labelledby="fax-boxes-title">
			<h2 id="fax-boxes-title" class="sr-only">{t('fax.boxes_title')}</h2>
			{#if store.boxes.length > 5 || canEditBoxes}
				<Toolbar>
					{#snippet search()}{#if store.boxes.length > 5}<SearchField
								class="fax-box-search"
								label={t('fax.search_boxes')}
								placeholder={t('fax.search_boxes_placeholder')}
								bind:value={boxQuery}
							/>{/if}{/snippet}
					{#snippet end()}{#if canEditBoxes}<Button
								class="fax-add-box"
								icon={ICONS.add}
								onclick={() => (editing = null)}>{t('fax.add_box')}</Button
							>{/if}{/snippet}
				</Toolbar>
			{/if}
			<Table
				rows={boxRows}
				columns={boxColumns}
				key={(b) => b.id}
				label={t('fax.boxes_title')}
				loading={store.state === 'loading' && !store.boxes.length}
				loadingText={t('fax.boxes_loading')}
				error={store.state === 'error' && !store.boxes.length ? store.error || t('fax.boxes_failed') : null}
				onretry={() => void store.load()}
				emptyText={boxQuery.trim() ? t('fax.boxes_no_match') : t('fax.boxes_empty')}
			/>
			{#if !boxQuery.trim() && grouped.people.length}
				<Button
					class="fax-people-boxes"
					variant="link"
					icon={peopleOpen ? 'expand_less' : 'expand_more'}
					aria-expanded={peopleOpen}
					onclick={() => (peopleOpen = !peopleOpen)}
					>{tn('fax.people_boxes_one', 'fax.people_boxes_other', grouped.people.length)}</Button
				>
			{/if}
		</section>
	{/if}
</div>

<ComposeSheet {store} />
{#if editing !== undefined}
	<BoxSheet
		box={editing}
		{departments}
		{extensions}
		{people}
		numbers={editing ? (deliveries.get(editing.id)?.numbers ?? []) : []}
		onclose={() => (editing = undefined)}
		onsaved={() => void reloadBoxes()}
		ondeleted={() => void reloadBoxes()}
	/>
{/if}

<style>
	.fax-split.wide {
		display: grid;
		grid-template-columns: minmax(320px, 460px) minmax(0, 1fr);
		gap: var(--space-6);
		align-items: start;
	}
	.fax-split.wide .fax-open {
		padding-inline-start: var(--space-6);
		border-inline-start: 1px solid var(--np-line);
		min-height: 60vh;
	}
	.pick-line {
		display: flex;
		align-items: center;
		justify-content: flex-end;
		gap: var(--space-2);
		min-height: 40px;
		color: var(--text-muted);
	}
	.pick-line > span {
		margin-inline-end: auto;
	}
	.rows {
		margin-top: var(--space-3);
		border-top: 1px solid var(--np-line);
	}
	/* Search, box filter and Select in one row of the list column */
	@media (min-width: 641px) {
		.fax-list :global(.toolbar-search) {
			flex-basis: 160px;
		}
	}
	.quiet {
		margin: 0;
		padding: var(--space-4) 0;
		color: var(--text-muted);
	}
	.arrives {
		display: block;
	}
	.phone-only {
		display: none;
	}
	@media (max-width: 599px) {
		.fax-page :global(.wide-only) {
			display: none;
		}
		.phone-only {
			display: block;
			color: var(--text-muted);
			font-size: var(--text-sm);
		}
	}
	.link-button {
		padding: 0;
		border: 0;
		background: none;
		color: var(--np-ink);
		font: inherit;
		text-align: start;
		cursor: pointer;
	}
	.link-button:hover {
		text-decoration: underline;
	}
	.link-button:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: 2px;
	}
</style>
