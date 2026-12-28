<!--
  Settings › Recordings (server.config): how calls are recorded (stereo),
  how long recordings are kept, the storage they may take and the free
  space they leave (below it new calls are not recorded, and calls go on),
  encryption with the server secret, the archive to a backup target, and
  the dial codes that start, stop and pause a recording during a call
  (GET and PATCH /api/recordings/settings). The storage line says what
  recordings take now. Which calls are recorded is on Recording rules.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { listBackupTargets, type BackupTarget } from '#lib/api/backups.ts';
	import {
		getRecordingSettings,
		saveRecordingSettings,
		type RecordingSettings,
		type RecordingSettingsChange,
		type RecordingStorage
	} from '#lib/api/recordings.ts';
	import { formatBytes, formatPercent } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import { withStepUp } from '#lib/people/step-up.svelte.ts';
	import { codeOk, days, fromMegabytes, megabytes, quotaShare } from '#lib/recordings/recordings.ts';
	import { can } from '#lib/state/session.svelte.ts';
	import Input from '#lib/ui/Input.svelte';
	import Meter from '#lib/ui/Meter.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Select from '#lib/ui/Select.svelte';
	import States from '#lib/ui/States.svelte';
	import ChangesBar from '#lib/ui/settings/ChangesBar.svelte';
	import ChoiceSegments from '#lib/ui/settings/ChoiceSegments.svelte';
	import SettingRow from '#lib/ui/settings/SettingRow.svelte';
	import SettingsBody from '#lib/ui/settings/SettingsBody.svelte';
	import SettingsGroup from '#lib/ui/settings/SettingsGroup.svelte';
	import SettingsMore from '#lib/settings/SettingsMore.svelte';
	import { SettingsDraft, saveAndConfirm } from '#lib/ui/settings/draft.svelte.ts';

	interface Values extends Record<string, unknown> {
		stereo: boolean;
		retention_days: string;
		message_retention_days: string;
		quota_mb: string;
		min_free_mb: string;
		encrypt: boolean;
		archive_target_id: string;
		archive_after_days: string;
		archive_mode: string;
		toggle_code: string;
		pause_code: string;
	}

	function valuesOf(s: RecordingSettings | null): Values {
		return {
			stereo: s?.stereo ?? true,
			retention_days: String(s?.retention_days ?? 90),
			message_retention_days: String(s?.message_retention_days ?? 30),
			quota_mb: megabytes(s?.quota_bytes ?? 0),
			min_free_mb: megabytes(s?.min_free_bytes ?? 500 * 1024 * 1024),
			encrypt: s?.encrypt ?? false,
			archive_target_id: s?.archive_target_id ?? '',
			archive_after_days: String(s?.archive_after_days ?? 0),
			archive_mode: s?.archive_mode ?? 'copy',
			toggle_code: s?.toggle_code ?? '*1',
			pause_code: s?.pause_code ?? '*2'
		};
	}

	const draft = new SettingsDraft<Values>(valuesOf(null), {
		stereo: { label: t('settings.recordings.stereo') },
		retention_days: { label: t('settings.recordings.retention') },
		message_retention_days: { label: t('settings.recordings.message_retention') },
		quota_mb: { label: t('settings.recordings.quota') },
		min_free_mb: { label: t('settings.recordings.min_free') },
		encrypt: { label: t('settings.recordings.encrypt') },
		archive_target_id: {
			label: t('settings.recordings.archive_target'),
			format: (v) => targetOptions.find((o) => o.value === v)?.label ?? String(v)
		},
		archive_after_days: { label: t('settings.recordings.archive_after') },
		archive_mode: { label: t('settings.recordings.archive_mode') },
		toggle_code: { label: t('settings.recordings.toggle_code') },
		pause_code: { label: t('settings.recordings.pause_code') }
	});
	$effect(() => draft.track());

	let loaded = $state(false);
	let error = $state<string | null>(null);
	let storage = $state.raw<RecordingStorage | null>(null);
	let targets = $state.raw<BackupTarget[]>([]);

	async function load() {
		try {
			const s = await getRecordingSettings();
			draft.load(valuesOf(s));
			storage = s.storage;
			loaded = true;
			error = null;
		} catch (err) {
			error = err instanceof Error && err.message ? err.message : t('settings.load_failed');
		}
		if (can('backup.view')) {
			try {
				targets = (await listBackupTargets()).items;
			} catch {
				targets = [];
			}
		}
	}

	$effect(() => {
		untrack(() => void load());
	});

	function change(v: Values, fields: readonly string[]): RecordingSettingsChange {
		const out: RecordingSettingsChange = {};
		for (const f of fields) {
			switch (f) {
				case 'stereo':
				case 'encrypt':
					out[f] = v[f];
					break;
				case 'retention_days':
				case 'message_retention_days':
				case 'archive_after_days':
					out[f] = days(v[f]) ?? undefined;
					break;
				case 'quota_mb':
					out.quota_bytes = fromMegabytes(v.quota_mb) ?? undefined;
					break;
				case 'min_free_mb':
					out.min_free_bytes = fromMegabytes(v.min_free_mb) ?? undefined;
					break;
				case 'archive_mode':
					out.archive_mode = v.archive_mode === 'move' ? 'move' : 'copy';
					break;
				case 'archive_target_id':
				case 'toggle_code':
				case 'pause_code':
					out[f] = v[f];
					break;
			}
		}
		return out;
	}

	async function save() {
		await saveAndConfirm(draft, async (changes) => {
			if (changes.some((c) => errorOf(c.field))) throw new Error(t('certs.fix_fields'));
			const body = change(
				draft.values,
				changes.map((c) => c.field)
			);
			const saved = await withStepUp(() => saveRecordingSettings(body));
			draft.load(valuesOf(saved));
			storage = saved.storage;
		});
	}

	const daysError = (field: 'retention_days' | 'message_retention_days' | 'archive_after_days') =>
		days(draft.values[field]) === null ? t('settings.recordings.days_invalid') : '';
	const mbError = (field: 'quota_mb' | 'min_free_mb') =>
		fromMegabytes(draft.values[field]) === null ? t('settings.recordings.size_invalid') : '';
	const codeError = (field: 'toggle_code' | 'pause_code') => {
		if (!codeOk(draft.values[field])) return t('settings.recordings.code_invalid');
		if (field === 'pause_code' && draft.values.pause_code === draft.values.toggle_code)
			return t('settings.recordings.code_same');
		return '';
	};

	/** What the page says at a field; the two codes are checked against each other */
	function errorOf(field: string): string {
		switch (field) {
			case 'retention_days':
			case 'message_retention_days':
			case 'archive_after_days':
				return daysError(field);
			case 'quota_mb':
			case 'min_free_mb':
				return mbError(field);
			case 'toggle_code':
			case 'pause_code':
				return codeError('toggle_code') || codeError('pause_code');
		}
		return '';
	}

	const targetOptions: { value: string; label: string }[] = $derived([
		{ value: '', label: t('settings.recordings.archive_none') },
		...targets
			.filter((x) => x.enabled || x.id === draft.loaded.archive_target_id)
			.map((x) => ({ value: x.id, label: x.name }))
	]);
	const modeOptions = $derived([
		{ value: 'copy', label: t('settings.recordings.archive_copy') },
		{ value: 'move', label: t('settings.recordings.archive_move') }
	]);
	const share = $derived(storage ? quotaShare(storage.used_bytes, storage.quota_bytes) : null);
