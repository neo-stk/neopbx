<!--
  The first run in this browser: test your audio. The speaker and the
  microphone to use, the microphone's level while the person speaks, a
  test sound, and Start. A browser is on one phone system (its address),
  so the phone apps' first step, choosing the phone system, is left out.
  Done once per browser (FIRST_RUN_PREF). Drawn flat on the page.
-->
<script lang="ts">
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { browserMedia } from '#lib/softphone/media.ts';
	import { caller } from '#lib/webcaller/caller.svelte.ts';
	import Btn from './Btn.svelte';
	import DeviceSelect from './DeviceSelect.svelte';
	import IconBtn from './IconBtn.svelte';
	import LevelMeter from './LevelMeter.svelte';
	import { ui } from './ui.svelte.ts';

	const phone = $derived(caller.phone);
	const snap = $derived(phone?.snapshot ?? null);

	let testing: { stop(): void } | null = null;
	function testSound() {
		testing?.stop();
		const tone = browserMedia().tone('test', snap?.speaker_id ?? '');
		testing = tone;
		setTimeout(() => tone.stop(), 1500);
	}
	$effect(() => () => testing?.stop());
</script>

<section class="np-setup" aria-labelledby="np-setup-title">
	<h1 class="title" id="np-setup-title" tabindex="-1">{t('caller.setup.title')}</h1>
	<p class="quiet">{t('caller.setup.text')}</p>
	{#if snap && phone}
		<DeviceSelect
			label={t('webcaller.settings.microphone')}
			devices={snap.microphones}
			value={snap.microphone_id}
			unnamed="webcaller.settings.microphone_n"
			onchange={(id) => void phone.phone.selectMicrophone(id)}
		>
			<LevelMeter deviceId={snap.microphone_id} />
		</DeviceSelect>
		{#if snap.can_choose_speaker}
			<DeviceSelect
				label={t('webcaller.settings.speaker')}
				devices={snap.speakers}
				value={snap.speaker_id}
				unnamed="webcaller.settings.speaker_n"
				onchange={(id) => void phone.phone.selectSpeaker(id)}
			>
				<IconBtn label={t('webcaller.settings.test_speaker')} glyph="play" onclick={testSound} />
			</DeviceSelect>
		{/if}
	{/if}
	<div class="foot">
		<Btn variant="primary" onclick={() => ui.finishFirstRun()}>{t('caller.setup.start')}</Btn>
	</div>
</section>

<style>
	.np-setup {
		display: flex;
		flex-direction: column;
		gap: var(--np-space-2);
		width: min(440px, 100%);
		margin: var(--np-space-6) auto;
		padding: var(--np-space-6) var(--np-space-5);
	}
	.title {
		margin: 0;
		font: 500 var(--np-size-4) / var(--np-line-4) var(--np-font-display);
		letter-spacing: -0.015em;
		outline: none;
	}
	.quiet {
		margin: 0 0 var(--np-space-3);
		color: var(--np-ink-2);
	}
	.actions {
		display: flex;
		gap: var(--np-space-2);
		padding-top: var(--np-space-3);
	}
	.foot {
		display: flex;
		gap: var(--np-space-2);
		margin-top: var(--np-space-5);
	}
	.foot {
		justify-content: flex-end;
	}
</style>
