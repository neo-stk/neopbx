<!--
  A queue's live view (queue.view): who waits in which order and for how
  long, whether they are a priority caller, past the SLA time or a booked
  callback, the queue's chats when it has any, and what each agent does
  now. queue.agents logs an agent in or out on their behalf. It polls
  every three seconds; while the call engine does not run it says so.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { ApiError } from '#lib/api/client.ts';
	import {
		getQueueLive,
		setQueueAgent,
		type QueueAgent,
		type QueueListItem,
		type QueueLive
	} from '#lib/api/queues.ts';
	import { formatDuration, formatNumber } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { AGENT_STATE_KEY, AGENT_STATE_TONE, chatsLine, waitedSeconds } from '#lib/queues/queues.ts';
	import { poll } from '#lib/state/live.ts';
	import { canWrite } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Table from '#lib/ui/Table.svelte';
	import type { Column } from '#lib/ui/table.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';

	interface Props {
		queue: QueueListItem;
		onclose: () => void;
	}

	let { queue, onclose }: Props = $props();

	const canAgents = canWrite('queue.agents');

	let live = $state.raw<QueueLive | null>(null);
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let off = $state(false);
	let now = $state(Date.now());
	/** The stored agents, for logging in and out while the engine does not run */
	let stored = $state.raw<QueueAgent[]>(untrack(() => queue.agents));

	async function load() {
		try {
			live = await getQueueLive(queue.id);
			now = Date.now();
			off = false;
			loadError = null;
		} catch (err) {
			if (err instanceof ApiError && err.code === 'asterisk_off') {
				off = true;
				loadError = null;
			} else {
				loadError = err instanceof Error && err.message ? err.message : t('queues.live_failed');
			}
		} finally {
			loading = false;
		}
	}

	$effect(() => untrack(() => poll(load, { every: 3000 })));

	async function setLogin(extensionId: string, name: string, on: boolean) {
		try {
			const saved = await setQueueAgent(queue.id, extensionId, on);
			stored = stored.map((a) => (a.extension_id === saved.extension_id ? saved : a));
			toast.success(t(on ? 'queues.agent_logged_in_done' : 'queues.agent_logged_out_done', { name }));
			void load();
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('queues.action_failed'));
		}
	}

	// The queue's chats beside its calls, only while it has any (#523)
	const chats = $derived(live ? chatsLine(live.chats) : null);
	const chatLongest = $derived(
		live && live.chats.waiting > 0 && live.chats.longest_waiting_since
			? waitedSeconds(live.chats.longest_waiting_since, now)
			: null
	);

	function sayChats(key: string, values: Record<string, number>): string {
		const out: Record<string, string> = {};
		for (const [k, v] of Object.entries(values)) out[k] = formatNumber(v);
		return t(key, out);
	}

	type Caller = QueueLive['callers'][number];
	type Agent = QueueLive['agent_states'][number];

	const callerColumns = $derived<Column<Caller>[]>([
		{ id: 'position', label: t('queues.position'), cell: positionCell, class: 'col-nowrap' },
		{ id: 'caller', label: t('queues.caller'), cell: callerCell, primary: true },
		{ id: 'waited', label: t('queues.waited'), cell: waitedCell, class: 'col-nowrap' }
	]);
	const storedColumns = $derived<Column<QueueAgent>[]>([
		{ id: 'agent', label: t('queues.agent'), cell: storedAgentCell, primary: true },
		{ id: 'state', label: t('queues.state'), cell: storedStateCell },
		...(canAgents
			? [
					{
						id: 'actions',
						label: t('queues.actions'),
						labelHidden: true,
						cell: storedLoginCell,
						align: 'actions' as const
					}
				]
			: [])
	]);
	const agentColumns = $derived<Column<Agent>[]>([
		{ id: 'agent', label: t('queues.agent'), cell: agentCell, primary: true },
		{ id: 'state', label: t('queues.state'), cell: stateCell },
		{ id: 'answered', label: t('queues.answered'), cell: answeredCell, class: 'col-nowrap' },
		...(canAgents
			? [
					{
						id: 'actions',
						label: t('queues.actions'),
						labelHidden: true,
						cell: loginCell,
						align: 'actions' as const
					}
				]
			: [])
	]);
</script>

