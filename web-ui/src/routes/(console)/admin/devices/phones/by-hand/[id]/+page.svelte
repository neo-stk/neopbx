<!--
  A desk phone set up by hand (/admin/devices/phones/by-hand/<device id>,
  device.view): what to type into the phone's own web page. The server,
  the port, the transport and the user name (also the authentication
  name) come from GET /api/devices/{id}/sip; the password only after Show
  password (device.edit, a step-up, written to the audit log as
  device.password_revealed), or once from the add sheet that just made the
  device (handover.ts). NeoPBX's devices register at the server directly,
  so there is no outbound proxy to give.
  A phone NeoPBX knows can be switched to automatic set-up here: its model
  and MAC address make a provisioned phone on the same device
  (POST /api/phones with device_id), which keeps the extension, the keys
  and the history; a model with fewer keys than the device has says first
  which keys will not show on it (#1151). A device a provisioned phone
  uses links to its page. Under the title: whose phone it is and whether
  it is registered now, kept current by the device.registration events
  (#1173).
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { ApiError } from '#lib/api/client.ts';
	import { type Transport } from '#lib/api/extensions.ts';
	import {
		createPhone,
		getDeviceSIP,
		listModels,
		listVendors,
		type DeviceSIP,
		type PhoneModel,
		type PhoneVendor
	} from '#lib/api/phones.ts';
	import { TRANSPORT_KEY } from '#lib/extensions/labels.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import { StepUpCancelled, withStepUp } from '#lib/people/step-up.svelte.ts';
	import { takeOver } from '#lib/phones/handover.ts';
	import SipPassword from '#lib/phones/SipPassword.svelte';
	import { getDeviceKeys, type DeviceKey } from '#lib/api/presence.ts';
	import KeysPast from '#lib/phones/KeysPast.svelte';
	import { readMAC, registrationState } from '#lib/phones/phones.ts';
	import { onConsoleEvents } from '#lib/shell/live-events.svelte.ts';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { setPageTitle } from '#lib/shell/page.svelte.ts';
	import { can, canWrite } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Facts, { type Fact } from '#lib/ui/Facts.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import States from '#lib/ui/States.svelte';
	import Status from '#lib/ui/Status.svelte';
	import ValueCopy from '#lib/ui/ValueCopy.svelte';
	import { createForm } from '#lib/ui/form.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';

	const allowed = can('device.view');
	const canEdit = canWrite('device.edit');
	const id = $derived(page.params.id ?? '');

	let sip = $state.raw<DeviceSIP | null>(null);
	let notFound = $state(false);
	let loadError = $state<string | null>(null);
	let password = $state<string | null>(null);
	let justMade = $state(false);
	let line = $state('');

	async function load() {
		try {
			sip = await getDeviceSIP(id);
			loadError = null;
			notFound = false;
			setPageTitle(sip.name);
		} catch (err) {
			if (err instanceof ApiError && err.status === 404) notFound = true;
			else loadError = err instanceof Error && err.message ? err.message : t('phones.byhand_failed');
		}
	}

	$effect(() => {
		if (!allowed) return;
		const dev = id;
		untrack(() => {
			const handed = takeOver(dev);
			password = handed?.sip_password ?? null;
			justMade = !!handed;
			void load();
		});
	});

	// Registered or not, as it changes
	$effect(() => {
		if (!allowed) return;
		const dev = id;
		return onConsoleEvents((event) => {
			if (event.type === 'pbx.link' || event.type === 'resync') return void load();
			if (event.type !== 'device.registration' || !sip) return;
			const d = event.device as { id?: string; registered?: boolean } | undefined;
			if (d?.id !== dev) return;
			sip = { ...sip, registration: d.registered ? 'online' : 'offline' };
		});
	});
	const registered = $derived(sip ? registrationState(sip) : null);

	/* ── Switching to automatic set-up ── */

	let models = $state.raw<PhoneModel[]>([]);
	let vendors = $state.raw<PhoneVendor[]>([]);
	$effect(() => {
		if (!allowed || !canEdit) return;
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
	// The device's keys, to say which a smaller model will not show
	let keys = $state.raw<DeviceKey[]>([]);
	$effect(() => {
		if (!allowed || !canEdit || !sip || sip.phone_id) return;
		const ctrl = new AbortController();
		getDeviceKeys(id, ctrl.signal).then(
			(k) => (keys = k.keys),
			() => (keys = [])
		);
		return () => ctrl.abort();
	});
	const modelOptions = $derived([
		{ value: '', label: t('phones.model_pick') },
		...models.map((m) => ({
			value: m.id,
			label: `${vendors.find((v) => v.id === m.vendor)?.name ?? m.vendor} ${m.name}`
		}))
	]);

	const form = createForm({
		initial: { model: '', mac: '' },
		validate: (v) => ({
			model: v.model ? undefined : t('phones.model_required'),
			mac: readMAC(v.mac) ? undefined : t('phones.mac_invalid')
		}),
		submit: async (v) => {
			try {
				const made = await withStepUp(() =>
					createPhone({ mac: readMAC(v.mac) ?? '', model: v.model, device_id: id })
				);
				toast.success(t('phones.byhand_switched_done', { mac: made.mac }));
				// eslint-disable-next-line svelte/no-navigation-without-resolve
				void goto(link(`/admin/devices/phones/${encodeURIComponent(made.id)}`));
			} catch (err) {
				if (err instanceof StepUpCancelled) return;
				throw err;
			}
		}
	});

	const facts = $derived<Fact[]>(
		sip
			? [
					{ label: t('extensions.cred_server'), value: serverValue },
					{ label: t('phones.byhand_port'), value: portValue },
					{
						label: t('extensions.cred_transport'),
						value: t(TRANSPORT_KEY[sip.transport as Transport] ?? 'extensions.transport_udp')
					},
					{ label: t('extensions.cred_username'), value: userValue },
					{ label: t('extensions.cred_password'), value: passwordValue }
				]
			: []
	);
</script>

{#snippet serverValue()}<ValueCopy value={sip?.sip_server} label={t('extensions.cred_server')} />{/snippet}
{#snippet portValue()}<ValueCopy value={sip?.sip_port} label={t('phones.byhand_port')} />{/snippet}
{#snippet userValue()}<ValueCopy value={sip?.sip_username} label={t('extensions.cred_username')} />{/snippet}
{#snippet passwordValue()}
	<SipPassword
		deviceId={id}
		label={t('extensions.cred_password')}
		bind:value={password}
		canShow={canEdit}
		onerror={(text) => (line = text)}
	/>
{/snippet}

{#if !allowed}
	<NoAccess />
{:else if notFound}
	<div class="page">
		<div class="page-head"><h1>{t('phones.not_found_title')}</h1></div>
		<p>{t('phones.byhand_not_found')}</p>
	</div>
{:else if loadError}
	<div class="page"><States kind="error" message={loadError} onretry={() => void load()} /></div>
{:else if !sip}
	<div class="page"><States kind="loading" message={t('phones.byhand_loading')} /></div>
{:else}
	<div class="page byhand-page">
		<div class="page-head">
			<h1>{sip.name}</h1>
			<p class="page-description">{t('phones.byhand_description')}</p>
		</div>
		<p class="whose">
			<span>{t('phones.extension_line', { number: sip.extension_number, name: sip.extension_name })}</span>
			{#if registered}<Status tone={registered.tone} label={t(registered.key)} />{/if}
		</p>

		<section class="section" aria-labelledby="byhand-values-title">
			<h2 id="byhand-values-title" class="sr-only">{t('phones.byhand_values')}</h2>
			<Facts items={facts} label={t('phones.byhand_values')} />
			{#if justMade}<p class="once">{t('extensions.cred_once')}</p>{/if}
			<FormStatus message={line} tone="error" />
		</section>

		{#if sip.phone_id}
			<section class="section" aria-labelledby="byhand-auto-title">
				<h2 id="byhand-auto-title">{t('phones.byhand_auto_title')}</h2>
				<p>{t('phones.byhand_provisioned')}</p>
				<a class="phone-link" href={link(`/admin/devices/phones/${encodeURIComponent(sip.phone_id)}`)}
					>{t('phones.byhand_open_phone')}</a
				>
			</section>
		{:else if canEdit && (sip.kind === 'desk_phone' || sip.kind === 'adapter' || sip.kind === 'sip')}
			<section class="section" aria-labelledby="byhand-auto-title">
				<h2 id="byhand-auto-title">{t('phones.byhand_auto_title')}</h2>
				<p>{t('phones.byhand_auto_hint')}</p>
				<form class="switch" id={form.id} onsubmit={form.onsubmit} novalidate>
					<Field label={t('phones.model')} error={form.errors.model} width="medium" required>
						{#snippet children(f)}<Select
								{...f}
								options={modelOptions}
								bind:value={form.values.model}
							/>{/snippet}
					</Field>
					<KeysPast {keys} model={models.find((m) => m.id === form.values.model) ?? null} />
					<Field label={t('phones.mac')} error={form.errors.mac} width="medium" required>
						{#snippet children(f)}<Input
								{...f}
								class="mono"
								autocomplete="off"
								spellcheck="false"
								bind:value={form.values.mac}
							/>{/snippet}
					</Field>
					<div>
						<Button class="switch-auto" type="submit" busy={form.busy}>{t('phones.byhand_switch')}</Button>
					</div>
					<FormStatus
						message={form.status.message}
						tone={form.status.state === 'error' ? 'error' : 'neutral'}
					/>
				</form>
			</section>
		{/if}
	</div>
	<StepUpHost />
{/if}

<style>
	.section p {
		margin: 0;
		max-width: var(--measure);
	}
	.section .once {
		margin-block-start: var(--space-3);
		color: var(--np-amber);
		font-weight: 500;
	}
	.whose {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2) var(--space-4);
		margin: 0;
	}
	.switch {
		display: grid;
		gap: var(--space-3);
		margin-block-start: var(--space-3);
		max-width: 28rem;
	}
	.phone-link {
		display: inline-flex;
		align-items: center;
		min-height: 44px;
	}
</style>
