<!--
  What is heard at one place: one of the given choices ("Standard",
  "Nothing"; one with a sound can be listened to) or an announcement of the admins' own (Incoming calls >
  Announcements), with a button to listen to it. Without the right to read
  the announcements only the choices and the current value are there. With
  department, the announcements a record of that department may play.
-->
<script lang="ts">
	import { untrack } from 'svelte';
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
		department?: string | undefined;
		disabled?: boolean;
		onchange?: (value: string) => void;
	}

	let { value = $bindable(), choices, department, disabled = false, onchange, ...field }: Props = $props();

	/** The announcements to pick from */
	let list = $state.raw<Announcement[]>([]);
	/** All of them, for the name of one that is set but may not be picked */
	let all = $state.raw<Announcement[]>([]);
	let audio = $state<HTMLAudioElement | null>(null);
	let playing = $state(false);

	$effect(() => {
		if (!can('prompt.view')) return;
		const ctrl = new AbortController();
		const from = department;
		allAnnouncements(ctrl.signal, from).then(
			async (found) => {
				list = found;
				const set = untrack(() => value);
				if (from && set.startsWith('announcement.') && !found.some((a) => a.key === set))
					all = await allAnnouncements(ctrl.signal).catch(() => []);
			},
			() => undefined
		);
		return () => ctrl.abort();
	});

	const options = $derived.by(() => {
		const out = [
			...choices.map(({ value, label }) => ({ value, label })),
			...list.map((a) => ({ value: a.key, label: a.name }))
		];
		// One that cannot be picked stays shown, by its key when the person cannot see it
		if (!out.some((o) => o.value === value))
			out.push({ value, label: all.find((a) => a.key === value)?.name ?? value });
		return out;
	});
	const chosen = $derived([...list, ...all].find((a) => a.key === value));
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
