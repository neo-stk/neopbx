<!--
  The test of the chosen microphone, for its row in the settings: a button
  that opens it and closes it again, so the browser's recording mark goes
  away, and its level as a thin bar on the line under the row. Another
  microphone chosen meanwhile takes over the running test. The meter is a
  role meter with its value, 0 to 100. `auto` starts it at once.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { levelOf } from '#lib/webcaller/audio.ts';
	import IconBtn from './IconBtn.svelte';

	let { deviceId, auto = false }: { deviceId: string; auto?: boolean } = $props();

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

	$effect(() => {
		if (untrack(() => auto)) untrack(() => void start());
	});

	$effect(() => () => {
		gone = true;
		stop?.();
	});
</script>

<IconBtn
	label={t(running ? 'webcaller.settings.stop_test' : 'webcaller.settings.test_mic')}
	glyph={running ? 'pause' : 'mic'}
	onclick={() => (stop ? stop() : void start())}
/>
{#if running}
	<span
		class="meter"
		role="meter"
		aria-label={t('caller.settings.input_level')}
		aria-valuemin="0"
		aria-valuemax="100"
		aria-valuenow={level}><i style:width={`${level}%`}></i></span
	>
{/if}
{#if error}<p class="error" role="alert">{error}</p>{/if}

<style>
	/* On the line under the row it stands in */
	.meter {
		position: absolute;
		inset: auto 0 -2px;
		overflow: hidden;
		height: 3px;
		border-radius: 2px;
	}
	.meter i {
		display: block;
		height: 100%;
		border-radius: inherit;
		background: var(--np-ink);
		transition: width 80ms linear;
	}
	.error {
		position: absolute;
		inset: auto 0 -26px;
		margin: 0;
		color: var(--np-red-ink);
		font-size: var(--np-size-1);
	}
</style>
