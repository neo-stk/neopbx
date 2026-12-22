<!--
  Settings › Network (server.config): the ports Asterisk listens on for
  SIP and audio, the public address for phones outside the office, and
  the networks that reach the server without NAT (GET and PATCH
  /api/settings/network; the saved keys of docs/pbx-link.md). A save
  applies Asterisk's configuration at once. The SIP ports and the NAT
  settings are in Asterisk's transports, which it reads only at its start:
  after such a save the page says so and offers the restart (decision
  P26). The same notice shows whenever the phone system owes a restart.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { getPBXStatus, type PBXStatus } from '#lib/api/pbx.ts';
	import { getNetworkSettings, saveNetworkSettings, type NetworkSaved } from '#lib/api/settings.ts';
	import { formatNumber, formatWords } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import RestartActions from '#lib/pbx/RestartActions.svelte';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import { withStepUp } from '#lib/people/step-up.svelte.ts';
	import Input from '#lib/ui/Input.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Select from '#lib/ui/Select.svelte';
	import States from '#lib/ui/States.svelte';
	import ChangesBar from '#lib/ui/settings/ChangesBar.svelte';
	import ListEditor from '#lib/ui/settings/ListEditor.svelte';
	import SettingRow from '#lib/ui/settings/SettingRow.svelte';
	import SettingsBody from '#lib/ui/settings/SettingsBody.svelte';
	import SettingsGroup from '#lib/ui/settings/SettingsGroup.svelte';
	import SettingsMore from '#lib/settings/SettingsMore.svelte';
	import { SettingsDraft, saveAndConfirm } from '#lib/ui/settings/draft.svelte.ts';
	import { cidrOk, networkChange, networkValues, portOk, type NetworkValues } from './server-values.ts';

	const draft = new SettingsDraft<NetworkValues>(networkValues(null), {
		sip_port: { label: t('settings.network.sip_port') },
		sip_tls_port: { label: t('settings.network.sip_tls_port') },
		rtp_port_start: { label: t('settings.network.rtp_start') },
		rtp_port_end: { label: t('settings.network.rtp_end') },
		sip_ipv6: { label: t('settings.network.ipv6') },
		external_address: { label: t('settings.network.external') },
		local_networks: { label: t('settings.network.local') }
	});
	$effect(() => draft.track());

	let loaded = $state(false);
	let automaticLocalNetworks = $state.raw<string[]>([]);
	let error = $state<string | null>(null);
	/** The link's state: whether a restart is owed, whether Asterisk runs here at all */
	let pbx = $state.raw<PBXStatus | null>(null);
	/** What the last save's apply said */
	let applied = $state.raw<NetworkSaved['apply']>(null);

	async function loadStatus() {
		try {
			pbx = await getPBXStatus();
		} catch {
			pbx = null;
		}
	}

	async function load() {
		try {
			const settings = await getNetworkSettings();
			automaticLocalNetworks = settings.automatic_local_networks;
			draft.load(networkValues(settings));
			loaded = true;
			error = null;
		} catch (err) {
			error = err instanceof Error && err.message ? err.message : t('settings.load_failed');
		}
		void loadStatus();
	}

	$effect(() => {
		untrack(() => void load());
	});

	async function save() {
		await saveAndConfirm(draft, async (changes) => {
			const saved = await withStepUp(() =>
				saveNetworkSettings(
					networkChange(
						draft.values,
						changes.map((c) => c.field)
					)
				)
			);
			applied = saved.apply;
			automaticLocalNetworks = saved.settings.automatic_local_networks;
			draft.load(networkValues(saved.settings));
			await loadStatus();
		});
	}

	const restartNeeded = $derived(
		!!(applied?.restart_needed || (pbx?.restart?.needed && !pbx.restart.scheduled))
	);
	const portError = (field: 'sip_port' | 'sip_tls_port') =>
		portOk(draft.values[field]) ? '' : t('settings.network.port_invalid');
	// Browsers never send to port 10080: a new range must leave it out. A
	// range that holds it already may stay until it is changed.
	const BROWSER_BLOCKED_PORT = 10080;
	/**
	 * How many calls the range carries at once (decision P96): each call
	 * leg takes an even port for RTP and the odd one above it for RTCP, and
	 * a call through the PBX has two legs. config.RTPCallsCarried counts the same.
	 */
	function rtpCalls(start: number, end: number): number {
		if (!Number.isFinite(start) || !Number.isFinite(end)) return 0;
		const first = start % 2 === 0 ? start : start + 1;
		if (end <= first) return 0;
		return Math.floor(Math.floor((end - first + 1) / 2) / 2);
	}
	const rtpError = $derived.by(() => {
		const start = Number(draft.values.rtp_port_start);
		const end = Number(draft.values.rtp_port_end);
		if (!(start >= 1024 && end <= 65535 && start < end)) return t('settings.network.rtp_invalid');
		const changed = draft.isChanged('rtp_port_start') || draft.isChanged('rtp_port_end');
		if (changed && start <= BROWSER_BLOCKED_PORT && BROWSER_BLOCKED_PORT <= end)
			return t('api_errors.network_rtp_blocked_port');
		return '';
	});
