<!--
  One call of the journal in a sheet (GET /api/calls/{id}): who called
  whom, when, how it ended, the trunk and numbers, and its timeline: the
  segments (ringing, talking, dialling out) and the legs (each channel:
  the caller, each device that rang, a trunk) on one scale from the call's
  start. Each bar is drawn for the eye; its row says the same in words for
  screen readers and narrow screens. Legs of web and app devices that sent
  a quality summary get a section with it (docs/call-quality.md).
-->
<script lang="ts">
	import { getCall, type Call } from '#lib/api/calls.ts';
	import { ApiError } from '#lib/api/client.ts';
	import {
		DIRECTION_KEY,
		ENDED_BY_KEY,
		outcomeKey,
		RESULT_KEY,
		ROLE_KEY,
		SEGMENT_KEY,
		outcomeTone,
		seconds,
		sideName,
		sideNumber,
		timeline,
		word,
		type Bar,
		type Names
	} from '#lib/calls/calllog.ts';
	import { qualityFacts, qualityLine, qualityTone } from '#lib/calls/quality.ts';
	import { formatClock, formatDuration } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Facts, { type Fact } from '#lib/ui/Facts.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import States from '#lib/ui/States.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Time from '#lib/ui/Time.svelte';
	import ValueCopy from '#lib/ui/ValueCopy.svelte';

	interface Props {
		/** The call from the list; the sheet loads its legs and segments */
		call: Call;
		names: Names;
		onclose: () => void;
	}

	let { call, names, onclose }: Props = $props();

	let full = $state.raw<Call | null>(null);
	let loadError = $state<string | null>(null);

	async function load() {
		loadError = null;
		try {
			full = await getCall(call.id);
		} catch (err) {
			loadError = err instanceof ApiError && err.status !== 500 ? err.message : t('calls.detail_failed');
		}
	}

	$effect(() => {
		void call.id;
		full = null;
		void load();
	});

	const c = $derived(full ?? call);
	const line = $derived(full ? timeline(full) : null);
	const measured = $derived((full?.legs ?? []).filter((l) => l.quality !== null));
	const legName = (l: { extension_id: string; device_id: string; number: string }) =>
		(l.extension_id && names.extension(l.extension_id)) || l.number || l.device_id;

	const who = (b: Bar): string => {
		if (b.extensionId) return names.extension(b.extensionId) || b.number || b.extensionId;
		if (b.trunkId) {
			const trunk = names.trunk(b.trunkId) || b.trunkId;
			return b.number ? `${b.number} (${trunk})` : trunk;
		}
		return b.number;
	};
	const at = (ms: number | null) => (ms === null ? '' : formatClock(seconds(ms)));

	const facts = $derived.by((): Fact[] => [
		{ label: t('calls.col_started'), value: startedFact },
		{
			label: t('calls.answered_at'),
			value: c.answered_at ? answeredFact : '',
			empty: t('calls.not_answered')
		},
		{ label: t('calls.ended_at'), value: c.ended_at ? endedFact : '' },
		{ label: t('calls.col_direction'), value: word(DIRECTION_KEY, c.direction, t) },
		{ label: t('calls.col_outcome'), value: outcomeFact },
		{ label: t('calls.ended_by'), value: c.ended_by ? word(ENDED_BY_KEY, c.ended_by, t) : '' },
		{ label: t('calls.ring_time'), value: formatDuration(seconds(c.ring_ms)) },
		{ label: t('calls.col_talk'), value: c.talk_ms > 0 ? formatDuration(seconds(c.talk_ms)) : '' },
		{ label: t('calls.department'), value: names.department(c.department_id) },
		{ label: t('calls.col_trunk'), value: c.trunk_id ? names.trunk(c.trunk_id) || c.trunk_id : '' },
		{ label: t('calls.did'), value: c.did },
		{ label: t('calls.caller_id_received'), value: c.caller_id_received },
		{ label: t('calls.caller_id_presented'), value: c.caller_id_presented },
		{ label: t('calls.cause'), value: c.cause ? String(c.cause) : '' },
		{ label: t('calls.call_id'), value: idFact }
	]);

	const title = $derived(
		t('calls.sheet_title', {
			from: sideName(c.from_name, c.from_number) || t('calls.anonymous'),
			to: sideName(c.to_name, c.to_number)
		})
	);
	const subtitle = $derived(
		[sideNumber(c.from_name, c.from_number), sideNumber(c.to_name, c.to_number)].filter(Boolean).join(' → ')
	);
</script>

