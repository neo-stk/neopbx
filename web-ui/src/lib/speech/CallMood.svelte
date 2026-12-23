<!--
  The mood of a recorded call (#601): the sentiment score of its
  transcript, that it is being scored, or why there is none. Nothing for a
  recording without one.
-->
<script lang="ts">
	import type { SpeechResult } from '#lib/api/speech.ts';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { MOOD_KEY, reasonKey } from './speech.ts';

	interface Props {
		result: Pick<SpeechResult, 'sentiment_score' | 'sentiment_state' | 'sentiment_error'>;
		/** In the small type of the call page */
		small?: boolean;
	}

	let { result, small = false }: Props = $props();

	const text = $derived.by(() => {
		if (result.sentiment_score !== null)
			return t('speech.mood_value', {
				mood: t(MOOD_KEY[result.sentiment_score] ?? 'speech.mood_3'),
				score: formatNumber(result.sentiment_score)
			});
		if (result.sentiment_state === 'pending') return t('speech.mood_pending');
		if (result.sentiment_state === 'failed')
			return t('speech.mood_failed', { reason: t(reasonKey(result.sentiment_error)) });
		return '';
	});
</script>

{#if text}
	<div class="mood" class:small>
		<h3>{t('speech.mood_title')}</h3>
		<p class:muted={result.sentiment_score === null} aria-live="polite">{text}</p>
	</div>
{/if}

<style>
	.mood {
		display: grid;
		gap: var(--space-2);
		margin-block-start: var(--space-4);
	}
	h3 {
		margin: 0;
		font-size: var(--text-base);
		font-weight: 600;
	}
	p {
		margin: 0;
	}
	.muted {
		color: var(--text-muted);
	}
	.small {
		gap: 6px;
		margin-block-start: 12px;
	}
	.small h3 {
		font-size: 12px;
		color: var(--np-ink-2);
	}
	.small p {
		font-size: 13px;
		line-height: 1.5;
	}
</style>
