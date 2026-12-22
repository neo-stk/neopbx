<!--
  Settings > Network and certificates (/admin/settings/network,
  server.config): the certificate, the SIP and media ports, the phone
  engine (the link to Asterisk) and the media security of each kind of
  device on one page with one Save bar. NAT, the certificate's other uses
  and ICE, tones and overrides sit under their More.
-->
<script lang="ts">
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import SettingsSection from '#lib/settings/SettingsSection.svelte';
	import CertificatesTab from '#lib/settings/tabs/CertificatesTab.svelte';
	import MediaTab from '#lib/settings/tabs/MediaTab.svelte';
	import NetworkTab from '#lib/settings/tabs/NetworkTab.svelte';
	import { needsRestart } from '#lib/settings/tabs/server-values.ts';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { can } from '#lib/state/session.svelte.ts';
	import PhoneEnginePart from './PhoneEnginePart.svelte';
</script>

{#if can('server.config')}
	<SettingsSection
		applies={t('settings.applies_now')}
		appliesFor={(fields) => (needsRestart(fields) ? t('settings.network.after_restart') : '')}
	>
		<CertificatesTab />
		<NetworkTab />
		<PhoneEnginePart />
		<MediaTab />
	</SettingsSection>
{:else}
	<NoAccess />
{/if}
