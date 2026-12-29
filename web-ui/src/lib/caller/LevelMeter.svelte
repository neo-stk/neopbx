<!--
  The input level of the chosen microphone as a thin bar, for the audio
  test: Test the microphone opens it, Stop closes it again so the
  browser's recording mark goes away. Another microphone chosen meanwhile
  takes over the running test. The meter is a role meter with its
  value, 0 to 100.
-->
<script lang="ts">
	import { untrack, type Snippet } from 'svelte';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { levelOf } from '#lib/webcaller/audio.ts';
	import Btn from './Btn.svelte';

	let { deviceId, children }: { deviceId: string; children?: Snippet } = $props();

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
		const device = deviceId;
		try {
			const stream = await navigator.mediaDevices.getUserMedia({
				audio: device ? { deviceId: { exact: device } } : true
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
		// Another one was chosen while this one opened
		if (!gone && device !== deviceId) {
			stop?.();
			await start();
		}
	}

	// By value: the softphone's snapshot is replaced often with the same microphone in it
	const chosen = $derived(deviceId);
	$effect(() => {
		void chosen;
		untrack(() => {
			if (!stop) return;
			stop();
			void start();
		});
	});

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
		<Btn variant="plain" glyph="pause" onclick={() => stop?.()}>{t('webcaller.settings.stop_test')}</Btn>
	{:else}
		<Btn variant="plain" glyph="mic" onclick={() => void start()}>{t('webcaller.settings.test_mic')}</Btn>
	{/if}
	{@render children?.()}
</div>
{#if error}<p class="error" role="alert">{error}</p>{/if}

<style>
	.np-setting {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: var(--np-space-3);
		min-height: 60px;
		border-bottom: 1px solid var(--np-line);
		font-size: 15px;
	}
	.meter {
		display: block;
		overflow: hidden;
		width: 220px;
		max-width: 45%;
		height: 6px;
		border-radius: 3px;
		background: var(--np-face-hover);
	}
	.meter i {
		display: block;
		height: 100%;
		background: var(--np-ink);
		transition: width 80ms linear;
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: 10px;
		padding-top: 26px;
	}
	.error {
		margin: var(--np-space-2) 0 0;
		color: var(--np-red-ink);
	}
</style>
