<!--
  Before joining: the meeting's name and organiser, a preview of the camera
  with a level meter of the microphone, the devices to use, the rest of the
  audio and video settings, a test of the connection, whether to come
  in with the microphone and the camera on, the name to show and the
  passcode when the meeting has one, and that the meeting is recorded, when
  it is. The browser asks for the devices only
  when the preview starts; a refusal is one sentence and joining still
  works without them.
-->
<script lang="ts">
	import { onDestroy, untrack } from 'svelte';
	import type { Public } from '#lib/api/meetings.ts';
	import { formatDateTime, formatNumber, formatPercent } from '#lib/i18n/format.ts';
	import { levelOf } from '#lib/webcaller/audio.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Checkbox from '#lib/ui/Checkbox.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Meter from '#lib/ui/Meter.svelte';
	import Select from '#lib/ui/Select.svelte';
	import MediaSettings from './MediaSettings.svelte';
	import SelfTest from './SelfTest.svelte';
	import { constraints, readMedia, writeMedia, type MediaPrefs } from './media.ts';
	import type { MediaChoice } from './session.svelte.ts';

	interface Props {
		link: string;
		info: Public;
		busy: boolean;
		error: string | null;
		onjoin: (name: string, passcode: string, media: MediaChoice) => void;
	}

	let { link, info, busy, error, onjoin }: Props = $props();

	let name = $state('');
	let passcode = $state('');
	let mic = $state(true);
	let camera = $state(true);
	let media = $state.raw<MediaPrefs>(readMedia());
	let settings = $state(false);
	let mics = $state.raw<MediaDeviceInfo[]>([]);
	let cameras = $state.raw<MediaDeviceInfo[]>([]);
	let deviceError = $state<string | null>(null);
	let level = $state(0);
	let nameError = $state<string | undefined>(undefined);
	let preview = $state<HTMLVideoElement | null>(null);
	let stream = $state.raw<MediaStream | null>(null);
	let audioCtx: AudioContext | null = null;
	let frame = 0;
	/** Counts the starts and stops: a stream the browser gives after the next one is not wanted */
	let turn = 0;

	$effect(() => {
		if (!name && info.viewer_name) name = info.viewer_name;
	});

	function stop() {
		turn++;
		cancelAnimationFrame(frame);
		stream?.getTracks().forEach((tr) => tr.stop());
		stream = null;
		void audioCtx?.close().catch(() => undefined);
		audioCtx = null;
	}

	async function start() {
		stop();
		const mine = turn;
		deviceError = null;
		if (!mic && !camera) return;
		let got: MediaStream;
		try {
			got = await navigator.mediaDevices.getUserMedia(constraints(media, mic, camera));
		} catch {
			if (mine === turn) deviceError = t('meet.devices_refused');
			return;
		}
		if (mine !== turn) {
			got.getTracks().forEach((tr) => tr.stop());
			return;
		}
		stream = got;
		const all = await navigator.mediaDevices.enumerateDevices();
		if (mine !== turn) return;
		mics = all.filter((d) => d.kind === 'audioinput');
		cameras = all.filter((d) => d.kind === 'videoinput');
		if (preview) preview.srcObject = got;
		const track = got.getAudioTracks()[0];
		if (track) {
			audioCtx = new AudioContext();
			const analyser = audioCtx.createAnalyser();
			audioCtx.createMediaStreamSource(new MediaStream([track])).connect(analyser);
			const data = new Float32Array(analyser.fftSize);
			const tick = () => {
				analyser.getFloatTimeDomainData(data);
				level = levelOf(data);
				frame = requestAnimationFrame(tick);
			};
			tick();
		}
	}

	$effect(() => {
		void mic;
		void camera;
		void media;
		untrack(() => void start());
	});

	onDestroy(stop);

	function change(prefs: MediaPrefs) {
		media = prefs;
		writeMedia(prefs);
	}

	function submit(e: SubmitEvent) {
		e.preventDefault();
		nameError = name.trim() ? undefined : t('api_errors.meeting_name_missing');
		if (nameError) return;
		stop();
		onjoin(name.trim(), passcode.trim(), { mic, camera });
	}

	/** A device kept from last time that is not there now shows as the browser's choice */
	const shown = (id: string, list: { value: string }[]) => (list.some((o) => o.value === id) ? id : '');
	const micOptions = $derived([
		{ value: '', label: t('meet.device_default') },
		...mics.map((d, i) => ({
			value: d.deviceId,
			label: d.label || t('meet.microphone_n', { n: formatNumber(i + 1) })
		}))
	]);
	const cameraOptions = $derived([
		{ value: '', label: t('meet.device_default') },
		...cameras.map((d, i) => ({
			value: d.deviceId,
			label: d.label || t('meet.camera_n', { n: formatNumber(i + 1) })
		}))
	]);
