<!--
  Settings, Sound: the microphone with its level, the speaker for calls,
  where it rings, with which tone and how loud, each with a button that tries
  it, and the noise suppression.
-->
<script lang="ts">
	import DeviceSelect from '#lib/caller/DeviceSelect.svelte';
	import IconBtn from '#lib/caller/IconBtn.svelte';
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

	let testing = $state.raw<{ kind: 'test' | 'ring'; stop(): void } | null>(null);
	let over: ReturnType<typeof setTimeout> | undefined;
	function stopTone() {
		clearTimeout(over);
		testing?.stop();
		testing = null;
	}
	function playTone(kind: 'test' | 'ring', deviceId: string) {
		stopTone();
		const tone = browserMedia().tone(kind, deviceId, snap?.ring_volume);
		testing = { kind, stop: () => tone.stop() };
		over = setTimeout(stopTone, kind === 'ring' ? 3000 : 2000);
	}
	$effect(() => stopTone);
</script>

{#if snap && phone}
	<DeviceSelect
		label={t('webcaller.settings.microphone')}
		devices={snap.microphones}
		value={snap.microphone_opening ?? snap.microphone_id}
		unnamed="webcaller.settings.microphone_n"
		onchange={(id) => void phone.phone.selectMicrophone(id).catch((err) => ui.say(ui.errorText(err)))}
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
			{@render trying('test', t('webcaller.settings.test_speaker'), snap.speaker_id)}
		</DeviceSelect>
		<DeviceSelect
			label={t('webcaller.settings.ringer')}
			devices={snap.speakers}
			value={snap.ringer_id}
			unnamed="webcaller.settings.speaker_n"
			onchange={(id) => phone.phone.selectRinger(id)}
		/>
	{/if}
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
		if (testing?.kind === 'ring') playTone('ring', snap?.ringer_id ?? '');
	}}
>
	{@render trying('ring', t('webcaller.settings.play_tone'), snap?.ringer_id ?? '')}
</DeviceSelect>
{#if snap && phone}
	<div class="np-setting">
		<label for="np-ring-volume">{t('webcaller.settings.ring_volume')}</label>
		<input
			id="np-ring-volume"
			type="range"
			min="0"
			max="100"
			step="5"
			value={Math.round(snap.ring_volume * 100)}
			style:--at={`${snap.ring_volume * 100}%`}
			oninput={(e) => phone.phone.setRingVolume(e.currentTarget.valueAsNumber / 100)}
			onchange={() => playTone('ring', snap.ringer_id)}
		/>
	</div>
	<LineRow
		label={t('caller.call.noise')}
		checked={snap.noise_suppression}
		onclick={() =>
			void caller.setNoiseSuppression(!snap.noise_suppression).catch((err) => ui.say(ui.errorText(err)))}
	/>
{/if}

{#snippet trying(kind: 'test' | 'ring', label: string, deviceId: string)}
	<IconBtn
		label={testing?.kind === kind ? t('webcaller.settings.stop_test') : label}
		glyph={testing?.kind === kind ? 'pause' : 'play'}
		onclick={() => (testing?.kind === kind ? stopTone() : playTone(kind, deviceId))}
	/>
{/snippet}

<style>
	.np-setting {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: var(--np-space-4);
		min-height: 60px;
		border-bottom: 1px solid var(--np-line);
		font-size: 15px;
	}
	input {
		width: 200px;
		max-width: 45%;
		height: var(--np-touch);
		margin: 0;
		background: none;
		appearance: none;
		cursor: pointer;
	}
	input::-webkit-slider-runnable-track {
		height: 4px;
		border-radius: 2px;
		background: linear-gradient(to right, var(--np-ink) var(--at), var(--np-face-hover) var(--at));
	}
	:global([dir='rtl']) input::-webkit-slider-runnable-track {
		background: linear-gradient(to left, var(--np-ink) var(--at), var(--np-face-hover) var(--at));
	}
	input::-moz-range-track {
		height: 4px;
		border-radius: 2px;
		background: var(--np-face-hover);
	}
	input::-moz-range-progress {
		height: 4px;
		border-radius: 2px;
		background: var(--np-ink);
	}
	input::-webkit-slider-thumb {
		width: 18px;
		height: 18px;
		margin-top: -7px;
		border-radius: 50%;
		background: var(--np-ink);
		appearance: none;
	}
	input::-moz-range-thumb {
		width: 18px;
		height: 18px;
		border: 0;
		border-radius: 50%;
		background: var(--np-ink);
	}
	input:focus-visible {
		border-radius: 10px;
		outline: 2px solid var(--np-focus);
	}
</style>
