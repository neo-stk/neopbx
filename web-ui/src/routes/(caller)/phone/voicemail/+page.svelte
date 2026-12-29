<!-- /phone/voicemail: the messages, and beside them the picked one with whoever left it. -->
<script lang="ts">
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { numberParty } from '#lib/caller/party.ts';
	import PersonPage from '#lib/caller/PersonPage.svelte';
	import PersonSide from '#lib/caller/PersonSide.svelte';
	import Split from '#lib/caller/Split.svelte';
	import { ui } from '#lib/caller/ui.svelte.ts';
	import VoicemailList from '#lib/caller/VoicemailList.svelte';
	import VoicemailMessage from '#lib/caller/VoicemailMessage.svelte';

	const picked = $derived(ui.selected?.kind === 'voicemail' ? ui.selected.message : null);
	const back = () => (ui.selected = null);
</script>

<h1 class="sr-only" tabindex="-1">{t('caller.tabs.voicemail')}</h1>
<Split label={t('caller.tabs.voicemail')} open={!!ui.selected}>
	{#snippet list()}<VoicemailList />{/snippet}
	{#snippet side()}
		{#if picked}
			{#key picked.id}
				<PersonPage
					party={{
						...numberParty(picked.caller_number, picked.caller_name),
						extensionId: picked.caller_extension_id ?? ''
					}}
					onback={back}
					without={picked.id}
				>
					{#snippet top()}<VoicemailMessage message={picked} ondeleted={back} />{/snippet}
				</PersonPage>
			{/key}
		{:else}
			<PersonSide />
		{/if}
	{/snippet}
</Split>
