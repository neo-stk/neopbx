<!--
  Recording transcripts of a queue or an extension (#602), or with
  `voicemail` the transcripts of an extension's voicemail messages (#2843):
  as on the server, on or off.
-->
<script lang="ts">
	import type { RecordingTranscripts } from '#lib/api/speech.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Field from '#lib/ui/Field.svelte';
	import Select from '#lib/ui/Select.svelte';
	import { transcriptOptions } from './transcripts.svelte.ts';

	interface Props {
		value: RecordingTranscripts;
		/** The saved value; null for a new queue or extension */
		saved: RecordingTranscripts | null;
		voicemail?: boolean;
	}

	let { value = $bindable(), saved, voicemail = false }: Props = $props();

	const options = $derived(transcriptOptions(saved));
	const offHint = $derived(voicemail ? t('speech.voicemail_off_hint') : t('speech.transcripts_off_hint'));
</script>

<Field
	label={voicemail ? t('speech.voicemail_transcripts') : t('speech.recording_transcripts')}
	hint={value === 'off' && saved && saved !== 'off' ? offHint : undefined}
	width="medium"
>
	{#snippet children(f)}<Select {...f} {options} bind:value />{/snippet}
</Field>
