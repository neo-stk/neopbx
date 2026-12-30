<!-- /phone/voicemail: the messages, and beside them the picked one with whoever left it. -->
<script lang="ts">
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import NotAsThem from '#lib/shell/NotAsThem.svelte';
	import { session } from '#lib/state/session.svelte.ts';
	import { numberParty } from '#lib/caller/party.ts';
	import PersonPage from '#lib/caller/PersonPage.svelte';
	import PersonSide from '#lib/caller/PersonSide.svelte';
	import Split from '#lib/caller/Split.svelte';
	import { ui } from '#lib/caller/ui.svelte.ts';
	import VoicemailList from '#lib/caller/VoicemailList.svelte';
	import VoicemailMessage from '#lib/caller/VoicemailMessage.svelte';
	import { voicemail } from '#lib/caller/voicemail.svelte.ts';

	const picked = $derived.by(() => {
		if (ui.selected?.kind !== 'voicemail') return null;
		const m = ui.selected.message;
		return voicemail.messages.find((x) => x.id === m.id) ?? m;
	});
	const back = () => (ui.selected = null);
</script>

<h1 class="sr-only" tabindex="-1">{t('caller.tabs.voicemail')}</h1>
{#if session.impersonation}
	<div class="closed"><NotAsThem /></div>
{:else}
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
{/if}

<style>
	/* In line with the field above */
	.closed {
		padding-inline: 28px;
	}
	@media (max-width: 1099px) {
		.closed {
			padding-inline: var(--np-space-4);
		}
	}
</style>
