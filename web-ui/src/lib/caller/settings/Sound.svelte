<!--
  Settings, Sound: the speaker, the microphone with its level, the noise
  suppression, the ring tone and where it rings, and a test of each.
-->
<script lang="ts">
	import Btn from '#lib/caller/Btn.svelte';
	import DeviceSelect from '#lib/caller/DeviceSelect.svelte';
	import LevelMeter from '#lib/caller/LevelMeter.svelte';
	import LineRow from '#lib/caller/LineRow.svelte';
	import { ui } from '#lib/caller/ui.svelte.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { browserMedia, RING_TONE_IDS } from '#lib/softphone/media.ts';
	import { readPref } from '#lib/util/storage.ts';
	import { caller, CALLER_PREF } from '#lib/webcaller/caller.svelte.ts';

	const phone = $derived(caller.phone);
	const snap = $derived(phone?.snapshot ?? null);

	const RING_KEY: Record<string, string> = {
		chord: 'webcaller.settings.tone_chord',
		classic: 'webcaller.settings.tone_classic',
		bright: 'webcaller.settings.tone_bright',
		soft: 'webcaller.settings.tone_soft'
	};
	let ringTone = $state(readPref(CALLER_PREF.ringTone) ?? 'chord');

	let testing: { stop(): void } | null = null;
	function playTone(kind: 'test' | 'ring', deviceId: string) {
		testing?.stop();
		const tone = browserMedia().tone(kind, deviceId);
		testing = tone;
		setTimeout(
			() => {
				tone.stop();
				if (testing === tone) testing = null;
			},
			kind === 'ring' ? 3000 : 2000
		);
	}
	$effect(() => () => testing?.stop());
</script>

{#if snap && phone}
	{#if snap.can_choose_speaker}
		<DeviceSelect
			label={t('webcaller.settings.speaker')}
			devices={snap.speakers}
			value={snap.speaker_id}
			unnamed="webcaller.settings.speaker_n"
			onchange={(id) => void phone.phone.selectSpeaker(id)}
		/>
	{/if}
	<DeviceSelect
		label={t('webcaller.settings.microphone')}
		devices={snap.microphones}
		value={snap.microphone_id}
		unnamed="webcaller.settings.microphone_n"
		onchange={(id) => void phone.phone.selectMicrophone(id).catch((err) => ui.say(ui.errorText(err)))}
	/>
	<LineRow
		label={t('caller.call.noise')}
		checked={snap.noise_suppression}
		onclick={() =>
			void caller.setNoiseSuppression(!snap.noise_suppression).catch((err) => ui.say(ui.errorText(err)))}
	/>
{/if}
<DeviceSelect
	label={t('webcaller.settings.ring_tone')}
	value={ringTone}
	options={RING_TONE_IDS.map((id) => ({
		value: id,
		label: t(RING_KEY[id] ?? 'webcaller.settings.tone_chord')
	}))}
	onchange={(id) => {
		ringTone = id;
		caller.chooseRingTone(id);
	}}
/>
{#if snap?.can_choose_speaker && phone}
	<DeviceSelect
		label={t('webcaller.settings.ringer')}
		devices={snap.speakers}
		value={snap.ringer_id}
		unnamed="webcaller.settings.speaker_n"
		onchange={(id) => phone.phone.selectRinger(id)}
	/>
{/if}
{#if snap && !snap.can_choose_speaker}<p class="quiet">{t('webcaller.settings.no_speaker_choice')}</p>{/if}
{#if snap}
	<LevelMeter deviceId={snap.microphone_id}>
		<Btn variant="plain" glyph="audio" onclick={() => playTone('test', snap.speaker_id)}
			>{t('webcaller.settings.test_speaker')}</Btn
		>
		<Btn variant="plain" glyph="bell" onclick={() => playTone('ring', snap.ringer_id)}
			>{t('webcaller.settings.play_tone')}</Btn
		>
	</LevelMeter>
{/if}

<style>
	.quiet {
		max-width: 68ch;
		margin: var(--np-space-3) 0 0;
		color: var(--np-ink-2);
	}
</style>