{#snippet startedFact()}<Time value={c.started_at} relative={false} seconds />{/snippet}
{#snippet answeredFact()}<Time value={c.answered_at ?? ''} relative={false} seconds />{/snippet}
{#snippet endedFact()}<Time value={c.ended_at ?? ''} relative={false} seconds />{/snippet}
{#snippet idFact()}<ValueCopy value={c.id} label={t('calls.call_id')} />{/snippet}
{#snippet outcomeFact()}<Status
		tone={outcomeTone(c.outcome)}
		label={outcomeKey(c.outcome) ? t(outcomeKey(c.outcome)) : c.outcome}
	/>{#if c.outcome === 'bridge_refused'}<p class="note">
			{t('calls.bridge_refused_hint', { field: t('bridges.exposed') })}
		</p>{/if}{/snippet}

{#snippet bars(list: Bar[], label: string, labelOf: (b: Bar) => string)}
	<ol class="timeline" aria-label={label}>
		{#each list as b, i (i)}
			<li class="bar-row">
				<div class="bar-text">
					<span class="bar-what">{labelOf(b)}</span>
					<bdi class="bar-who">{who(b)}</bdi>
					<bdi class="bar-when"
						>{b.end === null
							? t('calls.timeline_from', { start: at(b.start) })
							: t('calls.timeline_span', { start: at(b.start), end: at(b.end) })}{#if b.result}, {word(
								RESULT_KEY,
								b.result,
								t
							)}{/if}</bdi
					>
				</div>
				<div class="bar-track" aria-hidden="true">
					<div
						class={['bar', `is-${b.kind === 'segment' ? b.what : b.result}`]}
						style:margin-inline-start="{b.offset}%"
						style:inline-size="{b.width}%"
					></div>
				</div>
			</li>
		{/each}
	</ol>
{/snippet}

<Sheet class="call-sheet" {title} {subtitle} wide {onclose}>
	<section aria-labelledby="call-facts">
		<h3 id="call-facts" class="sr-only">{t('calls.details')}</h3>
		<Facts items={facts} />
	</section>
	<section class="call-timeline" aria-labelledby="call-timeline-title">
		<h3 id="call-timeline-title">{t('calls.timeline')}</h3>
		{#if loadError}
			<States kind="error" message={loadError} onretry={() => void load()} />
		{:else if !line}
			<States kind="loading" message={t('calls.timeline_loading')} />
		{:else if line.segments.length === 0 && line.legs.length === 0}
			<p class="note">{t('calls.timeline_empty')}</p>
		{:else}
			<p class="note">{t('calls.timeline_length', { length: formatClock(seconds(line.length)) })}</p>
			{#if line.segments.length}
				<h4>{t('calls.segments')}</h4>
				{@render bars(line.segments, t('calls.segments'), (b) => word(SEGMENT_KEY, b.what, t))}
			{/if}
			{#if line.legs.length}
				<h4>{t('calls.legs')}</h4>
				{@render bars(line.legs, t('calls.legs'), (b) => word(ROLE_KEY, b.what, t))}
			{/if}
		{/if}
	</section>
	{#if measured.length}
		<section class="call-quality" aria-labelledby="call-quality-title">
			<h3 id="call-quality-title">{t('calls.quality_title')}</h3>
			{#each measured as leg (leg.channel_id)}
				{#if leg.quality}
					{@const q = leg.quality}
					<h4>{t('calls.quality_of', { who: legName(leg) })}</h4>
					<p data-testid="leg-quality" data-level={q.level}>
						<Status tone={qualityTone(q.level)} label={qualityLine(q, t)} />
					</p>
					<Facts items={qualityFacts(q, t)} label={t('calls.quality_of', { who: legName(leg) })} />
				{/if}
			{/each}
		</section>
	{/if}
	{#snippet footer()}
		<Button onclick={onclose}>{t('common.close')}</Button>
	{/snippet}
</Sheet>

<style>
	.call-timeline,
	.call-quality {
		margin-block-start: var(--space-5);
	}
	.call-timeline h3,
	.call-quality h3 {
		margin: 0 0 var(--space-2);
	}
	.call-quality p {
		margin: 0 0 var(--space-2);
	}
	.call-timeline h4,
	.call-quality h4 {
		margin: var(--space-4) 0 var(--space-2);
		font-size: var(--text-base);
	}
	.note {
		margin: 0;
		color: var(--text-muted);
	}
	.timeline {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: var(--space-3);
	}
	.bar-row {
		display: grid;
		gap: var(--space-1);
	}
	.bar-text {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-1) var(--space-3);
		align-items: baseline;
	}
	.bar-what {
		font-weight: 600;
	}
	.bar-when {
		color: var(--text-muted);
		font-size: var(--text-sm);
		font-variant-numeric: tabular-nums;
	}
	.bar-track {
		block-size: 8px;
		background: var(--bg-subtle);
		border-radius: var(--radius);
		overflow: hidden;
	}
	.bar {
		block-size: 100%;
		border-radius: var(--radius);
		background: var(--text-muted);
	}
	.bar.is-talk,
	.bar.is-answered,
	.bar.is-hung_up {
		background: var(--success);
	}
	.bar.is-ring,
	.bar.is-dial {
		background: var(--accent);
	}
	.bar.is-busy,
	.bar.is-no_answer,
	.bar.is-failed,
	.bar.is-rejected,
	.bar.is-unavailable {
		background: var(--warning);
	}
</style>
