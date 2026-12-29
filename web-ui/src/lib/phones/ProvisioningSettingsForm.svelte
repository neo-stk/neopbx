<!--
  Provisioning settings (server.config): the address phones reach the
  server at (empty takes the phones' own HTTPS port on the public host),
  the SIP host, the transport of new phones and the lowest TLS version, the first-contact
  rule and the window, device certificates, the resync interval, SIP PnP,
  what an extension key does during a call, the phonebook, log servers outside the network,
  the hosts phones load firmware from and the Yealink RPS account. One save (PATCH /api/provisioning/settings);
  a browser session proves the password first (decision P26). A warning
  shows when phones came through a proxy NEOPBX_TRUST_PROXY does not name.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import {
		getSettings,
		saveSettings,
		type ProvisioningSettings,
		type SettingsInput
	} from '#lib/api/phones.ts';
	import { formatDateTime } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import { canWrite } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormSection from '#lib/ui/FormSection.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Select from '#lib/ui/Select.svelte';
	import States from '#lib/ui/States.svelte';
	import Switch from '#lib/ui/Switch.svelte';
	import Textarea from '#lib/ui/Textarea.svelte';
	import ValueCopy from '#lib/ui/ValueCopy.svelte';

	const writable = canWrite('server.config');
	const HOST_EXAMPLE = 'firmware.example.com';

	let current = $state.raw<ProvisioningSettings | null>(null);
	let loadError = $state<string | null>(null);

	interface Values {
		base_url: string;
		sip_host: string;
		transport: ProvisioningSettings['transport'];
		tls_min_version: ProvisioningSettings['tls_min_version'];
		first_contact: ProvisioningSettings['first_contact'];
		window_hours: string;
		client_certificates: ProvisioningSettings['client_certificates'];
		resync_minutes: string;
		pnp: boolean;
		pnp_interface: string;
		key_transfer: ProvisioningSettings['key_transfer'];
		syslog_outside: boolean;
		phonebook: boolean;
		firmware_hosts: string;
		rps_key_id: string;
		rps_secret: string;
	}

	let values = $state<Values>({
		base_url: '',
		sip_host: '',
		transport: 'tls',
		tls_min_version: '1.2',
		first_contact: 'window',
		window_hours: '24',
		client_certificates: 'verify',
		resync_minutes: '0',
		pnp: false,
		pnp_interface: '',
		key_transfer: '',
		syslog_outside: false,
		phonebook: true,
		firmware_hosts: '',
		rps_key_id: '',
		rps_secret: ''
	});
	let busy = $state(false);
	let line = $state<{ message: string; tone: 'ok' | 'error' | 'neutral' }>({ message: '', tone: 'neutral' });

	function valuesOf(s: ProvisioningSettings): Values {
		return {
			base_url: s.base_url,
			sip_host: s.sip_host,
			transport: s.transport,
			tls_min_version: s.tls_min_version,
			first_contact: s.first_contact,
			window_hours: String(Math.round((s.window_seconds / 3600) * 100) / 100),
			client_certificates: s.client_certificates,
			resync_minutes: String(s.resync_minutes),
			pnp: s.pnp,
			pnp_interface: s.pnp_interface,
			key_transfer: s.key_transfer,
			syslog_outside: s.syslog_outside,
			phonebook: s.phonebook,
			firmware_hosts: s.firmware_hosts.join('\n'),
			rps_key_id: s.yealink_rps.access_key_id,
			rps_secret: ''
		};
	}

	async function load() {
		try {
			current = await getSettings();
			values = valuesOf(current);
			loadError = null;
		} catch (err) {
			loadError = err instanceof Error && err.message ? err.message : t('phones.settings_failed');
		}
	}

	$effect(() => {
		untrack(() => void load());
	});

	/** The field rounds to hundredths of an hour: untouched, the stored seconds stay */
	const windowSeconds = $derived(
		current && values.window_hours === valuesOf(current).window_hours
			? current.window_seconds
			: Math.round(Number(values.window_hours) * 3600)
	);
	const windowError = $derived.by(() => {
		if (current && windowSeconds === current.window_seconds) return undefined;
		const h = Number(values.window_hours);
		return Number.isFinite(h) && h * 3600 >= 300 && h * 3600 <= 30 * 86400
			? undefined
			: t('phones.window_invalid');
	});
	const resyncError = $derived.by(() => {
		const m = Number(values.resync_minutes);
		return Number.isInteger(m) && m >= 0 && m <= 43200 ? undefined : t('phones.resync_invalid');
	});

	async function save(e: SubmitEvent) {
		e.preventDefault();
		if (!current || busy || windowError || resyncError) return;
		busy = true;
		line = { message: '', tone: 'neutral' };
		const v = values;
		const input: SettingsInput = {
			base_url: v.base_url.trim(),
			sip_host: v.sip_host.trim(),
			transport: v.transport,
			tls_min_version: v.tls_min_version,
			first_contact: v.first_contact,
			window_seconds: windowSeconds,
			client_certificates: v.client_certificates,
			resync_minutes: Number(v.resync_minutes),
			pnp: v.pnp,
			pnp_interface: v.pnp_interface.trim(),
			key_transfer: v.key_transfer,
			syslog_outside: v.syslog_outside,
			phonebook: v.phonebook,
			firmware_hosts: v.firmware_hosts.split(/[\s,]+/).filter(Boolean)
		};
		if (v.rps_key_id.trim() !== current.yealink_rps.access_key_id || v.rps_secret) {
			input.yealink_rps = { access_key_id: v.rps_key_id.trim() };
			if (v.rps_secret) input.yealink_rps.access_key_secret = v.rps_secret;
		}
		try {
			current = await withStepUp(() => saveSettings(input));
			values = valuesOf(current);
			line = { message: t('phones.settings_saved'), tone: 'ok' };
		} catch (err) {
			const text = failureText(err, t('phones.settings_save_failed'));
			if (text) line = { message: text, tone: 'error' };
		} finally {
			busy = false;
		}
	}

	const transportOptions = $derived([
		{ value: 'tls', label: t('phones.transport_tls') },
		{ value: 'tcp', label: t('phones.transport_tcp') },
		{ value: 'udp', label: t('phones.transport_udp') }
	]);
	const tlsOptions = [
		{ value: '1.2', label: 'TLS 1.2' },
		{ value: '1.3', label: 'TLS 1.3' }
	];
	const transferOptions = $derived([
		{ value: '', label: t('phones.key_transfer_phone') },
		{ value: 'blind', label: t('phones.key_transfer_blind') },
		{ value: 'attended', label: t('phones.key_transfer_attended') }
	]);
	const firstContactOptions = $derived([
		{ value: 'window', label: t('phones.first_contact_window') },
		{ value: 'open', label: t('phones.first_contact_open') }
	]);
	const certificateOptions = $derived([
		{ value: 'verify', label: t('phones.certificates_verify') },
		{ value: 'require', label: t('phones.certificates_require') }
	]);
</script>

<section class="section provisioning-settings" aria-labelledby="provisioning-settings-title">
	<h2 id="provisioning-settings-title" class="sr-only">{t('phones.tab_settings')}</h2>
	{#if loadError}
		<States kind="error" message={loadError} onretry={() => void load()} />
	{:else if !current}
		<States kind="loading" message={t('phones.settings_loading')} />
	{:else}
		{#if current.untrusted_proxy_seen_at}
			<Notice
				tone="warning"
				title={t('phones.proxy_title')}
				message={t('phones.proxy_message', { at: formatDateTime(current.untrusted_proxy_seen_at) })}
			/>
		{/if}
		<form class="settings-form" onsubmit={save} novalidate>
			<FormSection title={t('phones.section_address')}>
				<Field
					label={t('phones.base_url')}
					hint={current.default_base_url
						? t('phones.base_url_hint_default', { url: current.default_base_url })
						: t('phones.base_url_hint')}
					effect={t('phones.effect_next_fetch')}
				>
					{#snippet children(f)}<Input
							{...f}
							type="url"
							autocomplete="off"
							spellcheck="false"
							disabled={!writable}
							placeholder={current?.default_base_url || 'https://pbx.example.com'}
							bind:value={values.base_url}
						/>{/snippet}
				</Field>
				<div class="mac-url">
					<span class="mac-url-label">{t('phones.mac_url')}</span>
					<ValueCopy
						value={current.mac_url}
						mono
						label={t('phones.mac_url')}
						empty={t('phones.mac_url_none')}
					/>
				</div>
				<Field label={t('phones.sip_host')} hint={t('phones.sip_host_hint')} width="host">
					{#snippet children(f)}<Input
							{...f}
							autocomplete="off"
							spellcheck="false"
							disabled={!writable}
							bind:value={values.sip_host}
						/>{/snippet}
				</Field>
			</FormSection>
			<FormSection title={t('phones.section_sip')}>
				<Field label={t('phones.transport')} hint={t('phones.transport_hint')} width="medium">
					{#snippet children(f)}<Select
							{...f}
							options={transportOptions}
							disabled={!writable}
							bind:value={values.transport}
						/>{/snippet}
				</Field>
				<Field label={t('phones.tls_min')} width="medium">
					{#snippet children(f)}<Select
							{...f}
							options={tlsOptions}
							disabled={!writable}
							bind:value={values.tls_min_version}
						/>{/snippet}
				</Field>
				<Field label={t('phones.key_transfer')} effect={t('phones.effect_next_fetch')} width="host">
					{#snippet children(f)}<Select
							{...f}
							options={transferOptions}
							disabled={!writable}
							bind:value={values.key_transfer}
						/>{/snippet}
				</Field>
				<Switch
					label={t('phones.phonebook_own')}
					hint={t('phones.phonebook_own_hint')}
					disabled={!writable}
					bind:checked={values.phonebook}
				/>
			</FormSection>
			<FormSection title={t('phones.section_security')}>
				<Field label={t('phones.first_contact')} hint={t('phones.first_contact_hint')} width="host">
					{#snippet children(f)}<Select
							{...f}
							options={firstContactOptions}
							disabled={!writable}
							bind:value={values.first_contact}
						/>{/snippet}
				</Field>
				<Field
					label={t('phones.window_hours')}
					hint={t('phones.window_hint')}
					error={windowError}
					width="short"
				>
					{#snippet children(f)}<Input
							{...f}
							inputmode="decimal"
							disabled={!writable}
							bind:value={values.window_hours}
						/>{/snippet}
				</Field>
				<Field label={t('phones.certificates')} hint={t('phones.certificates_hint')} width="host">
					{#snippet children(f)}<Select
							{...f}
							options={certificateOptions}
							disabled={!writable}
							bind:value={values.client_certificates}
						/>{/snippet}
				</Field>
				<Switch
					label={t('phones.syslog_outside')}
					hint={t('phones.syslog_outside_hint')}
					disabled={!writable}
					bind:checked={values.syslog_outside}
				/>
				<Field label={t('phones.firmware_hosts')} hint={t('phones.firmware_hosts_hint')} width="host">
					{#snippet children(f)}<Textarea
							{...f}
							rows={3}
							spellcheck="false"
							placeholder={HOST_EXAMPLE}
							disabled={!writable}
							bind:value={values.firmware_hosts}
						/>{/snippet}
				</Field>
			</FormSection>
			<FormSection title={t('phones.section_resync')}>
				<Field
					label={t('phones.resync_minutes')}
					hint={t('phones.resync_hint')}
					error={resyncError}
					width="short"
				>
					{#snippet children(f)}<Input
							{...f}
							inputmode="numeric"
							disabled={!writable}
							bind:value={values.resync_minutes}
						/>{/snippet}
				</Field>
				<Switch
					label={t('phones.pnp')}
					hint={t('phones.pnp_hint')}
					disabled={!writable}
					bind:checked={values.pnp}
				/>
				{#if values.pnp && current.pnp_state === 'blocked'}
					<p class="pnp-blocked">{t('phones.found_blocked')}</p>
				{/if}
				{#if values.pnp}
					<Field label={t('phones.pnp_interface')} hint={t('phones.pnp_interface_hint')} width="medium">
						{#snippet children(f)}<Input
								{...f}
								autocomplete="off"
								spellcheck="false"
								disabled={!writable}
								bind:value={values.pnp_interface}
							/>{/snippet}
					</Field>
				{/if}
			</FormSection>
			<FormSection title={t('phones.section_rps')}>
				<p class="rps-state">
					{current.yealink_rps.configured ? t('phones.rps_configured') : t('phones.rps_not_configured')}
				</p>
				<Field label={t('phones.rps_key_id')} width="host">
					{#snippet children(f)}<Input
							{...f}
							autocomplete="off"
							spellcheck="false"
							disabled={!writable}
							bind:value={values.rps_key_id}
						/>{/snippet}
				</Field>
				<Field label={t('phones.rps_secret')} hint={t('phones.rps_secret_hint')} width="host">
					{#snippet children(f)}<Input
							{...f}
							type="password"
							autocomplete="new-password"
							disabled={!writable}
							bind:value={values.rps_secret}
						/>{/snippet}
				</Field>
			</FormSection>
			{#if writable}
				<div class="settings-actions">
					<Button class="save-settings" variant="primary" type="submit" {busy}
						>{t('phones.settings_save')}</Button
					>
					<FormStatus message={line.message} tone={line.tone} />
				</div>
			{/if}
		</form>
	{/if}
</section>

<style>
	.settings-form {
		display: grid;
		gap: var(--space-4);
		max-width: var(--measure);
	}
	.mac-url {
		display: grid;
		gap: var(--space-1);
	}
	.mac-url-label {
		font-weight: var(--strong);
	}
	.pnp-blocked {
		margin: 0;
		color: var(--np-amber);
		font-weight: 500;
	}
	.rps-state {
		margin: 0;
		color: var(--text-muted);
	}
	.settings-actions {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-3);
	}
</style>
