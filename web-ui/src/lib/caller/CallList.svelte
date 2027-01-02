<!--
  The calls, by day: all of them or the missed ones, and where there are
  any the queue calls to follow up (#309) and the recorded calls (#417).
  Calls in a row with the same party are one row with their number behind
  the name. A row opens the person; its second button calls them.
-->
<script lang="ts">
	import { page } from '$app/state';
	import { formatClock, formatNumber, formatPhone, formatTime } from '#lib/i18n/format.ts';
	import type { QueueMissedCall } from '#lib/api/queues.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { caller } from '#lib/webcaller/caller.svelte.ts';
	import { KIND_LABEL, type HistoryRow } from '#lib/webcaller/history.ts';
	import Btn from './Btn.svelte';
	import { extensionNumber, recentRows } from './finder.svelte.ts';
	import { emergencyUp } from './emergency-call.ts';
	import Glyph from './Glyph.svelte';
	import { canCall, onTheLine } from './handover.ts';
	import ListState from './ListState.svelte';
	import ListTabs from './ListTabs.svelte';
	import MorePages from './MorePages.svelte';
	import { callParty, groupCalls, groupParty, type CallGroup } from './party.ts';
	import { queueMissed } from './queuemissed.svelte.ts';
	import { recent } from './recent.svelte.ts';
	import RecentMark from './RecentMark.svelte';
	import Row from './Row.svelte';
	import Rows from './Rows.svelte';
	import StateScreen from './StateScreen.svelte';
	import { ui } from './ui.svelte.ts';
	import { dayWord } from './when.ts';

	type Filter = 'all' | 'missed' | 'queues' | 'recorded';
	/** The notification of a missed call opens the missed ones (?show=missed) */
	let filter = $state<Filter>(page.url?.searchParams.get('show') === 'missed' ? 'missed' : 'all');
	/** The follow-up entry whose actions show */
	let openCall = $state('');

	const followUp = $derived(queueMissed.items);
	const rows = $derived(recentRows());
	const shown = $derived(
		filter === 'recorded'
			? recent.recordedRows(extensionNumber)
			: filter === 'missed'
				? rows.filter((r) => r.kind === 'missed')
				: rows
	);

	/** Items under the word of their day */
	function byDay<T>(items: readonly T[], at: (x: T) => string): { day: string; items: T[] }[] {
		const out: { day: string; items: T[] }[] = [];
		for (const x of items) {
			const day = dayWord(at(x));
			const last = out.at(-1);
			if (last?.day === day) last.items.push(x);
			else out.push({ day, items: [x] });
		}
		return out;
	}
	const days = $derived(
		byDay(
			groupCalls(shown, (at) => dayWord(at)),
			(g) => g.rows[0]?.at ?? ''
		)
	);
	const followUpDays = $derived(byDay(followUp, (m) => m.started_at));

	const options = $derived([
		{ value: 'all' as Filter, label: t('webcaller.history.all') },
		{ value: 'missed' as Filter, label: t('webcaller.history.missed') },
		...(followUp.length || filter === 'queues'
			? [
					{
						value: 'queues' as Filter,
						label: t('supervisor.live_followup_title'),
						count: followUp.length ? formatNumber(followUp.length) : ''
					}
				]
			: []),
		...(recent.recorded.length || filter === 'recorded'
			? [{ value: 'recorded' as Filter, label: t('caller.recent.recorded') }]
			: [])
	]);
	const EMPTY: Record<Filter, string> = {
		all: 'caller.recent.empty_title',
		missed: 'caller.recent.none_missed',
		queues: 'caller.recent.none_queues',
		recorded: 'caller.recent.none_recorded'
	};
	const selected = $derived(ui.selected?.kind === 'party' ? ui.selected.party : null);
	/** The picked row: the very calls that were picked, else the first with the party */
	const selectedKey = $derived.by(() => {
		if (!selected) return '';
		const groups = days.flatMap((d) => d.items);
		const picked = selected.calls?.[0]?.id;
		return (
			groups.find((g) => picked && g.rows.some((r) => r.id === picked)) ??
			groups.find((g) => !!g.rows[0] && callParty(g.rows[0]) === selected.key)
		)?.key;
	});

	const number = (n: string) => (n ? formatPhone(n) : t('webcaller.history.hidden_number'));

	function title(g: CallGroup, r: HistoryRow): string {
		const who = r.name || number(r.number);
		return g.rows.length > 1 ? `${who} (${formatNumber(g.rows.length)})` : who;
	}
	/** Under a name the number; without a name how the call came */
	function detail(r: HistoryRow): string {
		if (r.asFax) return t('caller.recent.missed_fax');
		if (r.name && r.number) return number(r.number);
		if (r.line && r.kind !== 'outgoing')
			return t(r.kind === 'missed' ? 'caller.recent.line_missed_on' : 'caller.recent.line_incoming_on', {
				line: r.line
			});
		return t(KIND_LABEL[r.kind].key);
	}

	function queueCaller(m: QueueMissedCall): string {
		return m.name || number(m.number);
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
</script>

{#if caller.profile && !caller.profile.extension}
	<StateScreen
		glyph="history"
		title={t('caller.recent.no_extension_title')}
		text={t('softphone.error.no_extension')}
	/>
{:else}
	<ListTabs label={t('caller.recent.filter')} {options} value={filter} onchange={(v) => (filter = v)}>
		{#snippet end()}<MorePages
				ids={['phone-calls', 'phone-recordings', 'phone-transcripts', 'phone-queues']}
			/>{/snippet}
	</ListTabs>
	{#if caller.profileFailed && !caller.profile}
		<ListState
			state="error"
			message={t('forwarding.load_failed')}
			onretry={() => void caller.loadProfile()}
		/>
	{:else if !caller.profile || recent.state === 'loading'}
		<ListState state="loading" />
	{:else if recent.state === 'error'}
		<ListState state="error" message={recent.error} onretry={() => void recent.reload()} />
	{:else if filter === 'queues'}
		{#each followUpDays as g (g.day)}
			<Rows label={g.day}>
				{#each g.items as m (m.call_id)}
					{@const open = openCall === m.call_id}
					<Row
						title={queueCaller(m)}
						detail={t('caller.recent.queue_waited', {
							queue: m.queue.name || m.queue.number,
							time: formatClock(Math.round(m.waited_ms / 1000), { pad: true })
						})}
						expanded={open}
						onclick={() => (openCall = open ? '' : m.call_id)}
					>
						{#snippet start()}<Glyph name="missed" />{/snippet}
						{#snippet end()}{formatTime(m.started_at)}{/snippet}
					</Row>
					{#if open}
						<div class="settle">
							{#if m.number}<Btn
									variant="lime"
									glyph="call"
									disabled={emergencyUp()}
									onclick={() => void settle(m, true)}>{t('webcaller.history.call_back')}</Btn
								>{/if}
							<Btn variant="plain" onclick={() => void settle(m, false)}
								>{t('caller.recent.mark_handled')}</Btn
							>
						</div>
					{/if}
				{/each}
			</Rows>
		{:else}
			<p class="quiet">{t(EMPTY.queues)}</p>
		{/each}
	{:else}
		{#each days as d (d.day)}
			<Rows label={d.day}>
				{#each d.items as g (g.key)}
					{@const r = g.rows[0] as HistoryRow}
					<Row
						title={title(g, r)}
						detail={detail(r)}
						missed={r.kind === 'missed'}
						selected={selectedKey === g.key}
						action={r.callback && !emergencyUp() && !onTheLine([r.callback])
							? {
									word: t('caller.dial.call'),
									label: t('webcaller.favourites.call_name', { name: r.name || number(r.number) }),
									glyph: 'call',
									disabled: !canCall(),
									onclick: () => void ui.dial(r.callback)
								}
							: null}
						onclick={() => ui.open(groupParty(g))}
					>
						{#snippet start()}<RecentMark
								kind={r.kind}
								number={r.extension_id && !r.asFax ? r.number : ''}
							/><span class="sr-only">{t(KIND_LABEL[r.kind].key)}</span>{/snippet}
						{#snippet end()}{formatTime(r.at)}{/snippet}
					</Row>
				{/each}
			</Rows>
		{:else}
			<p class="quiet">{t(EMPTY[filter])}</p>
		{/each}
	{/if}
{/if}

<style>
	.settle {
		display: flex;
		flex-wrap: wrap;
		gap: var(--np-space-2);
		padding: 0 var(--np-space-3) var(--np-space-3) 62px;
	}
	.quiet {
		margin: 0;
		padding: var(--np-space-4) var(--np-space-3);
		color: var(--np-ink-2);
	}
</style>
