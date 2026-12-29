<!--
  Team chat settings (/admin/messaging, chat.edit): retention, idle close,
  edit window, files and digests, quick replies and external contacts. SMS
  lives in its own tab under Messaging (/admin/messaging/sms).
-->
<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { can, session } from '#lib/state/session.svelte.ts';
	import Tabs from '#lib/ui/Tabs.svelte';
	import ContactsTab from './ContactsTab.svelte';
	import GeneralTab from './GeneralTab.svelte';
	import QuickRepliesTab from './QuickRepliesTab.svelte';

	const TABS = ['general', 'quick-replies', 'contacts'] as const;
	type Tab = (typeof TABS)[number];
	const tab = $derived.by<Tab>(() => {
		const wanted = TABS.find((x) => x === page.url.searchParams.get('tab')) ?? 'general';
		return wanted === 'contacts' && session.impersonation ? 'general' : wanted;
	});
	const tabs = $derived([
		{ id: 'general', label: t('chat.settings.tab_general') },
		{ id: 'quick-replies', label: t('chat.settings.tab_quick_replies') },
		// Who wrote is closed like the chats while an admin is signed in as somebody
		...(session.impersonation ? [] : [{ id: 'contacts', label: t('chat.settings.tab_contacts') }])
	]);

	function choose(id: string) {
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(link('/admin/messaging') + (id === 'general' ? '' : '?tab=' + id), {
			replace: true,
			reset: false
		});
	}
</script>

{#if !can('chat.edit')}
	<NoAccess />
{:else}
	<div class="page chat-settings-page">
		<div class="page-head">
			<h1>{t('server.nav.team_chat')}</h1>
		</div>
		<Tabs {tabs} value={tab} label={t('server.nav.team_chat')} onchange={choose}>
			{#snippet children(id)}
				{#if id === 'general'}<GeneralTab />{:else if id === 'quick-replies'}<QuickRepliesTab
					/>{:else}<ContactsTab />{/if}
			{/snippet}
		</Tabs>
	</div>
	<StepUpHost />
{/if}
