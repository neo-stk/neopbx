<!--
  Audio and video of a meeting: the devices, the picture's quality and what
  the browser does to the microphone's sound. Each change counts at once,
  before joining and in the meeting, and stays for the next one.
-->
<script lang="ts">
	import { onMount } from 'svelte';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Switch from '#lib/ui/Switch.svelte';
	import { canBlur } from './blur.ts';
	import { QUALITIES, type MediaPrefs } from './media.ts';

	interface Props {
		media: MediaPrefs;
		onchange: (prefs: MediaPrefs) => void;
		onclose: () => void;
	}

	let { media, onchange, onclose }: Props = $props();

	let devices = $state.raw<MediaDeviceInfo[]>([]);

	const QUALITY_KEY = {
		save: 'meet.quality_save',
		standard: 'meet.quality_standard',
		full_hd: 'meet.quality_full_hd'
	} as const;
	/** Safari and Firefox on a phone send the sound where the phone says */
	const canChooseSpeaker =
		typeof HTMLMediaElement !== 'undefined' && 'setSinkId' in HTMLMediaElement.prototype;

	onMount(() => {
		const md = navigator.mediaDevices;
		const read = async () => (devices = await md.enumerateDevices().catch(() => []));
		void read();
		md.addEventListener('devicechange', read);
		return () => md.removeEventListener('devicechange', read);
	});

	function options(kind: MediaDeviceKind, nth: (n: string) => string) {
		return [
			{ value: '', label: t('meet.device_default') },
			...devices
				.filter((d) => d.kind === kind && d.deviceId && d.deviceId !== 'default')
				.map((d, i) => ({ value: d.deviceId, label: d.label || nth(formatNumber(i + 1)) }))
		];
	}
	const mics = $derived(options('audioinput', (n) => t('meet.microphone_n', { n })));
	const cameras = $derived(options('videoinput', (n) => t('meet.camera_n', { n })));
	const speakers = $derived(options('audiooutput', (n) => t('webcaller.settings.speaker_n', { n })));

	const set = (change: Partial<MediaPrefs>) => onchange({ ...media, ...change });
</script>

{#snippet device(label: string, key: 'mic' | 'camera' | 'speaker', list: { value: string; label: string }[])}
	{#if list.length > 1}
		<Field {label}>
			{#snippet children(f)}<Select
					{...f}
					class={`media-${key}`}
					options={list}
					value={list.some((o) => o.value === media[key]) ? media[key] : ''}
					onchange={(e: Event) => set({ [key]: (e.currentTarget as HTMLSelectElement).value })}
				/>{/snippet}
		</Field>
	{/if}
{/snippet}

<Dialog title={t('meet.media_title')} {onclose}>
	<div class="media">
		{@render device(t('meet.microphone'), 'mic', mics)}
		{#if canChooseSpeaker}{@render device(t('webcaller.settings.speaker'), 'speaker', speakers)}{/if}
		{@render device(t('meet.camera'), 'camera', cameras)}
		<Field label={t('meet.quality')} hint={media.quality === 'save' ? t('meet.quality_save_hint') : ''}>
			{#snippet children(f)}<Select
					{...f}
					class="media-quality"
					options={QUALITIES.map((q) => ({ value: q, label: t(QUALITY_KEY[q]) }))}
					value={media.quality}
					onchange={(e: Event) =>
						set({ quality: (e.currentTarget as HTMLSelectElement).value as MediaPrefs['quality'] })}
				/>{/snippet}
		</Field>
		{#if canBlur()}
			<Switch
				class="media-blur"
				label={t('meet.blur')}
				checked={media.blur}
				onchange={(e: Event) => set({ blur: (e.currentTarget as HTMLInputElement).checked })}
			/>
		{/if}
		<Switch
			class="media-echo"
			label={t('meet.echo')}
			checked={media.echoCancellation}
			onchange={(e: Event) => set({ echoCancellation: (e.currentTarget as HTMLInputElement).checked })}
		/>
		<Switch
			class="media-noise"
			label={t('meet.noise')}
			checked={media.noiseSuppression}
			onchange={(e: Event) => set({ noiseSuppression: (e.currentTarget as HTMLInputElement).checked })}
		/>
		<Switch
			class="media-gain"
			label={t('meet.gain')}
			checked={media.autoGainControl}
			onchange={(e: Event) => set({ autoGainControl: (e.currentTarget as HTMLInputElement).checked })}
		/>
	</div>
	{#snippet footer()}<Button onclick={onclose}>{t('common.close')}</Button>{/snippet}
</Dialog>

<style>
	.media {
		display: grid;
		gap: var(--space-3);
	}
</style>
