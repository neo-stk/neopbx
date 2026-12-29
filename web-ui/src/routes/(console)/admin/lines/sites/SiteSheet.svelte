<!--
  Add a remote site or edit one (trunk.edit from a system role): its name,
  the department whose devices it may carry, its own country for emergency
  numbers and tones (P156), whether it is on, and the gateway's settings,
  which a connected gateway gets at once.
-->
<script lang="ts">
	import { allDepartments, type Department } from '#lib/api/departments.ts';
	import {
		createSite,
		listSites,
		siteCountries,
		updateSite,
		type Site,
		type SiteCountries,
		type SiteSettings
	} from '#lib/api/sites.ts';
	import { formatWords, regionName } from '#lib/i18n/format.ts';
	import { t, tn } from '#lib/i18n/i18n.svelte.ts';
	import { LOG_LEVEL_KEY, countryChange, settingsErrors } from '#lib/sites/sites.ts';
	import { can } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Field from '#lib/ui/Field.svelte';
	import { toE164 } from '#lib/trunks/trunks.ts';
	import FormSection from '#lib/ui/FormSection.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import Switch from '#lib/ui/Switch.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import { createForm } from '#lib/ui/form.svelte.ts';

	let {
		site,
		onclose,
		onsaved
	}: {
		site: Site | null;
		onclose: () => void;
		onsaved: (s: Site) => void;
	} = $props();

	// The sheet is made for one site and closed after a save.
	// svelte-ignore state_referenced_locally
	const initial = site;
	const isNew = !initial;
	const s = initial?.settings;

	const form = createForm({
		initial: {
			name: initial?.name ?? '',
			department_id: initial?.department_id ?? '',
			country: initial?.country ?? '',
			emergency_caller_id: initial?.emergency_caller_id ?? '',
			enabled: initial?.enabled ?? true,
			sip_port: String(s?.sip_port ?? 5060),
			media_ports: s?.media_ports ?? '20000-20999',
			provisioning_port: String(s?.provisioning_port ?? 3377),
			provisioning_http_port: String(s?.provisioning_http_port ?? 0),
			pnp: s?.pnp ?? false,
			log_level: (s?.log_level || 'info') as 'error' | 'info' | 'debug'
		},
		validate: (v) => {
			const e = settingsErrors(v, s?.media_ports);
			const text = (k?: string) => (k ? t(k) : undefined);
			return {
				name: v.name.trim() ? undefined : t('sites.name_required'),
				emergency_caller_id:
					v.emergency_caller_id.trim() && !toE164(v.emergency_caller_id)
						? t('callrules.caller_id_invalid')
						: undefined,
				sip_port: text(e.sip_port),
				media_ports: text(e.media_ports),
				provisioning_port: text(e.provisioning_port),
				provisioning_http_port: text(e.provisioning_http_port)
			};
		},
		submit: async (v) => {
			const settings: SiteSettings = {
				sip_port: Number(v.sip_port),
				media_ports: v.media_ports.replace(/\s/g, ''),
				provisioning_port: Number(v.provisioning_port),
				provisioning_http_port: Number(v.provisioning_http_port),
				pnp: v.pnp,
				log_level: v.log_level
			};
			const fields = {
				name: v.name.trim(),
				department_id: v.department_id,
				country: v.country,
				emergency_caller_id: v.emergency_caller_id.trim() ? (toE164(v.emergency_caller_id) ?? '') : '',
				enabled: v.enabled,
				settings
			};
			// A site moved into a department with sites takes their
			// country (P156b), also when the list came after the move.
			if (initial && fields.department_id !== (initial.department_id ?? '') && others.length) {
				fields.country = others[0]?.country ?? fields.country;
			}
			if (!(await confirmCountry(fields))) return;
			onsaved(initial ? await updateSite(initial.id, fields) : await createSite(fields));
		}
	});

	let departments = $state.raw<Department[]>([]);
	$effect(() => {
		if (!can('department.view')) return;
		const ctrl = new AbortController();
		allDepartments(ctrl.signal).then(
			(list) => (departments = list),
			() => {}
		);
		return () => ctrl.abort();
	});
	let countries = $state.raw<SiteCountries | null>(null);
	$effect(() => {
		const ctrl = new AbortController();
		siteCountries(ctrl.signal).then(
			(c) => (countries = c),
			() => {}
		);
		return () => ctrl.abort();
	});
	const countryOptions = $derived(
		countries
			? [
					{ value: '', label: t('sites.country_server', { country: regionName(countries.server_country) }) },
					...countries.items
						.filter((c) => c.country !== countries?.server_country)
						.map((c) => ({ value: c.country, label: regionName(c.country, c.country) }))
						.sort((a, b) => a.label.localeCompare(b.label))
				]
			: []
	);
	// Every site of a department has its country (P156a): the select sets
	// it for all of them, and a site moved into a department takes the
	// department's.
	let allSites = $state.raw<Site[]>([]);
	$effect(() => {
		const ctrl = new AbortController();
		listSites(ctrl.signal).then(
			(list) => (allSites = list),
			() => {}
		);
		return () => ctrl.abort();
	});
	const others = $derived(
		form.values.department_id
			? allSites.filter((x) => x.department_id === form.values.department_id && x.id !== initial?.id)
			: []
	);
	let lastDepartment = initial?.department_id ?? '';
	$effect(() => {
		const dep = form.values.department_id;
		if (dep === lastDepartment) return;
		lastDepartment = dep;
		form.values.country = others[0]?.country ?? (dep ? form.values.country : '');
	});
	const countryHint = $derived.by(() => {
		const parts = [t('sites.country_hint')];
		if (others.length) {
			parts.push(
				t('sites.country_applies', {
					sites: formatWords([form.values.name.trim() || t('sites.this_site'), ...others.map((x) => x.name)])
				})
			);
		}
		const known = countries;
		const picked = known?.items.find((c) => c.country === form.values.country);
		if (known && picked && form.values.country) {
			const shared = picked.emergency_numbers.filter((n) => known.server_emergency_numbers.includes(n));
			parts.push(
				shared.length
					? tn('lines.emergency_site_down_one', 'lines.emergency_site_down_other', shared.length, {
							numbers: formatWords(shared),
							country: regionName(known.server_country, known.server_country)
						})
					: t('lines.emergency_site_down_none')
			);
		}
		return parts.join(' ');
	});
	// Before a save that changes the country of sites, the sheet names
	// them and the emergency numbers their phones gain or lose (P156b,
	// P156c).
	async function confirmCountry(fields: {
		name: string;
		country: string;
		department_id: string;
	}): Promise<boolean> {
		const change = countryChange(countries, initial, fields, others);
		if (!change || !countries) return true;
		const country = change.country || countries.server_country;
		const items = [];
		if (change.lost.length) {
			items.push(
				tn('sites.numbers_lost_one', 'sites.numbers_lost_other', change.lost.length, {
					numbers: formatWords(change.lost)
				})
			);
		}
		if (change.gained.length) {
			items.push(
				tn('sites.numbers_gained_one', 'sites.numbers_gained_other', change.gained.length, {
					numbers: formatWords(change.gained)
				})
			);
		}
		if (change.kind === 'move') {
			const department = fields.department_id
				? (departments.find((d) => d.id === fields.department_id)?.name ?? '')
				: t('sites.department_all');
			return confirm({
				title: t('sites.move_title', { name: fields.name, department }),
				message: t('sites.move_country', { name: fields.name, country: regionName(country, country) }),
				items,
				confirmLabel: t('sites.move_confirm')
			});
		}
		return confirm({
			title: t('sites.country_change_title', { country: regionName(country, country) }),
			message: tn('sites.country_change_sites_one', 'sites.country_change_sites_other', change.sites.length, {
				sites: formatWords(change.sites)
			}),
			items,
			confirmLabel: t('sites.country_change_confirm'),
			danger: change.lost.length > 0
		});
	}
	const departmentOptions = $derived([
		{ value: '', label: t('sites.department_all') },
		...departments.map((d) => ({ value: d.id, label: d.name }))
	]);
	const levels = $derived(
		(['error', 'info', 'debug'] as const).map((l) => ({ value: l, label: t(LOG_LEVEL_KEY[l]) }))
	);
