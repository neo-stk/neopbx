<!--
  How a phone finds its files, after a step-up (GET
  /api/phones/{id}/provisioning, written to the audit log): the phone's
  own URL with Copy and as a QR code, the MAC path for DHCP option 66,
  the phone's admin login, and what a phone set up by hand needs, with
  the logins of a DECT base's handsets (#1121), each with its own port and
  transport where they differ from the base's (#2611). The URL
  opens the phone's files, so the dialog says so and shows nothing until
  it is asked for. SIP passwords are not in the answer: each comes on its
  own Show password (decision P91).
-->
<script lang="ts">
	import type { PhoneProvisioning } from '#lib/api/phones.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import SipPassword from '#lib/phones/SipPassword.svelte';
	import Button from '#lib/ui/Button.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import Facts from '#lib/ui/Facts.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import QR from '#lib/ui/QR.svelte';
	import ValueCopy from '#lib/ui/ValueCopy.svelte';

	let { data, onclose }: { data: PhoneProvisioning; onclose: () => void } = $props();
	let line = $state('');
</script>

{#snippet urlValue()}<ValueCopy value={data.url} mono label={t('phones.url')} />{/snippet}
{#snippet macValue()}<ValueCopy value={data.mac_url} mono label={t('phones.mac_url')} />{/snippet}
{#snippet adminValue()}<ValueCopy
		value={data.admin_password}
		mono
		label={t('phones.admin_password')}
	/>{/snippet}
{#snippet sipPassword()}
	{#if data.manual.device_id}
		<SipPassword
			deviceId={data.manual.device_id}
			label={t('phones.manual_password')}
			onerror={(text) => (line = text)}
		/>
	{:else}
		{t('phones.manual_not_ready')}
	{/if}
{/snippet}

<Dialog open title={t('phones.provisioning_title')} size="large" {onclose}>
	<p class="secret-note">{t('phones.provisioning_secret')}</p>
	<div class="provisioning-grid">
		<div class="qr">
			<QR text={data.url} label={t('phones.qr_label')} size={192} />
		</div>
		<Facts
			label={t('phones.provisioning_title')}
			items={[
				{ label: t('phones.url'), value: urlValue },
				{ label: t('phones.mac_url'), value: macValue },
				{ label: t('phones.admin_user'), value: data.admin_user },
				{ label: t('phones.admin_password'), value: adminValue }
			]}
		/>
	</div>
	<h3 class="manual-title">{t('phones.manual_title')}</h3>
	<Facts
		label={t('phones.manual_title')}
		items={[
			{
				label: t('phones.manual_server'),
				value: data.manual.sip_server,
				empty: t('phones.manual_not_ready')
			},
			{
				label: t('phones.manual_port'),
				value: data.manual.sip_port ? String(data.manual.sip_port) : ''
			},
			{ label: t('phones.manual_transport'), value: data.manual.transport },
			{ label: t('phones.manual_user'), value: data.manual.user },
			{ label: t('phones.manual_password'), value: sipPassword }
		]}
	/>
	{#each data.manual.handsets as h (h.slot)}
		{#snippet handsetPassword()}<SipPassword
				deviceId={h.device_id}
				label={t('phones.manual_password')}
				onerror={(text) => (line = text)}
			/>{/snippet}
		<h4 class="manual-title">{t('phones.handset_line', { slot: String(h.slot) })}</h4>
		<Facts
			label={t('phones.handset_line', { slot: String(h.slot) })}
			items={[
				{ label: t('phones.manual_extension'), value: h.extension_number },
				...(h.sip_port !== data.manual.sip_port || h.transport !== data.manual.transport
					? [
							{ label: t('phones.manual_port'), value: String(h.sip_port) },
							{ label: t('phones.manual_transport'), value: h.transport }
						]
					: []),
				{ label: t('phones.manual_user'), value: h.user },
				{ label: t('phones.manual_password'), value: handsetPassword }
			]}
		/>
	{/each}
	<FormStatus message={line} tone="error" />
	{#if data.redirect_error}
		<p class="secret-note">{t('phones.redirect_out_of_step')}</p>
	{/if}
	{#snippet footer()}
		<Button variant="primary" onclick={onclose}>{t('phones.done')}</Button>
	{/snippet}
</Dialog>

<style>
	.secret-note {
		margin: 0;
		max-width: var(--measure);
	}
	.provisioning-grid {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-4);
		align-items: flex-start;
		margin-block: var(--space-3);
	}
	.qr {
		flex: none;
	}
	.provisioning-grid :global(.facts) {
		flex: 1 1 20rem;
		min-width: 0;
	}
	.manual-title {
		margin: var(--space-3) 0 0;
	}
</style>
