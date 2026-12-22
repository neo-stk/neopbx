<!--
  Reads a desk phone's MAC address from the barcode on its label with the
  camera (#433). It closes itself with the address; the camera stops with
  the dialog.
-->
<script lang="ts">
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { microphoneState } from '#lib/softphone/media.ts';
	import Button from '#lib/ui/Button.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import { barcodeReader } from './barcode.ts';

	interface Props {
		formats: string[];
		onfound: (mac: string) => void;
		onclose: () => void;
	}

	let { formats, onfound, onclose }: Props = $props();

	const LOOK_EVERY_MS = 200;
	let video = $state<HTMLVideoElement | null>(null);
	let problem = $state('');
	let several = $state(false);

	$effect(() => {
		const el = video;
		if (!el) return;
		let stopped = false;
		let stream: MediaStream | null = null;
		let timer: ReturnType<typeof setTimeout> | undefined;
		const stop = () => {
			stopped = true;
			clearTimeout(timer);
			for (const track of stream?.getTracks() ?? []) track.stop();
		};
		void (async () => {
			try {
				stream = await navigator.mediaDevices.getUserMedia({
					audio: false,
					video: { facingMode: 'environment', width: { ideal: 1920 }, height: { ideal: 1080 } }
				});
				if (stopped) {
					stop();
					return;
				}
				el.srcObject = stream;
				await el.play();
				const read = barcodeReader(formats);
				const look = async () => {
					// A frame the detector cannot take (none decoded yet) is no reason to end
					const seen = await read(el).catch(() => null);
					if (stopped) return;
					several = seen === 'several';
					if (seen && !several) {
						stop();
						onfound(seen);
						return;
					}
					timer = setTimeout(() => void look(), LOOK_EVERY_MS);
				};
				await look();
			} catch (err) {
				if (stopped) return;
				stop();
				problem = t(
					microphoneState(err) === 'denied'
						? 'softphone.error.camera_denied'
						: 'softphone.error.camera_unavailable'
				);
			}
		})();
		return stop;
	});
</script>

<Dialog title={t('phones.scan_camera')} {onclose}>
	{#if problem}
		<p role="alert">{problem}</p>
	{:else}
		<video bind:this={video} muted playsinline aria-label={t('phones.scan_view')}></video>
		<p role="status">{several ? t('phones.scan_several') : t('phones.scan_hint')}</p>
	{/if}
	{#snippet footer()}<Button onclick={onclose}>{t('common.cancel')}</Button>{/snippet}
</Dialog>

<style>
	video {
		display: block;
		inline-size: 100%;
		aspect-ratio: 4 / 3;
		object-fit: cover;
	}
	p {
		margin-block: var(--space-3) 0;
	}
</style>