</script>

<Sheet
	class="site-sheet"
	title={isNew ? t('sites.add') : t('sites.edit_title')}
	subtitle={initial?.name}
	status={form.status.message}
	statusTone={form.status.state === 'error' ? 'error' : 'neutral'}
	beforeclose={() => !form.busy}
	{onclose}
>
	<form id={form.id} onsubmit={form.onsubmit} novalidate>
		<Field label={t('sites.name')} hint={t('sites.name_hint')} error={form.errors.name} required>
			{#snippet children(f)}<Input
					{...f}
					data-autofocus
					maxlength={80}
					bind:value={form.values.name}
				/>{/snippet}
		</Field>
		{#if departments.length}
			<Field label={t('sites.department')} hint={t('sites.department_hint')} width="medium">
				{#snippet children(f)}<Select
						{...f}
						options={departmentOptions}
						bind:value={form.values.department_id}
					/>{/snippet}
			</Field>
		{/if}
		{#if countryOptions.length}
			<Field label={t('sites.country')} hint={countryHint} width="medium">
				{#snippet children(f)}<Select
						{...f}
						options={countryOptions}
						bind:value={form.values.country}
					/>{/snippet}
			</Field>
		{/if}
		<Field
			label={t('sites.emergency_caller_id')}
			hint={`${t('sites.emergency_caller_id_hint')} ${t('sites.emergency_by_assignment')}`}
			error={form.errors.emergency_caller_id}
			width="medium"
		>
			{#snippet children(f)}<Input
					{...f}
					inputmode="tel"
					placeholder="+49 30 23125000"
					bind:value={form.values.emergency_caller_id}
				/>{/snippet}
		</Field>
		{#if !isNew}
			<Switch label={t('sites.enabled')} hint={t('sites.enabled_hint')} bind:checked={form.values.enabled} />
		{/if}
		<FormSection title={t('sites.settings_title')}>
			<Field
				label={t('sites.sip_port')}
				hint={t('sites.sip_port_hint')}
				error={form.errors.sip_port}
				width="short"
			>
				{#snippet children(f)}<Input
						{...f}
						inputmode="numeric"
						maxlength={5}
						bind:value={form.values.sip_port}
					/>{/snippet}
			</Field>
			<Field
				label={t('sites.media_ports')}
				hint={t('sites.media_ports_hint')}
				error={form.errors.media_ports}
				width="medium"
			>
				{#snippet children(f)}<Input {...f} dir="ltr" bind:value={form.values.media_ports} />{/snippet}
			</Field>
			<Field
				label={t('sites.prov_port')}
				hint={t('sites.prov_port_hint')}
				error={form.errors.provisioning_port}
				width="short"
			>
				{#snippet children(f)}<Input
						{...f}
						inputmode="numeric"
						maxlength={5}
						bind:value={form.values.provisioning_port}
					/>{/snippet}
			</Field>
			<Field
				label={t('sites.prov_http_port')}
				hint={t('sites.prov_http_port_hint')}
				error={form.errors.provisioning_http_port}
				width="short"
			>
				{#snippet children(f)}<Input
						{...f}
						inputmode="numeric"
						maxlength={5}
						bind:value={form.values.provisioning_http_port}
					/>{/snippet}
			</Field>
			<Switch label={t('sites.pnp')} hint={t('sites.pnp_hint')} bind:checked={form.values.pnp} />
			<Field label={t('sites.log_level')} width="medium">
				{#snippet children(f)}<Select {...f} options={levels} bind:value={form.values.log_level} />{/snippet}
			</Field>
		</FormSection>
	</form>
	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" type="submit" form={form.id} busy={form.busy}
			>{isNew ? t('sites.add') : t('sites.save')}</Button
		>
	{/snippet}
</Sheet>
