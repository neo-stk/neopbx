<!--
  The microphones and speakers of a call, to change them while it goes on:
  in the call's sheet, in the small call window and in a meeting. The
  system's default comes first. A device that is plugged in or out while the
  list is open comes and goes in it.
-->
<script lang="ts">
	import { formatNumber } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import type { AudioDevice } from '#lib/softphone/types.ts';
	import Option from './Option.svelte';
	import Rows from './Rows.svelte';

	interface Props {
		microphones: readonly AudioDevice[];
		/** Null where the browser plays on the system's speaker only */
		speakers: readonly AudioDevice[] | null;
		microphone: string;
		/** One picked that is still opening: the call has `microphone` until then */
		opening?: string | null;
		speaker: string;
		onmicrophone: (id: string) => void;
		onspeaker: (id: string) => void;
	}

	let {
		microphones,
		speakers,
		microphone,
		opening = null,
		speaker,
		onmicrophone,
		onspeaker
	}: Props = $props();

	/** The arrow keys go through the list, Space or Enter chooses */
	function onkeydown(e: KeyboardEvent & { currentTarget: HTMLElement }) {
		const step = { ArrowDown: 1, ArrowUp: -1 }[e.key];
		if (!step) return;
		const rows = [...e.currentTarget.querySelectorAll<HTMLElement>('[role="radio"]')];
		const at = rows.indexOf(e.target as HTMLElement);
		if (at < 0) return;
		e.preventDefault();
		rows[(at + step + rows.length) % rows.length]?.focus();
	}
</script>

{#snippet list(
	label: string,
	unnamed: string,
	devices: readonly AudioDevice[],
	chosen: string,
	pick: (id: string) => void,
	opens: string | null = null
)}
	<Rows {label} role="radiogroup">
		<Option
			title={t('webcaller.settings.default_device')}
			checked={!devices.some((d) => d.id === chosen)}
			opening={opens === ''}
			onpick={() => pick('')}
		/>
		{#each devices as d, i (d.id)}
			<Option
				title={d.label || t(unnamed, { n: formatNumber(i + 1) })}
				checked={d.id === chosen}
				opening={opens === d.id}
				onpick={() => pick(d.id)}
			/>
		{/each}
	</Rows>
{/snippet}

<div class="np-audio-devices" role="presentation" {onkeydown}>
	{@render list(
		t('webcaller.settings.microphone'),
		'webcaller.settings.microphone_n',
		microphones,
		microphone,
		onmicrophone,
		opening
	)}
	{#if speakers}
		{@render list(
			t('webcaller.settings.speaker'),
			'webcaller.settings.speaker_n',
			speakers,
			speaker,
			onspeaker
		)}
	{/if}
</div>

<style>
	/* A short list: rows as high as a finger, both groups in sight */
	.np-audio-devices {
		--np-row: var(--np-touch);
		display: grid;
	}
	.np-audio-devices :global(.np-group-label) {
		padding: var(--np-space-3) var(--np-space-1) var(--np-space-1);
	}
	.np-audio-devices :global(.np-group-label:first-child) {
		padding-top: 0;
	}
</style>
