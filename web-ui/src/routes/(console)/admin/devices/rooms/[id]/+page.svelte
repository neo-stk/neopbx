<!--
  One extension (/admin/devices/rooms/<id>, extension.view): its facts, the
  DIDs that lead to it (number.view), and its devices (device.view) with
  whether each is registered: asked once (GET /api/devices/registrations),
  then kept current by the device.registration events; a change of the
  link to Asterisk or a resync asks again.

  - Edit (extension.edit): the sheet of the list (ExtensionSheet).
  - Devices (device.edit): add one by kind, and its SIP login is shown once
    (CredentialsDialog, with Copy and a QR code for softphones); show the
    password again (a step-up first), make a new one, change, switch off
    and delete a device.
  - Door (DoorSection): for an extension without a person, what makes it a
    door station.
  - Switch off and delete the extension (extension.edit,
    extension.delete), apart at the end.

  The server answers 404 for an extension the permission does not reach;
  the page then says so.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { ApiError } from '#lib/api/client.ts';
	import { allDepartments, type Department } from '#lib/api/departments.ts';
	import {
		deleteDevice,
		deleteExtension,
		deviceRegistrations,
		didsOfExtension,
		getExtension,
		listDevices,
		newDevicePassword,
		revealDevicePassword,
		updateDevice,
		updateExtension,
		type DID,
		type Device,
		type DeviceRegistrations,
		type DeviceSecret,
		type Extension
	} from '#lib/api/extensions.ts';
	import { DEVICE_KIND_KEY, OUTBOUND_KEY, REGISTRATION, TRANSPORT_KEY } from '#lib/extensions/labels.ts';
	import { kindKey } from '#lib/webcaller/owndevices.ts';
	import { formatDateTime, formatDuration } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { setPageTitle } from '#lib/shell/page.svelte.ts';
	import { onConsoleEvents } from '#lib/shell/live-events.svelte.ts';
	import { can, canWrite } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import DangerZone from '#lib/ui/DangerZone.svelte';
	import Empty from '#lib/ui/Empty.svelte';
	import Facts from '#lib/ui/Facts.svelte';
	import LiveStatus from '#lib/ui/LiveStatus.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuDivider from '#lib/ui/MenuDivider.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import States from '#lib/ui/States.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Table from '#lib/ui/Table.svelte';
	import ValueCopy from '#lib/ui/ValueCopy.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import type { Column } from '#lib/ui/table.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import ExtensionSheet from '#lib/extensions/ExtensionSheet.svelte';
	import CredentialsDialog from '#lib/extensions/CredentialsDialog.svelte';
	import DeviceDialog from '#lib/extensions/DeviceDialog.svelte';
	import DoorSection from '#lib/extensions/DoorSection.svelte';

	const allowed = can('extension.view');
	const id = $derived(page.params.id ?? '');

	let extension = $state.raw<Extension | null>(null);
	let loadError = $state<string | null>(null);
	let notFound = $state(false);

	async function load() {
		try {
			extension = await getExtension(id);
			loadError = null;
			notFound = false;
		} catch (err) {
			if (err instanceof ApiError && err.status === 404) notFound = true;
			else loadError = err instanceof Error && err.message ? err.message : t('extensions.load_failed');
		}
	}

	$effect(() => {
		if (!allowed) return;
		void id;
		untrack(() => {
			extension = null;
			void load();
			void loadDevices();
			void loadDIDs();
		});
	});

	$effect(() => setPageTitle(extension ? `${extension.number} ${extension.name}` : null));

	let departments = $state.raw<Department[]>([]);
	$effect(() => {
		if (!allowed || !can('department.view')) return;
		const ctrl = new AbortController();
		allDepartments(ctrl.signal).then(
			(list) => (departments = list),
			() => (departments = [])
		);
		return () => ctrl.abort();
	});

	const canEdit = canWrite('extension.edit');
	const canDelete = canWrite('extension.delete');
	const canDevices = can('device.view');
	const canEditDevices = canWrite('device.edit');
	const canDIDs = can('number.view');
	const canAudit = can('audit.view');

	/* ── Devices and their registration ── */

	let devices = $state.raw<Device[]>([]);
	let devicesLoading = $state(true);
	let devicesError = $state<string | null>(null);

	async function loadDevices() {
		if (!canDevices) return;
		devicesLoading = true;
		try {
			devices = await listDevices(id);
			devicesError = null;
		} catch (err) {
			devicesError =
				err instanceof ApiError && err.status === 403 ? err.message : t('extensions.devices_failed');
		} finally {
			devicesLoading = false;
		}
	}

	let registrations = $state.raw<DeviceRegistrations | null>(null);
	async function loadRegistrations(ext: string) {
		try {
			registrations = await deviceRegistrations(ext);
		} catch {
			registrations = null;
		}
	}
	$effect(() => {
		if (!allowed || !canDevices) return;
		const ext = id;
		untrack(() => void loadRegistrations(ext));
		return onConsoleEvents((event) => {
			if (event.type === 'pbx.link' || event.type === 'resync') return void loadRegistrations(ext);
			if (event.type !== 'device.registration' || !registrations) return;
			const d = event.device as { id?: string; extension_id?: string; registered?: boolean } | undefined;
			if (!d?.id || d.extension_id !== ext) return;
			const state = d.registered ? 'online' : 'offline';
			const items = registrations.items.some((r) => r.device_id === d.id)
				? registrations.items.map((r) => (r.device_id === d.id ? { ...r, state } : r))
				: [...registrations.items, { device_id: d.id, state }];
			registrations = { ...registrations, items } as DeviceRegistrations;
		});
	});
	const stateOf = (d: Device) => registrations?.items.find((r) => r.device_id === d.id)?.state ?? 'unknown';

	let dids = $state.raw<DID[]>([]);
	let didsError = $state<string | null>(null);
	async function loadDIDs() {
		if (!canDIDs) return;
		try {
			dids = await didsOfExtension(id);
			didsError = null;
		} catch {
			didsError = t('extensions.dids_load_failed');
		}
	}

	/* ── Dialogs and actions ── */

	let editing = $state(false);
	let deviceDialog = $state<{ device: Device | null } | null>(null);
	let credentials = $state.raw<{ secret: DeviceSecret; reason: 'new' | 'shown' } | null>(null);
	let busy = $state('');

	const failed = (err: unknown) => {
		const text = failureText(err, t('extensions.action_failed'));
		if (text) toast.error(text);
	};

	async function showPassword(d: Device) {
		try {
			const secret = await withStepUp(() => revealDevicePassword(d.id));
			credentials = { secret, reason: 'shown' };
		} catch (err) {
			failed(err);
		}
	}

	async function regenerate(d: Device) {
		const ok = await confirm({
			title: t('extensions.new_password_title'),
			message: t('extensions.new_password_confirm', { name: d.name }),
			confirmLabel: t('extensions.new_password'),
			confirmIcon: ICONS.password,
			danger: true
		});
		if (!ok) return;
		try {
			const secret = await withStepUp(() => newDevicePassword(d.id));
			credentials = { secret, reason: 'new' };
			toast.success(t('extensions.new_password_done', { name: d.name }));
		} catch (err) {
			failed(err);
		}
	}

	async function setDeviceEnabled(d: Device, enabled: boolean) {
		try {
			await updateDevice(d.id, { enabled });
			toast.success(
				t(enabled ? 'extensions.device_enabled_done' : 'extensions.device_disabled_done', { name: d.name })
			);
			void loadDevices();
		} catch (err) {
			failed(err);
		}
	}

	async function removeDevice(d: Device) {
		const ok = await confirm({
			title: t('extensions.device_delete_title'),
			message: t('extensions.device_delete_confirm', { name: d.name }),
			confirmLabel: t('extensions.device_delete'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		try {
			await deleteDevice(d.id);
			toast.success(t('extensions.device_deleted_done', { name: d.name }));
			void loadDevices();
			void load();
		} catch (err) {
			failed(err);
		}
	}

	async function setEnabled(enabled: boolean) {
		if (!extension) return;
		if (!enabled) {
			const ok = await confirm({
				title: t('extensions.disable_title'),
				message: t('extensions.disable_confirm', { number: extension.number, name: extension.name }),
				confirmLabel: t('extensions.disable'),
				confirmIcon: ICONS.disable,
				danger: true
			});
			if (!ok) return;
		}
		busy = 'status';
		try {
			extension = await updateExtension(extension.id, { enabled });
			toast.success(
				t(enabled ? 'extensions.enabled_done' : 'extensions.disabled_done', { number: extension.number })
			);
		} catch (err) {
			failed(err);
		} finally {
			busy = '';
		}
	}

	async function remove() {
		if (!extension) return;
		const ok = await confirm({
			title: t('extensions.delete_title'),
			message: t('extensions.delete_confirm', { number: extension.number, name: extension.name }),
			confirmLabel: t('extensions.delete'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		busy = 'delete';
		try {
			await deleteExtension(extension.id);
			toast.success(t('extensions.deleted_done', { number: extension.number }));
			// eslint-disable-next-line svelte/no-navigation-without-resolve
			void goto(link('/admin/devices/rooms'));
		} catch (err) {
			failed(err);
		} finally {
			busy = '';
		}
	}

	/* ── Parts ── */

	const departmentName = $derived(departments.find((d) => d.id === extension?.department_id)?.name ?? '');
	const facts = $derived(
		extension
			? [
					{ label: t('extensions.number'), value: extension.number },
					{ label: t('extensions.name'), value: extension.name },
					{ label: t('extensions.person'), value: personFact },
					...(departmentName ? [{ label: t('extensions.department'), value: departmentName }] : []),
					{
						label: t('extensions.caller_id'),
						value: extension.outbound_caller_id ? callerFact : '',
						empty: t('extensions.caller_id_main')
					},
					{
						label: t('extensions.emergency_caller_id'),
						value: extension.emergency_caller_id ? emergencyFact : '',
						empty: t('extensions.emergency_inherited')
					},
					{ label: t('extensions.outbound'), value: t(OUTBOUND_KEY[extension.outbound_calls]) },
					{
						label: t('extensions.ring_time'),
						value: extension.ring_seconds ? formatDuration(extension.ring_seconds) : '',
						empty: t('extensions.ring_default')
					},
					{ label: t('extensions.col_status'), value: statusFact }
				]
			: []
	);

	const registrationNote = $derived(
		registrations?.asterisk === 'off'
			? t('extensions.reg_asterisk_off')
			: registrations?.asterisk === 'disconnected'
				? t('extensions.reg_asterisk_down')
				: ''
	);

	const deviceColumns = $derived<Column<Device>[]>([
		{ id: 'name', label: t('extensions.device_name'), cell: deviceNameCell, minWidth: '12rem' },
		{ id: 'user', label: t('extensions.cred_username'), cell: deviceUserCell, class: 'col-nowrap' },
		{ id: 'transport', label: t('extensions.device_transport'), cell: transportCell, class: 'col-nowrap' },
		{
			id: 'registration',
			label: t('extensions.col_registration'),
			cell: registrationCell,
			class: 'col-nowrap'
		},
		...(canEditDevices
			? [
					{
						id: 'actions',
						label: t('extensions.actions'),
						labelHidden: true,
						cell: deviceActions,
						align: 'actions' as const
					}
				]
			: [])
	]);
	const didColumns = $derived<Column<DID>[]>([
		{ id: 'number', label: t('extensions.col_number'), cell: didNumberCell, class: 'col-nowrap' },
		{ id: 'name', label: t('extensions.col_name'), cell: didNameCell }
	]);
</script>

{#snippet personFact()}
	{#if extension?.account_id && can('account.view')}
		<a href={link(`/admin/people/users/${encodeURIComponent(extension.account_id)}`)}
			>{extension.account_name}</a
		>
	{:else if extension?.account_id}
		{extension.account_name}
	{:else}
		<Empty word={t('extensions.no_person')} />
	{/if}
{/snippet}
{#snippet callerFact()}<bdi dir="ltr">{extension?.outbound_caller_id}</bdi>{/snippet}
{#snippet emergencyFact()}<bdi dir="ltr">{extension?.emergency_caller_id}</bdi>{/snippet}
{#snippet statusFact()}<Status
		tone={extension?.enabled ? 'good' : 'neutral'}
		label={extension?.enabled ? t('extensions.status_on') : t('extensions.status_off')}
	/>{/snippet}

{#snippet deviceNameCell(d: Device)}
	<span class="cell-line">{d.name}</span>
	{#if d.client_kind}
		<!-- A browser or app of the person (docs/own-devices.md) -->
		<span class="cell-sub">{t(kindKey(d))}</span>
		{#if d.last_seen_at}<span class="cell-sub"
				>{t('own_devices.last_seen', { time: formatDateTime(d.last_seen_at) })}</span
			>{/if}
	{:else if d.name !== t(DEVICE_KIND_KEY[d.kind])}<span class="cell-sub">{t(DEVICE_KIND_KEY[d.kind])}</span
		>{/if}
{/snippet}
{#snippet deviceUserCell(d: Device)}<ValueCopy
		value={d.sip_username}
		label={t('extensions.cred_username')}
	/>{/snippet}
{#snippet transportCell(d: Device)}{t(TRANSPORT_KEY[d.transport])}{/snippet}
{#snippet registrationCell(d: Device)}{#if d.enabled}{@const r = REGISTRATION[stateOf(d)]}<Status
			tone={r.tone}
			label={t(r.key)}
		/>{:else}<Status tone="neutral" label={t('extensions.device_off')} />{/if}{/snippet}
{#snippet deviceActions(d: Device)}
	<MenuButton kebab label={t('extensions.device_actions', { name: d.name })}>
		<MenuItem
			class="act-show-password"
			icon={ICONS.view}
			haspopup="dialog"
			onselect={() => void showPassword(d)}>{t('extensions.show_password_menu')}</MenuItem
		>
		<MenuItem
			class="act-new-password"
			icon={ICONS.password}
			haspopup="dialog"
			onselect={() => void regenerate(d)}>{t('extensions.new_password_menu')}</MenuItem
		>
		<MenuItem
			class="act-edit-device"
			icon={ICONS.edit}
			haspopup="dialog"
			onselect={() => (deviceDialog = { device: d })}>{t('extensions.edit_menu')}</MenuItem
		>
		{#if d.enabled}
			<MenuItem
				class="act-disable-device"
				icon={ICONS.disable}
				onselect={() => void setDeviceEnabled(d, false)}>{t('extensions.device_disable_menu')}</MenuItem
			>
		{:else}
			<MenuItem class="act-enable-device" icon={ICONS.enable} onselect={() => void setDeviceEnabled(d, true)}
				>{t('extensions.enable')}</MenuItem
			>
		{/if}
		<MenuDivider />
		<MenuItem class="act-delete-device" icon={ICONS.delete} danger onselect={() => void removeDevice(d)}
			>{t('extensions.delete_menu')}</MenuItem
		>
	</MenuButton>
{/snippet}
{#snippet didNumberCell(d: DID)}<bdi dir="ltr">{d.number}</bdi>{/snippet}
{#snippet didNameCell(d: DID)}{#if d.name}{d.name}{:else}<Empty />{/if}{/snippet}

{#if !allowed}
	<NoAccess />
{:else if notFound}
	<div class="page">
		<div class="page-head"><h1>{t('extensions.not_found_title')}</h1></div>
		<p>{t('extensions.not_found')}</p>
		<p>
			<Button href={link('/admin/devices/rooms')} icon={ICONS.open}>{t('extensions.back_to_list')}</Button>
		</p>
	</div>
{:else if loadError}
	<div class="page"><States kind="error" message={loadError} onretry={() => void load()} /></div>
{:else if !extension}
	<div class="page"><States kind="loading" message={t('extensions.loading_one')} /></div>
{:else}
	<div class="page extension-page">
		<div class="page-head">
			<h1><span class="ext-number">{extension.number}</span> {extension.name}</h1>
			<div class="page-actions">
				{#if canEdit}
					<Button class="edit-extension" variant="primary" icon={ICONS.edit} onclick={() => (editing = true)}
						>{t('extensions.edit')}</Button
					>
				{/if}
				<MenuButton class="more-actions" label={t('extensions.more')}>
					<MenuItem class="act-plan" icon={ICONS.details} href={link('/admin/devices/rooms/plan')}
						>{t('extensions.plan_menu')}</MenuItem
					>
					{#if canAudit}
						<MenuItem
							class="act-audit"
							icon={ICONS.history}
							href={link(
								`/admin/settings/logs?target_type=extension&target_id=${encodeURIComponent(extension.id)}`
							)}>{t('extensions.audit_menu')}</MenuItem
						>
					{/if}
				</MenuButton>
			</div>
		</div>

		<div class="page-cols">
			<div class="page-main">
				<section class="section" aria-labelledby="ext-facts-title">
					<h2 id="ext-facts-title">{t('extensions.facts_title')}</h2>
					<Facts items={facts} />
				</section>

				{#if !extension.account_id}<DoorSection {extension} />{/if}

				{#if canDevices}
					<section class="section" id="devices" aria-labelledby="ext-devices-title">
						<div class="section-head">
							<h2 id="ext-devices-title">{t('extensions.devices_title')}</h2>
							{#if canEditDevices}
								<Button
									class="add-device"
									size="sm"
									icon={ICONS.add}
									onclick={() => (deviceDialog = { device: null })}>{t('extensions.device_add')}</Button
								>
							{/if}
						</div>
						<p class="section-note">{t('extensions.devices_note')}</p>
						{#if registrationNote}<p class="section-note reg-note">{registrationNote}</p>{/if}
						<LiveStatus />
						<div class="devices-table">
							<Table
								rows={devices}
								columns={deviceColumns}
								key={(d) => d.id}
								label={t('extensions.devices_title')}
								loading={devicesLoading && !devices.length}
								loadingText={t('extensions.devices_loading')}
								error={devicesError}
								onretry={() => void loadDevices()}
								emptyText={t('extensions.devices_empty')}
							/>
						</div>
					</section>
				{/if}

				{#if canDIDs}
					<section class="section" id="dids" aria-labelledby="ext-dids-title">
						<h2 id="ext-dids-title">{t('extensions.dids_title')}</h2>
						<p class="section-note">{t('extensions.dids_note')}</p>
						<Table
							rows={dids}
							columns={didColumns}
							key={(d) => d.id}
							label={t('extensions.dids_title')}
							error={didsError}
							onretry={() => void loadDIDs()}
							emptyText={t('extensions.dids_empty')}
						/>
					</section>
				{/if}

				{#if canEdit || canDelete}
					<DangerZone
						title={t('extensions.danger_title')}
						rows={[
							...(canEdit
								? [
										extension.enabled
											? {
													title: t('extensions.disable'),
													consequence: t('extensions.disable_consequence'),
													action: t('extensions.disable_menu'),
													busy: busy === 'status',
													onclick: () => void setEnabled(false)
												}
											: {
													title: t('extensions.enable'),
													consequence: t('extensions.enable_consequence'),
													action: t('extensions.enable'),
													busy: busy === 'status',
													onclick: () => void setEnabled(true)
												}
									]
								: []),
							...(canDelete
								? [
										{
											title: t('extensions.delete'),
											consequence: t('extensions.delete_consequence'),
											action: t('extensions.delete_menu'),
											busy: busy === 'delete',
											onclick: () => void remove()
										}
									]
								: [])
						]}
					/>
				{/if}
			</div>
		</div>
	</div>

	{#if editing}
		<ExtensionSheet
			{extension}
			{departments}
			onclose={() => (editing = false)}
			onsaved={(x) => {
				extension = x;
				void loadDIDs();
			}}
		/>
	{/if}
	{#if deviceDialog}
		<DeviceDialog
			extensionId={extension.id}
			device={deviceDialog.device}
			onclose={() => (deviceDialog = null)}
			oncreated={(secret) => {
				deviceDialog = null;
				credentials = { secret, reason: 'new' };
				toast.success(t('extensions.device_added', { name: secret.name }));
				void loadDevices();
				void load();
			}}
			onsaved={() => void loadDevices()}
		/>
	{/if}
	{#if credentials}
		<CredentialsDialog
			secret={credentials.secret}
			reason={credentials.reason}
			onclose={() => (credentials = null)}
		/>
	{/if}
	<StepUpHost />
{/if}

<style>
	.section p {
		margin: 0;
	}
	.section-note {
		margin-block-end: var(--space-3);
	}
	.ext-number {
		font-variant-numeric: tabular-nums;
	}
	.devices-table :global(.cell-line) {
		display: block;
	}
	.devices-table :global(.cell-sub) {
		display: block;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.devices-table :global(td.col-nowrap) {
		white-space: nowrap;
	}
</style>