</script>

<div class="prejoin">
	<div class="preview-col">
		<div class="preview">
			{#if camera && !deviceError}
				<video bind:this={preview} autoplay playsinline muted aria-label={t('meet.preview')}></video>
			{:else}
				<p class="preview-off">{t('meet.camera_off_preview')}</p>
			{/if}
		</div>
		{#if mic && !deviceError}
			<div class="level">
				<span>{t('meet.mic_level')}</span><Meter
					value={level}
					text={formatPercent(level)}
					high={101}
					full={101}
				/>
			</div>
		{/if}
		{#if deviceError}<p class="device-error" role="alert">{deviceError}</p>{/if}
	</div>
	<form class="join-form" onsubmit={submit} novalidate>
		<h1>{info.title}</h1>
		<p class="lead">
			{#if info.kind === 'scheduled' && info.starts_at}
				{t('meet.scheduled_by', { organiser: info.organiser, when: formatDateTime(info.starts_at) })}
			{:else}
				{t('meet.organised_by', { organiser: info.organiser })}
			{/if}
		</p>
		<Field label={t('meet.your_name')} error={nameError} required>
			{#snippet children(f)}<Input {...f} class="join-name" autocomplete="name" bind:value={name} />{/snippet}
		</Field>
		{#if info.needs_passcode}
			<Field label={t('meet.passcode')} width="short">
				{#snippet children(f)}<Input
						{...f}
						class="join-passcode"
						inputmode="numeric"
						autocomplete="off"
						bind:value={passcode}
					/>{/snippet}
			</Field>
		{/if}
		<Checkbox class="join-mic" label={t('meet.join_with_mic')} bind:checked={mic} />
		<Checkbox class="join-camera" label={t('meet.join_with_camera')} bind:checked={camera} />
		{#if mics.length > 1 && mic}
			<Field label={t('meet.microphone')} width="medium">
				{#snippet children(f)}<Select
						{...f}
						options={micOptions}
						bind:value={() => shown(media.mic, micOptions), (v) => change({ ...media, mic: v })}
					/>{/snippet}
			</Field>
		{/if}
		{#if cameras.length > 1 && camera}
			<Field label={t('meet.camera')} width="medium">
				{#snippet children(f)}<Select
						{...f}
						options={cameraOptions}
						bind:value={() => shown(media.camera, cameraOptions), (v) => change({ ...media, camera: v })}
					/>{/snippet}
			</Field>
		{/if}
		<div class="tools">
			<Button class="media-settings" size="sm" icon="tune" onclick={() => (settings = true)}
				>{t('meet.media')}</Button
			>
			<SelfTest {link} {media} tracks={() => stream?.getTracks() ?? []} disabled={!stream} />
		</div>
		<div role="status">
			{#if info.recording}<p class="recorded">{t('meet.recording_notice')}</p>{/if}
		</div>
		{#if info.lobby && info.role === 'participant'}
			<p class="hint">{t('meet.lobby_hint')}</p>
		{/if}
		<div class="actions">
			<Button class="join-button" variant="primary" type="submit" icon="videocam" {busy}
				>{t('meet.join')}</Button
			>
		</div>
		<FormStatus message={error ?? ''} tone={error ? 'error' : 'neutral'} />
	</form>
</div>
{#if settings}<MediaSettings {media} onchange={change} onclose={() => (settings = false)} />{/if}

<style>
	.prejoin {
		display: grid;
		gap: var(--space-5);
		grid-template-columns: minmax(0, 1fr);
		max-width: 64rem;
		margin: 0 auto;
	}
	@media (min-width: 900px) {
		.prejoin {
			grid-template-columns: minmax(0, 3fr) minmax(0, 2fr);
			align-items: start;
		}
	}
	.preview-col {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
	}
	.preview {
		aspect-ratio: 16 / 9;
		border-radius: var(--radius);
		background: var(--bg-subtle);
		overflow: hidden;
		display: grid;
		place-items: center;
	}
	.preview video {
		width: 100%;
		height: 100%;
		object-fit: cover;
		transform: scaleX(-1);
	}
	.preview-off,
	.hint,
	.lead {
		color: var(--text-muted);
	}
	.level {
		display: grid;
		grid-template-columns: auto minmax(0, 1fr);
		gap: var(--space-2);
		align-items: center;
		color: var(--text-muted);
	}
	.device-error {
		color: var(--danger);
	}
	.join-form {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
	}
	.join-form h1 {
		margin: 0;
	}
	.tools {
		display: flex;
		flex-wrap: wrap;
		align-items: flex-start;
		gap: var(--space-2);
	}
	.actions {
		display: flex;
		gap: var(--space-2);
	}
</style>
