<!--
  Wallboards (/wallboard, queue.view or a queue's supervisor): the boards
  of queues the person may see. Open shows a board full size; queue.edit
  adds, changes and deletes boards and makes the kiosk link, a read-only
  address that shows one board on a screen without a sign-in.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { goto } from '$app/navigation';
	import { ApiError } from '#lib/api/client.ts';
	import { allDepartments, type Department } from '#lib/api/departments.ts';
	import { listQueues, type QueueListItem } from '#lib/api/queues.ts';
	import { deleteWallboard, listMonitorQueues, listWallboards, type Wallboard } from '#lib/api/supervisor.ts';
	import { formatWords } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import { canWrite } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuDivider from '#lib/ui/MenuDivider.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Table from '#lib/ui/Table.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import type { Column } from '#lib/ui/table.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import KioskDialog from './KioskDialog.svelte';
	import WallboardDialog from './WallboardDialog.svelte';

	const canEdit = canWrite('queue.edit');

	let rows = $state.raw<Wallboard[]>([]);
	let queues = $state.raw<QueueListItem[]>([]);
	// The queues the person may watch, for the names of the board's queues
	// when they may not edit boards (queue.view or a queue's supervisor)
	let watched = $state.raw<{ id: string; name: string }[]>([]);
	let departments = $state.raw<Department[]>([]);
	let loading = $state(true);
	let loadError = $state<string | null>(null);

	async function load() {
		try {
			rows = await listWallboards();
			loadError = null;
		} catch (err) {
			loadError = err instanceof ApiError && err.status !== 500 ? err.message : t('wallboard.list_failed');
		} finally {
			loading = false;
		}
	}

	async function loadChoices() {
		try {
			const [q, d] = await Promise.all([listQueues({ limit: 500, offset: 0 }), allDepartments()]);
			queues = q.items;
			departments = d;
		} catch {
			// Without them the names of queues show as their ids and the sheet says it cannot load
		}
	}

	async function loadWatched() {
		try {
			watched = await listMonitorQueues();
		} catch {
			// The names of queues show as their ids
		}
	}

	$effect(() => {
		untrack(() => {
			void load();
			if (canEdit) void loadChoices();
			else void loadWatched();
		});
	});

	const queueName = $derived(new Map([...watched, ...queues].map((q) => [q.id, q.name])));

	let editing = $state<{ board: Wallboard | null } | null>(null);
	let kiosk = $state.raw<Wallboard | null>(null);

	function open(b: Wallboard) {
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(link(`/supervisor/wallboard/${encodeURIComponent(b.id)}`));
	}

	async function remove(b: Wallboard) {
		const ok = await confirm({
			title: t('wallboard.delete_title'),
			message: t('wallboard.delete_confirm', { name: b.name }),
			confirmLabel: t('wallboard.delete'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		try {
			await deleteWallboard(b.id);
			toast.success(t('wallboard.deleted_done', { name: b.name }));
			void load();
		} catch (err) {
			toast.error(err instanceof ApiError && err.status !== 500 ? err.message : t('wallboard.action_failed'));
		}
	}

	const columns = $derived<Column<Wallboard>[]>([
		{ id: 'name', label: t('wallboard.col_name'), cell: nameCell, primary: true, minWidth: '12rem' },
		{ id: 'queues', label: t('wallboard.col_queues'), cell: queuesCell },
		{ id: 'kiosk', label: t('wallboard.col_kiosk'), cell: kioskCell },
		{
			id: 'actions',
			label: t('wallboard.col_actions'),
			labelHidden: true,
			cell: actionsCell,
			align: 'actions'
		}
	]);
</script>

{#snippet nameCell(b: Wallboard)}<a
		class="board-link"
		href={link(`/supervisor/wallboard/${encodeURIComponent(b.id)}`)}>{b.name}</a
	>{/snippet}
{#snippet queuesCell(b: Wallboard)}{formatWords(b.queue_ids.map((id) => queueName.get(id) ?? id))}{/snippet}
{#snippet kioskCell(b: Wallboard)}<Status
		tone={b.kiosk ? 'good' : 'neutral'}
		label={b.kiosk ? t('wallboard.kiosk_on') : t('wallboard.kiosk_off')}
	/>{/snippet}
{#snippet actionsCell(b: Wallboard)}
	<MenuButton kebab label={t('wallboard.actions_for', { name: b.name })}>
		<MenuItem class="act-open" icon={ICONS.open} onselect={() => open(b)}>{t('wallboard.open')}</MenuItem>
		{#if b.may_edit}
			<MenuItem class="act-edit" icon={ICONS.edit} onselect={() => (editing = { board: b })}
				>{t('wallboard.edit')}</MenuItem
			>
			<MenuItem class="act-kiosk" icon={ICONS.link} onselect={() => (kiosk = b)}
				>{t('wallboard.kiosk_menu')}</MenuItem
			>
			<MenuDivider />
			<MenuItem class="act-delete" icon={ICONS.delete} danger onselect={() => void remove(b)}
				>{t('wallboard.delete_menu')}</MenuItem
			>
		{/if}
	</MenuButton>
{/snippet}

<div class="page page-wide wallboards-page">
	<div class="page-head">
		<h1>{t('server.nav.wallboard')}</h1>
		{#if canEdit}
			<div class="page-actions">
				<Button
					class="add-board"
					variant="primary"
					icon={ICONS.add}
					onclick={() => (editing = { board: null })}>{t('wallboard.add')}</Button
				>
			</div>
		{/if}
	</div>

	<section class="section" aria-labelledby="boards-title">
		<h2 id="boards-title" class="sr-only">{t('server.nav.wallboard')}</h2>
		<Table
			{rows}
			{columns}
			key={(b) => b.id}
			label={t('server.nav.wallboard')}
			{loading}
			loadingText={t('wallboard.loading')}
			error={loadError}
			onretry={() => void load()}
			emptyText={t('wallboard.empty')}
		/>
	</section>
</div>

{#if editing}
	<WallboardDialog
		board={editing.board}
		{queues}
		{departments}
		onclose={() => (editing = null)}
		onsaved={() => void load()}
	/>
{/if}
<StepUpHost />
{#if kiosk}
	<KioskDialog board={kiosk} onclose={() => (kiosk = null)} onchanged={() => void load()} />
{/if}
