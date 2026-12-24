<!--
  Plays one recording with the large play key and seek track of
  AudioPlayer, on the audio route, which answers ranges, so it can jump. Under it, which
  side is on which channel of a stereo file, and the paused spans, which
  hold no audio.
-->
<script lang="ts">
	import { audioHref, type Recording } from '#lib/api/recordings.ts';
	import { formatClock } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import AudioPlayer from '#lib/media/AudioPlayer.svelte';
	import MissingSides from './MissingSides.svelte';
	import { partyText } from './recordings.ts';

	let { recording, class: cls = '' }: { recording: Recording; class?: string } = $props();

	let failed = $state(false);
</script>

<div class={['recording-player', cls]}>
	<AudioPlayer
		bind:failed
		src={audioHref(recording.id)}
		label={t('recordings.player_label', {
			from: partyText(recording.from),
			to: partyText(recording.to)
		})}
		length={recording.duration_ms / 1000}
		speed
	/>
	{#if failed}
		<p class="player-note is-error" role="alert">{t('recordings.player_failed')}</p>
	{/if}
	{#if recording.stereo}
		<p class="player-note">
			{t('recordings.player_stereo', { left: partyText(recording.from), right: partyText(recording.to) })}
		</p>
	{/if}
	{#if recording.missing_sides.length}
		<p class="player-note"><MissingSides {recording} /></p>
	{/if}
	{#if recording.pauses.length}
		<ul class="pauses" aria-label={t('recordings.pauses_label')}>
			{#each recording.pauses as p, i (i)}
				<li>
					{t('recordings.pause_span', {
						from: formatClock(p.from_ms / 1000),
						to: formatClock(p.to_ms / 1000)
					})}
				</li>
			{/each}
		</ul>
	{/if}
</div>

<style>
	.recording-player {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		max-width: var(--measure);
	}
	.player-note {
		margin: 0;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.player-note.is-error {
		color: var(--danger);
	}
	.pauses {
		margin: 0;
		padding-inline-start: var(--space-4);
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
</style>
