<!--
  Settings, Devices: the phone systems of the desktop app, the person's own
  browsers, apps and phones, setting up the phone app, and this page as an
  app of its own.
-->
<script lang="ts">
	import PhoneSetup from '#lib/app-sign-in/PhoneSetup.svelte';
	import Btn from '#lib/caller/Btn.svelte';
	import LineRow from '#lib/caller/LineRow.svelte';
	import Option from '#lib/caller/Option.svelte';
	import Rows from '#lib/caller/Rows.svelte';
	import { leavesCall } from '#lib/caller/menu.svelte.ts';
	import { desktopBridge } from '#lib/desktop/bridge.ts';
	import { desktopSystems } from '#lib/desktop/systems.svelte.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import { phoneMoreEntries } from '#lib/shell/phone-nav.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import { caller } from '#lib/webcaller/caller.svelte.ts';
	import { install, promptInstall } from '#lib/webcaller/install.svelte.ts';
	import OwnDevices from '#lib/webcaller/OwnDevices.svelte';

	const phone = $derived(caller.phone);
	const activeDetail = $derived(
		caller.profile?.extension
			? t('caller.system.detail', {
					name: session.raw?.user.display_name ?? '',
					number: caller.profile.extension.number
				})
			: ''
	);
	/** The desktop app is installed already */
	const app = desktopBridge() !== null;
	const clickToCall = $derived(phoneMoreEntries(session.nav).find((e) => e.id === 'phone-click-to-call'));
</script>

{#if desktopSystems.list.length || desktopSystems.canManage}
	<h3>{t('caller.settings.systems')}</h3>
	<Rows role="radiogroup" name={t('caller.settings.systems')}>
		{#each desktopSystems.list as s (s.id)}
			<Option
				title={s.name}
				detail={s.active ? activeDetail : desktopSystems.detail(s)}
				checked={s.active}
				onpick={() => {
					if (!s.active) void desktopSystems.switchTo(s.id);
				}}
			/>
		{/each}
	</Rows>
	{#if desktopSystems.canManage}
		<LineRow label={t('caller.system.manage')} glyph="settings" onclick={() => desktopSystems.manage()} />
	{/if}
{/if}

<h3>{t('own_devices.title')}</h3>
<OwnDevices
	thisDevice={phone?.snapshot.device_id ?? null}
	onchange={() => void caller.loadMyDevices()}
	onremovedThis={() => phone?.phone.markDeviceRemoved()}
/>

<PhoneSetup surface="caller" />

{#if !app}
	<h3>{t('webcaller.settings.install')}</h3>
	{#if install.installed}
		<p class="quiet">{t('webcaller.settings.installed')}</p>
	{:else if install.offer}
		<p class="quiet">{t('webcaller.settings.install_hint')}</p>
		<div class="actions">
			<Btn variant="plain" glyph="download" onclick={() => void promptInstall()}
				>{t('webcaller.settings.install_button')}</Btn
			>
		</div>
	{:else}
		<p class="quiet">{t('webcaller.settings.install_manual')}</p>
	{/if}
{/if}
{#if clickToCall}
	<div class="page">
		<LineRow
			label={clickToCall.text}
			glyph="call"
			href={link(clickToCall.href)}
			target={leavesCall() ? '_blank' : undefined}
		/>
	</div>
{/if}

<style>
	h3 {
		margin: 30px 0 6px;
		font-size: 15px;
		font-weight: 600;
		line-height: 20px;
	}
	h3:first-child {
		margin-top: 0;
	}
	.quiet {
		max-width: 68ch;
		margin: 0;
		color: var(--np-ink-2);
	}
	.actions {
		padding-top: var(--np-space-3);
	}
	.page {
		margin-top: 30px;
		border-top: 1px solid var(--np-line);
	}
</style>