</script>

{#snippet text(
	field:
		| 'retention_days'
		| 'message_retention_days'
		| 'archive_after_days'
		| 'quota_mb'
		| 'min_free_mb'
		| 'toggle_code'
		| 'pause_code',
	f: {
		id: string;
		describedby: string | undefined;
		invalid: boolean;
	},
	numeric: boolean
)}
	<Input
		id={f.id}
		describedby={f.describedby}
		invalid={f.invalid}
		width="short"
		inputmode={numeric ? 'numeric' : 'tel'}
		value={draft.values[field]}
		oninput={(e) => draft.set(field, e.currentTarget.value)}
	/>
{/snippet}

{#if error}
	<States kind="error" message={error} onretry={() => void load()} />
{:else if !loaded}
	<States kind="loading" />
{:else}
	<SettingsBody>
		{#if storage?.full}
			<Notice
				tone="danger"
				title={t('settings.recordings.full_title')}
				message={storage.reason === 'quota'
					? t('settings.recordings.full_quota')
					: t('settings.recordings.full_disk')}
			/>
		{/if}
		<p class="rules-link">
			{t('settings.recordings.rules_note')}
			<a href={link('/admin/settings/recording/rules')}>{t('server.nav.recording_rules')}</a>
		</p>

		<SettingsGroup
			id="recording-group"
			title={t('settings.recordings.how_title')}
			description={t('settings.recordings.how_desc')}
			consequence={t('settings.recordings.new_calls')}
		>
			<SettingRow
				id="recording-stereo"
				label={t('settings.recordings.stereo')}
				help={t('settings.recordings.stereo_help')}
				checked={draft.values.stereo}
				changed={draft.isChanged('stereo')}
				onchange={(on) => draft.set('stereo', on)}
			/>
			<SettingRow
				id="recording-encrypt"
				label={t('settings.recordings.encrypt')}
				help={t('settings.recordings.encrypt_help')}
				checked={draft.values.encrypt}
				changed={draft.isChanged('encrypt')}
				onchange={(on) => draft.set('encrypt', on)}
			/>
			<SettingRow
				id="recording-toggle-code"
				label={t('settings.recordings.toggle_code')}
				help={t('settings.recordings.toggle_code_help')}
				changed={draft.isChanged('toggle_code')}
				error={codeError('toggle_code')}
			>
				{#snippet control(f)}{@render text('toggle_code', f, false)}{/snippet}
			</SettingRow>
			<SettingRow
				id="recording-pause-code"
				label={t('settings.recordings.pause_code')}
				help={t('settings.recordings.pause_code_help')}
				changed={draft.isChanged('pause_code')}
				error={codeError('pause_code')}
			>
				{#snippet control(f)}{@render text('pause_code', f, false)}{/snippet}
			</SettingRow>
		</SettingsGroup>

		<SettingsMore id="recordings-more" title={t('settings.recordings.more')}>
			<SettingsGroup
				id="recording-storage-group"
				title={t('settings.recordings.storage_title')}
				facts
				description={storage
					? t('settings.recordings.storage_desc', {
							count: String(storage.count),
							used: formatBytes(storage.used_bytes)
						})
					: ''}
				consequence={t('settings.recordings.right_away')}
			>
				{#if share !== null}
					<div class="quota-meter">
						<Meter
							value={share}
							max={1}
							text={t('settings.recordings.quota_used', { share: formatPercent(share, { fraction: true }) })}
						/>
					</div>
				{/if}
				<SettingRow
					id="recording-retention"
					label={t('settings.recordings.retention')}
					help={t('settings.recordings.retention_help')}
					changed={draft.isChanged('retention_days')}
					error={daysError('retention_days')}
				>
					{#snippet control(f)}{@render text('retention_days', f, true)}{/snippet}
				</SettingRow>
				<SettingRow
					id="recording-message-retention"
					label={t('settings.recordings.message_retention')}
					help={t('settings.recordings.retention_help')}
					changed={draft.isChanged('message_retention_days')}
					error={daysError('message_retention_days')}
				>
					{#snippet control(f)}{@render text('message_retention_days', f, true)}{/snippet}
				</SettingRow>
				<SettingRow
					id="recording-quota"
					label={t('settings.recordings.quota')}
					help={t('settings.recordings.quota_help')}
					changed={draft.isChanged('quota_mb')}
					error={mbError('quota_mb')}
				>
					{#snippet control(f)}{@render text('quota_mb', f, true)}{/snippet}
				</SettingRow>
				<SettingRow
					id="recording-min-free"
					label={t('settings.recordings.min_free')}
					help={storage && storage.free_bytes >= 0
						? t('settings.recordings.min_free_help_now', { free: formatBytes(storage.free_bytes) })
						: t('settings.recordings.min_free_help')}
					changed={draft.isChanged('min_free_mb')}
					error={mbError('min_free_mb')}
				>
					{#snippet control(f)}{@render text('min_free_mb', f, true)}{/snippet}
				</SettingRow>
			</SettingsGroup>

			<SettingsGroup
				id="recording-archive-group"
				title={t('settings.recordings.archive_title')}
				description={t('settings.recordings.archive_desc')}
				consequence={t('settings.recordings.hourly')}
			>
				<SettingRow
					id="recording-archive-target"
					label={t('settings.recordings.archive_target')}
					help={targets.length
						? t('settings.recordings.archive_target_help')
						: t('settings.recordings.archive_no_targets')}
					changed={draft.isChanged('archive_target_id')}
				>
					{#snippet control(f)}
						<Select
							id={f.id}
							describedby={f.describedby}
							width="medium"
							options={targetOptions}
							value={draft.values.archive_target_id}
							onchange={(e) => draft.set('archive_target_id', e.currentTarget.value)}
						/>
					{/snippet}
				</SettingRow>
				<SettingRow
					id="recording-archive-after"
					label={t('settings.recordings.archive_after')}
					help={t('settings.recordings.archive_after_help')}
					changed={draft.isChanged('archive_after_days')}
					error={daysError('archive_after_days')}
				>
					{#snippet control(f)}{@render text('archive_after_days', f, true)}{/snippet}
				</SettingRow>
				<SettingRow
					id="recording-archive-mode"
					label={t('settings.recordings.archive_mode')}
					help={t('settings.recordings.archive_mode_help')}
					changed={draft.isChanged('archive_mode')}
					group
				>
					{#snippet control(f)}
						<ChoiceSegments
							id={f.id}
							labelledby={f.labelledby}
							options={modeOptions}
							value={draft.values.archive_mode}
							onchange={(v) => draft.set('archive_mode', v)}
						/>
					{/snippet}
				</SettingRow>
			</SettingsGroup>
		</SettingsMore>
		{#snippet bar()}<ChangesBar {draft} onsave={save} />{/snippet}
	</SettingsBody>
	<StepUpHost />
{/if}

<style>
	.rules-link {
		margin: 0 0 var(--space-4);
		max-width: var(--measure);
		color: var(--text-muted);
	}
	.quota-meter {
		max-width: var(--measure);
		margin-block-end: var(--space-3);
	}
</style>
