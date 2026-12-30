<!--
  Settings › Calling (server.config): the server's country, whose number
  plan reads every number and names the emergency numbers; the area code
  that local numbers get; how long the call journal keeps calls; and the
  extension the failsafe rings for inbound calls while the server is down
  (GET and PATCH /api/calling/settings, GET /api/calling/countries;
  docs/calling.md); what a held caller hears and how a transfer rings (GET
  and PATCH /api/calling/call-handling, docs/transfers.md); and whether the parties of a call hear a tone when a
  supervisor starts to listen in (GET and PATCH /api/settings/monitor,
  docs/supervisor.md, which needs a step-up). A save applies at once.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import {
		getCallingSettings,
		listCountries,
		saveCallingSettings,
		type CallingSettings,
		type CountryPlan
	} from '#lib/api/callrules.ts';
	import { getCallHandling, listMusicClasses, saveCallHandling, type CallHandling } from '#lib/api/media.ts';
	import { getMonitorSettings, setMonitorSettings } from '#lib/api/supervisor.ts';
	import { listDestinations, type DestinationOption } from '#lib/api/trunks.ts';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import { withStepUp } from '#lib/people/step-up.svelte.ts';
	import { formatNumber, regionName, formatWords } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import States from '#lib/ui/States.svelte';
	import ChangesBar from '#lib/ui/settings/ChangesBar.svelte';
	import SettingRow from '#lib/ui/settings/SettingRow.svelte';
	import SettingsBody from '#lib/ui/settings/SettingsBody.svelte';
	import SettingsGroup from '#lib/ui/settings/SettingsGroup.svelte';
	import SettingsMore from '#lib/settings/SettingsMore.svelte';
	import { SettingsDraft, saveAndConfirm } from '#lib/ui/settings/draft.svelte.ts';

	type Values = {
		country: string;
		area_code: string;
		journal_retention_days: string;
		inbound_fallback_extension_id: string;
		monitor_tone: 'on' | 'off';
		music_on_hold_class: string;
		transfer_ring_seconds: string;
		transfer_ring_back: 'on' | 'off';
		dial_by_name_per_day: string;
		transfer_code: string;
		forwarded_caller: string;
		phones_forward_outside: 'on' | 'off';
	};

	/** The most seconds a transfer target rings (calling.TransferRingMax) */
	const RING_MAX = 300;
	/** The most names a caller looks for in a day (calling.MaxDialByNamePerDay) */
	const NAMES_MAX = 1000;

	const valuesOf = (s: CallingSettings | null, tone = false, h: CallHandling | null = null): Values => ({
		country: s?.country ?? 'DE',
		area_code: s?.area_code ?? '',
		journal_retention_days: String(s?.journal_retention_days ?? 365),
		inbound_fallback_extension_id: s?.inbound_fallback_extension_id ?? '',
		monitor_tone: tone ? 'on' : 'off',
		music_on_hold_class: h?.music_on_hold_class ?? 'default',
		transfer_ring_seconds: String(h?.transfer_ring_seconds ?? 20),
		transfer_ring_back: (h?.transfer_ring_back ?? true) ? 'on' : 'off',
		dial_by_name_per_day: String(h?.dial_by_name_per_day ?? 30),
		transfer_code: h?.transfer_code ?? '',
		forwarded_caller: s?.forwarded_caller ?? 'own',
		phones_forward_outside: s?.phones_forward_outside ? 'on' : 'off'
	});

	const draft = new SettingsDraft<Values>(valuesOf(null), {
		country: { label: t('settings.calling.country'), format: (v) => regionName(String(v)) },
		area_code: { label: t('settings.calling.area_code') },
		journal_retention_days: { label: t('settings.calling.retention') },
		inbound_fallback_extension_id: { label: t('settings.calling.fallback') },
		monitor_tone: {
			label: t('supervisor.tone_setting'),
			format: (v) => (v === 'on' ? t('supervisor.tone_on') : t('supervisor.tone_off'))
		},
		music_on_hold_class: { label: t('settings.calling.music') },
		transfer_ring_seconds: { label: t('settings.calling.transfer_ring') },
		transfer_ring_back: {
			label: t('settings.calling.ring_back'),
			format: (v) => (v === 'on' ? t('supervisor.tone_on') : t('supervisor.tone_off'))
		},
		dial_by_name_per_day: { label: t('settings.calling.names_per_day') },
		transfer_code: { label: t('settings.calling.transfer_code') },
		forwarded_caller: {
			label: t('extensions.forwarded_caller'),
			format: (v) => t(v === 'caller' ? 'extensions.forwarded_caller_number' : 'extensions.forwarded_own')
		},
		phones_forward_outside: {
			label: t('settings.calling.phones_outside'),
			format: (v) => (v === 'on' ? t('supervisor.tone_on') : t('supervisor.tone_off'))
		}
	});
	$effect(() => draft.track());

	let loaded = $state(false);
	let error = $state<string | null>(null);
	let countries = $state.raw<CountryPlan[]>([]);
	let extensions = $state.raw<DestinationOption[]>([]);
	let classes = $state.raw<string[]>([]);

	async function load() {
		try {
			const [s, c, m, h] = await Promise.all([
				getCallingSettings(),
				listCountries(),
				getMonitorSettings(),
				getCallHandling()
			]);
			countries = c;
			draft.load(valuesOf(s, m.tone, h));
			loaded = true;
			error = null;
		} catch (err) {
			error = err instanceof Error && err.message ? err.message : t('settings.load_failed');
		}
		listDestinations({ kind: 'extension' }).then(
			(list) => (extensions = list),
			() => (extensions = [])
		);
		// The classes with music in them; the one in use stays in the list
		listMusicClasses().then(
			(list) => (classes = list.filter((c) => c.files > 0).map((c) => c.name)),
			() => (classes = [])
		);
	}

	$effect(() => {
		untrack(() => void load());
	});

	async function save() {
		await saveAndConfirm(draft, async (changes) => {
			if (changes.some((c) => fieldErrors[c.field])) throw new Error(t('certs.fix_fields'));
			const body: Partial<CallingSettings> = {};
			const handling: Partial<CallHandling> = {};
			let tone = draft.values.monitor_tone === 'on';
			for (const c of changes) {
				if (c.field === 'monitor_tone') tone = (await withStepUp(() => setMonitorSettings(tone))).tone;
				if (c.field === 'journal_retention_days')
					body.journal_retention_days = Number(draft.values.journal_retention_days);
				else if (c.field === 'country') body.country = draft.values.country;
				else if (c.field === 'forwarded_caller')
					body.forwarded_caller = draft.values.forwarded_caller as CallingSettings['forwarded_caller'];
				else if (c.field === 'phones_forward_outside')
					body.phones_forward_outside = draft.values.phones_forward_outside === 'on';
				else if (c.field === 'area_code') body.area_code = draft.values.area_code.trim();
				else if (c.field === 'inbound_fallback_extension_id')
					body.inbound_fallback_extension_id = draft.values.inbound_fallback_extension_id;
				else if (c.field === 'music_on_hold_class')
					handling.music_on_hold_class = draft.values.music_on_hold_class;
				else if (c.field === 'transfer_ring_seconds')
					handling.transfer_ring_seconds = Number(draft.values.transfer_ring_seconds);
				else if (c.field === 'transfer_ring_back')
					handling.transfer_ring_back = draft.values.transfer_ring_back === 'on';
				else if (c.field === 'dial_by_name_per_day')
					handling.dial_by_name_per_day = Number(draft.values.dial_by_name_per_day);
				else if (c.field === 'transfer_code') handling.transfer_code = draft.values.transfer_code.trim();
			}
			const saved = Object.keys(body).length
				? await withStepUp(() => saveCallingSettings(body))
				: await getCallingSettings();
			const h = await (Object.keys(handling).length ? saveCallHandling(handling) : getCallHandling());
			draft.load(valuesOf(saved, tone, h));
		});
	}

	const plan = $derived(countries.find((c) => c.country === draft.values.country));
	const countryOptions = $derived(
		countries
			.map((c) => ({ value: c.country, label: regionName(c.country) }))
			.sort((a, b) => a.label.localeCompare(b.label))
	);
	const retentionError = $derived.by(() => {
		const n = Number(draft.values.journal_retention_days);
		return draft.values.journal_retention_days.trim() && Number.isInteger(n) && n >= 0 && n <= 3650
			? ''
			: t('settings.calling.retention_invalid');
	});
	const ringError = $derived.by(() => {
		const n = Number(draft.values.transfer_ring_seconds);
		return draft.values.transfer_ring_seconds.trim() && Number.isInteger(n) && n >= 0 && n <= RING_MAX
			? ''
			: t('settings.calling.transfer_ring_invalid', { max: formatNumber(RING_MAX) });
	});
	const namesError = $derived.by(() => {
		const n = Number(draft.values.dial_by_name_per_day);
		return draft.values.dial_by_name_per_day.trim() && Number.isInteger(n) && n >= 0 && n <= NAMES_MAX
			? ''
			: t('settings.calling.transfer_ring_invalid', { max: formatNumber(NAMES_MAX) });
	});
	const codeError = $derived(
		/^([*#][0-9*#]{0,3})?$/.test(draft.values.transfer_code.trim())
			? ''
			: t('settings.calling.transfer_code_invalid')
	);
	const classOptions = $derived(
		[...new Set([draft.values.music_on_hold_class, ...classes])]
			.sort()
			.map((name) => ({ value: name, label: name }))
	);
	const areaError = $derived(
		/^[0-9]{0,6}$/.test(draft.values.area_code.trim()) ? '' : t('settings.calling.area_code_invalid')
	);
	/** What the page says at each field; nothing marked is saved */
	const fieldErrors = $derived<Record<string, string>>({
		journal_retention_days: retentionError,
		transfer_ring_seconds: ringError,
		dial_by_name_per_day: namesError,
		transfer_code: codeError,
		area_code: areaError
	});
</script>

{#if error}
	<States kind="error" message={error} onretry={() => void load()} />
{:else if !loaded}
	<States kind="loading" />
{:else}
	<SettingsBody>
		<SettingsGroup
			id="calling-numbers-group"
			title={t('settings.calling.numbers_title')}
			description={t('settings.calling.numbers_desc')}
			consequence={t('settings.calling.applies_now')}
		>
			<SettingRow
				id="calling-country"
				label={t('settings.calling.country')}
				help={plan
					? `${t('settings.calling.country_help', {
							code: plan.country_code,
							numbers: formatWords(plan.emergency_numbers)
						})} ${t('settings.calling.country_missing')}`
					: ''}
				changed={draft.isChanged('country')}
			>
				{#snippet control(f)}
					<Select
						id={f.id}
						describedby={f.describedby}
						width="host"
						options={countryOptions}
						value={draft.values.country}
						onchange={(e) => draft.set('country', e.currentTarget.value)}
					/>
				{/snippet}
			</SettingRow>
			<SettingRow
				id="calling-area-code"
				label={t('settings.calling.area_code')}
				help={t('settings.calling.area_code_help')}
				changed={draft.isChanged('area_code')}
				error={areaError}
			>
				{#snippet control(f)}
					<Input
						id={f.id}
						describedby={f.describedby}
						invalid={f.invalid}
						width="short"
						inputmode="numeric"
						placeholder="30"
						value={draft.values.area_code}
						oninput={(e) => draft.set('area_code', e.currentTarget.value)}
					/>
				{/snippet}
			</SettingRow>
		</SettingsGroup>

		<SettingsGroup
			id="calling-handling-group"
			title={t('settings.calling.handling_title')}
			consequence={t('settings.calling.applies_now')}
		>
			<SettingRow
				id="calling-music"
				label={t('settings.calling.music')}
				help={t('settings.calling.music_help')}
				changed={draft.isChanged('music_on_hold_class')}
			>
				{#snippet control(f)}
					<Select
						id={f.id}
						describedby={f.describedby}
						width="host"
						options={classOptions}
						value={draft.values.music_on_hold_class}
						onchange={(e) => draft.set('music_on_hold_class', e.currentTarget.value)}
					/>
				{/snippet}
			</SettingRow>
			<SettingRow
				id="calling-transfer-ring"
				label={t('settings.calling.transfer_ring')}
				help={t('settings.calling.transfer_ring_help')}
				changed={draft.isChanged('transfer_ring_seconds')}
				error={ringError}
			>
				{#snippet control(f)}
					<Input
						id={f.id}
						describedby={f.describedby}
						invalid={f.invalid}
						width="short"
						type="number"
						min={0}
						max={RING_MAX}
						value={draft.values.transfer_ring_seconds}
						oninput={(e) => draft.set('transfer_ring_seconds', e.currentTarget.value)}
					/>
				{/snippet}
			</SettingRow>
			<SettingRow
				id="calling-ring-back"
				label={t('settings.calling.ring_back')}
				help={t('settings.calling.ring_back_help')}
				checked={draft.values.transfer_ring_back === 'on'}
				onchange={(on) => draft.set('transfer_ring_back', on ? 'on' : 'off')}
				changed={draft.isChanged('transfer_ring_back')}
			/>
			<SettingRow
				id="calling-transfer-code"
				label={t('settings.calling.transfer_code')}
				help={t('settings.calling.transfer_code_help')}
				changed={draft.isChanged('transfer_code')}
				error={codeError}
			>
				{#snippet control(f)}
					<Input
						id={f.id}
						describedby={f.describedby}
						invalid={f.invalid}
						width="short"
						maxlength={4}
						placeholder="#"
						value={draft.values.transfer_code}
						oninput={(e) => draft.set('transfer_code', e.currentTarget.value)}
					/>
				{/snippet}
			</SettingRow>
			<SettingRow
				id="calling-forwarded-caller"
				label={t('extensions.forwarded_caller')}
				help={t('settings.calling.forwarded_caller_help')}
				changed={draft.isChanged('forwarded_caller')}
			>
				{#snippet control(f)}
					<Select
						id={f.id}
						describedby={f.describedby}
						width="medium"
						options={[
							{ value: 'own', label: t('extensions.forwarded_own') },
							{ value: 'caller', label: t('extensions.forwarded_caller_number') }
						]}
						value={draft.values.forwarded_caller}
						onchange={(e) => draft.set('forwarded_caller', e.currentTarget.value)}
					/>
				{/snippet}
			</SettingRow>
			<SettingRow
				id="calling-phones-outside"
				label={t('settings.calling.phones_outside')}
				help={t('settings.calling.phones_outside_help')}
				checked={draft.values.phones_forward_outside === 'on'}
				onchange={(on) => draft.set('phones_forward_outside', on ? 'on' : 'off')}
				changed={draft.isChanged('phones_forward_outside')}
			/>
		</SettingsGroup>

		<SettingsMore id="calling-more" title={t('settings.calling.more')}>
			<SettingsGroup
				id="calling-journal-group"
				title={t('settings.calling.journal_title')}
				description={t('settings.calling.journal_desc')}
				consequence={t('settings.calling.applies_now')}
			>
				<SettingRow
					id="calling-retention"
					label={t('settings.calling.retention')}
					help={t('settings.calling.retention_help', { max: formatNumber(3650) })}
					changed={draft.isChanged('journal_retention_days')}
					error={retentionError}
				>
					{#snippet control(f)}
						<Input
							id={f.id}
							describedby={f.describedby}
							invalid={f.invalid}
							width="short"
							type="number"
							min={0}
							max={3650}
							value={draft.values.journal_retention_days}
							oninput={(e) => draft.set('journal_retention_days', e.currentTarget.value)}
						/>
					{/snippet}
				</SettingRow>
			</SettingsGroup>

			<SettingsGroup
				id="calling-names-group"
				title={t('ivr.action_dial_by_name')}
				consequence={t('settings.calling.applies_now')}
			>
				<SettingRow
					id="calling-names-per-day"
					label={t('settings.calling.names_per_day')}
					help={t('settings.calling.names_per_day_help')}
					changed={draft.isChanged('dial_by_name_per_day')}
					error={namesError}
				>
					{#snippet control(f)}
						<Input
							id={f.id}
							describedby={f.describedby}
							invalid={f.invalid}
							width="short"
							type="number"
							min={0}
							max={NAMES_MAX}
							value={draft.values.dial_by_name_per_day}
							oninput={(e) => draft.set('dial_by_name_per_day', e.currentTarget.value)}
						/>
					{/snippet}
				</SettingRow>
			</SettingsGroup>

			<SettingsGroup
				id="calling-failsafe-group"
				title={t('settings.calling.failsafe_title')}
				description={t('settings.calling.failsafe_desc')}
				consequence={t('settings.calling.applies_now')}
			>
				<SettingRow
					id="calling-fallback"
					label={t('settings.calling.fallback')}
					help={t('settings.calling.fallback_help')}
					changed={draft.isChanged('inbound_fallback_extension_id')}
				>
					{#snippet control(f)}
						<Select
							id={f.id}
							describedby={f.describedby}
							width="host"
							options={[
								{ value: '', label: t('settings.calling.fallback_none') },
								...extensions.map((x) => ({ value: x.id, label: `${x.number} ${x.name}` }))
							]}
							value={draft.values.inbound_fallback_extension_id}
							onchange={(e) => draft.set('inbound_fallback_extension_id', e.currentTarget.value)}
						/>
					{/snippet}
				</SettingRow>
			</SettingsGroup>

			<SettingsGroup
				id="calling-monitor-group"
				title={t('supervisor.settings_title')}
				description={t('supervisor.settings_desc')}
				consequence={t('settings.calling.applies_now')}
			>
				<SettingRow
					id="calling-monitor-tone"
					label={t('supervisor.tone_setting')}
					help={t('supervisor.tone_help')}
					checked={draft.values.monitor_tone === 'on'}
					onchange={(on) => draft.set('monitor_tone', on ? 'on' : 'off')}
					changed={draft.isChanged('monitor_tone')}
				/>
			</SettingsGroup>
		</SettingsMore>
		{#snippet bar()}<ChangesBar {draft} onsave={save} />{/snippet}
	</SettingsBody>
	<StepUpHost />
{/if}