</script>

{#snippet port(
	field: 'sip_port' | 'sip_tls_port' | 'rtp_port_start' | 'rtp_port_end',
	f: { id: string; describedby: string | undefined; invalid: boolean }
)}
	<Input
		id={f.id}
		describedby={f.describedby}
		invalid={f.invalid}
		type="number"
		width="short"
		min={1024}
		max={65535}
		value={draft.values[field]}
		oninput={(e) => draft.set(field, Number(e.currentTarget.value))}
	/>
{/snippet}

{#if error}
	<States kind="error" message={error} onretry={() => void load()} />
{:else if !loaded}
	<States kind="loading" />
{:else}
	<SettingsBody>
		{#if pbx && !pbx.enabled}
			<Notice tone="info" message={t('settings.network.asterisk_off')} />
		{/if}
		{#if applied?.error}
			<Notice tone="danger" title={t('settings.network.apply_failed')} message={applied.error.message} />
		{/if}
		{#if restartNeeded}
			<Notice tone="warning" title={t('settings.network.restart_title')}>
				<p class="notice-text">{t('settings.network.restart_text')}</p>
				<RestartActions onrestarted={() => void loadStatus()} />
				<p class="notice-text">
					<a href={link('/admin/settings/network#phone-engine')}>{t('settings.network.status_link')}</a>
				</p>
			</Notice>
		{/if}

		<SettingsGroup
			id="sip-group"
			title={t('settings.network.sip_title')}
			description={t('settings.network.sip_desc')}
			consequence={t('settings.network.after_restart')}
		>
			<SettingRow
				id="sip-port"
				label={t('settings.network.sip_port')}
				help={t('settings.network.sip_port_help')}
				keyName="NEOPBX_SIP_PORT"
				changed={draft.isChanged('sip_port')}
				error={portError('sip_port')}
			>
				{#snippet control(f)}{@render port('sip_port', f)}{/snippet}
			</SettingRow>
			<SettingRow
				id="sip-tls-port"
				label={t('settings.network.sip_tls_port')}
				help={t('settings.network.sip_tls_port_help')}
				keyName="NEOPBX_SIP_TLS_PORT"
				changed={draft.isChanged('sip_tls_port')}
				error={portError('sip_tls_port')}
			>
				{#snippet control(f)}{@render port('sip_tls_port', f)}{/snippet}
			</SettingRow>
		</SettingsGroup>

		<SettingsGroup
			id="rtp-group"
			title={t('settings.network.rtp_title')}
			facts
			description={t('settings.network.rtp_desc', {
				calls: formatNumber(rtpCalls(Number(draft.values.rtp_port_start), Number(draft.values.rtp_port_end)))
			})}
			consequence={t('settings.network.new_calls')}
		>
			<SettingRow
				id="rtp-port-start"
				label={t('settings.network.rtp_start')}
				keyName="NEOPBX_RTP_PORT_START"
				changed={draft.isChanged('rtp_port_start')}
				error={rtpError}
			>
				{#snippet control(f)}{@render port('rtp_port_start', f)}{/snippet}
			</SettingRow>
			<SettingRow
				id="rtp-port-end"
				label={t('settings.network.rtp_end')}
				keyName="NEOPBX_RTP_PORT_END"
				changed={draft.isChanged('rtp_port_end')}
			>
				{#snippet control(f)}{@render port('rtp_port_end', f)}{/snippet}
			</SettingRow>
		</SettingsGroup>

		<SettingsMore id="network-more" title={t('settings.network.more')}>
			<SettingsGroup
				id="ipv6-group"
				title={t('settings.network.ipv6_title')}
				consequence={t('settings.network.after_restart')}
			>
				<SettingRow
					id="sip-ipv6"
					label={t('settings.network.ipv6')}
					help={t('settings.network.ipv6_help')}
					keyName="NEOPBX_SIP_IPV6"
					changed={draft.isChanged('sip_ipv6')}
				>
					{#snippet control(f)}
						<Select
							id={f.id}
							describedby={f.describedby}
							width="host"
							options={[
								{ value: 'off', label: t('settings.network.ipv6_off') },
								{ value: 'auto', label: t('settings.network.ipv6_auto') },
								{ value: 'on', label: t('settings.network.ipv6_on') }
							]}
							value={draft.values.sip_ipv6}
							onchange={(e) => draft.set('sip_ipv6', e.currentTarget.value)}
						/>
					{/snippet}
				</SettingRow>
			</SettingsGroup>
			<SettingsGroup
				id="nat-group"
				title={t('settings.network.nat_title')}
				description={t('settings.network.nat_desc')}
				consequence={t('settings.network.after_restart')}
			>
				<SettingRow
					id="external-address"
					label={t('settings.network.external')}
					help={t('settings.network.external_help')}
					keyName="NEOPBX_EXTERNAL_ADDRESS"
					changed={draft.isChanged('external_address')}
				>
					{#snippet control(f)}
						<Input
							id={f.id}
							describedby={f.describedby}
							width="host"
							placeholder="203.0.113.10"
							value={draft.values.external_address}
							oninput={(e) => draft.set('external_address', e.currentTarget.value)}
						/>
					{/snippet}
				</SettingRow>
				<SettingRow
					id="local-networks"
					label={t('settings.network.local')}
					help={t('settings.network.local_help')}
					keyName="NEOPBX_LOCAL_NETWORKS"
					changed={draft.isChanged('local_networks')}
				>
					{#snippet control(f)}
						<ListEditor
							id={f.id}
							describedby={f.describedby}
							items={draft.values.local_networks}
							onchange={(items) => draft.set('local_networks', items)}
							itemLabel={(n) => t('settings.network.local_entry', { n: formatNumber(n) })}
							check={(entry) => (cidrOk(entry) ? '' : t('settings.network.local_invalid'))}
							addLabel={t('settings.network.local_add')}
						/>
					{/snippet}
				</SettingRow>
				{#if automaticLocalNetworks.length}
					<Notice
						tone="info"
						message={t('settings.network.automatic_local_networks', {
							networks: formatWords(automaticLocalNetworks)
						})}
					/>
				{/if}
			</SettingsGroup>
		</SettingsMore>
		{#snippet bar()}<ChangesBar {draft} onsave={save} />{/snippet}
	</SettingsBody>
	<StepUpHost />
{/if}

<style>
	.notice-text {
		margin: 0 0 var(--space-2);
	}
</style>
