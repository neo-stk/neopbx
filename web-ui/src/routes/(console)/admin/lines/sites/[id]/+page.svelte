<!--
  A remote site (/sites/<id>, trunk.view): the gateway's state (connected
  or not, over what, since when, from where, its version and round trip),
  the devices that may come through it, the phones seen there and those
  found by plug and play, the last request the server refused, and the
  site's own line for emergency calls (LineSection). With
  trunk.edit from a system role: Pair a gateway (a step-up, then the code
  and the install line), Edit, Choose devices, and Forget gateway and
  Delete site in the danger zone. The state follows the tunnel every
  15 seconds.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { ApiError } from '#lib/api/client.ts';
	import {
		deleteSite,
		getSite,
		getSiteStatus,
		listSiteDevices,
		listSiteDiscovered,
		listSitePhones,
		makeSiteCode,
		unpairSite,
		type Site,
		type SiteCode,
		type SiteDevice,
		type SiteDiscovered,
		type SitePhone,
		type SiteStatus
	} from '#lib/api/sites.ts';
	import { formatNumber, regionName } from '#lib/i18n/format.ts';
	import { joinParts } from '#lib/i18n/parts.ts';
	import { pluralKey, t } from '#lib/i18n/i18n.svelte.ts';
	import { phoneText } from '#lib/i18n/phone.ts';
	import { link } from '#lib/nav.ts';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { setPageTitle } from '#lib/shell/page.svelte.ts';
	import {
		gatewayParts,
		phonesConnectTo,
		portProblemText,
		provisioningURL,
		KIND_KEY,
		REASON_KEY,
		STATE_KEY,
		STATE_TONE,
		TRANSPORT_KEY
	} from '#lib/sites/sites.ts';
	import { poll } from '#lib/state/live.ts';
	import { can, canWrite } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import CountLine from '#lib/ui/CountLine.svelte';
	import DangerZone from '#lib/ui/DangerZone.svelte';
	import Facts, { type Fact } from '#lib/ui/Facts.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import States from '#lib/ui/States.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Table from '#lib/ui/Table.svelte';
	import Time from '#lib/ui/Time.svelte';
	import ValueCopy from '#lib/ui/ValueCopy.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import type { Column } from '#lib/ui/table.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import SiteSheet from '../SiteSheet.svelte';
	import CodeDialog from './CodeDialog.svelte';
	import DevicesSheet from './DevicesSheet.svelte';
	import LineSection from './LineSection.svelte';

	const allowed = can('trunk.view');
	const canEdit = canWrite('trunk.edit');
	const id = $derived(page.params.id ?? '');

	let site = $state.raw<Site | null>(null);
	let status = $state.raw<SiteStatus | null>(null);
	let loadError = $state<string | null>(null);
	let notFound = $state(false);
	let busy = $state('');
	let line = $state<{ message: string; tone: 'ok' | 'error' | 'neutral' }>({ message: '', tone: 'neutral' });
	let code = $state.raw<SiteCode | null>(null);
	let editing = $state(false);
	let choosing = $state(false);

	async function load() {
		try {
			site = await getSite(id);
			loadError = null;
			notFound = false;
			setPageTitle(site.name);
		} catch (err) {
			if (err instanceof ApiError && err.status === 404) notFound = true;
			else loadError = err instanceof Error && err.message ? err.message : t('sites.site_failed');
		}
	}
	$effect(() => {
		if (!allowed) return;
		void id;
		untrack(() => void load());
	});

	// The tunnel's state follows the gateway, a test call over the site's own
	// line closer.
	const testing = $derived(status?.emergency_line?.test?.outcome === '');
	let again = $state(0);
	$effect(() => {
		if (!allowed || !id) return;
		void again;
		const siteId = id;
		return poll(
			async () => {
				status = await getSiteStatus(siteId);
				if (site && status.state !== site.state) void load();
			},
			{ every: testing ? 2000 : 15000 }
		);
	});

	// The lists under the facts: each with its own loading, empty and error state.
	type List<T> = { rows: T[]; loading: boolean; error: string | null };
	let devices = $state.raw<List<SiteDevice>>({ rows: [], loading: true, error: null });
	let phones = $state.raw<List<SitePhone>>({ rows: [], loading: true, error: null });
	let found = $state.raw<List<SiteDiscovered>>({ rows: [], loading: true, error: null });

	async function fill<T>(set: (l: List<T>) => void, fetch: () => Promise<T[]>, failed: string) {
		try {
			set({ rows: await fetch(), loading: false, error: null });
		} catch (err) {
			set({
				rows: [],
				loading: false,
				error: err instanceof ApiError && err.status === 403 ? err.message : failed
			});
		}
	}
	const loadDevices = () =>
		fill(
			(l) => (devices = l),
			() => listSiteDevices(id),
			t('sites.part_failed')
		);
	const loadPhones = () =>
		fill(
			(l) => (phones = l),
			() => listSitePhones(id),
			t('sites.part_failed')
		);
	const loadFound = () =>
		fill(
			(l) => (found = l),
			() => listSiteDiscovered(id),
			t('sites.part_failed')
		);
	$effect(() => {
		if (!allowed) return;
		void id;
		untrack(() => {
			void loadDevices();
			void loadPhones();
			void loadFound();
		});
	});

	async function act(name: string, run: () => Promise<string>) {
		if (busy) return;
		busy = name;
		line = { message: '', tone: 'neutral' };
		try {
			line = { message: await run(), tone: 'ok' };
		} catch (err) {
			const text = failureText(err, t('sites.action_failed'));
			if (text) line = { message: text, tone: 'error' };
		} finally {
			busy = '';
		}
	}

	const pair = () =>
		act('code', async () => {
			code = await withStepUp(() => makeSiteCode(id));
			void load();
			return t('sites.code_made');
		});

	async function unpair() {
		if (!site) return;
		const ok = await confirm({
			title: t('sites.unpair_title'),
			message: t('sites.unpair_confirm', { name: site.name }),
			confirmLabel: t('sites.unpair_title'),
			danger: true
		});
		if (!ok) return;
		await act('unpair', async () => {
			site = await unpairSite(id);
			return t('sites.unpaired', { name: site.name });
		});
	}

	async function remove() {
		if (!site) return;
		const name = site.name;
		const ok = await confirm({
			title: t('sites.delete_title'),
			message: t('sites.delete_confirm', { name }),
			confirmLabel: t('sites.delete_title'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		await act('delete', async () => {
			await deleteSite(id);
			toast.success(t('sites.deleted', { name }));
			// eslint-disable-next-line svelte/no-navigation-without-resolve
			void goto(link('/admin/lines/sites'));
			return t('sites.deleted', { name });
		});
	}

	function factsOf(s: Site, st: SiteStatus | null): Fact[] {
		const connected = s.state === 'connected';
		const facts: Fact[] = [{ label: t('sites.fact_state'), value: stateValue }];
		if (connected) {
			facts.push(
				{ label: t('sites.fact_since'), value: sinceValue },
				{ label: t('sites.fact_address'), value: st?.remote_address ? addressValue : '' },
				{
					label: t('sites.fact_rtt'),
					value: st?.rtt_ms ? t('sites.rtt_value', { ms: formatNumber(st.rtt_ms) }) : ''
				},
				{
					label: t('sites.fact_traffic'),
					value: st
						? t('sites.traffic_value', {
								phones: formatNumber(st.phones),
								streams: formatNumber(st.media_sessions)
							})
						: ''
				}
			);
		}
		facts.push(
			{
				label: t('sites.fact_country'),
				value: s.country ? regionName(s.country, s.country) : '',
				empty: t('sites.country_server_short')
			},
			{
				label: t('sites.emergency_caller_id'),
				value: s.emergency_caller_id ? phoneText(s.emergency_caller_id) : '',
				empty: t('sites.emergency_caller_id_none')
			},
			...(s.paired && s.gateway_lan_address
				? [
						{ label: t('sites.fact_lan'), value: lanValue },
						...(s.settings.provisioning_port ? [{ label: t('sites.fact_prov'), value: provValue }] : [])
					]
				: []),
			{ label: t('sites.fact_gateway'), value: joinParts(gatewayParts(s)), empty: t('common.none') },
			{ label: t('sites.fact_seen'), value: seenValue },
			{ label: t('sites.code_label'), value: s.code_expires_at ? codeValue : '', empty: t('common.none') }
		);
		return facts;
	}
	const facts = $derived<Fact[]>(site ? factsOf(site, status) : []);

	const deviceColumns = $derived<Column<SiteDevice>[]>([
		{ id: 'number', label: t('sites.col_extension'), cell: extCell, primary: true },
		{ id: 'name', label: t('sites.col_device'), cell: deviceCell },
		{ id: 'state', label: t('sites.fact_state'), cell: deviceStateCell, class: 'col-nowrap' }
	]);
	const phoneColumns = $derived<Column<SitePhone>[]>([
		{ id: 'name', label: t('sites.col_device'), cell: phoneCell, primary: true },
		{ id: 'lan', label: t('sites.col_lan'), cell: lanCell },
		{ id: 'seen', label: t('sites.col_seen'), cell: phoneSeenCell, class: 'col-nowrap' }
	]);
	// Three columns, so the table fits a phone: the LAN address goes under
	// the MAC address.
	const foundColumns = $derived<Column<SiteDiscovered>[]>([
		{ id: 'model', label: t('sites.col_model'), cell: modelCell, primary: true },
		{ id: 'mac', label: t('phones.mac'), cell: macCell },
		{ id: 'seen', label: t('sites.col_seen'), cell: foundSeenCell, class: 'col-nowrap' }
	]);
</script>

{#snippet stateValue()}{#if site}<Status
			tone={STATE_TONE[site.state]}
			label={t(STATE_KEY[site.state])}
		/>{#if site.state === 'connected' && site.transport}
			<span class="sub">{t(TRANSPORT_KEY[site.transport])}</span>{/if}{/if}{/snippet}
{#snippet sinceValue()}<Time value={site?.connected_since ?? null} />{/snippet}
{#snippet addressValue()}<span class="mono" dir="ltr">{status?.remote_address}</span>{/snippet}
{#snippet lanValue()}{#if site}<ValueCopy
			value={phonesConnectTo(site)}
			label={t('sites.fact_lan')}
		/>{/if}{/snippet}
{#snippet provValue()}{#if site}<ValueCopy
			value={provisioningURL(site)}
			label={t('sites.fact_prov')}
		/>{/if}{/snippet}
{#snippet seenValue()}<Time value={site?.last_seen_at ?? null} empty={t('phones.never')} />{/snippet}
{#snippet codeValue()}<span
		>{t('sites.code_open_until')} <Time value={site?.code_expires_at ?? null} relative={false} /></span
	>{/snippet}
{#snippet extCell(d: SiteDevice)}{d.extension_number}<span class="cell-sub">{d.extension_name}</span
	>{/snippet}
{#snippet deviceCell(d: SiteDevice)}{d.name}<span class="cell-sub"
		>{t(KIND_KEY[d.kind] ?? 'extensions.kind_sip')}</span
	>{/snippet}
{#snippet deviceStateCell(d: SiteDevice)}<Status
		tone={d.enabled ? 'good' : 'neutral'}
		label={d.enabled ? t('common.on') : t('common.off')}
	/>{/snippet}
{#snippet phoneCell(p: SitePhone)}{p.extension_number}
	{p.name}{#if p.user_agent}<span class="cell-sub">{p.user_agent}</span>{/if}{/snippet}
{#snippet lanCell(p: SitePhone)}<span class="mono" dir="ltr">{p.lan_address}</span>{/snippet}
{#snippet phoneSeenCell(p: SitePhone)}<Time value={p.last_seen_at} />{/snippet}
{#snippet macCell(d: SiteDiscovered)}<span class="mono" dir="ltr">{d.mac}</span><span
		class="cell-sub mono"
		dir="ltr">{d.lan_address}</span
	>{/snippet}
{#snippet modelCell(d: SiteDiscovered)}{[d.vendor, d.model].filter(Boolean).join(' ')}{#if d.firmware}<span
			class="cell-sub">{d.firmware}</span
		>{/if}{/snippet}
{#snippet foundSeenCell(d: SiteDiscovered)}<Time value={d.last_seen_at} />{/snippet}

{#if !allowed}
	<NoAccess />
{:else if notFound}
	<div class="page">
		<div class="page-head"><h1>{t('sites.not_found_title')}</h1></div>
		<p>{t('sites.not_found')}</p>
	</div>
{:else if loadError}
	<div class="page"><States kind="error" message={loadError} onretry={() => void load()} /></div>
{:else if !site}
	<div class="page"><States kind="loading" message={t('common.loading')} /></div>
{:else}
	<div class="page site-page">
		<div class="page-head">
			<h1>{site.name}</h1>
			{#if canEdit}
				<div class="page-actions">
					<Button
						class="pair"
						variant="primary"
						icon={ICONS.link}
						busy={busy === 'code'}
						onclick={() => void pair()}>{site.paired ? t('sites.pair_again') : t('sites.pair')}</Button
					>
					<Button class="edit-site" icon={ICONS.edit} onclick={() => (editing = true)}
						>{t('sites.edit_title')}</Button
					>
				</div>
			{/if}
		</div>
		<FormStatus message={line.message} tone={line.tone} />
		{#if status?.port_problem}
			<Notice
				tone="warning"
				title={t('home.att_sites_port_title')}
				message={portProblemText(status.port_problem)}
			/>
		{/if}

		<section class="section" aria-labelledby="site-facts-title">
			<h2 id="site-facts-title">{t('sites.facts_title')}</h2>
			<Facts items={facts} label={t('sites.facts_title')} />
			{#if status?.last_refusal}
				<p class="refusal" role="status">
					<CountLine
						text={t(pluralKey('sites.refusals_one', 'sites.refusals_other', status.refusals))}
						values={{ count: formatNumber(status.refusals) }}
					/>
					{t('sites.refusal_line', {
						user: status.last_refusal.user || '?',
						address: status.last_refusal.address,
						reason: t(REASON_KEY[status.last_refusal.reason])
					})}
					<Time value={status.last_refusal.at} />
				</p>
			{/if}
			{#if !site.paired}<p class="note">{t('sites.how_note')}</p>{/if}
		</section>

		<LineSection
			{site}
			status={status?.emergency_line ?? null}
			{canEdit}
			{busy}
			{act}
			onsaved={(s, message) => {
				site = s;
				line = { message, tone: 'ok' };
				again++;
			}}
			ontested={() => again++}
		/>

		<section class="section" aria-labelledby="site-devices-title">
			<div class="section-head">
				<h2 id="site-devices-title">{t('sites.devices_title')}</h2>
				{#if canEdit}
					<Button class="choose-devices" size="sm" onclick={() => (choosing = true)}
						>{t('sites.choose')}</Button
					>
				{/if}
			</div>
			<p class="note">{t('sites.devices_note')}</p>
			<div class="site-table">
				<Table
					rows={devices.rows}
					columns={deviceColumns}
					key={(d) => d.device_id}
					label={t('sites.devices_title')}
					loading={devices.loading}
					loadingText={t('common.loading')}
					error={devices.error}
					onretry={() => void loadDevices()}
					emptyText={t('sites.devices_empty')}
				/>
			</div>
		</section>

		<section class="section" aria-labelledby="site-phones-title">
			<h2 id="site-phones-title">{t('sites.phones_title')}</h2>
			<div class="site-table">
				<Table
					rows={phones.rows}
					columns={phoneColumns}
					key={(p) => p.device_id}
					label={t('sites.phones_title')}
					loading={phones.loading}
					loadingText={t('common.loading')}
					error={phones.error}
					onretry={() => void loadPhones()}
					emptyText={t('sites.phones_empty')}
				/>
			</div>
		</section>

		<section class="section" aria-labelledby="site-found-title">
			<h2 id="site-found-title">{t('sites.found_title')}</h2>
			<div class="site-table">
				<Table
					rows={found.rows}
					columns={foundColumns}
					key={(d) => d.mac}
					label={t('sites.found_title')}
					loading={found.loading}
					loadingText={t('common.loading')}
					error={found.error}
					onretry={() => void loadFound()}
					emptyText={site.settings.pnp ? t('sites.found_empty') : t('sites.found_off')}
				/>
			</div>
		</section>

		{#if canEdit}
			<DangerZone
				title={t('sites.danger_title')}
				rows={[
					...(site.paired
						? [
								{
									title: t('sites.unpair_title'),
									consequence: t('sites.unpair_consequence'),
									action: t('sites.unpair_menu'),
									busy: busy === 'unpair',
									onclick: () => void unpair()
								}
							]
						: []),
					{
						title: t('sites.delete_title'),
						consequence: t('sites.delete_consequence'),
						action: t('sites.delete_menu'),
						busy: busy === 'delete',
						onclick: () => void remove()
					}
				]}
			/>
		{/if}
	</div>

	{#if editing}
		<SiteSheet
			{site}
			onclose={() => (editing = false)}
			onsaved={(s) => {
				editing = false;
				site = s;
				line = { message: t('sites.saved'), tone: 'ok' };
			}}
		/>
	{/if}
	{#if choosing}
		<DevicesSheet
			{site}
			current={devices.rows}
			onclose={() => (choosing = false)}
			onsaved={(list) => {
				choosing = false;
				devices = { rows: list, loading: false, error: null };
				line = { message: t('sites.devices_saved'), tone: 'ok' };
				void load();
			}}
		/>
	{/if}
	{#if code}
		<CodeDialog {code} name={site.name} ownLine={!!site.emergency_line} onclose={() => (code = null)} />
	{/if}
	<StepUpHost />
{/if}

<style>
	.section-head {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: var(--space-2);
	}
	.note,
	.refusal {
		margin: 0;
		max-width: var(--measure);
	}
	.note {
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.refusal {
		margin-block-start: var(--space-3);
	}
	.sub {
		margin-inline-start: var(--space-2);
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.mono {
		font-family: var(--mono);
	}
	.site-table :global(.cell-sub) {
		display: block;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.site-table :global(td.col-nowrap) {
		white-space: nowrap;
	}
</style>
