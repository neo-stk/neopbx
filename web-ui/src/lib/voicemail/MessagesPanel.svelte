<!--
  The messages of one box, newest first, filtered by all, new or heard.
  A click on a row opens the message with its player; the row menu marks
  it, forwards it to another box, calls the caller back and deletes it.
  `open` opens a message by id once the list has loaded (the link of the
  mail about it).
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { ApiError } from '#lib/api/client.ts';
	import {
		callBack,
		deleteMessage,
		getMessage,
		listMessages,
		markMessage,
		type Message,
		type MyBox
	} from '#lib/api/voicemail.ts';
	import { formatClock } from '#lib/i18n/format.ts';
	import { pluralKey, t } from '#lib/i18n/i18n.svelte.ts';
	import CountLine from '#lib/ui/CountLine.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuDivider from '#lib/ui/MenuDivider.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Pagination from '#lib/ui/Pagination.svelte';
	import SegmentedFilter from '#lib/ui/SegmentedFilter.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Table from '#lib/ui/Table.svelte';
	import Time from '#lib/ui/Time.svelte';
	import Toolbar from '#lib/ui/Toolbar.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import type { Column } from '#lib/ui/table.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import ForwardDialog from './ForwardDialog.svelte';
	import MessageSheet from './MessageSheet.svelte';
	import { callerText } from './voicemail.ts';

	interface Props {
		box: MyBox;
		canDelete: boolean;
		open?: string | null;
		onopened?: () => void;
		onchanged?: () => void;
	}

	let { box, canDelete, open = null, onopened, onchanged }: Props = $props();

	const PAGE_SIZE = 50;
	type Filter = '' | 'new' | 'heard';

	let filter = $state<Filter>('');
	let pageNo = $state(1);
	let rows = $state.raw<Message[]>([]);
	let total = $state(0);
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let generation = 0;

	async function load() {
		const gen = ++generation;
		loading = true;
		try {
			const result = await listMessages(box.id, {
				heard: filter,
				limit: PAGE_SIZE,
				offset: (pageNo - 1) * PAGE_SIZE
			});
			if (gen !== generation) return;
			rows = result.items;
			total = result.total;
			// The last message of the last page is gone: the page before it loads
			if (!rows.length && total && pageNo > 1) pageNo = Math.ceil(total / PAGE_SIZE);
			loadError = null;
		} catch (err) {
			if (gen !== generation) return;
			loadError = err instanceof ApiError && err.status === 403 ? err.message : t('voicemail.list_failed');
		} finally {
			if (gen === generation) loading = false;
		}
	}

	$effect(() => {
		void box.id;
		void filter;
		void pageNo;
		untrack(() => void load());
	});

	let showing = $state.raw<Message | null>(null);
	let forwarding = $state.raw<Message | null>(null);

	$effect(() => {
		const id = open;
		if (!id) return;
		untrack(() => {
			getMessage(id)
				.then((m) => (showing = m))
				.catch(() => toast.error(t('api_errors.voicemail_message_not_found')))
				.finally(() => onopened?.());
		});
	});

	function changed() {
		void load();
		onchanged?.();
	}

	async function mark(m: Message, heard: boolean) {
		try {
			await markMessage(m.id, heard);
			toast.success(t(heard ? 'voicemail.marked_heard' : 'voicemail.marked_new'));
			changed();
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('voicemail.action_failed'));
		}
	}

	async function remove(m: Message) {
		const who = callerText(m);
		const ok = await confirm({
			title: t('voicemail.delete_title'),
			message: who
				? t('voicemail.delete_confirm', { caller: who.name })
				: t('voicemail.delete_confirm_unknown'),
			confirmLabel: t('voicemail.delete'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		try {
			await deleteMessage(m.id);
			toast.success(t('voicemail.deleted_done'));
			if (showing?.id === m.id) showing = null;
			changed();
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('voicemail.action_failed'));
		}
	}

	async function call(m: Message) {
		try {
			await callBack(m.caller_number);
			toast.success(t('voicemail.calling_back'));
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('voicemail.call_failed'));
		}
	}

	const filters = $derived([
		{ value: '' as Filter, label: t('voicemail.filter_all') },
		{ value: 'new' as Filter, label: t('voicemail.filter_new') },
		{ value: 'heard' as Filter, label: t('voicemail.filter_heard') }
	]);

	const columns = $derived<Column<Message>[]>([
		{ id: 'caller', label: t('voicemail.col_caller'), cell: callerCell, primary: true, minWidth: '12rem' },
		{ id: 'received', label: t('voicemail.col_received'), cell: receivedCell, class: 'col-nowrap' },
		{ id: 'length', label: t('voicemail.col_length'), cell: lengthCell, class: 'col-nowrap' },
		{ id: 'state', label: t('voicemail.col_state'), cell: stateCell, class: 'col-nowrap' },
		{ id: 'actions', label: t('voicemail.actions'), labelHidden: true, cell: actionsCell, align: 'actions' }
	]);
</script>

{#snippet callerCell(m: Message)}{@const who = callerText(m)}{#if who}{who.name}{#if who.number}<span
				class="cell-sub">{who.number}</span
			>{/if}{:else}{t('voicemail.unknown_caller')}{/if}{/snippet}
{#snippet receivedCell(m: Message)}<Time value={m.received_at} relative />{/snippet}
{#snippet lengthCell(m: Message)}{formatClock(Math.round(m.duration_ms / 1000))}{/snippet}
{#snippet stateCell(m: Message)}{#if m.heard}<Status
			tone="neutral"
			label={t('voicemail.state_heard')}
		/>{:else}<Status tone="waiting" label={t('voicemail.state_new')} />{/if}{/snippet}
{#snippet actionsCell(m: Message)}
	{@const who = callerText(m)}
	<MenuButton
		kebab
		label={t('voicemail.actions_for', { caller: who?.name ?? t('voicemail.unknown_caller') })}
	>
		<MenuItem class="act-play" icon={ICONS.start} onselect={() => (showing = m)}
			>{t('voicemail.play')}</MenuItem
		>
		{#if m.heard}
			<MenuItem class="act-mark-new" icon={ICONS.hide} onselect={() => void mark(m, false)}
				>{t('voicemail.mark_new')}</MenuItem
			>
		{:else}
			<MenuItem class="act-mark-heard" icon={ICONS.view} onselect={() => void mark(m, true)}
				>{t('voicemail.mark_heard')}</MenuItem
			>
		{/if}
		<MenuItem class="act-forward" icon={ICONS.send} onselect={() => (forwarding = m)}
			>{t('voicemail.forward_menu')}</MenuItem
		>
		{#if m.caller_number}
			<MenuItem class="act-call" icon="reply" onselect={() => void call(m)}
				>{t('voicemail.call_back')}</MenuItem
			>
		{/if}
		{#if canDelete}
			<MenuDivider />
			<MenuItem class="act-delete" icon={ICONS.delete} danger onselect={() => void remove(m)}
				>{t('voicemail.delete_menu')}</MenuItem
			>
		{/if}
	</MenuButton>
{/snippet}

<section class="section messages" aria-labelledby="messages-title">
	<h2 id="messages-title" class="sr-only">{t('voicemail.tab_messages')}</h2>
	<Toolbar class="message-filters">
		<SegmentedFilter
			label={t('voicemail.filter_label')}
			options={filters}
			bind:value={filter}
			onchange={() => (pageNo = 1)}
		/>
	</Toolbar>
	{#if !loading && !loadError && (filter || total > PAGE_SIZE)}
		<div class="list-count" aria-live="polite">
			<CountLine
				text={t(pluralKey('voicemail.count_one', 'voicemail.count_other', total))}
				values={{ count: total }}
			/>
		</div>
	{/if}
	<Table
		{rows}
		{columns}
		key={(m) => m.id}
		label={t('voicemail.tab_messages')}
		onrowclick={(m) => (showing = m)}
		loading={loading && !rows.length}
		loadingText={t('voicemail.loading_messages')}
		error={loadError}
		onretry={() => void load()}
		emptyText={filter ? t('voicemail.empty_filtered') : t('voicemail.empty')}
	/>
	{#if total > PAGE_SIZE}
		<Pagination
			page={pageNo}
			{total}
			pageSize={PAGE_SIZE}
			label={t('voicemail.pages')}
			onchange={(p) => (pageNo = p)}
		/>
	{/if}
</section>

{#if showing}
	<MessageSheet
		message={showing}
		{box}
		{canDelete}
		onclose={() => (showing = null)}
		onchanged={changed}
		onforward={(m) => (forwarding = m)}
		ondelete={(m) => void remove(m)}
		oncall={(m) => void call(m)}
	/>
{/if}
{#if forwarding}
	<ForwardDialog message={forwarding} {box} onclose={() => (forwarding = null)} onforwarded={changed} />
{/if}

<style>
	.list-count {
		margin: 0;
	}
	.messages :global(td.col-nowrap) {
		white-space: nowrap;
	}
	.messages :global(.cell-sub) {
		display: block;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
</style>
