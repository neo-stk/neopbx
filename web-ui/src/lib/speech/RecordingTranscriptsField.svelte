<!--
  Recording transcripts of a queue or an extension (#602): as on the
  server, on or off. On needs server.config, as the server's own switch
  does; whoever lacks it keeps an on that is there and can turn it off.
-->
<script lang="ts">
	import type { RecordingTranscripts } from '#lib/api/speech.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { canWrite } from '#lib/state/session.svelte.ts';
	import Field from '#lib/ui/Field.svelte';
	import Select from '#lib/ui/Select.svelte';

	interface Props {
		value: RecordingTranscripts;
		/** The saved value; null for a new queue or extension */
		saved: RecordingTranscripts | null;
	}

	let { value = $bindable(), saved }: Props = $props();

	const options = $derived([
		{ value: 'server', label: t('speech.transcripts_server') },
		...(canWrite('server.config') || saved === 'on' ? [{ value: 'on', label: t('common.on') }] : []),
		{ value: 'off', label: t('common.off') }
	]);
</script>

<Field
	label={t('speech.recording_transcripts')}
	hint={value === 'off' && saved && saved !== 'off' ? t('speech.transcripts_off_hint') : undefined}
	width="medium"
>
	{#snippet children(f)}<Select {...f} {options} bind:value />{/snippet}
</Field>
