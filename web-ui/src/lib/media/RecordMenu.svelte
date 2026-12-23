<!--
  Record: with this computer's microphone or by phone (#234). `onsave`
  takes the WAV file of either; the dialog closes when it is through and
  shows the message of an error it throws. `text` is what to say.
-->
<script lang="ts">
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { canWrite } from '#lib/state/session.svelte.ts';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import PhoneRecordDialog from './PhoneRecordDialog.svelte';
	import RecordDialog from './RecordDialog.svelte';

	interface Props {
		onsave: (file: File) => Promise<void>;
		title?: string;
		text?: string;
		size?: 'sm';
		disabled?: boolean;
	}

	let { onsave, title = t('caller.call.record'), text, size, disabled = false }: Props = $props();

	/** The longest recording in seconds, as by phone */
	const LIMIT = 300;
	let open = $state<'microphone' | 'phone' | null>(null);

	async function save(file: File) {
		await onsave(file);
		open = null;
	}
</script>

<MenuButton class="record-menu" label={t('caller.call.record')} icon="mic" {size} {disabled}>
	<MenuItem class="record-microphone" icon="mic" onselect={() => (open = 'microphone')}
		>{t('voicemail.greeting_record_browser')}</MenuItem
	>
	{#if canWrite('prompt.edit')}
		<MenuItem class="record-phone" icon="call" onselect={() => (open = 'phone')}
			>{t('voicemail.greeting_record')}</MenuItem
		>
	{/if}
</MenuButton>

{#if open === 'microphone'}
	<RecordDialog {title} {text} limit={LIMIT} onsave={save} onclose={() => (open = null)} />
{:else if open === 'phone'}
	<PhoneRecordDialog {title} {text} onsave={save} onclose={() => (open = null)} />
{/if}
