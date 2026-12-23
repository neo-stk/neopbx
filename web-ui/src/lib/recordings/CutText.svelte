<!-- Where and why the recording of a conference room ends early, or that somebody is not in it -->
<script lang="ts">
	import type { RecordingCut } from '#lib/api/recordings.ts';
	import { formatTime } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';

	let { cut, why = true }: { cut: RecordingCut; why?: boolean } = $props();

	const from = $derived(formatTime(cut.from, { seconds: true }));
	const where = $derived(
		cut.to
			? t('recordings.cut_range', { from, to: formatTime(cut.to, { seconds: true }) })
			: t(cut.reason === 'halted' ? 'recordings.cut_ended' : 'recordings.cut_open', { from })
	);
</script>

{#if cut.reason === 'left_out'}<span>{t('recordings.cut_why_left_out')}</span>
{:else}<span>{where}</span>
	{#if why}<span
			>{t(cut.reason === 'halted' ? 'recordings.cut_why_halted' : 'recordings.cut_why_notice_missed')}</span
		>
		{#if cut.left_out}<span>{t('recordings.cut_why_left_out')}</span>{/if}{/if}
{/if}
