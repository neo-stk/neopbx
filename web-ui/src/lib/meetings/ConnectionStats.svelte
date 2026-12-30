<!--
  How this browser's own connection to the meeting is (MEET-20): a word for
  it, and the figures behind it, read every two seconds while it is open.
-->
<script lang="ts">
	import { onMount } from 'svelte';
	import { formatNumber, formatPercent } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { poll } from '#lib/state/live.ts';
	import Button from '#lib/ui/Button.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import Facts from '#lib/ui/Facts.svelte';
	import Status from '#lib/ui/Status.svelte';
	import { figureText, RATING_KEY, RATING_TONE } from './meetings.ts';
	import type { MeetingSession } from './session.svelte.ts';
	import { figures, rate, type Figures, type Reading } from './stats.ts';

	let { session, onclose }: { session: MeetingSession; onclose: () => void } = $props();

	const EVERY_MS = 2000;
	let last: Reading | null = null;
	let now = $state.raw<Record<keyof Reading, Figures | null> | null>(null);

	async function read() {
		const next = await session.stats();
		if (next && last) {
			const was = last;
			const of = (k: keyof Reading) => figures(was[k], next[k]);
			now = {
				sent_audio: of('sent_audio'),
				sent_video: of('sent_video'),
				received_audio: of('received_audio'),
				received_video: of('received_video')
			};
		}
		last = next;
	}
	onMount(() => poll(read, { every: EVERY_MS, essential: true }));

	const list = $derived(now ? Object.values(now) : []);
	const measured = $derived(list.some(Boolean));
	const rating = $derived(rate(list));
	/** Jitter of the sound alone, as the rating takes it */
	const worst = (k: 'roundTrip' | 'jitter') => {
		const all = list.flatMap((f) => (f && f[k] !== null && !(k === 'jitter' && f.picture) ? [f[k]] : []));
		return all.length ? t('meet.stats_ms', { ms: formatNumber(Math.round(Math.max(...all))) }) : '';
	};
	const line = (f: Figures | null | undefined) => (f ? figureText(f, t, formatNumber, formatPercent) : '');
</script>

{#snippet word()}<Status tone={RATING_TONE[rating]} label={t(RATING_KEY[rating])} />{/snippet}

<Dialog title={t('meet.stats_title')} {onclose}>
	{#if measured}
		<Facts
			items={[
				{ label: t('meet.stats_connection'), value: word },
				{ label: t('calls.quality_rtt'), value: worst('roundTrip') },
				{ label: t('calls.quality_jitter'), value: worst('jitter') },
				{ label: t('meet.stats_sent_audio'), value: line(now?.sent_audio) },
				{ label: t('meet.stats_sent_video'), value: line(now?.sent_video) },
				{ label: t('meet.stats_received_audio'), value: line(now?.received_audio) },
				{ label: t('meet.stats_received_video'), value: line(now?.received_video) }
			]}
		/>
	{:else}
		<p role="status">{t('meet.stats_none')}</p>
	{/if}
	{#snippet footer()}<Button onclick={onclose}>{t('common.close')}</Button>{/snippet}
</Dialog>
