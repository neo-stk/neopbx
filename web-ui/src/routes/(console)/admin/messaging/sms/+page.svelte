<!--
  SMS settings (/admin/messaging/sms, chat.edit): provider, credentials,
  webhook address and numbers that take SMS.
-->
<script lang="ts">
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { can } from '#lib/state/session.svelte.ts';
	import SmsTab from './SmsTab.svelte';
</script>

{#if !can('chat.edit')}
	<NoAccess />
{:else}
	<div class="page sms-settings-page">
		<div class="page-head">
			<h1>{t('server.nav.sms')}</h1>
		</div>
		<SmsTab />
	</div>
	<StepUpHost />
{/if}
