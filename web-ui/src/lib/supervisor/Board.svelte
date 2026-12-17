<!--
  A wallboard: a queue's or a group of queues' numbers, read across a
  room. Plain large sentences and rows, no tiles and no charts: who waits,
  the longest wait, the service level against the SLA time, the calls of
  the day, the chats beside the calls when there are any, a row per queue
  on a board of several, and the agents by state.
  The text grows with the screen from the type tokens. Used by the
  console's board page and the kiosk page.
-->
<script lang="ts">
	import type { WallboardBoard } from '#lib/api/supervisor.ts';
	import { formatDateTime, formatDuration, formatNumber, formatTime, formatWords } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import {
		agentGroups,
		boardSLA,
		chatLines,
		chatLongestWaitSeconds,
		dayLines,
		headNumbers,
		longestWaitSeconds,
		serviceLevelLine,
		waitingLine,
		type Line
	} from '#lib/supervisor/board.ts';
	import { hasChats, waitedSeconds } from '#lib/queues/queues.ts';
	import Notice from '#lib/ui/Notice.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Table from '#lib/ui/Table.svelte';
	import type { Column } from '#lib/ui/table.ts';

	interface Props {
		board: WallboardBoard;
		/** The time the waits count to, in ms */
		now: number;
		/** The heading level of the board's name */
		headingLevel?: 1 | 2;
	}

	let { board, now, headingLevel = 2 }: Props = $props();

	const head = $derived(headNumbers(board));
	const waiting = $derived(waitingLine(head));
	const longest = $derived(longestWaitSeconds(head, now));
	const sla = $derived(serviceLevelLine(head, boardSLA(board)));
	const day = $derived(dayLines(head));
	const chats = $derived(chatLines(head, boardSLA(board)));
	const chatLongest = $derived(chatLongestWaitSeconds(head, now));
	const queuesWithChats = $derived(board.queues.some((q) => hasChats(q.numbers.chats)));
	const groups = $derived(agentGroups(board));
	const since = $derived(board.queues.find((q) => q.counters_since)?.counters_since ?? null);

	function say(line: Line): string {
		const values: Record<string, string> = {};
		for (const [k, v] of Object.entries(line.values)) {
			values[k] = k === 'seconds' ? formatDuration(v) : typeof v === 'number' ? formatNumber(v) : v;
		}
		return t(line.key, values);
	}

	type Row = WallboardBoard['queues'][number];
	const columns = $derived<Column<Row>[]>([
		{ id: 'queue', label: t('wallboard.col_queue'), cell: queueCell, primary: true },
		{ id: 'waiting', label: t('wallboard.col_waiting'), cell: waitingCell, align: 'num' },
		{ id: 'longest', label: t('wallboard.col_longest'), cell: longestCell, align: 'num' },
		{ id: 'answered', label: t('wallboard.col_answered'), cell: answeredCell, align: 'num' },
		{ id: 'abandoned', label: t('wallboard.col_abandoned'), cell: abandonedCell, align: 'num' },
		{ id: 'sla', label: t('wallboard.col_service_level'), cell: slaCell, align: 'num' },
		...(queuesWithChats
			? [{ id: 'chats', label: t('wallboard.col_chats'), cell: chatsCell, align: 'num' as const }]
			: [])
	]);
</script>