{#snippet positionCell(c: Caller)}{formatNumber(c.position)}{/snippet}
{#snippet callerCell(c: Caller)}{c.name || c.number || t('queues.caller_hidden')}{#if c.name && c.number}<span
			class="cell-sub">{c.number}</span
		>{/if}{#if c.callback}<span class="cell-sub">{t('queues.caller_callback')}</span
		>{/if}{#if c.priority}<span class="cell-sub">{t('queues.caller_priority')}</span>{/if}{/snippet}
{#snippet waitedCell(c: Caller)}{formatDuration(waitedSeconds(c.waiting_since, now))}{#if c.sla_breached}<span
			class="cell-sub">{t('queues.caller_sla')}</span
		>{/if}{/snippet}
{#snippet agentCell(a: Agent)}{a.name}<span class="cell-sub"
		>{t('queues.number_line', { number: a.number })}</span
	>{/snippet}
{#snippet stateCell(a: Agent)}<Status
		tone={AGENT_STATE_TONE[a.state]}
		label={t(AGENT_STATE_KEY[a.state])}
	/>{/snippet}
{#snippet answeredCell(a: Agent)}{formatNumber(a.answered)}{/snippet}
{#snippet loginCell(a: Agent)}
	{#if a.state === 'logged_out'}
		<Button size="sm" onclick={() => void setLogin(a.extension_id, a.name, true)}>{t('queues.log_in')}</Button
		>
	{:else}
		<Button size="sm" onclick={() => void setLogin(a.extension_id, a.name, false)}
			>{t('queues.log_out')}</Button
		>
	{/if}
{/snippet}

{#snippet storedAgentCell(a: QueueAgent)}{a.name}<span class="cell-sub"
		>{t('queues.number_line', { number: a.number })}</span
	>{/snippet}
{#snippet storedStateCell(a: QueueAgent)}<Status
		tone="neutral"
		label={t(a.logged_in ? 'queues.logged_in' : 'queues.state_logged_out')}
	/>{/snippet}
{#snippet storedLoginCell(a: QueueAgent)}
	{#if a.logged_in}
		<Button size="sm" onclick={() => void setLogin(a.extension_id, a.name, false)}
			>{t('queues.log_out')}</Button
		>
	{:else}
		<Button size="sm" onclick={() => void setLogin(a.extension_id, a.name, true)}>{t('queues.log_in')}</Button
		>
	{/if}
{/snippet}

<Sheet class="queue-live-sheet" wide title={t('queues.live_title', { name: queue.name })} {onclose}>
	{#if off}
		<Notice tone="info" message={t('queues.live_off')} />
		<section class="live-section" aria-labelledby="stored-agents">
			<h3 id="stored-agents">{t('queues.agents_title')}</h3>
			<Table
				rows={stored}
				columns={storedColumns}
				key={(a) => a.extension_id}
				label={t('queues.agents_title')}
				emptyText={t('queues.no_agents_yet')}
			/>
		</section>
	{:else if loadError}
		<Notice tone="danger" role="alert" message={loadError} />
		<Button onclick={() => void load()}>{t('errors.try_again')}</Button>
	{:else}
		<section class="live-section" aria-labelledby="live-callers">
			<h3 id="live-callers">{t('queues.callers_title')}</h3>
			<Table
				rows={live?.callers ?? []}
				columns={callerColumns}
				key={(c) => String(c.position)}
				label={t('queues.callers_title')}
				{loading}
				loadingText={t('queues.loading')}
				emptyText={t('queues.live_nobody')}
			/>
		</section>
		{#if chats}
			<section class="live-section" aria-labelledby="live-chats">
				<h3 id="live-chats">{t('queues.chats_title')}</h3>
				<p class="chats-line">{sayChats(chats.key, chats.values)}</p>
				{#if chatLongest !== null}
					<p class="chats-line">{t('wallboard.longest_wait', { duration: formatDuration(chatLongest) })}</p>
				{/if}
			</section>
		{/if}
		<section class="live-section" aria-labelledby="live-agents">
			<h3 id="live-agents">{t('queues.agents_title')}</h3>
			<Table
				rows={live?.agent_states ?? []}
				columns={agentColumns}
				key={(a) => a.extension_id}
				label={t('queues.agents_title')}
				{loading}
				loadingText={t('queues.loading')}
				emptyText={t('queues.no_agents_yet')}
			/>
		</section>
	{/if}
	{#snippet footer()}
		<Button variant="primary" onclick={onclose}>{t('common.close')}</Button>
	{/snippet}
</Sheet>

<style>
	.live-section {
		margin-bottom: var(--space-5);
	}
	.live-section h3 {
		margin: 0 0 var(--space-2);
		font-size: var(--text-md);
	}
	.live-section :global(.cell-sub) {
		display: block;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.chats-line {
		margin: 0;
		font-variant-numeric: tabular-nums;
	}
	.live-section :global(td.col-nowrap) {
		white-space: nowrap;
	}
</style>
