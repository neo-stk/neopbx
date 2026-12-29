<!--
  Add a desk phone or change one. Adding: the vendor, then the model with
  what it can do (lines, keys, expansion modules, codecs, TLS, SRTP, the
  device certificate), the MAC address typed or from a barcode scanner
  (readMAC takes the address out of what the scanner sends), and the
  extension whose device the phone uses: one of its desk phone devices, or
  a new desk phone device the server makes with the phone in one request
  (POST /api/phones with new_device), so a refused phone leaves no device
  behind. Editing changes the model, the MAC address, the device and
  the phone's own settings (PATCH /api/phones/{id}).
  A phone with a device and a move to another device open the window that
  hands out the SIP password, so a browser session proves the password
  first (withStepUp, StepUpHost on the page; #579).
  Another phone (any model NeoPBX does not provision) needs only the
  extension and a name: the sheet makes a desk phone device
  (POST /api/devices, a step-up first as on a person's page) and hands its
  SIP login to onbyhand, whose page shows what to type into the phone.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import {
		createPhone,
		listExtensions,
		updatePhone,
		type DiscoveredPhone,
		type Extension,
		type Phone,
		type PhoneModel,
		type PhoneVendor
	} from '#lib/api/phones.ts';
	import { createDevice, type DeviceSecret } from '#lib/api/extensions.ts';
	import { getDeviceKeys, type DeviceKey } from '#lib/api/presence.ts';
	import KeysPast from './KeysPast.svelte';
	import { ExtensionDevices } from './extension-devices.svelte.ts';
	import MacScanner from './MacScanner.svelte';
	import { barcodeFormats } from './barcode.ts';
	import { StepUpCancelled, withStepUp } from '#lib/people/step-up.svelte.ts';
	import { formatNumber, regionName, timeZones } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import ChoiceList from '#lib/ui/ChoiceList.svelte';
	import Disclosure from '#lib/ui/Disclosure.svelte';
	import Facts, { type Fact } from '#lib/ui/Facts.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormSection from '#lib/ui/FormSection.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import Switch from '#lib/ui/Switch.svelte';
	import Textarea from '#lib/ui/Textarea.svelte';
	import { createForm } from '#lib/ui/form.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ApiError } from '#lib/api/client.ts';
	import { ownSettingsOf, readPaging, wholeFrom, withOwnSettings } from './own-settings.ts';
	import { readMAC, TONE_COUNTRIES } from './phones.ts';

	interface Props {
		/** null adds a phone */
		phone: Phone | null;
		/** A phone found on the network: the sheet starts with its vendor, model and MAC */
		found?: DiscoveredPhone | null;
		models: readonly PhoneModel[];
		vendors: readonly PhoneVendor[];
		onclose: () => void;
		onsaved: (phone: Phone) => void;
		/** Another phone was added, to be set up by hand: its device with the SIP login */
		onbyhand?: (secret: DeviceSecret) => void;
		/** The phone changed meanwhile (412): load it again */
		onstale?: () => void;
	}

	let {
		phone: currentPhone,
		found = null,
		models,
		vendors,
		onclose,
		onsaved,
		onbyhand,
		onstale
	}: Props = $props();
	const phone = untrack(() => currentPhone);
	/** The vendor choice of a phone NeoPBX does not provision */
	const OTHER = 'other';
	const adding = phone === null;

	let extensions = $state.raw<Extension[]>([]);
	let extensionsError = $state(false);

	$effect(() => {
		const ctrl = new AbortController();
		listExtensions(ctrl.signal).then(
			(list) => (extensions = list),
			() => (extensionsError = true)
		);
		return () => ctrl.abort();
	});

	/** What the camera can read here; the button shows only where it can (#433) */
	let scanFormats = $state.raw<string[]>([]);
	let scanning = $state(false);
	void barcodeFormats().then((f) => (scanFormats = f));

	/** The catalogue's vendor of the found phone: its model's, else by its name */
	function foundVendor(): string | undefined {
		if (!found) return undefined;
		const name = found.vendor.toLowerCase();
		return (
			models.find((m) => m.id === found.model_id)?.vendor ??
			vendors.find((v) => v.id === name || v.name.toLowerCase() === name)?.id
		);
	}

	/** The phone's own settings a model takes from its file */
	const carriedBy = (model: string): readonly string[] => models.find((m) => m.id === model)?.settings ?? [];

	const form = createForm({
		initial: untrack(() => ({
			vendor: phone?.vendor ?? foundVendor() ?? vendors[0]?.id ?? '',
			model: phone?.model ?? found?.model_id ?? '',
			mac: phone?.mac ?? found?.mac ?? '',
			extension: '',
			name: '',
			device_choice: 'existing' as 'existing' | 'new',
			device: phone?.device_id ?? '',
			language: phone?.settings.language ?? '',
			time_zone: phone?.settings.time_zone ?? '',
			country: phone?.settings.country ?? '',
			vlan_id: phone ? String(phone.settings.vlan_id || '') : '',
			...ownSettingsOf(phone?.settings)
		})),
		validate: (v) => {
			const carries = carriedBy(v.model);
			return {
				model: v.vendor === OTHER || v.model ? undefined : t('phones.model_required'),
				mac: v.vendor === OTHER || readMAC(v.mac) ? undefined : t('phones.mac_invalid'),
				name: v.vendor === OTHER && !v.name.trim() ? t('phones.name_required') : undefined,
				extension: adding && !v.extension ? t('phones.extension_required') : undefined,
				device:
					v.extension &&
					v.vendor !== OTHER &&
					v.device_choice === 'existing' &&
					!devices.has(v.extension, v.device)
						? t('phones.device_required')
						: undefined,
				vlan_id:
					v.vlan_id && !(/^\d{1,4}$/.test(v.vlan_id) && Number(v.vlan_id) <= 4094)
						? t('phones.vlan_invalid')
						: undefined,
				phonebook_hours:
					carries.includes('phonebook') &&
					v.phonebook_url.trim() &&
					v.phonebook_hours !== ownSettingsOf(phone?.settings).phonebook_hours &&
					!wholeFrom(v.phonebook_hours, 1, 360)
						? t('phones.phonebook_refresh_invalid')
						: undefined,
				syslog_port:
					carries.includes('syslog') && v.syslog_host.trim() && !wholeFrom(v.syslog_port, 1, 65535)
						? t('backups.port_invalid')
						: undefined,
				paging: carries.includes('paging') && !readPaging(v.paging) ? t('phones.paging_invalid') : undefined
			};
		},
		submit: async (v) => {
			if (adding && v.vendor === OTHER) {
				let made: DeviceSecret;
				try {
					made = await withStepUp(() =>
						createDevice({ extension_id: v.extension, name: v.name.trim(), kind: 'desk_phone' })
					);
				} catch (err) {
					if (err instanceof StepUpCancelled) return;
					throw err;
				}
				toast.success(t('phones.byhand_added_done', { name: made.name }));
				onbyhand?.(made);
				onclose();
				return;
			}
			const mac = readMAC(v.mac) ?? '';
			const settings = {
				...withOwnSettings(phone?.settings ?? {}, v, carriedBy(v.model)),
				language: v.language,
				time_zone: v.time_zone,
				country: v.country,
				vlan_id: v.vlan_id ? Number(v.vlan_id) : 0
			};
			if (adding) {
				const device =
					v.device_choice === 'new'
						? {
								new_device: {
									extension_id: v.extension,
									name: t('phones.new_device_name', { model: selectedModel?.name ?? v.model })
								}
							}
						: { device_id: v.device };
				let created: Phone;
				try {
					created = await withStepUp(() => createPhone({ mac, model: v.model, ...device, settings }));
				} catch (err) {
					if (err instanceof StepUpCancelled) return;
					throw err;
				}
				toast.success(t('phones.added_done', { mac: created.mac }));
				onsaved(created);
				onclose();
				return;
			}
			if (!phone) return;
			const id = phone.id;
			const version = phone.updated_at;
			const input = {
				mac,
				model: v.model,
				...(v.device && v.device !== phone.device_id ? { device_id: v.device } : {}),
				settings
			};
			let saved: Phone;
			try {
				saved = await withStepUp(() => updatePhone(id, input, version));
			} catch (err) {
				if (err instanceof StepUpCancelled) return;
				if (err instanceof ApiError && err.code === 'changed_meanwhile') {
					// Someone else changed the phone meanwhile: show what holds now (#1247)
					toast.info(t('phones.changed_meanwhile'));
					onstale?.();
					onclose();
					return;
				}
				throw err;
			}
			if (saved.redirect_error) toast.error(t('phones.redirect_out_of_step'));
			else toast.success(t('phones.saved_done', { mac: saved.mac }));
			if (saved.device_id !== phone.device_id && saved.handsets?.length)
				toast.info(t('phones.base_device_changed'));
			onsaved(saved);
			onclose();
		}
	});

	// The extension's devices, for picking one; without an extension a phone keeps its device
	const devices: ExtensionDevices = new ExtensionDevices(() => form.values.extension, {
		picked: () => (form.values.device = form.values.extension ? '' : (phone?.device_id ?? '')),
		loaded: (list) => {
			form.values.device = list[0]?.id ?? '';
			if (adding && !list.length) form.values.device_choice = 'new';
		}
	});

	const vendorOptions = $derived([
		...vendors.map((v) => ({ value: v.id, label: v.name })),
		...(adding ? [{ value: OTHER, label: t('phones.vendor_other') }] : [])
	]);
	const other = $derived(adding && form.values.vendor === OTHER);
	const modelOptions = $derived([
		{ value: '', label: t('phones.model_pick') },
		...models.filter((m) => m.vendor === form.values.vendor).map((m) => ({ value: m.id, label: m.name }))
	]);
	const selectedModel = $derived(models.find((m) => m.id === form.values.model) ?? null);

	const carries = $derived(carriedBy(form.values.model));
	const priorityOptions = $derived(
		Array.from({ length: 8 }, (_, i) => ({ value: String(i), label: formatNumber(i) }))
	);
	const syslogTransports = $derived([
		{ value: 'udp', label: t('phones.transport_udp') },
		{ value: 'tcp', label: t('phones.transport_tcp') },
		{ value: 'tls', label: t('phones.transport_tls') }
	]);
	const syslogLevels = $derived([
		{ value: '3', label: t('phones.syslog_errors') },
		{ value: '4', label: t('phones.syslog_warnings') },
		{ value: '6', label: t('phones.syslog_info') },
		{ value: '7', label: t('phones.syslog_debug') }
	]);
	const transferOptions = $derived([
		{ value: '', label: t('phones.key_transfer_server') },
		{ value: 'blind', label: t('phones.key_transfer_blind') },
		{ value: 'attended', label: t('phones.key_transfer_attended') }
	]);
	/** A section with an error opens, so the error is not hidden */
	let moreOpen = $state(false);
	$effect(() => {
		if (form.errors.phonebook_hours || form.errors.syslog_port || form.errors.paging) moreOpen = true;
	});

	// The keys of the device the phone uses, to say which the model will
	// not show (#1151); a new device has none
	let deviceKeys = $state.raw<DeviceKey[]>([]);
	$effect(() => {
		const dev = adding && form.values.device_choice === 'new' ? '' : form.values.device;
		deviceKeys = [];
		if (!dev || form.values.vendor === OTHER) return;
		const ctrl = new AbortController();
		getDeviceKeys(dev, ctrl.signal).then(
			(k) => (deviceKeys = k.keys),
			() => (deviceKeys = [])
		);
		return () => ctrl.abort();
	});
	const selectedVendor = $derived(vendors.find((v) => v.id === form.values.vendor) ?? null);
	const extensionOptions = $derived([
		{ value: '', label: t('phones.extension_pick') },
		...extensions.map((e) => ({
			value: e.id,
			label: t('phones.extension_line', { number: e.number, name: e.name })
		}))
	]);
	const deviceOptions = $derived(devices.list.map((d) => ({ value: d.id, label: d.name })));
	const languageOptions = $derived([
		{ value: '', label: t('phones.language_default') },
		...(session.raw?.lang.available ?? []).map((l) => ({ value: l.code, label: l.native }))
	]);
	const zoneOptions = $derived(
		timeZones({ none: t('phones.zone_default'), current: phone?.settings.time_zone })
	);
	const toneOptions = $derived([
		{ value: '', label: t('phones.tones_default') },
		...[...new Set([...TONE_COUNTRIES, ...(phone?.settings.country ? [phone.settings.country] : [])])]
			.map((c) => ({ value: c, label: regionName(c, c) }))
			.sort((a, b) => a.label.localeCompare(b.label))
	]);
	const macPreview = $derived(readMAC(form.values.mac));

	const capabilities = $derived<Fact[]>(
		selectedModel
			? [
					{ label: t('phones.cap_lines'), value: formatNumber(selectedModel.lines) },
					{ label: t('phones.cap_keys'), value: formatNumber(selectedModel.line_keys) },
					{
						label: t('phones.cap_expansion'),
						value: selectedModel.expansion
							? t('phones.cap_expansion_value', {
									name: selectedModel.expansion.name,
									modules: formatNumber(selectedModel.expansion.modules),
									keys: formatNumber(selectedModel.expansion.keys)
								})
							: '',
						empty: t('phones.cap_none')
					},
					{ label: t('phones.cap_codecs'), value: selectedModel.codecs.join(', ') },
					{ label: t('phones.cap_tls'), value: selectedModel.tls_versions.join(', ') },
					{ label: t('phones.cap_srtp'), value: selectedModel.srtp ? t('phones.yes') : t('phones.no') },
					{
						label: t('phones.cap_certificate'),
						value: selectedVendor?.client_certificate
							? t('phones.cap_certificate_checked')
							: t('phones.cap_certificate_none')
					}
				]
			: []
	);

	const deviceChoices = $derived([
		{
			value: 'existing' as const,
			title: t('phones.device_existing'),
			description: t('phones.device_existing_hint')
		},
		{ value: 'new' as const, title: t('phones.device_new'), description: t('phones.device_new_hint') }
	]);
</script>

<Sheet
	class="phone-sheet"
	title={adding ? t('phones.add_title') : t('phones.edit_title', { mac: phone?.mac ?? '' })}
	status={form.status.message}
	statusTone={form.status.state === 'error' ? 'error' : 'neutral'}
	beforeclose={() => !form.busy}
	{onclose}
>
	<form id={form.id} onsubmit={form.onsubmit} novalidate>
		<FormSection title={t('phones.section_model')}>
			<Field label={t('phones.vendor')} width="medium">
				{#snippet children(f)}<Select
						{...f}
						options={vendorOptions}
						bind:value={form.values.vendor}
						onchange={() => (form.values.model = '')}
					/>{/snippet}
			</Field>
			{#if other}
				<p class="mac-read">{t('phones.byhand_hint')}</p>
			{:else}
				<Field label={t('phones.model')} error={form.errors.model} width="medium" required>
					{#snippet children(f)}<Select
							{...f}
							options={modelOptions}
							bind:value={form.values.model}
						/>{/snippet}
				</Field>
				{#if selectedModel}
					<div class="capabilities">
						<Facts items={capabilities} label={t('phones.capabilities', { model: selectedModel.name })} />
					</div>
					<KeysPast keys={deviceKeys} model={selectedModel} />
				{/if}
			{/if}
		</FormSection>
		{#if !other}
			<FormSection title={t('phones.section_mac')}>
				<Field
					label={t('phones.mac')}
					hint={t('phones.mac_hint')}
					error={form.errors.mac}
					width="medium"
					required
				>
					{#snippet children(f)}<Input
							{...f}
							class="mono"
							autocomplete="off"
							spellcheck="false"
							data-autofocus
							bind:value={form.values.mac}
						/>{/snippet}
				</Field>
				{#if scanFormats.length}
					<div><Button size="sm" onclick={() => (scanning = true)}>{t('phones.scan_camera')}</Button></div>
				{/if}
				{#if macPreview && macPreview !== form.values.mac.trim().toLowerCase()}
					<p class="mac-read">{t('phones.mac_read', { mac: macPreview })}</p>
				{/if}
			</FormSection>
		{/if}
		<FormSection title={t('phones.section_device')}>
			{#if extensionsError}
				<p class="mac-read">{t('phones.extensions_failed')}</p>
			{/if}
			<Field label={t('phones.extension')} error={form.errors.extension} required={adding}>
				{#snippet children(f)}<Select
						{...f}
						options={extensionOptions}
						bind:value={form.values.extension}
					/>{/snippet}
			</Field>
			{#if other}
				<Field label={t('phones.byhand_name')} error={form.errors.name} width="medium" required>
					{#snippet children(f)}<Input
							{...f}
							autocomplete="off"
							placeholder={t('phones.byhand_name_placeholder')}
							bind:value={form.values.name}
						/>{/snippet}
				</Field>
			{:else if adding && form.values.extension}
				<ChoiceList
					type="radio"
					label={t('phones.section_device')}
					name="phone-device-choice"
					choices={deviceChoices}
					bind:value={form.values.device_choice}
				/>
			{/if}
			{#if !other && form.values.extension && form.values.device_choice === 'existing' && devices.failed}
				<p class="mac-read" role="alert">{t('extensions.devices_failed')}</p>
				<div><Button size="sm" onclick={() => devices.retry()}>{t('errors.try_again')}</Button></div>
			{:else if !other && form.values.extension && form.values.device_choice === 'existing' && (deviceOptions.length || form.errors.device)}
				<Field label={t('phones.device')} error={form.errors.device}>
					{#snippet children(f)}<Select
							{...f}
							options={deviceOptions}
							bind:value={form.values.device}
						/>{/snippet}
				</Field>
			{:else if !adding && phone?.device_id}
				<p class="mac-read">
					{t('phones.device_now', {
						number: phone.extension_number,
						name: phone.extension_name,
						device: phone.device_name
					})}
				</p>
			{/if}
		</FormSection>
		{#if !other}
			<FormSection title={t('phones.section_own')}>
				<Field label={t('phones.language')} width="medium">
					{#snippet children(f)}<Select
							{...f}
							options={languageOptions}
							bind:value={form.values.language}
						/>{/snippet}
				</Field>
				<Field label={t('phones.time_zone')} width="host">
					{#snippet children(f)}<Select
							{...f}
							options={zoneOptions}
							bind:value={form.values.time_zone}
						/>{/snippet}
				</Field>
				<Field label={t('phones.tones')} width="medium">
					{#snippet children(f)}<Select
							{...f}
							options={toneOptions}
							bind:value={form.values.country}
						/>{/snippet}
				</Field>
				<Field
					label={t('phones.vlan')}
					hint={t('phones.vlan_hint')}
					error={form.errors.vlan_id}
					width="short"
				>
					{#snippet children(f)}<Input
							{...f}
							inputmode="numeric"
							bind:value={form.values.vlan_id}
						/>{/snippet}
				</Field>
			</FormSection>
			{#if carries.length}
				<Disclosure class="more-settings" title={t('phones.more_settings')} level={3} bind:open={moreOpen}>
					{#if moreOpen}<div class="more-fields">
							{#if carries.includes('key_transfer')}
								<Field label={t('phones.key_transfer')} width="host">
									{#snippet children(f)}<Select
											{...f}
											options={transferOptions}
											bind:value={form.values.key_transfer}
										/>{/snippet}
								</Field>
							{/if}
							{#if carries.includes('phonebook')}
								<Field label={t('phones.phonebook_url')} hint={t('phones.phonebook_url_hint')}>
									{#snippet children(f)}<Input
											{...f}
											autocomplete="off"
											spellcheck="false"
											type="url"
											bind:value={form.values.phonebook_url}
										/>{/snippet}
								</Field>
								{#if form.values.phonebook_url.trim()}
									<Field label={t('phones.phonebook_name')} width="medium">
										{#snippet children(f)}<Input
												{...f}
												autocomplete="off"
												spellcheck="false"
												bind:value={form.values.phonebook_name}
											/>{/snippet}
									</Field>
									<Field
										label={t('phones.phonebook_refresh')}
										error={form.errors.phonebook_hours}
										width="short"
									>
										{#snippet children(f)}<Input
												{...f}
												autocomplete="off"
												spellcheck="false"
												inputmode="numeric"
												bind:value={form.values.phonebook_hours}
											/>{/snippet}
									</Field>
								{/if}
							{/if}
							{#if carries.includes('firmware')}
								<Field label={t('phones.firmware_url')} hint={t('phones.firmware_url_hint')}>
									{#snippet children(f)}<Input
											{...f}
											autocomplete="off"
											spellcheck="false"
											type="url"
											bind:value={form.values.firmware_url}
										/>{/snippet}
								</Field>
								{#if form.values.firmware_url.trim()}
									<Field
										label={t('phones.firmware_version')}
										hint={t('phones.firmware_version_hint')}
										width="medium"
									>
										{#snippet children(f)}<Input
												{...f}
												autocomplete="off"
												spellcheck="false"
												bind:value={form.values.firmware_version}
											/>{/snippet}
									</Field>
								{/if}
							{/if}
							{#if carries.includes('syslog')}
								<Field label={t('phones.syslog_host')} width="host">
									{#snippet children(f)}<Input
											{...f}
											autocomplete="off"
											spellcheck="false"
											bind:value={form.values.syslog_host}
										/>{/snippet}
								</Field>
								{#if form.values.syslog_host.trim()}
									<Field label={t('phones.byhand_port')} error={form.errors.syslog_port} width="short">
										{#snippet children(f)}<Input
												{...f}
												autocomplete="off"
												spellcheck="false"
												inputmode="numeric"
												bind:value={form.values.syslog_port}
											/>{/snippet}
									</Field>
									<Field label={t('phones.manual_transport')} width="medium">
										{#snippet children(f)}<Select
												{...f}
												options={syslogTransports}
												bind:value={form.values.syslog_transport}
											/>{/snippet}
									</Field>
									<Field label={t('phones.syslog_level')} width="medium">
										{#snippet children(f)}<Select
												{...f}
												options={syslogLevels}
												bind:value={form.values.syslog_level}
											/>{/snippet}
									</Field>
								{/if}
							{/if}
							{#if carries.includes('vlan') && form.values.vlan_id.trim()}
								<Field label={t('phones.vlan_priority')} width="short">
									{#snippet children(f)}<Select
											{...f}
											options={priorityOptions}
											bind:value={form.values.vlan_priority}
										/>{/snippet}
								</Field>
							{/if}
							{#if carries.includes('lldp')}
								<Switch label={t('phones.lldp')} bind:checked={form.values.lldp} />
							{/if}
							{#if carries.includes('paging')}
								<Field label={t('phones.paging')} hint={t('phones.paging_hint')} error={form.errors.paging}>
									{#snippet children(f)}<Textarea
											{...f}
											rows={3}
											spellcheck="false"
											placeholder="239.1.1.1:5000"
											bind:value={form.values.paging}
										/>{/snippet}
								</Field>
							{/if}
						</div>
					{/if}
				</Disclosure>
			{/if}
		{/if}
	</form>
	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" type="submit" form={form.id} busy={form.busy}
			>{adding ? t('phones.add') : t('phones.save')}</Button
		>
	{/snippet}
</Sheet>

{#if scanning}
	<MacScanner
		formats={scanFormats}
		onfound={(mac) => {
			form.values.mac = mac;
			scanning = false;
		}}
		onclose={() => (scanning = false)}
	/>
{/if}

<style>
	.more-fields {
		display: grid;
		gap: var(--space-4);
		margin-block-start: var(--space-3);
	}
	.capabilities {
		margin-block-start: var(--space-2);
	}
	.mac-read {
		margin: 0;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
</style>
