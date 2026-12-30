<!--
  Tests the connection before joining (MEET-20): sends what the preview
  shows to the server and back, and says in a sentence how a meeting would
  be, with the figures behind it when it is not good.
-->
<script lang="ts">
	import { onDestroy } from 'svelte';
	import { startCheck } from '#lib/api/meetings.ts';
	import { formatNumber, formatPercent } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import type { MediaPrefs } from './media.ts';
	import { figureText } from './meetings.ts';
	import { runCheck, type TestResult } from './selftest.ts';

	interface Props {
		link: string;
		media: MediaPrefs;
		/** What the preview has: the camera's and the microphone's tracks */
		tracks: () => MediaStreamTrack[];
		disabled: boolean;
	}

	let { link, media, tracks, disabled }: Props = $props();

	const SAID_KEY = { good: 'meet.test_good', fair: 'meet.test_fair', poor: 'meet.test_poor' } as const;

	let running = $state(false);
	let error = $state('');
	let result = $state.raw<TestResult | null>(null);
	let abort: AbortController | null = null;
	onDestroy(() => abort?.abort());

	async function run() {
		running = true;
		error = '';
		result = null;
		const mine = new AbortController();
		abort = mine;
		try {
			const got = await runCheck(await startCheck(link), tracks(), media, mine.signal);
			if (mine.signal.aborted) return;
			result = got;
			if (!got) error = t('meet.test_nothing');
		} catch (err) {
			if (mine.signal.aborted) return;
			// What the server says is a sentence already; what a socket says is none
			error = err instanceof Error && err.name === 'ApiError' ? err.message : t('meet.test_nothing');
		} finally {
			running = false;
		}
	}

	const line = (key: string, f: TestResult['audio']) =>
		f ? `${t(key)}: ${figureText(f, t, formatNumber, formatPercent)}` : '';
</script>

<Button
	class="test-connection"
	size="sm"
	icon="network_ping"
	busy={running}
	{disabled}
	onclick={() => void run()}>{t('meet.test')}</Button
>
<div class="said" role="status">
	{#if running}<p class="note">{t('meet.test_running')}</p>{/if}
	{#if result}
		<p class="test-result" data-rating={result.rating}>{t(SAID_KEY[result.rating])}</p>
		{#if result.rating !== 'good'}
			{#if result.audio}<p class="note">{line('meet.microphone', result.audio)}</p>{/if}
			{#if result.video}<p class="note">{line('meet.camera', result.video)}</p>{/if}
		{/if}
	{/if}
</div>
{#if error}<p class="failed" role="alert">{error}</p>{/if}

<style>
	/* The button stands in the row of the page's tools, what it says below that row */
	.said,
	.failed {
		flex-basis: 100%;
		margin: 0;
	}
	.said {
		display: grid;
		gap: var(--space-2);
	}
	.said p {
		margin: 0;
	}
	.note {
		color: var(--text-muted);
	}
	.failed {
		color: var(--danger);
	}
</style>
