<!--
  What is heard at one place: one of the given choices ("Standard",
  "Nothing"; one with a sound can be listened to) or an announcement of the admins' own (Incoming calls >
  Announcements), with a button to listen to it. Without the right to read
  the announcements only the choices and the current value are there.
-->
<script lang="ts">
	import { onMount } from 'svelte';
	import { allAnnouncements, byLanguage, recordingPath, type Announcement } from '#lib/api/announcements.ts';
	import { link } from '#lib/nav.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { can } from '#lib/state/session.svelte.ts';
	import type { FieldControl } from '#lib/ui/Field.svelte';
	import IconButton from '#lib/ui/IconButton.svelte';
	import Select from '#lib/ui/Select.svelte';

	interface Props extends Partial<FieldControl> {
		value: string;
		/** The choices before the announcements */
		choices: readonly { value: string; label: string; sound?: string }[];
		disabled?: boolean;
		onchange?: (value: string) => void;
	}

	let { value = $bindable(), choices, disabled = false, onchange, ...field }: Props = $props();

	let list = $state.raw<Announcement[]>([]);
	let audio = $state<HTMLAudioElement | null>(null);
	let playing = $state(false);

	onMount(() => {
		if (!can('prompt.view')) return;
		const ctrl = new AbortController();
		allAnnouncements(ctrl.signal).then(
			(all) => (list = all),
			() => undefined
		);
		return () => ctrl.abort();
	});

	const options = $derived.by(() => {
		const out = [
			...choices.map(({ value, label }) => ({ value, label })),
			...list.map((a) => ({ value: a.key, label: a.name }))
		];
		// One the person cannot see stays shown as it is
		if (!out.some((o) => o.value === value)) out.push({ value, label: value });
		return out;
	});
	const chosen = $derived(list.find((a) => a.key === value));
	const recording = $derived(chosen && byLanguage(chosen.recordings)[0]);
	const choice = $derived(choices.find((c) => c.value === value));
	/** What can be listened to */
	const heard = $derived(
		choice
			? choice.sound && { name: choice.label, src: choice.sound }
			: chosen && recording && { name: chosen.name, src: recordingPath(chosen.id, recording.language) }
	);

	function listen() {
		if (!audio) return;
		if (playing) audio.pause();
		else {
			audio.currentTime = 0;
			void audio.play().catch(() => (playing = false));
		}
	}
</script>

<div class="picker">
	<Select
		{...field}
		{options}
		{value}
		{disabled}
		onchange={(e) => {
			value = e.currentTarget.value;
			onchange?.(value);
		}}
	/>
	{#if heard}
		<IconButton
			icon={playing ? 'stop' : 'play_arrow'}
			label={playing ? t('media.record_stop') : t('music.listen_to', { name: heard.name })}
			onclick={listen}
		/>
		<audio
			bind:this={audio}
			preload="none"
			src={link(heard.src)}
			onplay={() => (playing = true)}
			onpause={() => (playing = false)}
			onended={() => (playing = false)}
		></audio>
	{/if}
</div>

<style>
	.picker {
		display: flex;
		align-items: center;
		gap: var(--space-2);
	}
</style>
