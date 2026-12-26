<!--
  Where the phones are and who is told when somebody dials an emergency
  number: the main office, every site, and single phones elsewhere
  (GET /api/emergency/places, trunk.edit from a system role). The people are
  called and get a message in the app, the addresses get a mail. A place in
  the United States that lacks one of them is named (47 CFR 9.16).
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import {
		getEmergencyPlaces,
		setEmergencyPhonePlace,
		setEmergencyPlace,
		type Emergency,
		type EmergencyLocation,
		type EmergencyPhone,
		type EmergencyPlace,
		type EmergencyPlaces
	} from '#lib/api/callrules.ts';
	import { listDevices, type Device } from '#lib/api/extensions.ts';
	import { allExtensions, type ExtensionChoice } from '#lib/api/ringgroups.ts';
	import { siteCountries } from '#lib/api/sites.ts';
	import type { Trunk } from '#lib/api/trunks.ts';
	import { compareText, formatWords, regionName } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { joinParts } from '#lib/i18n/parts.ts';
	import MemberList from '#lib/ringgroups/MemberList.svelte';
	import { label, type MemberItem } from '#lib/ringgroups/groups.ts';
	import Button from '#lib/ui/Button.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import Empty from '#lib/ui/Empty.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Select from '#lib/ui/Select.svelte';
	import States from '#lib/ui/States.svelte';
	import Table from '#lib/ui/Table.svelte';
	import Textarea from '#lib/ui/Textarea.svelte';
	import { createForm } from '#lib/ui/form.svelte.ts';
	import type { Column } from '#lib/ui/table.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import {
		NO_LOCATION,
		addressOk,
		addressText,
		incompleteInUS,
		mailLines,
		noAddress,
		trimmed,
		wrongMail
	} from './places.ts';

	let { emergency, trunks }: { emergency: Emergency; trunks: Trunk[] } = $props();

	let data = $state.raw<EmergencyPlaces | null>(null);
	let loadError = $state('');
	let extensions = $state.raw<ExtensionChoice[]>([]);
	let countries = $state.raw<string[]>([]);

	async function load() {
		try {
			data = await getEmergencyPlaces();
			loadError = '';
		} catch (err) {
			// A role for one department sees the page without this section
			const status = (err as { status?: number }).status;
			loadError = status === 403 ? '' : t('callrules.emergency_failed');
		}
	}
	$effect(() => {
		untrack(() => void load());
		const ctrl = new AbortController();
		allExtensions(ctrl.signal).then(
			(list) => (extensions = list),
			() => {}
		);
		siteCountries(ctrl.signal).then(
			(c) => (countries = [c.server_country, ...c.items.map((x) => x.country)]),
			() => {}
		);
		return () => ctrl.abort();
	});

	const nameOf = (p: EmergencyPlace) => p.name || t('callrules.place_main');
	const inside = (l: EmergencyLocation) => [
		l.floor && t('server.emergency_notice.floor', { floor: l.floor }),
		l.room && t('server.emergency_notice.room', { room: l.room })
	];
	const where = (l: EmergencyLocation) => joinParts([addressText(l), ...inside(l)]);
	const lacking = $derived(data ? incompleteInUS(data.places, emergency) : []);
	const noLine = $derived(
		!!data?.places.some((p) => p.location.country === 'US') &&
			trunks.length > 0 &&
			!trunks.some((x) => x.enabled && x.emergency_location)
	);
	const countryOptions = $derived([
		{ value: '', label: t('security.country_choose') },
		...[...new Set(['US', ...countries])]
			.map((c) => ({ value: c, label: regionName(c, c) }))
			.sort((a, b) => compareText(a.label, b.label))
	]);

	/* ── The address, for a place and for a phone ── */

	let editing = $state.raw<EmergencyPlace | null>(null);
	let phone = $state.raw<EmergencyPhone | 'new' | null>(null);

	const place = createForm({
		initial: { location: { ...NO_LOCATION }, people: [] as MemberItem[], mails: '' },
		validate: (v) => {
			const wrong = wrongMail(mailLines(v.mails));
			return {
				location: addressOk(v.location) ? undefined : t('callrules.place_address_invalid'),
				mails: wrong ? t('callrules.place_mail_invalid', { address: wrong }) : undefined
			};
		},
		submit: async (v) => {
			if (!editing) return;
			data = await setEmergencyPlace(editing.id, {
				location: noAddress(v.location) ? NO_LOCATION : trimmed(v.location),
				extension_ids: v.people.map((p) => p.id),
				addresses: mailLines(v.mails)
			});
			toast.success(t('callrules.place_saved', { name: nameOf(editing) }));
			editing = null;
		}
	});

	function edit(p: EmergencyPlace) {
		place.reset({
			location: { ...p.location },
			people: p.people.map((x) => ({ id: x.extension_id, number: x.number, name: x.name })),
			mails: p.addresses.join('\n')
		});
		editing = p;
	}

	let extension = $state('');
	let devices = $state.raw<Device[]>([]);
	const single = createForm({
		initial: { device_id: '', location: { ...NO_LOCATION } },
		validate: (v) => ({
			device_id: v.device_id ? undefined : t('hotdesk.device_required'),
			location: addressOk(v.location) ? undefined : t('callrules.place_address_invalid')
		}),
		submit: async (v) => {
			const l = trimmed(v.location);
			data = await setEmergencyPhonePlace(v.device_id, noAddress(l) ? { floor: l.floor, room: l.room } : l);
			phone = null;
		}
	});

	function editPhone(p: EmergencyPhone | 'new') {
		extension = '';
		devices = [];
		single.reset(
			p === 'new'
				? { device_id: '', location: { ...NO_LOCATION } }
				: { device_id: p.device_id, location: { ...p.location } }
		);
		phone = p;
	}

	async function pick(id: string) {
		extension = id;
		single.values.device_id = '';
		devices = id ? await listDevices(id).catch(() => []) : [];
		if (devices.length === 1) single.values.device_id = devices[0]?.id ?? '';
	}

	const columns = $derived<Column<EmergencyPlace>[]>([
		{ id: 'place', label: t('server.emergency_notice.place'), cell: nameCell, primary: true },
		{ id: 'address', label: t('callrules.place_address'), cell: addressCell },
		{ id: 'told', label: t('callrules.place_told'), cell: toldCell },
		{ id: 'actions', label: t('callrules.actions'), labelHidden: true, cell: editCell, align: 'actions' }
	]);
	const phoneColumns = $derived<Column<EmergencyPhone>[]>([
		{ id: 'phone', label: t('server.emergency_notice.phone'), cell: phoneCell, primary: true },
		{ id: 'address', label: t('callrules.place_address'), cell: phoneAddressCell },
		{ id: 'actions', label: t('callrules.actions'), labelHidden: true, cell: phoneEditCell, align: 'actions' }
	]);
