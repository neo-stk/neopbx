<!--
  The input level of the chosen microphone as a thin bar, for the audio
  test: Test the microphone opens it, Stop closes it again so the
  browser's recording mark goes away. The meter is a role meter with its
  value, 0 to 100.
-->
<script lang="ts">
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { levelOf } from '#lib/webcaller/audio.ts';
	import Btn from './Btn.svelte';

	let { deviceId }: { deviceId: string } = $props();

	let running = $state(false);
	let level = $state(0);
	let error = $state('');
	let stop: (() => void) | null = null;
	let opening = false;
	let gone = false;

	async function start() {
		if (opening) return;
		opening = true;
		error = '';
		try {
			const stream = await navigator.mediaDevices.getUserMedia({
				audio: deviceId ? { deviceId: { exact: deviceId } } : true
			});
			// The browser's question was answered after the page was left
			if (gone) {
				stream.getTracks().forEach((tr) => tr.stop());
				return;
			}
			const ctx = new AudioContext();
			const analyser = ctx.createAnalyser();
			analyser.fftSize = 1024;
			ctx.createMediaStreamSource(stream).connect(analyser);
			const buf = new Float32Array(analyser.fftSize);
			let frame = 0;
			const tick = () => {
				analyser.getFloatTimeDomainData(buf);
				level = levelOf(buf);
				frame = requestAnimationFrame(tick);
			};
			tick();
			running = true;
			stop = () => {
				cancelAnimationFrame(frame);
				stream.getTracks().forEach((tr) => tr.stop());
				void ctx.close();
				running = false;
				level = 0;
				stop = null;
			};
		} catch {
			error = t('softphone.error.microphone_unavailable');
		} finally {
			opening = false;
		}
	}

	$effect(() => () => {
		gone = true;
		stop?.();
	});
</script>

<div class="np-setting">
	<span>{t('caller.settings.input_level')}</span>
	<span
		class="meter"
		role="meter"
		aria-label={t('caller.settings.input_level')}
		aria-valuemin="0"
		aria-valuemax="100"
		aria-valuenow={level}><i style:width={`${level}%`}></i></span
	>
</div>
<div class="actions">
	{#if running}
		<Btn variant="text" glyph="pause" onclick={() => stop?.()}>{t('webcaller.settings.stop_test')}</Btn>
	{:else}
		<Btn variant="text" glyph="mic" onclick={() => void start()}>{t('webcaller.settings.test_mic')}</Btn>
	{/if}
</div>
{#if error}<p class="error" role="alert">{error}</p>{/if}

<style>
	.np-setting {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: var(--np-space-3);
		min-height: 56px;
		border-bottom: 1px solid var(--np-line);
	}
	.meter {
		display: block;
		overflow: hidden;
		width: 160px;
		height: 6px;
		border-radius: 3px;
		background: var(--np-fill);
		box-shadow: inset 0 0 0 1px var(--np-line);
	}
	.meter i {
		display: block;
		height: 100%;
		background: var(--np-ink);
		transition: width 80ms linear;
	}
	.actions {
		display: flex;
		gap: var(--np-space-2);
		padding-top: var(--np-space-3);
	}
	.error {
		margin: var(--np-space-2) 0 0;
		color: var(--np-red);
	}
</style>