{#snippet queueCell(q: Row)}{q.name}<span class="cell-sub">{q.number}</span>{/snippet}
{#snippet waitingCell(q: Row)}{formatNumber(q.numbers.waiting)}{/snippet}
{#snippet longestCell(q: Row)}{#if q.numbers.waiting > 0 && q.numbers.longest_waiting_since}{formatDuration(
			waitedSeconds(q.numbers.longest_waiting_since, now)
		)}{:else}{t('wallboard.none')}{/if}{/snippet}
{#snippet answeredCell(q: Row)}{formatNumber(q.numbers.answered)}{/snippet}
{#snippet abandonedCell(q: Row)}{formatNumber(q.numbers.abandoned)}{/snippet}
{#snippet chatsCell(q: Row)}{formatNumber(q.numbers.chats.waiting)}{/snippet}
{#snippet slaCell(q: Row)}{#if q.numbers.service_level_percent !== null}{t('wallboard.percent', {
			percent: formatNumber(q.numbers.service_level_percent)
		})}{:else}{t('wallboard.none')}{/if}{/snippet}

<div class="board">
	<div class="board-head">
		<svelte:element this={headingLevel === 1 ? 'h1' : 'h2'} class="board-name">{board.name}</svelte:element>
		<p class="board-updated">
			{t('wallboard.updated_at', { time: formatTime(board.at, { seconds: true }) })}
		</p>
	</div>

	{#if !board.live}
		<Notice tone="info" message={t('wallboard.off')} />
	{:else}
		<p class="hero tone-{waiting.tone}">{say(waiting)}</p>
		{#if longest !== null}
			<p class="big">{t('wallboard.longest_wait', { duration: formatDuration(longest) })}</p>
		{/if}
		{#if sla}
			<p class="big tone-{sla.tone}">{say(sla)}</p>
		{/if}
		<div class="day">
			{#each day as line (line.key)}
				<p class="mid tone-{line.tone ?? 'neutral'}">{say(line)}</p>
			{/each}
			{#if since}
				<p class="board-since">{t('wallboard.counted_since', { time: formatDateTime(since) })}</p>
			{/if}
		</div>

		{#if chats.length}
			<section class="board-chats" aria-labelledby="board-chats-title">
				<h3 id="board-chats-title" class="board-section-title">{t('wallboard.chats_title')}</h3>
				<div class="day">
					{#each chats as line, i (line.key)}
						<p class="mid tone-{line.tone ?? 'neutral'}">{say(line)}</p>
						{#if i === 0 && chatLongest !== null}
							<p class="mid">{t('wallboard.longest_wait', { duration: formatDuration(chatLongest) })}</p>
						{/if}
					{/each}
				</div>
			</section>
		{/if}

		{#if board.queues.length > 1}
			<section class="board-queues" aria-labelledby="board-queues-title">
				<h3 id="board-queues-title" class="board-section-title">{t('wallboard.queues_title')}</h3>
				<Table rows={board.queues} {columns} key={(q) => q.id} label={t('wallboard.queues_title')} />
			</section>
		{/if}

		<section class="board-agents" aria-labelledby="board-agents-title">
			<h3 id="board-agents-title" class="board-section-title">{t('wallboard.agents_title')}</h3>
			{#if groups.length}
				<ul class="agent-groups">
					{#each groups as g (g.state)}
						<li class="agent-group">
							<span class="agent-state"><Status tone={g.tone} label={t(g.key)} /></span>
							<span class="agent-names">{formatWords(g.names)}</span>
						</li>
					{/each}
				</ul>
			{:else}
				<p class="mid">{t('wallboard.no_agents')}</p>
			{/if}
		</section>
	{/if}
</div>

<style>
	/* Read across a room: the text grows with the screen, from the type tokens */
	.board {
		--board-unit: clamp(var(--text-md), 2.2vw, calc(var(--text-xl) * 1.5));
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
		font-size: var(--board-unit);
		line-height: 1.25;
	}
	.board-head {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		justify-content: space-between;
		gap: var(--space-3);
	}
	.board-name {
		margin: 0;
		font-size: calc(var(--board-unit) * 1.25);
	}
	.board-updated,
	.board-since {
		margin: 0;
		color: var(--text-muted);
		font-size: calc(var(--board-unit) * 0.7);
	}
	.hero {
		margin: 0;
		font-size: calc(var(--board-unit) * 3);
		font-weight: 600;
		font-variant-numeric: tabular-nums;
	}
	.big {
		margin: 0;
		font-size: calc(var(--board-unit) * 1.8);
		font-variant-numeric: tabular-nums;
	}
	.mid {
		margin: 0;
		font-size: calc(var(--board-unit) * 1.2);
		font-variant-numeric: tabular-nums;
	}
	.day {
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
	}
	.tone-danger {
		color: var(--danger);
	}
	.tone-warning {
		color: var(--warning);
	}
	.board-section-title {
		margin: var(--space-4) 0 var(--space-2);
		font-size: var(--board-unit);
	}
	.board-queues :global(.data-table) {
		font-size: var(--board-unit);
	}
	.board-queues :global(.cell-sub) {
		display: block;
		color: var(--text-muted);
		font-size: calc(var(--board-unit) * 0.7);
	}
	.agent-groups {
		margin: 0;
		padding: 0;
		list-style: none;
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
	}
	/* The state's mark grows with the board's text, on its middle (#568) */
	.agent-state :global(.status) {
		align-items: center;
	}
	.agent-state :global(.status::before) {
		width: 0.5em;
		height: 0.5em;
	}
	.agent-state :global(.status.is-waiting::before),
	.agent-state :global(.status.is-warning::before) {
		width: 0.55em;
		height: 0.6em;
	}
	.agent-group {
		display: grid;
		grid-template-columns: minmax(10ch, max-content) 1fr;
		gap: var(--space-4);
		align-items: baseline;
		font-size: calc(var(--board-unit) * 1.1);
	}
	@media (max-width: 600px) {
		.agent-group {
			grid-template-columns: 1fr;
			gap: var(--space-1);
		}
	}
</style>
