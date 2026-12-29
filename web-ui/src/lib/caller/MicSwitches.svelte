<!--
  What the browser does with the microphone's sound, one switch each: noise
  suppression and echo cancellation. In Settings, Sound, and in the Audio
  sheet of a call (`glyphs`), where they work at once.
-->
<script lang="ts">
	import LineRow from './LineRow.svelte';
	import { ui } from './ui.svelte.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import type { Snapshot } from '#lib/softphone/types.ts';
	import { caller } from '#lib/webcaller/caller.svelte.ts';

	interface Props {
		snap: Snapshot;
		glyphs?: boolean;
	}

	let { snap, glyphs = false }: Props = $props();

	const set = (done: Promise<void>) => void done.catch((err) => ui.say(ui.errorText(err)));
</script>

<LineRow
	label={t('caller.call.noise')}
	glyph={glyphs ? 'noise' : undefined}
	checked={snap.noise_suppression}
	onclick={() => set(caller.setNoiseSuppression(!snap.noise_suppression))}
/>
<LineRow
	label={t('caller.call.echo')}
	glyph={glyphs ? 'audio' : undefined}
	checked={snap.echo_cancellation}
	onclick={() => set(caller.setEchoCancellation(!snap.echo_cancellation))}
/>
<p>{t('caller.call.echo_hint')}</p>

<style>
	p {
		max-width: 68ch;
		margin: var(--np-space-2) 0;
		color: var(--np-ink-2);
	}
</style>
