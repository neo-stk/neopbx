<!--
  Settings › Media (server.config): for each kind of device and for
  trunks, the codecs in order, SRTP and TLS as off, optional or required,
  the DTMF mode and the NAT handling; the STUN and TURN servers and the
  ICE address pairs for web and app callers behind NAT; the tone zone; and
  the devices and trunks with settings of their own (docs/media.md). A
  save writes Asterisk's configuration at once. The server warns about
  combinations phones often cannot do, and names the devices and trunks
  that cannot meet a required setting: they take emergency calls only.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import {
		TARGETS,
		getMediaSettings,
		listMediaOverrides,
		removeMediaOverride,
		saveMediaSettings,
		type MediaOverride,
		type MediaSettings,
		type Target
	} from '#lib/api/media.ts';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { joinParts } from '#lib/i18n/parts.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import CodecOrder from '#lib/media/CodecOrder.svelte';
	import {
		CODEC_KEY,
		DESC_KEY,
		DTMF_KEY,
		HELP_KEY,
		HELD_KEY,
		MODE_KEY,
		NAT_KEY,
		TARGET_KEY,
		TURN_TRANSPORTS,
		TURN_TRANSPORT_KEY,
		field,
		mediaChange,
		mediaValues,
		parseICEEntry,
		serverOk,
		warningsFor,
		type MediaValues
	} from '#lib/media/media.ts';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import ChoiceList from '#lib/ui/ChoiceList.svelte';
	import Input from '#lib/ui/Input.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Select from '#lib/ui/Select.svelte';
	import States from '#lib/ui/States.svelte';
	import Table from '#lib/ui/Table.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import ChangesBar from '#lib/ui/settings/ChangesBar.svelte';
	import ListEditor from '#lib/ui/settings/ListEditor.svelte';
	import SettingRow from '#lib/ui/settings/SettingRow.svelte';
	import SettingsBody from '#lib/ui/settings/SettingsBody.svelte';
	import SettingsGroup from '#lib/ui/settings/SettingsGroup.svelte';
	import SettingsMore from '#lib/settings/SettingsMore.svelte';
	import { SettingsDraft, saveAndConfirm } from '#lib/ui/settings/draft.svelte.ts';
	import type { Column } from '#lib/ui/table.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import OverrideSheet from './OverrideSheet.svelte';

	const SETTING_KEY = {
		codecs: 'media.codecs',
		srtp: 'media.srtp',
		tls: 'media.tls',
		dtmf: 'media.dtmf',
		nat: 'media.nat'
	} as const;

	function labels() {
		const out: Record<string, { label: string }> = {};
		for (const target of TARGETS) {
			for (const f of ['codecs', 'srtp', 'tls', 'dtmf', 'nat'] as const) {
				out[field(target, f)] = { label: `${t(TARGET_KEY[target])}: ${t(SETTING_KEY[f])}` };
			}
		}
		out.stun_server = { label: t('media.stun') };
		out.turn_server = { label: t('media.turn') };
		out.turn_username = { label: t('media.turn_user') };
		out.turn_password = { label: t('media.turn_password') };
		out.turn_secret = { label: t('media.turn_secret') };
		out.turn_transports = { label: t('media.turn_transports') };
		out.turn_tls_server = { label: t('media.turn_tls_server') };
		out.ice_hosts = { label: t('media.ice_hosts') };
		out.ice_keep_local = { label: t('media.ice_keep_local') };
		out.tone_zone = { label: t('media.tone_zone') };
		return out;
	}

	const draft = new SettingsDraft<MediaValues>(mediaValues(null), labels());
	$effect(() => draft.track());

	let settings = $state.raw<MediaSettings | null>(null);
	let error = $state<string | null>(null);

	let overrides = $state.raw<MediaOverride[]>([]);
	let overridesError = $state<string | null>(null);
	let overridesLoading = $state(true);
	let editing = $state.raw<MediaOverride | 'new' | null>(null);

	async function load() {
		try {
			settings = await getMediaSettings();
			draft.load(mediaValues(settings));
			error = null;
		} catch (err) {
			error = err instanceof Error && err.message ? err.message : t('settings.load_failed');
		}
		void loadOverrides();
	}

	/** After a change of an override: the page's own unsaved changes stay */
	async function overridesChanged() {
		void loadOverrides();
		try {
			settings = await getMediaSettings();
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('settings.load_failed'));
		}
	}

	async function loadOverrides() {
		overridesLoading = true;
		try {
			overrides = (await listMediaOverrides()).items;
			overridesError = null;
		} catch (err) {
			overridesError = err instanceof Error && err.message ? err.message : t('media.overrides_failed');
		} finally {
			overridesLoading = false;
		}
	}

	$effect(() => {
		untrack(() => void load());
	});

	async function save() {
		await saveAndConfirm(draft, async (changes) => {
			settings = await withStepUp(() =>
				saveMediaSettings(
					mediaChange(
						draft.values,
						changes.map((c) => c.field)
					)
				)
			);
			draft.load(mediaValues(settings));
		});
	}

	/** Removes a saved secret at once, apart from the other changes: the field can only send a new one (#475) */
	async function removeSecret(key: 'turn_secret' | 'turn_password') {
		const name = t(key === 'turn_secret' ? 'media.turn_secret' : 'media.turn_password');
		const ok = await confirm({
			title: t('media.secret_remove_title', { name }),
			confirmLabel: t('media.secret_remove'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		try {
			settings = await withStepUp(() => saveMediaSettings({ [key]: '' }));
			toast.success(t('media.secret_removed', { name }));
		} catch (err) {
			const text = failureText(err, t('media.action_failed'));
			if (text) toast.error(text);
		}
	}

	async function removeOverride(o: MediaOverride) {
		const ok = await confirm({
			title: t('media.override_remove_title'),
			message: t('media.override_remove_confirm', { name: o.name }),
			confirmLabel: t('media.override_remove'),
			confirmIcon: ICONS.reset,
			danger: true
		});
		if (!ok) return;
		try {
			await withStepUp(() => removeMediaOverride(o.target, o.id));
			toast.success(t('media.override_removed', { name: o.name }));
			void overridesChanged();
		} catch (err) {
			const text = failureText(err, t('media.action_failed'));
			if (text) toast.error(text);
		}
	}

	const modeOptions = (target: Target) =>
		(target === 'trunk'
			? (['', 'off', 'optional', 'required'] as const)
			: (['off', 'optional', 'required'] as const)
		).map((m) => ({
			value: m,
			label: t(m === '' ? 'media.mode_template' : (MODE_KEY[m] ?? m))
		}));
	const dtmfOptions = (target: Target) =>
		(target === 'trunk' ? ['', ...(settings?.dtmf_modes ?? [])] : (settings?.dtmf_modes ?? [])).map((m) => ({
			value: m,
			label: t(m === '' ? 'media.dtmf_template' : (DTMF_KEY[m] ?? m))
		}));
	const natOptions = (target: Target) =>
		(target === 'trunk' ? (['', 'auto', 'off'] as const) : (['auto', 'off', 'ice'] as const)).map((m) => ({
			value: m,
			label: t(m === '' ? 'media.nat_template' : (NAT_KEY[m] ?? m))
		}));
	const zoneOptions = $derived([
		{
			value: '',
			label: t('media.tone_zone_country', {
				zone: settings?.tone_zones.find((z) => z.zone === settings?.tone_zone_in_use)?.description ?? ''
			})
		},
		...(settings?.tone_zones ?? []).map((z) => ({ value: z.zone, label: z.description }))
	]);
	const overrideColumns = $derived<Column<MediaOverride>[]>([
		{ id: 'name', label: t('media.override_name'), cell: overrideName, primary: true },
		{ id: 'codecs', label: t('media.codecs'), cell: overrideCodecs },
		{ id: 'modes', label: t('media.override_modes'), cell: overrideModes },
		{
			id: 'actions',
			label: t('media.override_actions'),
			labelHidden: true,
			cell: overrideActions,
			align: 'actions' as const
		}
	]);
	const codecList = (list: readonly string[]) =>
		joinParts(list.map((c) => (CODEC_KEY[c] ? t(CODEC_KEY[c]) : c)));
</script>

{#snippet overrideName(o: MediaOverride)}{o.name}<span class="cell-sub"
		>{o.target === 'trunk'
			? t('media.target_trunk')
			: t(TARGET_KEY[o.kind as Target] ?? 'media.target_sip')}</span
	>{/snippet}
{#snippet overrideCodecs(o: MediaOverride)}{o.codecs.length
		? codecList(o.codecs)
		: t('media.as_default')}{/snippet}
{#snippet overrideModes(o: MediaOverride)}
	{#each [['media.srtp', o.srtp, MODE_KEY], ['media.tls', o.tls, MODE_KEY], ['media.dtmf', o.dtmf, DTMF_KEY], ['media.nat', o.nat, NAT_KEY]] as const as [label, value, keys] (label)}
		{#if value}<span class="cell-line">{t(label)}: {t(keys[value] ?? value)}</span>{/if}
	{/each}
{/snippet}
{#snippet overrideActions(o: MediaOverride)}
	<MenuButton kebab label={t('media.override_actions_for', { name: o.name })}>
		<MenuItem class="act-edit" icon={ICONS.edit} onselect={() => (editing = o)}
			>{t('media.override_edit')}</MenuItem
		>
		<MenuItem class="act-remove" icon={ICONS.reset} danger onselect={() => void removeOverride(o)}
			>{t('media.override_remove_menu')}</MenuItem
		>
	</MenuButton>
{/snippet}

{#snippet selectRow(
	target: Target,
	f: 'srtp' | 'tls' | 'dtmf' | 'nat',
	options: { value: string; label: string }[]
)}
	<SettingRow
		id={`media-${target}-${f}`}
		label={t(SETTING_KEY[f])}
		help={t(HELP_KEY[f])}
		changed={draft.isChanged(field(target, f))}
	>
		{#snippet control(c)}
			<Select
				id={c.id}
				describedby={c.describedby}
				width="medium"
				{options}
				value={draft.values[field(target, f)] as string}
				onchange={(e: Event) => draft.set(field(target, f), (e.currentTarget as HTMLSelectElement).value)}
			/>
		{/snippet}
	</SettingRow>
{/snippet}

{#if error}
	<States kind="error" message={error} onretry={() => void load()} />
{:else if !settings}
	<States kind="loading" />
{:else}
	<SettingsBody>
		{#if settings.held.length}
			<Notice tone="warning" title={t('media.held_title')}>
				<ul class="held">
					{#each settings.held as h (h.target + h.id)}
						<li>{t(HELD_KEY[h.target] ?? 'media.held_device', { name: h.name })}: {h.message}</li>
					{/each}
				</ul>
			</Notice>
		{/if}

		<SettingsMore id="media-more" title={t('media.more')}>
			{#each TARGETS as target (target)}
				{@const warnings = warningsFor(settings, target)}
				<SettingsGroup
					id={`media-${target}`}
					title={t(TARGET_KEY[target])}
					description={t(DESC_KEY[target])}
					consequence={t('media.after_save')}
				>
					{#snippet note()}
						{#each warnings as w (w.code)}
							<Notice tone="warning" message={w.message} />
						{/each}
					{/snippet}
					<SettingRow
						id={`media-${target}-codecs`}
						label={t('media.codecs')}
						help={t(target === 'trunk' ? 'media.codecs_help_trunk' : 'media.codecs_help')}
						changed={draft.isChanged(field(target, 'codecs'))}
					>
						{#snippet control(c)}
							<CodecOrder
								id={c.id}
								describedby={c.describedby}
								value={draft.values[field(target, 'codecs')] as string[]}
								codecs={settings?.codecs ?? []}
								browsersOnly={target === 'web' || target === 'app'}
								onchange={(next) => draft.set(field(target, 'codecs'), next)}
							/>
						{/snippet}
					</SettingRow>
					{#if target === 'web'}
						<p class="fixed">{t('media.web_fixed')}</p>
					{:else}
						{@render selectRow(target, 'srtp', modeOptions(target))}
						{@render selectRow(target, 'tls', modeOptions(target))}
						{@render selectRow(target, 'dtmf', dtmfOptions(target))}
						{@render selectRow(target, 'nat', natOptions(target))}
					{/if}
				</SettingsGroup>
			{/each}

			<SettingsGroup
				id="media-ice"
				title={t('media.ice_title')}
				description={t('media.ice_desc')}
				consequence={t('media.after_save')}
			>
				<SettingRow
					id="media-stun"
					label={t('media.stun')}
					help={t('media.stun_help')}
					changed={draft.isChanged('stun_server')}
					error={serverOk(String(draft.values.stun_server)) ? '' : t('media.server_invalid')}
				>
					{#snippet control(c)}<Input
							id={c.id}
							describedby={c.describedby}
							width="host"
							value={String(draft.values.stun_server)}
							oninput={(e) => draft.set('stun_server', e.currentTarget.value)}
						/>{/snippet}
				</SettingRow>
				<SettingRow
					id="media-turn"
					label={t('media.turn')}
					help={t('media.turn_help')}
					changed={draft.isChanged('turn_server')}
					error={serverOk(String(draft.values.turn_server)) ? '' : t('media.server_invalid')}
				>
					{#snippet control(c)}<Input
							id={c.id}
							describedby={c.describedby}
							width="host"
							value={String(draft.values.turn_server)}
							oninput={(e) => draft.set('turn_server', e.currentTarget.value)}
						/>{/snippet}
				</SettingRow>
				<SettingRow
					id="media-turn-secret"
					label={t('media.turn_secret')}
					help={t('media.turn_secret_help')}
					changed={draft.isChanged('turn_secret')}
				>
					{#snippet control(c)}<span class="secret-field"
							><Input
								id={c.id}
								describedby={c.describedby}
								type="password"
								autocomplete="new-password"
								width="medium"
								placeholder={settings?.has_turn_secret ? t('media.saved_unchanged') : ''}
								value={String(draft.values.turn_secret)}
								oninput={(e) => draft.set('turn_secret', e.currentTarget.value)}
							/>{#if settings?.has_turn_secret}<Button
									size="sm"
									variant="danger-quiet"
									icon={ICONS.delete}
									aria-describedby={c.labelledby}
									onclick={() => void removeSecret('turn_secret')}>{t('media.secret_remove')}</Button
								>{/if}</span
						>{/snippet}
				</SettingRow>
				<SettingRow
					id="media-turn-transports"
					label={t('media.turn_transports')}
					help={t('media.turn_transports_help')}
					group
					changed={draft.isChanged('turn_transports')}
					error={(draft.values.turn_transports as string[]).length ? '' : t('media.turn_transports_needed')}
				>
					{#snippet control(c)}
						<ChoiceList
							type="checkbox"
							labelledby={c.labelledby}
							describedby={c.describedby}
							name="media-turn-transports"
							selected={draft.values.turn_transports as string[]}
							choices={TURN_TRANSPORTS.map((x, i) => ({
								value: x,
								id: i === 0 ? c.id : undefined,
								title: t(TURN_TRANSPORT_KEY[x])
							}))}
							onchange={(v, on) => {
								const list = (draft.values.turn_transports as string[]).filter((x) => x !== v);
								draft.set('turn_transports', on ? [...list, v] : list);
							}}
						/>
					{/snippet}
				</SettingRow>
				{#if (draft.values.turn_transports as string[]).includes('tls')}
					<SettingRow
						id="media-turn-tls"
						label={t('media.turn_tls_server')}
						help={t('media.turn_tls_server_help')}
						changed={draft.isChanged('turn_tls_server')}
						error={serverOk(String(draft.values.turn_tls_server)) ? '' : t('media.server_invalid')}
					>
						{#snippet control(c)}<Input
								id={c.id}
								describedby={c.describedby}
								width="host"
								value={String(draft.values.turn_tls_server)}
								oninput={(e) => draft.set('turn_tls_server', e.currentTarget.value)}
							/>{/snippet}
					</SettingRow>
				{/if}
				<SettingRow
					id="media-turn-user"
					label={t('media.turn_user')}
					help={t('media.turn_user_help')}
					changed={draft.isChanged('turn_username')}
				>
					{#snippet control(c)}<Input
							id={c.id}
							describedby={c.describedby}
							width="medium"
							autocomplete="off"
							value={String(draft.values.turn_username)}
							oninput={(e) => draft.set('turn_username', e.currentTarget.value)}
						/>{/snippet}
				</SettingRow>
				<SettingRow
					id="media-turn-password"
					label={t('media.turn_password')}
					changed={draft.isChanged('turn_password')}
				>
					{#snippet control(c)}<span class="secret-field"
							><Input
								id={c.id}
								describedby={c.describedby}
								type="password"
								autocomplete="new-password"
								width="medium"
								placeholder={settings?.has_turn_password ? t('media.saved_unchanged') : ''}
								value={String(draft.values.turn_password)}
								oninput={(e) => draft.set('turn_password', e.currentTarget.value)}
							/>{#if settings?.has_turn_password}<Button
									size="sm"
									variant="danger-quiet"
									icon={ICONS.delete}
									aria-describedby={c.labelledby}
									onclick={() => void removeSecret('turn_password')}>{t('media.secret_remove')}</Button
								>{/if}</span
						>{/snippet}
				</SettingRow>
				<SettingRow
					id="media-ice-hosts"
					label={t('media.ice_hosts')}
					help={t('media.ice_hosts_help')}
					changed={draft.isChanged('ice_hosts')}
				>
					{#snippet control(c)}
						<ListEditor
							id={c.id}
							describedby={c.describedby}
							items={draft.values.ice_hosts as string[]}
							onchange={(items) => draft.set('ice_hosts', items)}
							itemLabel={(n) => t('media.ice_host_entry', { n: formatNumber(n) })}
							check={(entry) => (parseICEEntry(entry, false) ? '' : t('media.ice_host_invalid'))}
							addLabel={t('media.ice_host_add')}
						/>
					{/snippet}
				</SettingRow>
				<SettingRow
					id="media-ice-keep-local"
					label={t('media.ice_keep_local')}
					help={t('media.ice_keep_local_help')}
					checked={!!draft.values.ice_keep_local}
					onchange={(on) => draft.set('ice_keep_local', on)}
					changed={draft.isChanged('ice_keep_local')}
				/>
			</SettingsGroup>

			<SettingsGroup
				id="media-tones"
				title={t('media.tones_title')}
				description={t('media.tones_desc')}
				consequence={t('media.after_save')}
			>
				<SettingRow
					id="media-tone-zone"
					label={t('media.tone_zone')}
					help={t('media.tone_zone_help')}
					changed={draft.isChanged('tone_zone')}
				>
					{#snippet control(c)}<Select
							id={c.id}
							describedby={c.describedby}
							width="host"
							options={zoneOptions}
							value={String(draft.values.tone_zone)}
							onchange={(e: Event) => draft.set('tone_zone', (e.currentTarget as HTMLSelectElement).value)}
						/>{/snippet}
				</SettingRow>
			</SettingsGroup>

			<SettingsGroup
				id="media-overrides"
				title={t('media.overrides_title')}
				description={t('media.overrides_desc')}
			>
				{#snippet actions()}
					<Button class="add-override" icon={ICONS.add} onclick={() => (editing = 'new')}
						>{t('media.override_add')}</Button
					>
				{/snippet}
				<div class="overrides">
					<Table
						rows={overrides}
						columns={overrideColumns}
						key={(o) => o.target + o.id}
						label={t('media.overrides_title')}
						loading={overridesLoading && !overrides.length}
						loadingText={t('media.overrides_loading')}
						error={overridesError}
						onretry={() => void loadOverrides()}
						emptyText={t('media.overrides_empty')}
					/>
				</div>
			</SettingsGroup>
		</SettingsMore>
		{#snippet bar()}<ChangesBar {draft} onsave={save} />{/snippet}
	</SettingsBody>
	{#if editing}
		<OverrideSheet
			override={editing === 'new' ? null : editing}
			codecs={settings.codecs}
			dtmfModes={settings.dtmf_modes}
			onclose={() => (editing = null)}
			onsaved={() => {
				editing = null;
				void overridesChanged();
			}}
		/>
	{/if}
	<StepUpHost />
{/if}

<style>
	/* A saved secret's Remove sits beside its field, under it on a narrow screen */
	.secret-field {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2) var(--space-3);
	}
	.secret-field > :global(.form-input) {
		flex: 1 1 12rem;
	}
	.held {
		margin: 0;
		padding-inline-start: var(--space-4);
	}
	.fixed {
		margin: 0;
		max-width: var(--measure);
		color: var(--text-muted);
	}
	.overrides :global(.cell-sub),
	.overrides :global(.cell-line) {
		display: block;
	}
	.overrides :global(.cell-sub) {
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
</style>
