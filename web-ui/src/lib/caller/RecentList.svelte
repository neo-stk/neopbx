<!--
  Recent calls: a quiet filter (All, Missed, Incoming, Outgoing, Recorded
  while one has recorded calls, #417, and Queues while one's queues have
  abandoned calls to follow up, #309), the
  calls grouped by day, each a row with its kind, the name, a line that
  says what kind and the number ("Missed, 030 23125 234") and the time. A
  row opens its detail: in place of the list on the phone, in the side
  column on the desktop.
-->
<script lang="ts">
	import { formatClock, formatPhone, formatTime } from '#lib/i18n/format.ts';
	import type { QueueMissedCall } from '#lib/api/queues.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import { caller } from '#lib/webcaller/caller.svelte.ts';
	import type { HistoryKind, HistoryRow } from '#lib/webcaller/history.ts';
	import Btn from './Btn.svelte';
	import Chips from './Chips.svelte';
	import Glyph from './Glyph.svelte';
	import RecentMark from './RecentMark.svelte';
	import ListState from './ListState.svelte';
	import RecentDetail from './RecentDetail.svelte';
	import { queueMissed } from './queuemissed.svelte.ts';
	import { recent } from './recent.svelte.ts';
	import Rows from './Rows.svelte';
	import Row from './Row.svelte';
	import StateScreen from './StateScreen.svelte';
	import { ui } from './ui.svelte.ts';
	import { viewport } from './viewport.svelte.ts';
	import { inSentence } from './views.ts';
	import { dayWord } from './when.ts';

	type Filter = 'all' | HistoryKind | 'recorded' | 'queues';
	let filter = $state<Filter>('all');
	/** The follow-up entry whose actions show */
	let openCall = $state('');

	const extNumber = (id: string) => caller.colleagues.find((c) => c.extension_id === id)?.number ?? '';
	const rows = $derived(recent.rows(extNumber));
	const shown = $derived(
		filter === 'all'
			? rows
			: filter === 'recorded'
				? recent.recordedRows(extNumber)
				: rows.filter((r) => r.kind === filter)
	);
	const followUp = $derived(queueMissed.items);
	const followUpDays = $derived.by(() => {
		const out: { day: string; items: QueueMissedCall[] }[] = [];
		for (const m of followUp) {
			const day = dayWord(m.started_at);
			const last = out.at(-1);
			if (last && last.day === day) last.items.push(m);
			else out.push({ day, items: [m] });
		}
		return out;
	});
	const groups = $derived.by(() => {
		const out: { day: string; rows: HistoryRow[] }[] = [];
		for (const r of shown) {
			const day = dayWord(r.at);
			const last = out.at(-1);
			if (last && last.day === day) last.rows.push(r);
			else out.push({ day, rows: [r] });
		}
		return out;
	});
	const selected = $derived(ui.selected?.kind === 'recent' ? ui.selected.row : null);
	const inline = $derived(viewport.layout !== 'wide' && selected);

	const KIND_LINE: Record<HistoryKind, string> = {
		missed: 'caller.recent.line_missed',
		incoming: 'caller.recent.line_incoming',
		outgoing: 'caller.recent.line_outgoing'
	};
	const KIND_ONLY: Record<HistoryKind, string> = {
		missed: 'webcaller.history.missed',
		incoming: 'webcaller.history.incoming',
		outgoing: 'webcaller.history.outgoing'
	};
	const KIND_ON: Record<'incoming' | 'missed', string> = {
		incoming: 'caller.recent.line_incoming_on',
		missed: 'caller.recent.line_missed_on'
	};
	const EMPTY: Record<Filter, string> = {
		all: 'caller.recent.empty_title',
		missed: 'caller.recent.none_missed',
		incoming: 'caller.recent.none_incoming',
		outgoing: 'caller.recent.none_outgoing',
		recorded: 'caller.recent.none_recorded',
		queues: 'caller.recent.none_queues'
	};

	function caller_(m: QueueMissedCall) {
		return m.name || (m.number ? formatPhone(m.number) : t('webcaller.history.hidden_number'));
	}
	function waited(m: QueueMissedCall) {
		return t('caller.recent.queue_waited', {
			queue: m.queue.name || m.queue.number,
			time: formatClock(Math.round(m.waited_ms / 1000), { pad: true })
		});
	}
	async function settle(m: QueueMissedCall, callBack: boolean) {
		openCall = '';
		if (callBack) void ui.dial(m.number);
		try {
			await queueMissed.handle(m, callBack);
		} catch (err) {
			ui.say(ui.errorText(err));
		}
	}

	function number(r: HistoryRow) {
		return r.number ? formatPhone(r.number) : t('webcaller.history.hidden_number');
	}
	function detail(r: HistoryRow) {
		if (r.asFax) return t('caller.recent.missed_fax');
		if (r.line && r.kind !== 'outgoing') return t(KIND_ON[r.kind], { line: r.line });
		if (!r.name) return t(KIND_ONLY[r.kind]);
		return t(KIND_LINE[r.kind], { number: inSentence(number(r)) });
	}
	function open(r: HistoryRow) {
		ui.selected = { kind: 'recent', row: r, call: recent.calls.find((c) => c.id === r.id) ?? null };
	}
</script>

{#if inline && selected}
	<RecentDetail row={selected} side={false} />
{:else if !caller.profile && !caller.profileFailed}
	<section class="np-list"><ListState state="loading" /></section>
{:else if !caller.profile?.extension}
	<StateScreen
		glyph="history"
		title={t('caller.recent.no_extension_title')}
		text={t('softphone.error.no_extension')}
	/>
{:else if recent.state === 'loading'}
	<section class="np-list"><ListState state="loading" /></section>
{:else if recent.state === 'error'}
	<section class="np-list">
		<ListState state="error" message={recent.error} onretry={() => void recent.reload()} />
	</section>
{:else if rows.length === 0 && followUp.length === 0}
	<StateScreen glyph="history" title={t('caller.recent.empty_title')} text={t('caller.recent.empty_text')}>
		{#if viewport.layout === 'phone'}<Btn href={link('/phone')}>{t('caller.recent.open_dial_pad')}</Btn>{/if}
	</StateScreen>
{:else}
	<section class="np-list" aria-label={t('caller.tabs.recent')}>
		<Chips
			label={t('caller.recent.filter')}
			options={[
				{ value: 'all', label: t('webcaller.history.all') },
				{ value: 'missed', label: t('webcaller.history.missed') },
				{ value: 'incoming', label: t('webcaller.history.incoming') },
				{ value: 'outgoing', label: t('webcaller.history.outgoing') },
				...(recent.recorded.length > 0 || filter === 'recorded'
					? [{ value: 'recorded' as const, label: t('caller.recent.recorded') }]
					: []),
				...(followUp.length > 0 || filter === 'queues'
					? [
							{
								value: 'queues' as const,
								label: followUp.length
									? `${t('caller.recent.queues')} ${followUp.length}`
									: t('caller.recent.queues')
							}
						]
					: [])
			]}
			value={filter}
			onchange={(v) => (filter = v)}
		/>
		{#if filter === 'queues'}
			{#each followUpDays as g (g.day)}
				<Rows label={g.day}>
					{#each g.items as m (m.call_id)}
						{@const isOpen = openCall === m.call_id}
						<div class={['item', isOpen && 'open']}>
							<Row
								title={caller_(m)}
								detail={waited(m)}
								strong
								expanded={isOpen}
								onclick={() => (openCall = isOpen ? '' : m.call_id)}
							>
								{#snippet start()}<Glyph name="missed" />{/snippet}
								{#snippet end()}{formatTime(m.started_at)}{/snippet}
							</Row>
							{#if isOpen}
								<div class="actions">
									{#if m.number}<Btn variant="lime" glyph="call" onclick={() => void settle(m, true)}
											>{t('webcaller.history.call_back')}</Btn
										>{/if}
									<Btn onclick={() => void settle(m, false)}>{t('caller.recent.mark_handled')}</Btn>
								</div>
							{/if}
						</div>
					{/each}
				</Rows>
			{:else}
				<p class="quiet">{t(EMPTY.queues)}</p>
			{/each}
		{:else}
			{#each groups as g (g.day)}
				<Rows label={g.day}>
					{#each g.rows as r (r.id)}
						<Row
							title={r.name || number(r)}
							detail={detail(r)}
							strong={r.kind === 'missed'}
							selected={viewport.layout === 'wide' && selected?.id === r.id}
							onclick={() => open(r)}
						>
							{#snippet start()}<RecentMark
									kind={r.kind}
									number={r.extension_id && !r.asFax ? r.number : ''}
								/>{/snippet}
							{#snippet end()}{formatTime(r.at)}{/snippet}
						</Row>
					{/each}
				</Rows>
			{:else}
				<p class="quiet">{t(EMPTY[filter])}</p>
			{/each}
		{/if}
	</section>
{/if}

<style>
	.np-list {
		padding: 0 var(--np-space-4) var(--np-space-5);
	}
	.item.open {
		padding-bottom: var(--np-space-4);
		border-bottom: 1px solid var(--np-line);
	}
	.item.open :global(.np-row) {
		border-bottom: 0;
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--np-space-2);
		padding-inline-start: var(--np-space-7);
	}
	.quiet {
		margin: 0;
		padding: var(--np-space-4) 0;
		color: var(--np-ink-2);
	}
</style>