</script>

{#snippet nameCell(p: EmergencyPlace)}{nameOf(p)}{/snippet}
{#snippet addressCell(p: EmergencyPlace)}{#if where(p.location)}{where(p.location)}{:else}<Empty
			word={t('callrules.place_address_none')}
		/>{/if}{/snippet}
{#snippet toldCell(p: EmergencyPlace)}{#if p.people.length + p.addresses.length}<span class="told"
			>{formatWords([...p.people.map(label), ...p.addresses])}</span
		>{:else}<Empty word={t('hotdesk.nobody')} />{/if}{/snippet}
{#snippet editCell(p: EmergencyPlace)}<Button
		size="sm"
		variant="ghost"
		icon={ICONS.edit}
		onclick={() => edit(p)}>{t('callrules.edit')}</Button
	>{/snippet}
{#snippet phoneCell(p: EmergencyPhone)}{joinParts([p.number, p.name])}{/snippet}
{#snippet phoneAddressCell(p: EmergencyPhone)}{where(p.location)}{/snippet}
{#snippet phoneEditCell(p: EmergencyPhone)}<Button
		size="sm"
		variant="ghost"
		icon={ICONS.edit}
		onclick={() => editPhone(p)}>{t('callrules.edit')}</Button
	>{/snippet}

{#snippet address(l: EmergencyLocation, error: string | undefined)}
	<div class="address">
		<Field label={t('callrules.place_house_number')} width="short">
			{#snippet children(f)}<Input {...f} bind:value={l.house_number} />{/snippet}
		</Field>
		<Field label={t('callrules.place_street')} {error}>
			{#snippet children(f)}<Input {...f} bind:value={l.street} />{/snippet}
		</Field>
		<Field label={t('callrules.place_postal_code')} width="short">
			{#snippet children(f)}<Input {...f} bind:value={l.postal_code} />{/snippet}
		</Field>
		<Field label={t('callrules.place_city')}>
			{#snippet children(f)}<Input {...f} bind:value={l.city} />{/snippet}
		</Field>
		<Field label={t('callrules.place_state')} width="short">
			{#snippet children(f)}<Input {...f} bind:value={l.state} />{/snippet}
		</Field>
		<Field label={t('callrules.country')}>
			{#snippet children(f)}<Select {...f} options={countryOptions} bind:value={l.country} />{/snippet}
		</Field>
		<Field label={t('callrules.place_floor')} width="short">
			{#snippet children(f)}<Input {...f} bind:value={l.floor} />{/snippet}
		</Field>
		<Field label={t('callrules.place_room')}>
			{#snippet children(f)}<Input {...f} bind:value={l.room} />{/snippet}
		</Field>
	</div>
{/snippet}

{#if loadError}
	<States kind="error" message={loadError} onretry={() => void load()} />
{:else if data}
	<section class="section" aria-labelledby="emergency-places-title">
		<h2 id="emergency-places-title">{t('callrules.place_title')}</h2>
		<p class="note">{t('callrules.place_note')}</p>
		{#if lacking.length}
			<Notice
				tone="warning"
				message={t('callrules.place_us_missing', { places: formatWords(lacking.map(nameOf)) })}
			/>
		{:else if noLine}
			<Notice tone="warning" message={t('callrules.place_us_line')} />
		{/if}
		<Table
			rows={data.places}
			{columns}
			key={(p) => p.id}
			label={t('callrules.place_title')}
			emptyText={t('callrules.place_address_none')}
		/>
		<h3>{t('callrules.place_phones_title')}</h3>
		<p class="note">{t('callrules.place_phones_note')}</p>
		{#if data.phones.length}
			<Table
				rows={data.phones}
				columns={phoneColumns}
				key={(p) => p.device_id}
				label={t('callrules.place_phones_title')}
				emptyText={t('callrules.place_address_none')}
			/>
		{/if}
		<div class="add">
			<Button icon="add" onclick={() => editPhone('new')}>{t('callrules.place_phone_add')}</Button>
		</div>
	</section>
{/if}

{#if editing}
	<Dialog title={nameOf(editing)} onclose={() => (editing = null)}>
		<form id={place.id} onsubmit={place.onsubmit} novalidate>
			{@render address(place.values.location, place.errors.location)}
			<h3>{t('callrules.place_told')}</h3>
			<MemberList
				ordered={false}
				bind:items={place.values.people}
				{extensions}
				label={t('callrules.place_told')}
				emptyText={t('hotdesk.nobody')}
				pickLabel={t('ring_groups.member_pick')}
			/>
			<div class="mails">
				<Field
					label={t('callrules.place_mails')}
					hint={t('callrules.place_mails_hint')}
					error={place.errors.mails}
				>
					{#snippet children(f)}<Textarea
							{...f}
							rows={2}
							placeholder={t('caller.fax.forward_placeholder')}
							bind:value={place.values.mails}
						/>{/snippet}
				</Field>
			</div>
			<FormStatus message={place.status.state === 'error' ? place.status.message : ''} tone="error" />
		</form>
		{#snippet footer()}
			<Button onclick={() => (editing = null)}>{t('common.cancel')}</Button>
			<Button variant="primary" type="submit" form={place.id} busy={place.busy}>{t('callrules.save')}</Button>
		{/snippet}
	</Dialog>
{/if}

{#if phone}
	{@const known = phone === 'new' ? null : phone}
	<Dialog
		title={known ? joinParts([known.number, known.name]) : t('callrules.place_phone_add')}
		onclose={() => (phone = null)}
	>
		<form id={single.id} onsubmit={single.onsubmit} novalidate>
			{#if !known}
				<Field
					label={t('callrules.kind_extension')}
					error={devices.length > 1 ? undefined : single.errors.device_id}
				>
					{#snippet children(f)}<Select
							{...f}
							options={[
								{ value: '', label: t('ring_groups.member_pick') },
								...extensions.map((x) => ({ value: x.id, label: label(x) }))
							]}
							bind:value={() => extension, (id) => void pick(id)}
						/>{/snippet}
				</Field>
				{#if devices.length > 1}
					<Field label={t('server.emergency_notice.phone')} error={single.errors.device_id}>
						{#snippet children(f)}<Select
								{...f}
								options={[
									{ value: '', label: t('hotdesk.device_required') },
									...devices.map((d) => ({ value: d.id, label: d.name }))
								]}
								bind:value={single.values.device_id}
							/>{/snippet}
					</Field>
				{/if}
			{/if}
			{@render address(single.values.location, single.errors.location)}
			<FormStatus message={single.status.state === 'error' ? single.status.message : ''} tone="error" />
		</form>
		{#snippet footer()}
			{#if known}<Button
					variant="ghost"
					onclick={() => {
						single.values.location = { ...NO_LOCATION };
						single.submit();
					}}>{t('settings_ui.remove')}</Button
				>{/if}
			<Button onclick={() => (phone = null)}>{t('common.cancel')}</Button>
			<Button variant="primary" type="submit" form={single.id} busy={single.busy}
				>{t('callrules.save')}</Button
			>
		{/snippet}
	</Dialog>
{/if}

<style>
	.note {
		margin: 0 0 var(--space-3);
		color: var(--text-muted);
		font-size: var(--text-sm);
		max-width: var(--measure);
	}
	h3 {
		margin: var(--space-5) 0 var(--space-2);
		font-size: var(--text-md, 15px);
	}
	/* A long mail address breaks, so the row's button stays in reach on a phone */
	.told {
		overflow-wrap: anywhere;
	}
	.add {
		display: flex;
		margin-block-start: var(--space-3);
	}
	.mails {
		margin-block-start: var(--space-4);
	}
	.address {
		display: grid;
		grid-template-columns: auto minmax(0, 1fr);
		column-gap: var(--space-3);
	}
</style>
