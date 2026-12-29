<!--
  A desk phone (/phones/<id>, device.view). Its facts: model, MAC address,
  extension and device, department, the last fetch with address and
  firmware, the window and the redirect service. Actions with device.edit:
  Show URL and QR code (a step-up, written to the audit log), Resync (the
  one primary), Reboot, Open the window, Get a new URL, the redirect
  service, Edit, and Delete in the danger zone. The keys come from the
  device's keys (/devices/<id>/keys, the presence part's editor), the
  preview shows the files the phone gets next with every password hidden,
  and the fetch log is the phone's own. Set up by hand opens what to type
  into the phone without provisioning (by-hand/<device id>).
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { ApiError } from '#lib/api/client.ts';
	import {
		deletePhone,
		getConfig,
		getPhone,
		getProvisioning,
		listModels,
		listVendors,
		openWindow,
		resetPhoneCertificate,
		resyncPhone,
		rotateURL,
		setRedirect,
		type Phone,
		type PhoneConfig,
		type PhoneModel,
		type PhoneProvisioning,
		type PhoneVendor,
		type PhoneWarning
	} from '#lib/api/phones.ts';
	import { getDeviceKeys, type DeviceKeys } from '#lib/api/presence.ts';
	import { formatDateTime, formatNumber } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import FetchLog from '#lib/phones/FetchLog.svelte';
	import HandsetList from '#lib/phones/HandsetList.svelte';
	import PhoneSheet from '#lib/phones/PhoneSheet.svelte';
	import ProvisioningDialog from '#lib/phones/ProvisioningDialog.svelte';
	import { modelName, newURL, phoneState } from '#lib/phones/phones.ts';
	import { KIND_KEY } from '#lib/presence/keys.ts';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { setPageTitle } from '#lib/shell/page.svelte.ts';
	import { can, canWrite } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import CodeBlock from '#lib/ui/CodeBlock.svelte';
	import DangerZone from '#lib/ui/DangerZone.svelte';
	import Disclosure from '#lib/ui/Disclosure.svelte';
	import Facts, { type Fact } from '#lib/ui/Facts.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import States from '#lib/ui/States.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Time from '#lib/ui/Time.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';

	const allowed = can('device.view');
	const id = $derived(page.params.id ?? '');

	let phone = $state.raw<Phone | null>(null);
	/** Only the phone's own answer has them, an action's has none */
	let warnings = $state.raw<PhoneWarning[]>([]);
	const canEdit = $derived(!!phone?.can_edit && canWrite('device.edit'));
	let loadError = $state<string | null>(null);
	let notFound = $state(false);
	let models = $state.raw<PhoneModel[]>([]);
	let vendors = $state.raw<PhoneVendor[]>([]);
	let keys = $state.raw<DeviceKeys | null>(null);
	let config = $state.raw<PhoneConfig | null>(null);
	let configError = $state<string | null>(null);
	let provisioning = $state.raw<PhoneProvisioning | null>(null);
	let editing = $state(false);
	let busy = $state('');
	let line = $state<{ message: string; tone: 'ok' | 'error' | 'neutral' }>({ message: '', tone: 'neutral' });
	/** The actions under the facts say how they went there, the page head's at the head */
	const FACT_ACTIONS = ['reboot', 'window', 'rotate', 'redirect', 'certificate'];
	let lineAt = $state<'head' | 'facts'>('head');
	let logKey = $state(0);
	/** The phone's model when it is a DECT base, whose handsets the page lists */
	const dectModel = $derived(models.find((m) => m.id === phone?.model && m.dect_handsets > 0) ?? null);

	async function load() {
		try {
			phone = await getPhone(id);
			warnings = phone.warnings ?? [];
			loadError = null;
			notFound = false;
			configChanged();
			setPageTitle(t('phones.phone_title', { mac: phone.mac }));
		} catch (err) {
			if (err instanceof ApiError && err.status === 404) notFound = true;
			else loadError = err instanceof Error && err.message ? err.message : t('phones.phone_failed');
		}
	}

	$effect(() => {
		if (!allowed) return;
		void id;
		untrack(() => void load());
	});
	$effect(() => {
		if (!allowed) return;
		const ctrl = new AbortController();
		listModels(ctrl.signal).then(
			(m) => (models = m),
			() => (models = [])
		);
		listVendors(ctrl.signal).then(
			(v) => (vendors = v),
			() => (vendors = [])
		);
		return () => ctrl.abort();
	});
	// The keys the phone gets are its device's
	$effect(() => {
		const dev = phone?.device_id;
		keys = null;
		if (!dev) return;
		const ctrl = new AbortController();
		getDeviceKeys(dev, ctrl.signal).then(
			(k) => (keys = k),
			() => (keys = null)
		);
		return () => ctrl.abort();
	});

	let previewOpen = $state(false);
	let configAsked = 0;

	async function loadConfig() {
		if (!canEdit) return;
		const asked = ++configAsked;
		try {
			const files = await getConfig(id);
			if (asked !== configAsked) return;
			config = files;
			configError = null;
		} catch (err) {
			if (asked !== configAsked) return;
			config = null;
			configError = err instanceof Error && err.message ? err.message : t('phones.preview_failed');
		}
	}

	/** What the phone gets next changed: an open preview loads again, a closed one when it opens */
	function configChanged() {
		if (previewOpen) return void loadConfig();
		configAsked++;
		config = null;
		configError = null;
	}

	/** Runs an action and says how it went; the fetch log reloads after it unless the phone is gone */
	async function act(name: string, run: () => Promise<string>, reloadLog = true) {
		if (busy) return;
		busy = name;
		lineAt = FACT_ACTIONS.includes(name) ? 'facts' : 'head';
		line = { message: '', tone: 'neutral' };
		try {
			line = { message: await run(), tone: 'ok' };
			if (reloadLog) logKey++;
		} catch (err) {
			const text = failureText(err, t('phones.action_failed'));
			if (text) line = { message: text, tone: 'error' };
		} finally {
			busy = '';
		}
	}

	const showURL = () =>
		act('url', async () => {
			provisioning = await withStepUp(() => getProvisioning(id));
			return t('phones.url_shown');
		});

	const resync = () =>
		act('resync', async () => {
			phone = await resyncPhone(id, false);
			return t('phones.resync_done');
		});

	async function reboot() {
		const ok = await confirm({
			title: t('phones.reboot_title'),
			message: t('phones.reboot_confirm', { mac: phone?.mac ?? '' }),
			confirmLabel: t('phones.reboot')
		});
		if (!ok) return;
		await act('reboot', async () => {
			phone = await resyncPhone(id, true);
			return t('phones.reboot_done');
		});
	}

	const openTheWindow = () =>
		act('window', async () => {
			phone = await withStepUp(() => openWindow(id));
			warnings = warnings.filter((w) => w.code !== 'window_closed');
			return t('phones.window_done');
		});

	async function resetCertificate(current: Phone) {
		const label = t('phones.reset_certificate');
		const ok = await confirm({
			title: label,
			message: t('phones.reset_certificate_confirm', { mac: current.mac }),
			confirmLabel: label,
			danger: true
		});
		if (!ok || id !== current.id) return;
		await act('certificate', async () => {
			const updated = await withStepUp(() => resetPhoneCertificate(current));
			if (id === updated.id) phone = updated;
			return t('phones.reset_certificate_done');
		});
	}

	async function rotate() {
		const ok = await confirm({
			title: t('phones.rotate_title'),
			message: t('phones.rotate_confirm'),
			confirmLabel: t('phones.rotate')
		});
		if (!ok) return;
		await act('rotate', async () => {
			const p = await withStepUp(() => rotateURL(id));
			configChanged();
			return p.redirect_error ? t('phones.redirect_out_of_step') : newURLText();
		});
	}

	/** The phone does not find its new URL by itself: Open the window is beside the line */
	const newURLText = () => `${t('phones.rotate_done')} ${t('phones.rotate_next')}`;

	function saved(p: Phone) {
		const moved = !!phone && newURL(phone, p);
		phone = p;
		configChanged();
		if (!moved) return;
		lineAt = 'facts';
		line = { message: newURLText(), tone: 'neutral' };
	}

	/** Set when a delete failed after the redirect service let the phone go (#1675) */
	let redirectLost = $state(false);

	const redirect = (on: boolean) =>
		act('redirect', async () => {
			phone = await (on ? withStepUp(() => setRedirect(id, true)) : setRedirect(id, false));
			redirectLost = false;
			configChanged();
			return on ? t('phones.redirect_set_done') : t('phones.redirect_removed_done');
		});

	async function remove() {
		if (!phone) return;
		const current = phone;
		const ok = await confirm({
			title: t('phones.delete_title'),
			message: t('phones.delete_confirm', { mac: current.mac }),
			confirmLabel: t('phones.delete'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		await act(
			'delete',
			async () => {
				try {
					await deletePhone(current.id, current.updated_at);
				} catch (err) {
					// The phone stays, now without its redirect: show it as it is
					// and offer to send it through the service again
					if (err instanceof ApiError && err.code === 'phone_delete_redirect_removed') {
						redirectLost = true;
						await load();
					}
					throw err;
				}
				toast.success(t('phones.deleted_done'));
				// eslint-disable-next-line svelte/no-navigation-without-resolve
				void goto(link('/admin/devices'));
				return t('phones.deleted_done');
			},
			false
		);
	}

	function factsOf(p: Phone): Fact[] {
		return [
			{ label: t('phones.col_state'), value: stateValue },
			{ label: t('phones.model'), value: modelName(p.model, models) },
			{ label: t('phones.mac'), value: macValue },
			{
				label: t('phones.extension'),
				value: p.device_id
					? t('phones.extension_line', { number: p.extension_number, name: p.extension_name })
					: '',
				empty: t('phones.no_device')
			},
			{ label: t('phones.device'), value: p.device_name, empty: t('phones.no_device') },
			{ label: t('phones.col_last_fetch'), value: lastValue },
			{ label: t('phones.last_address'), value: p.last_fetch?.address ? addressValue : '' },
			{ label: t('phones.firmware'), value: p.last_fetch?.firmware ?? '' },
			{ label: t('phones.window'), value: windowValue },
			{
				label: t('phones.redirect'),
				value:
					p.redirect === 'yealink-rps'
						? t('phones.redirect_yealink_rps')
						: p.redirect === 'snom-sraps'
							? t('phones.redirect_snom_sraps')
							: '',
				empty: t('phones.cap_none')
			}
		];
	}
	const facts = $derived<Fact[]>(phone ? factsOf(phone) : []);

	const vendor = $derived(vendors.find((v) => v.id === phone?.vendor) ?? null);
	const current = $derived(phone ? phoneState(phone, Date.now()) : null);
</script>

{#snippet stateValue()}{#if current}<Status tone={current.tone} label={t(current.key)} />{/if}{/snippet}
{#snippet macValue()}<span class="mono" dir="ltr">{phone?.mac}</span>{/snippet}
{#snippet addressValue()}<span class="mono" dir="ltr">{phone?.last_fetch?.address}</span>{/snippet}
{#snippet lastValue()}<Time value={phone?.last_fetch?.at ?? null} empty={t('phones.never')} />{/snippet}
{#snippet windowValue()}
	{#if phone?.window_until && Date.parse(phone.window_until) > Date.now()}
		{#if phone.window_address}{t('phones.window_bound', { address: phone.window_address })}{:else}{t(
				'phones.window_any'
			)}{/if}
		<Time value={phone.window_until} />
	{:else}{t('phones.window_closed')}{/if}
{/snippet}

{#if !allowed}
	<NoAccess />
{:else if notFound}
	<div class="page">
		<div class="page-head"><h1>{t('phones.not_found_title')}</h1></div>
		<p>{t('phones.not_found')}</p>
	</div>
{:else if loadError}
	<div class="page"><States kind="error" message={loadError} onretry={() => void load()} /></div>
{:else if !phone}
	<div class="page"><States kind="loading" message={t('phones.phone_loading')} /></div>
{:else}
	<div class="page phone-page">
		<div class="page-head">
			<h1>{t('phones.phone_title', { mac: phone.mac })}</h1>
			{#if canEdit}
				<div class="page-actions">
					<Button
						class="resync"
						variant="primary"
						icon={ICONS.reload}
						busy={busy === 'resync'}
						onclick={() => void resync()}>{t('phones.resync')}</Button
					>
					<Button class="show-url" icon={ICONS.qr} busy={busy === 'url'} onclick={() => void showURL()}
						>{t('phones.show_url')}</Button
					>
					<Button class="edit-phone" icon={ICONS.edit} onclick={() => (editing = true)}
						>{t('phones.edit')}</Button
					>
				</div>
			{/if}
			<p class="page-description">
				{t('phones.phone_description', { model: modelName(phone.model, models) })}
			</p>
		</div>
		{#if lineAt === 'head'}<FormStatus message={line.message} tone={line.tone} />{/if}
		{#if redirectLost && canEdit && vendor?.redirect && !phone.redirect}
			<div class="redirect-again">
				<Button
					class="redirect-again-button"
					size="sm"
					busy={busy === 'redirect'}
					onclick={() => void redirect(true)}>{t('phones.redirect_set')}</Button
				>
			</div>
		{/if}

		<section class="section" aria-labelledby="phone-facts-title">
			<h2 id="phone-facts-title">{t('phones.facts_title')}</h2>
			<Facts items={facts} label={t('phones.facts_title')} />
			{#if phone.firmware_needed}
				<p class="attention">{t('phones.firmware_needed', { version: phone.firmware_needed })}</p>
			{/if}
			{#each warnings as w (w.code)}<p class="attention">{w.message}</p>{/each}
			{#if phone.config_waiting_since}
				<p class="attention waiting">
					{t('phones.config_waiting', { at: formatDateTime(phone.config_waiting_since) })}
				</p>
				{#if canEdit}
					<div class="fetch-now">
						<Button size="sm" busy={busy === 'resync'} onclick={() => void resync()}
							>{t('phones.config_waiting_action')}</Button
						>
					</div>
				{/if}
			{/if}
			{#if phone.device_id}
				<a
					class="byhand-link"
					href={link(`/admin/devices/phones/by-hand/${encodeURIComponent(phone.device_id)}`)}
					>{t('phones.byhand_link')}</a
				>
			{/if}
			{#if canEdit}
				<div class="more-actions">
					<Button class="reboot" size="sm" busy={busy === 'reboot'} onclick={() => void reboot()}
						>{t('phones.reboot_menu')}</Button
					>
					<Button class="open-window" size="sm" busy={busy === 'window'} onclick={() => void openTheWindow()}
						>{t('phones.open_window')}</Button
					>
					<MenuButton label={t('extensions.more')} size="sm" align="end" disabled={!!busy}>
						<MenuItem haspopup="dialog" onselect={() => void rotate()}>{t('phones.rotate_menu')}</MenuItem>
						{#if phone.can_reset_certificate && canWrite('server.config')}
							<MenuItem haspopup="dialog" onselect={() => phone && void resetCertificate(phone)}
								>{t('phones.reset_certificate')}</MenuItem
							>
						{/if}
						{#if vendor?.redirect && !phone.redirect}
							<MenuItem onselect={() => void redirect(true)}>{t('phones.redirect_set')}</MenuItem>
						{:else if phone.redirect}
							<MenuItem onselect={() => void redirect(false)}>{t('phones.redirect_remove')}</MenuItem>
						{/if}
					</MenuButton>
				</div>
				{#if lineAt === 'facts'}<FormStatus message={line.message} tone={line.tone} />{/if}
			{/if}
		</section>

		{#if dectModel}
			<HandsetList {phone} model={dectModel} {canEdit} onchanged={saved} onstale={() => void load()} />
		{/if}

		<section class="section" aria-labelledby="phone-keys-title">
			<h2 id="phone-keys-title">{t('phones.keys_title')}</h2>
			{#if !phone.device_id}
				<p>{t('phones.keys_no_device')}</p>
			{:else if keys}
				<p>
					{keys.keys.length
						? t('phones.keys_summary', { count: formatNumber(keys.keys.length) })
						: t('phones.keys_none')}
				</p>
				{#if keys.keys.length}
					<ul class="key-list">
						{#each keys.keys as k (k.position)}
							<li>
								{t('phones.key_line', {
									position: formatNumber(k.position),
									label: k.label || k.number || k.value || t(KIND_KEY[k.kind])
								})}
							</li>
						{/each}
					</ul>
				{/if}
				<a class="keys-link" href={link(`/admin/devices/${encodeURIComponent(phone.device_id)}/keys`)}
					>{t('phones.keys_edit')}</a
				>
			{:else}
				<p>{t('phones.keys_loading')}</p>
			{/if}
		</section>

		{#if canEdit}
			<Disclosure
				title={t('phones.preview_title')}
				level={2}
				bind:open={previewOpen}
				ontoggle={(open) => open && !config && void loadConfig()}
			>
				{#if configError}
					<States kind="error" message={configError} onretry={() => void loadConfig()} />
				{:else if !config}
					<States kind="loading" message={t('phones.preview_loading')} />
				{:else}
					{#each config.files as f (f.name)}
						<CodeBlock code={f.content} title={f.name} />
						{#if f.warnings.length}
							<ul class="warnings" aria-label={t('phones.preview_warnings')}>
								{#each f.warnings as w (w)}<li>{w}</li>{/each}
							</ul>
						{/if}
					{/each}
				{/if}
			</Disclosure>
		{/if}

		{#key logKey}
			<FetchLog phoneId={phone.id} level={2} />
		{/key}

		{#if canEdit}
			<DangerZone
				title={t('phones.danger_title')}
				rows={[
					{
						title: t('phones.delete_row'),
						consequence: phone.redirect
							? t('phones.delete_consequence_redirect')
							: t('phones.delete_consequence'),
						action: t('phones.delete_menu'),
						busy: busy === 'delete',
						onclick: () => void remove()
					}
				]}
			/>
		{/if}
	</div>

	{#if editing}
		<PhoneSheet
			{phone}
			{models}
			{vendors}
			onclose={() => (editing = false)}
			onsaved={saved}
			onstale={() => void load()}
		/>
	{/if}
	{#if provisioning}
		<ProvisioningDialog data={provisioning} onclose={() => (provisioning = null)} />
	{/if}
	<StepUpHost />
{/if}

<style>
	.more-actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
		margin-block-start: var(--space-3);
	}
	.key-list,
	.warnings {
		margin: 0;
		padding-inline-start: var(--space-5);
	}
	.section p {
		margin: 0;
		max-width: var(--measure);
	}
	.section .attention {
		margin-block-start: var(--space-3);
		color: var(--np-amber);
		font-weight: 500;
	}
	.byhand-link,
	.keys-link {
		display: inline-flex;
		align-items: center;
		min-height: 44px;
	}
</style>
