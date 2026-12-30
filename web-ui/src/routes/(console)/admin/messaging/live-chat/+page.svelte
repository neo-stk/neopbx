<!--
  Live chat (/live-chat): the widgets on the company's websites (chat.edit),
  the visitors who use them (chat.view in the widget's department) and the
  blocked visitor addresses of those departments (chat.edit). Widgets: Add
  widget and a click on a row open the sheet; the row menu shows the embed
  code, gives a new key and deletes. Visitors: the last seen first, a click
  opens what the agent may know of one, with End chat and Block address.
  Blocked addresses: active department blocks with Lift block (step-up for
  browser sessions via StepUpHost). The tab is in the address (?tab=).
  Above the tabs' content, a line for each full widget with Block waiting
  visitors… (BusyWidgets), where Admin Home's entry for a full widget leads.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { ApiError } from '#lib/api/client.ts';
	import { allDepartments, type Department } from '#lib/api/departments.ts';
	import {
		deleteBlock,
		deleteWidget,
		listBlocks,
		listVisitors,
		listWidgets,
		renewWidgetKey,
		type Block,
		type Visitor,
		type Widget
	} from '#lib/api/livechat.ts';
	import { listDestinations, type DestinationOption } from '#lib/api/trunks.ts';
	import { pluralKey, t } from '#lib/i18n/i18n.svelte.ts';
	import BusyWidgets from '#lib/livechat/BusyWidgets.svelte';
	import { VISITOR_STATE_KEY, VISITOR_STATE_TONE, visitorState } from '#lib/livechat/widgets.ts';
	import { link } from '#lib/nav.ts';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import NotAsThem from '#lib/shell/NotAsThem.svelte';
	import { can, canWrite, session } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import CountLine from '#lib/ui/CountLine.svelte';
	import Empty from '#lib/ui/Empty.svelte';
	import ListRow from '#lib/ui/ListRow.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuDivider from '#lib/ui/MenuDivider.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Pagination from '#lib/ui/Pagination.svelte';
	import RowList from '#lib/ui/RowList.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Switch from '#lib/ui/Switch.svelte';
	import Table from '#lib/ui/Table.svelte';
	import Tabs from '#lib/ui/Tabs.svelte';
	import Time from '#lib/ui/Time.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import type { Column } from '#lib/ui/table.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import EmbedDialog from './EmbedDialog.svelte';
	import VisitorSheet from './VisitorSheet.svelte';
	import WidgetSheet from './WidgetSheet.svelte';

	const PAGE_SIZE = 50;

	const canEdit = canWrite('chat.edit');
	// The visitors are closed like the chats while an admin is signed in as somebody
	const seesVisitors = (can('chat.view') || can('chat.edit')) && !session.impersonation;
	const allowed = can('chat.edit') || seesVisitors;

	const tab = $derived.by<'widgets' | 'visitors' | 'blocks'>(() => {
		if (!can('chat.edit')) return 'visitors';
		const raw = page.url.searchParams.get('tab');
		if (raw === 'visitors' && seesVisitors) return 'visitors';
		if (raw === 'blocks') return 'blocks';
		return 'widgets';
	});
	const pageNo = $derived(Math.max(1, Number(page.url.searchParams.get('page')) || 1));
	const activeOnly = $derived(page.url.searchParams.get('active') === 'true');

	/** Only the missed chats of blocked addresses, which the list leaves out otherwise (#1069) */
	const blockedOnly = $derived(page.url.searchParams.get('blocked') === 'only');

	function show(next: { tab?: string; page?: number; active?: boolean; blocked?: boolean }) {
		// eslint-disable-next-line svelte/prefer-svelte-reactivity -- built once for the next address, never kept
		const params = new URLSearchParams();
		const tb = next.tab ?? tab;
		if (tb === 'visitors' || tb === 'blocks') params.set('tab', tb);
		const p = next.page ?? 1;
		if (p > 1) params.set('page', String(p));
		if (tb === 'visitors' && (next.active ?? activeOnly)) params.set('active', 'true');
		if (tb === 'visitors' && (next.blocked ?? (blockedOnly && next.active === undefined)))
			params.set('blocked', 'only');
		const qs = params.toString();
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(link(qs ? `/admin/messaging/live-chat?${qs}` : '/admin/messaging/live-chat'), {
			replace: true,
			reset: false
		});
	}

	/* Widgets */
	let widgets = $state.raw<Widget[]>([]);
	let widgetTotal = $state(0);
	let widgetsLoading = $state(true);
	let widgetsError = $state<string | null>(null);
	let widgetGen = 0;

	async function loadWidgets() {
		const gen = ++widgetGen;
		widgetsLoading = true;
		try {
			const r = await listWidgets({ limit: PAGE_SIZE, offset: (pageNo - 1) * PAGE_SIZE });
			if (gen !== widgetGen) return;
			const last = Math.max(1, Math.ceil(r.total / PAGE_SIZE));
			if (!r.items.length && pageNo > last) {
				show({ page: last });
				return;
			}
			widgets = r.items;
			widgetTotal = r.total;
			widgetsError = null;
		} catch (err) {
			if (gen !== widgetGen) return;
			widgetsError = err instanceof ApiError && err.status === 403 ? err.message : t('live_chat.list_failed');
		} finally {
			if (gen === widgetGen) widgetsLoading = false;
		}
	}

	/* Visitors */
	let visitors = $state.raw<Visitor[]>([]);
	let visitorTotal = $state(0);
	let blockedMissed = $state(0);
	let visitorsLoading = $state(true);
	let visitorsError = $state<string | null>(null);
	let visitorGen = 0;

	async function loadVisitors() {
		const gen = ++visitorGen;
		visitorsLoading = true;
		try {
			const r = await listVisitors({
				active: activeOnly,
				blocked: blockedOnly ? 'only' : 'hidden',
				limit: PAGE_SIZE,
				offset: (pageNo - 1) * PAGE_SIZE
			});
			if (gen !== visitorGen) return;
			const last = Math.max(1, Math.ceil(r.total / PAGE_SIZE));
			if (!r.items.length && pageNo > last) {
				show({ page: last });
				return;
			}
			visitors = r.items;
			visitorTotal = r.total;
			blockedMissed = r.blocked_missed;
			visitorsError = null;
		} catch (err) {
			if (gen !== visitorGen) return;
			visitorsError =
				err instanceof ApiError && err.status === 403 ? err.message : t('live_chat.visitors_failed');
		} finally {
			if (gen === visitorGen) visitorsLoading = false;
		}
	}

	/* Blocked addresses */
	let blocks = $state.raw<Block[]>([]);
	let blockTotal = $state(0);
	let blocksLoading = $state(true);
	let blocksError = $state<string | null>(null);
	let blockGen = 0;

	async function loadBlocks() {
		const gen = ++blockGen;
		blocksLoading = true;
		try {
			const r = await listBlocks({ limit: PAGE_SIZE, offset: (pageNo - 1) * PAGE_SIZE });
			if (gen !== blockGen) return;
			const last = Math.max(1, Math.ceil(r.total / PAGE_SIZE));
			if (!r.items.length && pageNo > last) {
				show({ page: last });
				return;
			}
			blocks = r.items;
			blockTotal = r.total;
			blocksError = null;
		} catch (err) {
			if (gen !== blockGen) return;
			blocksError =
				err instanceof ApiError && err.status === 403 ? err.message : t('live_chat.blocks_failed');
		} finally {
			if (gen === blockGen) blocksLoading = false;
		}
	}

	$effect(() => {
		if (!allowed) return;
		void pageNo;
		void activeOnly;
		void blockedOnly;
		const which = tab;
		untrack(() => {
			if (which === 'widgets') void loadWidgets();
			else if (which === 'blocks') void loadBlocks();
			else void loadVisitors();
		});
	});

	/* What the widgets' and blocks' columns and the sheet name */
	let departments = $state.raw<Department[]>([]);
	let destinations = $state.raw<DestinationOption[]>([]);
	$effect(() => {
		if (!can('chat.edit')) return;
		untrack(() => {
			void allDepartments().then(
				(d) => (departments = d),
				() => (departments = [])
			);
			void listDestinations({}).then(
				(d) => (destinations = d),
				() => (destinations = [])
			);
		});
	});
	const destinationName = $derived(
		new Map(destinations.map((d) => [`${d.kind}:${d.id}`, d.name ? `${d.number} ${d.name}` : d.number]))
	);
	const departmentName = $derived(new Map(departments.map((d) => [d.id, d.name])));

	let editing = $state<{ widget: Widget | null } | null>(null);
	let embedOf = $state<Widget | null>(null);
	let visitorOpen = $state<Visitor | null>(null);

	async function renew(w: Widget) {
		const ok = await confirm({
			title: t('live_chat.new_key_title'),
			message: t('live_chat.new_key_confirm', { name: w.name }),
			confirmLabel: t('live_chat.new_key'),
			confirmIcon: 'key'
		});
		if (!ok) return;
		try {
			await renewWidgetKey(w.id);
			toast.success(t('live_chat.new_key_done', { name: w.name }));
			void loadWidgets();
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('live_chat.action_failed'));
		}
	}

	async function remove(w: Widget) {
		const ok = await confirm({
			title: t('live_chat.delete_title'),
			message: t('live_chat.delete_confirm', { name: w.name }),
			confirmLabel: t('live_chat.delete'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		try {
			await deleteWidget(w.id);
			toast.success(t('live_chat.deleted_done', { name: w.name }));
			void loadWidgets();
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('live_chat.action_failed'));
		}
	}

	async function liftBlock(b: Block) {
		const ok = await confirm({
			title: t('live_chat.lift_block_title'),
			message: t('live_chat.lift_block_confirm', { address: b.address }),
			confirmLabel: t('live_chat.lift_block'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		try {
			await withStepUp(() => deleteBlock(b.id));
			toast.success(t('live_chat.lift_block_done', { address: b.address }));
			void loadBlocks();
		} catch (err) {
			const msg = failureText(err, t('live_chat.lift_block_failed'));
			if (msg) toast.error(msg);
		}
	}

	const widgetColumns = $derived<Column<Widget>[]>([
		{ id: 'name', label: t('live_chat.col_name'), cell: nameCell, primary: true, minWidth: '12rem' },
		{ id: 'sites', label: t('live_chat.col_sites'), cell: sitesCell, minWidth: '12rem' },
		{ id: 'destination', label: t('live_chat.col_destination'), cell: destinationCell },
		{ id: 'calls', label: t('live_chat.col_calls'), cell: callsCell, class: 'col-nowrap' },
		{ id: 'state', label: t('live_chat.col_state'), cell: stateCell, class: 'col-nowrap' },
		...(departments.length > 1
			? [{ id: 'department', label: t('live_chat.col_department'), cell: departmentCell } as Column<Widget>]
			: []),
		{ id: 'actions', label: t('live_chat.actions'), labelHidden: true, cell: actionsCell, align: 'actions' }
	]);

	const visitorColumns = $derived<Column<Visitor>[]>([
		{ id: 'visitor', label: t('live_chat.col_visitor'), cell: visitorCell, primary: true, minWidth: '10rem' },
		{ id: 'widget', label: t('live_chat.col_widget'), cell: widgetCell },
		{ id: 'page', label: t('live_chat.col_page'), cell: pageCell, minWidth: '12rem' },
		{ id: 'seen', label: t('live_chat.col_seen'), cell: seenCell, class: 'col-nowrap' },
		{ id: 'vstate', label: t('live_chat.col_state'), cell: visitorStateCell, class: 'col-nowrap' }
	]);

	const blockColumns = $derived<Column<Block>[]>([
		{
			id: 'address',
			label: t('live_chat.col_address'),
			cell: blockAddressCell,
			primary: true,
			minWidth: '11rem'
		},
		{ id: 'reason', label: t('live_chat.col_reason'), cell: blockReasonCell, minWidth: '10rem' },
		{ id: 'blocked_by', label: t('live_chat.col_blocked_by'), cell: blockByCell, minWidth: '10rem' },
		{ id: 'expires', label: t('live_chat.col_expires'), cell: blockExpiresCell, class: 'col-nowrap' },
		...(departments.length > 1
			? [
					{
						id: 'department',
						label: t('live_chat.col_department'),
						cell: blockDepartmentCell
					} as Column<Block>
				]
			: []),
		...(canEdit
			? [
					{
						id: 'actions',
						label: t('live_chat.actions'),
						labelHidden: true,
						cell: blockActionsCell,
						align: 'actions' as const
					}
				]
			: [])
	]);

	function destText(d: { kind: string; id: string } | null): string {
		if (!d) return '';
		return destinationName.get(`${d.kind}:${d.id}`) ?? t('live_chat.destination_hidden');
	}
</script>

{#snippet nameCell(w: Widget)}{w.name}{/snippet}
{#snippet sitesCell(w: Widget)}{#if w.allowed_origins.length}{w.allowed_origins.join(', ')}{:else}<Empty
			word={t('live_chat.no_sites')}
		/>{/if}{/snippet}
{#snippet destinationCell(w: Widget)}{#if w.destination}{destText(w.destination)}{:else}<Empty
			word={t('live_chat.offline_only')}
		/>{/if}{/snippet}
{#snippet callsCell(w: Widget)}{w.call_enabled
		? destText(w.call_destination)
		: t('live_chat.calls_off')}{/snippet}
{#snippet stateCell(w: Widget)}<Status
		tone={w.enabled ? 'good' : 'neutral'}
		label={w.enabled ? t('live_chat.state_on') : t('live_chat.state_off')}
	/>{/snippet}
{#snippet departmentCell(w: Widget)}{departmentName.get(w.department_id) ?? ''}{/snippet}
{#snippet actionsCell(w: Widget)}
	<MenuButton kebab label={t('live_chat.actions_for', { name: w.name })}>
		<MenuItem class="act-embed" icon="code" onselect={() => (embedOf = w)}
			>{t('live_chat.embed_menu')}</MenuItem
		>
		{#if canEdit}
			<MenuItem class="act-edit" icon={ICONS.edit} onselect={() => (editing = { widget: w })}
				>{t('live_chat.edit_menu')}</MenuItem
			>
			<MenuItem class="act-key" icon="key" onselect={() => void renew(w)}
				>{t('live_chat.new_key_menu')}</MenuItem
			>
			<MenuDivider />
			<MenuItem class="act-delete" icon={ICONS.delete} danger onselect={() => void remove(w)}
				>{t('live_chat.delete_menu')}</MenuItem
			>
		{/if}
	</MenuButton>
{/snippet}
{#snippet visitorCell(v: Visitor)}{v.name || t('live_chat.visitor_unnamed')}{#if v.email}<span
			class="cell-sub">{v.email}</span
		>{/if}{/snippet}
{#snippet widgetCell(v: Visitor)}{v.widget_name}{/snippet}
{#snippet pageCell(v: Visitor)}{#if v.page_title || v.page_url}{v.page_title || v.page_url}<span
			class="cell-sub">{v.browser}</span
		>{:else}<Empty />{/if}{/snippet}
{#snippet seenCell(v: Visitor)}<Time value={v.last_seen_at} />{/snippet}
{#snippet visitorStateCell(v: Visitor)}{@const s = visitorState(v)}<Status
		tone={VISITOR_STATE_TONE[s]}
		label={t(VISITOR_STATE_KEY[s])}
	/>{/snippet}
{#snippet blockAddressCell(b: Block)}<span class="mono">{b.address}</span>{/snippet}
{#snippet blockReasonCell(b: Block)}{#if b.reason}{b.reason}{:else}<Empty />{/if}{/snippet}
{#snippet blockByCell(b: Block)}{#if b.created_by_name}{b.created_by_name}{:else}<Empty />{/if}<span
		class="cell-sub"><Time value={b.created_at} kind="dateTime" relative={false} /></span
	>{/snippet}
{#snippet blockExpiresCell(b: Block)}<Time value={b.expires_at} kind="dateTime" relative={false} />{/snippet}
{#snippet blockDepartmentCell(b: Block)}{departmentName.get(b.department_id) ?? ''}{/snippet}
{#snippet blockActionsCell(b: Block)}
	<MenuButton kebab label={t('live_chat.actions_for', { name: b.address })}>
		<MenuItem class="act-lift" icon={ICONS.delete} danger onselect={() => void liftBlock(b)}
			>{t('live_chat.lift_block_menu')}</MenuItem
		>
	</MenuButton>
{/snippet}

{#if !allowed}
	{#if session.impersonation}<NotAsThem />{:else}<NoAccess />{/if}
{:else}
	<div class="page page-wide live-chat-page">
		<div class="page-head">
			<h1>{t('server.nav.live_chat')}</h1>
			{#if canEdit && tab === 'widgets'}
				<div class="page-actions">
					<Button
						class="add-widget"
						variant="primary"
						icon={ICONS.add}
						onclick={() => (editing = { widget: null })}>{t('live_chat.add')}</Button
					>
				</div>
			{/if}
		</div>

		{#if can('chat.edit')}
			<Tabs
				label={t('server.nav.live_chat')}
				tabs={[
					{ id: 'widgets', label: t('live_chat.tab_widgets') },
					...(seesVisitors ? [{ id: 'visitors', label: t('live_chat.tab_visitors') }] : []),
					{ id: 'blocks', label: t('live_chat.tab_blocks') }
				]}
				value={tab}
				onchange={(id) => show({ tab: id })}
			/>
		{/if}

		<BusyWidgets
			stepUpHost={false}
			onblocked={() => {
				if (tab === 'blocks') void loadBlocks();
				else if (tab === 'visitors') void loadVisitors();
			}}
		/>

		{#if tab === 'widgets'}
			<section class="section" aria-labelledby="widgets-title">
				<h2 id="widgets-title" class="sr-only">{t('live_chat.tab_widgets')}</h2>
				{#if !widgetsLoading && !widgetsError && widgetTotal > PAGE_SIZE}
					<div aria-live="polite">
						<CountLine
							text={t(pluralKey('live_chat.count_one', 'live_chat.count_other', widgetTotal))}
							values={{ count: widgetTotal }}
						/>
					</div>
				{/if}
				<Table
					rows={widgets}
					columns={widgetColumns}
					key={(w) => w.id}
					label={t('live_chat.tab_widgets')}
					onrowclick={canEdit ? (w) => (editing = { widget: w }) : undefined}
					loading={widgetsLoading && !widgets.length}
					loadingText={t('live_chat.loading')}
					error={widgetsError}
					onretry={() => void loadWidgets()}
					emptyText={t('live_chat.empty')}
				/>
				{#if widgetTotal > PAGE_SIZE}
					<Pagination
						page={pageNo}
						total={widgetTotal}
						pageSize={PAGE_SIZE}
						label={t('live_chat.pages')}
						onchange={(p) => show({ page: p })}
					/>
				{/if}
			</section>
		{:else if tab === 'blocks' && can('chat.edit')}
			<section class="section" aria-labelledby="blocks-title">
				<h2 id="blocks-title" class="sr-only">{t('live_chat.tab_blocks')}</h2>
				{#if !blocksLoading && !blocksError && blockTotal > PAGE_SIZE}
					<div aria-live="polite">
						<CountLine
							text={t(pluralKey('live_chat.blocks_count_one', 'live_chat.blocks_count_other', blockTotal))}
							values={{ count: blockTotal }}
						/>
					</div>
				{/if}
				<Table
					rows={blocks}
					columns={blockColumns}
					key={(b) => b.id}
					label={t('live_chat.tab_blocks')}
					loading={blocksLoading && !blocks.length}
					loadingText={t('live_chat.blocks_loading')}
					error={blocksError}
					onretry={() => void loadBlocks()}
					emptyText={t('live_chat.blocks_empty')}
				/>
				{#if blockTotal > PAGE_SIZE}
					<Pagination
						page={pageNo}
						total={blockTotal}
						pageSize={PAGE_SIZE}
						label={t('live_chat.blocks_pages')}
						onchange={(p) => show({ page: p })}
					/>
				{/if}
			</section>
		{:else if seesVisitors}
			<section class="section" aria-labelledby="visitors-title">
				<h2 id="visitors-title" class="sr-only">{t('live_chat.tab_visitors')}</h2>
				<Switch
					class="active-only"
					label={t('live_chat.active_only')}
					checked={activeOnly}
					onchange={(e) => show({ active: e.currentTarget.checked })}
				/>
				{#if blockedOnly}
					<RowList label={t('live_chat.blocked_missed')}
						><ListRow
							title={t('live_chat.blocked_missed_back')}
							onclick={() => show({ blocked: false })}
						/></RowList
					>
				{:else if blockedMissed > 0}
					<RowList label={t('live_chat.blocked_missed')}>
						<ListRow
							title={t('live_chat.blocked_missed')}
							count={blockedMissed}
							chevron
							onclick={() => show({ blocked: true })}
						/>
					</RowList>
				{/if}
				{#if !visitorsLoading && !visitorsError && visitorTotal > PAGE_SIZE}
					<div aria-live="polite">
						<CountLine
							text={t(
								pluralKey('live_chat.visitors_count_one', 'live_chat.visitors_count_other', visitorTotal)
							)}
							values={{ count: visitorTotal }}
						/>
					</div>
				{/if}
				<Table
					rows={visitors}
					columns={visitorColumns}
					key={(v) => v.id}
					label={t('live_chat.tab_visitors')}
					onrowclick={(v) => (visitorOpen = v)}
					loading={visitorsLoading && !visitors.length}
					loadingText={t('live_chat.visitors_loading')}
					error={visitorsError}
					onretry={() => void loadVisitors()}
					emptyText={activeOnly ? t('live_chat.visitors_empty_active') : t('live_chat.visitors_empty')}
				/>
				{#if visitorTotal > PAGE_SIZE}
					<Pagination
						page={pageNo}
						total={visitorTotal}
						pageSize={PAGE_SIZE}
						label={t('live_chat.visitor_pages')}
						onchange={(p) => show({ page: p })}
					/>
				{/if}
			</section>
		{/if}
	</div>

	{#if editing}
		<WidgetSheet
			widget={editing.widget}
			{departments}
			onclose={() => (editing = null)}
			onsaved={(w) => {
				void loadWidgets();
				if (!editing?.widget) embedOf = w;
			}}
		/>
	{/if}
	{#if embedOf}
		<EmbedDialog widget={embedOf} onclose={() => (embedOf = null)} />
	{/if}
	{#if visitorOpen}
		<VisitorSheet
			visitor={visitorOpen}
			canBlock={canEdit}
			onclose={() => (visitorOpen = null)}
			onchanged={() => void loadVisitors()}
		/>
	{/if}
	<StepUpHost />
{/if}

<style>
	.live-chat-page :global(td.col-nowrap) {
		white-space: nowrap;
	}
	.live-chat-page :global(.cell-sub) {
		display: block;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.live-chat-page :global(.mono) {
		font-family: var(--mono);
		overflow-wrap: anywhere;
	}
</style>
