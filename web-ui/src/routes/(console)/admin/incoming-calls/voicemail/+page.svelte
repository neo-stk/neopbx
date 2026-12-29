<!--
  Mailboxes (/voicemail/boxes, voicemail.view): every box the permission
  reaches, the boxes of extensions and the shared boxes with a number of
  their own. A row opens the box at /voicemail?box=; Add shared mailbox
  (voicemail.edit) opens the sheet, and the menu next to it deletes the
  messages of every mailbox the person may edit; the row menu deletes a
  shared box. The
  tab Settings (server.config) holds the server's voicemail settings.
  Search, filter, page and tab are in the address.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { ApiError } from '#lib/api/client.ts';
	import { allDepartments, type Department } from '#lib/api/departments.ts';
	import { allExtensions, type ExtensionChoice } from '#lib/api/ringgroups.ts';
	import { deleteBox, getBoxToDelete, listBoxes, purgeMessages, type Box } from '#lib/api/voicemail.ts';
	import { formatBytes } from '#lib/i18n/format.ts';
	import { pluralKey, t, tn } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import { withStepUp } from '#lib/people/step-up.svelte.ts';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { can, canWrite, session } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import CountLine from '#lib/ui/CountLine.svelte';
	import Empty from '#lib/ui/Empty.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuDivider from '#lib/ui/MenuDivider.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Pagination from '#lib/ui/Pagination.svelte';
	import ReadOnlyHint from '#lib/ui/ReadOnlyHint.svelte';
	import SearchField from '#lib/ui/SearchField.svelte';
	import SegmentedFilter from '#lib/ui/SegmentedFilter.svelte';
	import Table from '#lib/ui/Table.svelte';
	import Tabs from '#lib/ui/Tabs.svelte';
	import Toolbar from '#lib/ui/Toolbar.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import type { Column } from '#lib/ui/table.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import RevealTarget from '#lib/settings/RevealTarget.svelte';
	import ServerSettings from '#lib/voicemail/ServerSettings.svelte';
	import { DELIVERY_KEY, boxLabel } from '#lib/voicemail/voicemail.ts';
	import SharedBoxSheet from './SharedBoxSheet.svelte';

	const PAGE_SIZE = 50;
	type Kind = '' | 'extension' | 'shared';

	const allowed = can('voicemail.view');
	const canEdit = canWrite('voicemail.edit');
	const canSettings = can('server.config');

	const tab = $derived(page.url.searchParams.get('tab') === 'settings' && canSettings ? 'settings' : 'boxes');
	const pageNo = $derived(Math.max(1, Number(page.url.searchParams.get('page')) || 1));
	const q = $derived(page.url.searchParams.get('q') ?? '');
	const kind = $derived(
		(['extension', 'shared'].includes(page.url.searchParams.get('kind') ?? '')
			? page.url.searchParams.get('kind')
			: '') as Kind
	);

	let rows = $state.raw<Box[]>([]);
	let total = $state(0);
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let generation = 0;

	async function load() {
		const gen = ++generation;
		loading = true;
		try {
			const result = await listBoxes({ search: q, kind, limit: PAGE_SIZE, offset: (pageNo - 1) * PAGE_SIZE });
			if (gen !== generation) return;
			rows = result.items;
			total = result.total;
			if (!rows.length && total && pageNo > 1) show({ page: String(Math.ceil(total / PAGE_SIZE)) });
			loadError = null;
		} catch (err) {
			if (gen !== generation) return;
			loadError = err instanceof ApiError && err.status === 403 ? err.message : t('voicemail.boxes_failed');
		} finally {
			if (gen === generation) loading = false;
		}
	}

	$effect(() => {
		if (!allowed || tab !== 'boxes') return;
		void pageNo;
		void q;
		void kind;
		untrack(() => void load());
	});

	let extensions = $state.raw<ExtensionChoice[]>([]);
	let departments = $state.raw<Department[]>([]);
	async function loadChoices() {
		const [x, d] = await Promise.allSettled([allExtensions(), allDepartments()]);
		extensions = x.status === 'fulfilled' ? x.value : [];
		departments = d.status === 'fulfilled' ? d.value : [];
	}

	let searchInput = $state(untrack(() => q));
	let searchTimer: ReturnType<typeof setTimeout> | undefined;
	$effect(() => {
		const value = searchInput.trim();
		if (value === untrack(() => q)) return;
		clearTimeout(searchTimer);
		searchTimer = setTimeout(() => show({ q: value, page: null }), 250);
		return () => clearTimeout(searchTimer);
	});
	$effect(() => {
		const value = q;
		untrack(() => {
			if (value !== searchInput.trim()) searchInput = value;
		});
	});

	function show(params: Record<string, string | null>) {
		// eslint-disable-next-line svelte/prefer-svelte-reactivity -- built once for the next address, never kept
		const p = new URLSearchParams(page.url.searchParams.toString());
		for (const [k, v] of Object.entries(params)) {
			if (v === null || v === '') p.delete(k);
			else p.set(k, v);
		}
		const qs = p.toString();
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(link(qs ? `/admin/incoming-calls/voicemail?${qs}` : '/admin/incoming-calls/voicemail'), {
			replace: true,
			reset: false
		});
	}

	function open(b: Box) {
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(link(`/phone/voicemail/manage?box=${encodeURIComponent(b.id)}`));
	}

	let adding = $state(false);
	function startAdding() {
		adding = true;
		void loadChoices();
	}

	/** Asks with the number of messages the box has now, and again when that changed before the answer */
	async function remove({ id }: Box) {
		try {
			for (let changed = false; ; changed = true) {
				const b = await getBoxToDelete(id);
				const question = t('voicemail.box_delete_confirm', { name: boxLabel(b), count: b.total_messages });
				const ok = await confirm({
					title: t('voicemail.box_delete_title'),
					message: changed ? `${t('voicemail.box_messages_changed')} ${question}` : question,
					confirmLabel: t('voicemail.box_delete'),
					confirmIcon: ICONS.delete,
					danger: true
				});
				if (!ok) break;
				try {
					await deleteBox(b);
					toast.success(t('voicemail.box_deleted', { name: boxLabel(b) }));
					break;
				} catch (err) {
					if (!(err instanceof ApiError && err.code === 'changed_meanwhile')) throw err;
				}
			}
			void load();
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('voicemail.action_failed'));
		}
	}

	/** Deletes the messages of every mailbox voicemail.edit reaches */
	async function purge() {
		const ok = await confirm({
			title: t('voicemail.purge_title'),
			message: t('voicemail.purge_text'),
			check: { label: t('voicemail.purge_check'), required: true },
			confirmLabel: t('voicemail.purge_confirm'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		try {
			const { messages } = await withStepUp(() => purgeMessages());
			toast.success(
				t(pluralKey('voicemail.purge_done_one', 'voicemail.purge_done_other', messages), { count: messages })
			);
			void load();
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('voicemail.action_failed'));
		}
	}

	const kinds = $derived([
		{ value: '' as Kind, label: t('voicemail.kind_all') },
		{ value: 'extension' as Kind, label: t('voicemail.kind_extension') },
		{ value: 'shared' as Kind, label: t('voicemail.kind_shared') }
	]);

	const columns = $derived<Column<Box>[]>([
		{ id: 'number', label: t('voicemail.col_number'), cell: numberCell, class: 'col-nowrap' },
		{ id: 'name', label: t('voicemail.col_name'), cell: nameCell, primary: true, minWidth: '12rem' },
		// The messages, also how many there are, are closed while an admin is signed in as somebody
		...(session.impersonation
			? []
			: [{ id: 'messages', label: t('voicemail.col_messages'), cell: messagesCell } as Column<Box>]),
		{ id: 'delivery', label: t('voicemail.col_delivery'), cell: deliveryCell },
		...(canEdit
			? [
					{
						id: 'actions',
						label: t('voicemail.actions'),
						labelHidden: true,
						cell: actionsCell,
						align: 'actions'
					} as Column<Box>
				]
			: [])
	]);
</script>

{#snippet numberCell(b: Box)}<span class="number">{b.number}</span>{/snippet}
<!-- An extension's box is the usual kind: only a shared box and a box that is off say so -->
{#snippet nameCell(b: Box)}{b.name}{#if !b.enabled}<span class="cell-sub">{t('voicemail.box_off')}</span
		>{:else if b.kind === 'shared'}<span class="cell-sub">{t('voicemail.kind_shared_one')}</span
		>{/if}{/snippet}
{#snippet messagesCell(b: Box)}{#if b.total_messages}{tn(
			'voicemail.messages_count_one',
			'voicemail.messages_count_other',
			b.total_messages
		)}<span class="cell-sub"
			>{t('voicemail.new_and_size', { count: b.new_messages, size: formatBytes(b.size_bytes) })}</span
		>{:else}<Empty word={t('voicemail.no_messages')} />{/if}{/snippet}
{#snippet deliveryCell(b: Box)}{t(DELIVERY_KEY[b.delivery])}{/snippet}
{#snippet actionsCell(b: Box)}
	<MenuButton kebab label={t('voicemail.box_actions_for', { name: boxLabel(b) })}>
		<MenuItem class="act-open" icon={ICONS.open} onselect={() => open(b)}>{t('voicemail.box_open')}</MenuItem>
		{#if b.kind === 'shared' && !session.impersonation}
			<MenuDivider />
			<MenuItem class="act-delete" icon={ICONS.delete} danger onselect={() => void remove(b)}
				>{t('voicemail.box_delete_menu')}</MenuItem
			>
		{/if}
	</MenuButton>
{/snippet}

{#if !allowed}
	<NoAccess />
{:else}
	<div class="page page-wide boxes-page">
		<div class="page-head">
			<h1>{t('server.nav.shared_voicemail')}</h1>
			{#if canEdit && tab === 'boxes'}
				<div class="page-actions">
					<Button class="add-shared-box" variant="primary" icon={ICONS.add} onclick={startAdding}
						>{t('voicemail.box_add')}</Button
					>
					<MenuButton class="more-actions" label={t('extensions.more')}>
						<MenuItem
							class="vm-purge"
							icon={ICONS.delete}
							danger
							haspopup="dialog"
							onselect={() => void purge()}>{t('voicemail.purge')}</MenuItem
						>
					</MenuButton>
				</div>
			{/if}
		</div>
		<ReadOnlyHint writes={['voicemail.edit']} />

		{#if canSettings}
			<Tabs
				tabs={[
					{ id: 'boxes', label: t('voicemail.tab_boxes') },
					{ id: 'settings', label: t('voicemail.tab_server_settings') }
				]}
				value={tab}
				label={t('server.nav.shared_voicemail')}
				onchange={(id) => show({ tab: id === 'boxes' ? null : id, page: null })}
			/>
		{/if}

		{#if tab === 'settings'}
			<div class="server-settings"><ServerSettings /></div>
			<RevealTarget />
		{:else}
			<section class="section" aria-labelledby="boxes-title">
				<h2 id="boxes-title" class="sr-only">{t('server.nav.shared_voicemail')}</h2>
				<Toolbar class="box-filters">
					{#snippet search()}<SearchField
							label={t('voicemail.box_search')}
							bind:value={searchInput}
						/>{/snippet}
					<SegmentedFilter
						label={t('voicemail.kind_label')}
						options={kinds}
						value={kind}
						onchange={(k) => show({ kind: k, page: null })}
					/>
				</Toolbar>
				{#if !loading && !loadError && (q || total > PAGE_SIZE)}
					<div class="list-count" aria-live="polite">
						<CountLine
							text={t(pluralKey('voicemail.box_count_one', 'voicemail.box_count_other', total))}
							values={{ count: total }}
						/>
					</div>
				{/if}
				<Table
					{rows}
					{columns}
					key={(b) => b.id}
					label={t('server.nav.shared_voicemail')}
					onrowclick={open}
					loading={loading && !rows.length}
					loadingText={t('voicemail.loading_boxes')}
					error={loadError}
					onretry={() => void load()}
					emptyText={q || kind ? t('voicemail.boxes_empty_filtered') : t('voicemail.boxes_empty')}
				/>
				{#if total > PAGE_SIZE}
					<Pagination
						page={pageNo}
						{total}
						pageSize={PAGE_SIZE}
						label={t('voicemail.box_pages')}
						onchange={(p) => show({ page: p > 1 ? String(p) : null })}
					/>
				{/if}
			</section>
		{/if}
	</div>

	{#if adding}
		<SharedBoxSheet {extensions} {departments} onclose={() => (adding = false)} onsaved={() => void load()} />
	{/if}
	{#if tab === 'boxes'}<StepUpHost />{/if}
{/if}

<style>
	/* A setting reached from the search or a link: outlined for a moment, as on the settings pages */
	.server-settings :global(.is-found) {
		outline: 2px solid var(--accent);
		outline-offset: 4px;
		border-radius: var(--radius);
	}
	.list-count {
		margin: 0;
	}
	.number {
		font-variant-numeric: tabular-nums;
	}
	.boxes-page :global(td.col-nowrap) {
		white-space: nowrap;
	}
	.boxes-page :global(.cell-sub) {
		display: block;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
</style>
