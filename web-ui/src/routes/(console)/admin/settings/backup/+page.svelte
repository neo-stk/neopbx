<!--
  Settings > Backup and updates (/admin/settings/backup): one tidy page
  combining Automatic backups, Backup targets, Recent backups (backup.view /
  backup.run / backup.restore), System updates (UpdatesTab, server.config),
  Storage, System notifications, Mail texts, Standby server and Advanced
  parameters (server.config; standby changes need backup.restore). One
  ChangesBar saves the schedule, the update channel and daily look, storage,
  alert and standby settings.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { ApiError } from '#lib/api/client.ts';
	import {
		getBackupSchedule,
		listBackupTargets,
		setBackupSchedule,
		type BackupSchedule,
		type BackupStatus,
		type BackupTarget
	} from '#lib/api/backups.ts';
	import {
		CHANNELS,
		ROLES,
		getAlerts,
		getUpdates,
		getStandby,
		getClock,
		getStorage,
		measureStorage,
		saveAlerts,
		goOnActive,
		saveStandby,
		saveStorageThresholds,
		saveUpdateSettings,
		syncStandby,
		takeOver,
		testAlerts,
		type AlertSettings,
		type AlertTopicKey,
		type Standby,
		type ServerClock,
		type StorageArea,
		type StorageDisk,
		type StorageReport,
		type UpdateStatus
	} from '#lib/api/system.ts';
	import TargetsGroup from '#lib/backups/TargetsGroup.svelte';
	import { FREQUENCY_KEY, scheduleBody, scheduleProblems } from '#lib/backups/backups.ts';
	import { formatBytes, formatDateTime, formatNumber, formatWeekday } from '#lib/i18n/format.ts';
	import { t, tf, tn } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import RailToggle from '#lib/settings/RailToggle.svelte';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { canPanel, canWritePanel } from '#lib/state/session.svelte.ts';
	import {
		ACTIVE_KEY,
		ACTIVE_TONE,
		AREA_KEY,
		CHANNEL_KEY,
		CLOCK_KEY,
		CLOCK_TONE,
		DISK_KEY,
		DISK_TONE,
		TOPIC_KEY,
		looksLikeAddress,
		parseAddresses,
		retentionSaid,
		secondsOff,
		standbySummary
	} from '#lib/system/system.ts';
	import Button from '#lib/ui/Button.svelte';
	import Checkbox from '#lib/ui/Checkbox.svelte';
	import Disclosure from '#lib/ui/Disclosure.svelte';
	import Facts from '#lib/ui/Facts.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Meter from '#lib/ui/Meter.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import ReadOnlyHint from '#lib/ui/ReadOnlyHint.svelte';
	import Select from '#lib/ui/Select.svelte';
	import ShowWhen, { showWhenControl } from '#lib/ui/ShowWhen.svelte';
	import States from '#lib/ui/States.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Table from '#lib/ui/Table.svelte';
	import Textarea from '#lib/ui/Textarea.svelte';
	import Time from '#lib/ui/Time.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import ChangesBar from '#lib/ui/settings/ChangesBar.svelte';
	import SettingRow from '#lib/ui/settings/SettingRow.svelte';
	import SettingsBody from '#lib/ui/settings/SettingsBody.svelte';
	import SettingsGroup from '#lib/ui/settings/SettingsGroup.svelte';
	import { PartlySaved, SettingsDraft, saveAndConfirm } from '#lib/ui/settings/draft.svelte.ts';
	import type { Column } from '#lib/ui/table.ts';
	import '#lib/settings/settings-pane.css';
	import AdvancedTab from './system/AdvancedTab.svelte';
	import MailTextsTab from './system/MailTextsTab.svelte';
	import UpdatesTab from './system/UpdatesTab.svelte';
	import RecentBackupsBlock from './RecentBackupsBlock.svelte';
	import {
		buildBackupDraftValues,
		extractScheduleValues,
		type BackupDraftValues,
		type StandbyRole
	} from './backup-draft.ts';

	const hasBackupView = $derived(canPanel('backup.view', 'backup'));
	const canBackupRun = $derived(canWritePanel('backup.run', 'backup'));
	const canBackupRestore = $derived(canWritePanel('backup.restore', 'backup'));
	const hasConfig = $derived(canPanel('server.config', 'settings'));
	const canWriteConfig = $derived(canWritePanel('server.config', 'settings'));
	const allowed = $derived(hasBackupView || hasConfig);

	const URL_EXAMPLE = 'https://pbx.example.com';
	const HOOK_EXAMPLE = '/usr/local/bin/move-address';
	const ROLE_KEY: Record<StandbyRole, string> = {
		active: 'system.standby.role_active',
		standby: 'system.standby.role_standby'
	};

	const draft = new SettingsDraft<BackupDraftValues>(
		buildBackupDraftValues({ schedule: null, updates: null, storage: null, alerts: null, standby: null }),
		{
			sched_enabled: { label: t('backups.schedule_enabled') },
			sched_frequency: { label: t('backups.frequency') },
			sched_time: { label: t('backups.time') },
			sched_weekday: { label: t('backups.weekday') },
			sched_keep_count: { label: t('backups.keep_count') },
			sched_keep_days: { label: t('backups.keep_days') },
			sched_target_ids: { label: t('backups.schedule_targets') },
			sched_passphrase: {
				label: t('backups.schedule_passphrase'),
				format: () => t('identity.secret_hidden')
			},
			sched_remove_passphrase: { label: t('backups.schedule_passphrase_remove') },
			upd_channel: {
				label: t('system.updates.channel'),
				format: (v) => t(CHANNEL_KEY[v as (typeof CHANNELS)[number]] ?? String(v))
			},
			upd_check_enabled: { label: t('system.updates.daily') },
			stor_low_free_percent: { label: t('system.storage.low') },
			stor_full_free_percent: { label: t('system.storage.full') },
			alert_topics: { label: t('system.alerts.topics') },
			alert_to_admins: { label: t('system.alerts.to_admins') },
			alert_addresses: { label: t('system.alerts.addresses') },
			alert_interval_minutes: { label: t('system.alerts.interval') },
			standby_role: { label: t('system.standby.role') },
			standby_active_url: { label: t('system.standby.active_url') },
			standby_target_id: { label: t('system.standby.target') },
			standby_sync_minutes: { label: t('system.standby.sync_minutes') },
			standby_probe_seconds: { label: t('system.standby.probe_seconds') },
			standby_failures_to_take_over: { label: t('system.standby.failures') },
			standby_auto_take_over: { label: t('system.standby.auto') },
			standby_witness: { label: t('system.standby.witness') },
			standby_hook: { label: t('system.standby.hook') },
			standby_passphrase: { label: t('system.standby.passphrase'), format: () => t('identity.secret_hidden') }
		}
	);
	$effect(() => draft.track());

	let backupStatus = $state.raw<BackupStatus | null>(null);
	let schedule = $state.raw<BackupSchedule | null>(null);
	let targets = $state.raw<BackupTarget[]>([]);
	let updates = $state.raw<UpdateStatus | null>(null);
	let storage = $state.raw<StorageReport | null>(null);
	let clock = $state.raw<ServerClock | null>(null);
	let alerts = $state.raw<AlertSettings | null>(null);
	let standby = $state.raw<Standby | null>(null);
	let loaded = $state(false);
	let error = $state<string | null>(null);

	function syncDraft() {
		draft.load(buildBackupDraftValues({ schedule, updates, storage, alerts, standby }));
	}

	async function load() {
		error = null;
		try {
			const tasks: Promise<unknown>[] = [];
			if (hasBackupView) {
				tasks.push(
					Promise.all([getBackupSchedule(), listBackupTargets()]).then(([sc, tg]) => {
						schedule = sc;
						targets = tg.items;
					})
				);
			}
			if (hasConfig) {
				tasks.push(
					Promise.all([getUpdates(), getStorage(), getAlerts(), getStandby(), getClock()]).then(
						([up, st, al, sb, cl]) => {
							updates = up;
							storage = st;
							alerts = al;
							standby = sb;
							clock = cl;
						}
					)
				);
			}
			await Promise.all(tasks);
			syncDraft();
			loaded = true;
		} catch (err) {
			error = failureText(err, t('system.load_failed')) ?? t('system.load_failed');
		}
	}

	$effect(() => {
		if (!allowed) return;
		untrack(() => void load());
	});

	/** Puts what the person changed on the schedule as somebody else saved it */
	async function rebase() {
		const [current, list] = await Promise.all([getBackupSchedule(), listBackupTargets()]);
		const mine = draft.changes;
		schedule = current;
		targets = list.items;
		syncDraft();
		for (const c of mine) draft.set(c.field, c.toValue);
	}

	/* ── Validation ── */
	const minPassphrase = $derived(backupStatus?.passphrase_min_length ?? 12);
	const schedVals = $derived(extractScheduleValues(draft.values));
	const schedProblems = $derived(hasBackupView ? scheduleProblems(schedVals, minPassphrase) : {});
	const schedErr = (field: string) =>
		schedProblems[field] ? t(schedProblems[field], { min: minPassphrase }) : undefined;

	const storageError = $derived(
		!Number.isInteger(draft.values.stor_low_free_percent) ||
			!Number.isInteger(draft.values.stor_full_free_percent) ||
			draft.values.stor_full_free_percent < 1 ||
			draft.values.stor_low_free_percent > 50 ||
			draft.values.stor_full_free_percent >= draft.values.stor_low_free_percent
			? t('system.storage.threshold_range')
			: undefined
	);

	const alertList = $derived(parseAddresses(draft.values.alert_addresses));
	const alertAddressError = $derived(
		alertList.length > 10
			? t('system.alerts.addresses_too_many')
			: alertList.some((a) => !looksLikeAddress(a))
				? t('system.alerts.addresses_invalid')
				: undefined
	);
	const alertIntervalError = $derived(
		!Number.isInteger(draft.values.alert_interval_minutes) ||
			draft.values.alert_interval_minutes < 5 ||
			draft.values.alert_interval_minutes > 1440
			? t('system.alerts.interval_range')
			: undefined
	);

	const standbyUrlError = $derived(
		draft.values.standby_role === 'standby' && !/^https?:\/\/[^\s/]+/.test(draft.values.standby_active_url)
			? t('system.standby.url_invalid')
			: undefined
	);
	const standbyTargetError = $derived(
		draft.values.standby_role === 'standby' && !draft.values.standby_target_id
			? t('system.standby.target_needed')
			: undefined
	);

	/* ── Unified Save ── */
	async function save() {
		const changed = draft.changes.map((c) => c.field);
		const schedChanged = changed.filter((f) => f.startsWith('sched_'));
		const updChanged = changed.filter((f) => f.startsWith('upd_'));
		const storChanged = changed.filter((f) => f.startsWith('stor_'));
		const alertChanged = changed.filter((f) => f.startsWith('alert_'));
		const standbyChanged = changed.filter((f) => f.startsWith('standby_'));

		if (schedChanged.length && Object.keys(schedProblems).length) {
			draft.error = t('backups.schedule_fix');
			return;
		}
		if (storChanged.length && storageError) {
			draft.error = storageError;
			return;
		}
		if (alertChanged.length && (alertAddressError || alertIntervalError)) {
			draft.error = alertAddressError ?? alertIntervalError ?? t('system.save_failed');
			return;
		}
		if (standbyChanged.length && (standbyUrlError || standbyTargetError)) {
			draft.error = standbyUrlError ?? standbyTargetError ?? t('system.save_failed');
			return;
		}

		await saveAndConfirm(draft, async () => {
			const saved: string[] = [];
			const runStep = async (fields: string[], fn: () => Promise<void>) => {
				if (!fields.length) return;
				try {
					await fn();
					saved.push(...fields);
				} catch (err) {
					if (saved.length > 0) {
						const msg = err instanceof Error && err.message ? err.message : t('settings_ui.save_failed');
						const partly = new PartlySaved(msg, saved);
						// A step-up cancelled after an earlier part saved: that part stays saved
						if (err instanceof Error && err.name === 'StepUpCancelled') partly.name = err.name;
						throw partly;
					}
					throw err;
				}
			};

			await runStep(schedChanged, async () => {
				if (!schedule) throw new Error(t('system.load_failed'));
				const { revision } = schedule;
				try {
					schedule = await withStepUp(() => setBackupSchedule(scheduleBody(schedVals), revision));
				} catch (err) {
					if (!(err instanceof ApiError && err.code === 'changed_meanwhile')) throw err;
					await rebase();
					throw new Error(t('backups.changed_meanwhile'), { cause: err });
				}
			});

			await runStep(updChanged, async () => {
				const next = await withStepUp(() =>
					saveUpdateSettings({
						channel: draft.values.upd_channel,
						check_enabled: draft.values.upd_check_enabled
					})
				);
				if (updates) updates = { ...updates, channel: next.channel, check_enabled: next.check_enabled };
			});

			await runStep(storChanged, async () => {
				await withStepUp(() =>
					saveStorageThresholds({
						low_free_percent: draft.values.stor_low_free_percent,
						full_free_percent: draft.values.stor_full_free_percent
					})
				);
				storage = await getStorage();
			});

			await runStep(alertChanged, async () => {
				alerts = await withStepUp(() =>
					saveAlerts({
						topics: draft.values.alert_topics as Record<AlertTopicKey, boolean>,
						to_admins: draft.values.alert_to_admins,
						addresses: alertList,
						interval_minutes: draft.values.alert_interval_minutes
					})
				);
			});

			await runStep(standbyChanged, async () => {
				const body = {
					role: draft.values.standby_role,
					active_url: draft.values.standby_active_url,
					target_id: draft.values.standby_target_id,
					sync_minutes: draft.values.standby_sync_minutes,
					probe_seconds: draft.values.standby_probe_seconds,
					failures_to_take_over: draft.values.standby_failures_to_take_over,
					auto_take_over: draft.values.standby_auto_take_over,
					// Saving something else decides nothing about it
					...(draft.isChanged('standby_witness') || standby?.witness_decided
						? { witness: draft.values.standby_witness }
						: {}),
					hook: draft.values.standby_hook,
					...(draft.values.standby_passphrase ? { passphrase: draft.values.standby_passphrase } : {})
				};
				standby = await withStepUp(() => saveStandby(body));
			});

			syncDraft();
		});
	}

	/* ── Action handlers (Measure, Test alert, Sync standby, Take over) ── */
	let measuring = $state(false);
	let measureLine = $state<{ message: string; tone: 'ok' | 'error' | 'neutral' }>({
		message: '',
		tone: 'neutral'
	});
	async function measure() {
		measuring = true;
		try {
			storage = await measureStorage();
			measureLine = { message: t('system.storage.measured'), tone: 'ok' };
		} catch (err) {
			measureLine = { message: failureText(err, t('system.load_failed')) ?? '', tone: 'error' };
		} finally {
			measuring = false;
		}
	}

	let testingAlert = $state(false);
	let alertTestLine = $state<{ message: string; tone: 'ok' | 'error' | 'neutral' }>({
		message: '',
		tone: 'neutral'
	});
	async function sendTestAlert() {
		testingAlert = true;
		alertTestLine = { message: '', tone: 'neutral' };
		try {
			const n = await testAlerts();
			alertTestLine = {
				message: tn('system.alerts.test_sent_one', 'system.alerts.test_sent_other', n),
				tone: 'ok'
			};
		} catch (err) {
			alertTestLine = {
				message: failureText(err, t('system.alerts.test_failed')) ?? '',
				tone: 'error'
			};
		} finally {
			testingAlert = false;
		}
	}

	let standbyBusy = $state<'' | 'sync' | 'take' | 'witness' | 'go-on'>('');
	let standbyActionLine = $state<{ message: string; tone: 'ok' | 'error' | 'neutral' }>({
		message: '',
		tone: 'neutral'
	});
	async function runStandbySync() {
		standbyBusy = 'sync';
		standbyActionLine = { message: '', tone: 'neutral' };
		try {
			standby = await syncStandby();
			// A file was left out, and the standby has a checked backup all the same
			const left = standby.state.sync_error;
			standbyActionLine = left
				? { message: left, tone: 'error' }
				: { message: t('system.standby.synced'), tone: 'ok' };
		} catch (err) {
			standbyActionLine = {
				message: failureText(err, t('system.standby.sync_failed')) ?? '',
				tone: 'error'
			};
			// The state says in full why there is none
			standby = await getStandby().catch(() => standby);
		} finally {
			standbyBusy = '';
		}
	}

	async function leaveWitnessOff() {
		standbyBusy = 'witness';
		try {
			standby = await withStepUp(() => saveStandby({ witness: false }));
			standbyActionLine = { message: '', tone: 'neutral' };
		} catch (err) {
			standbyActionLine = { message: failureText(err, t('system.save_failed')) ?? '', tone: 'error' };
		} finally {
			standbyBusy = '';
		}
	}

	/** Another server took over: this one becomes its standby, once saved */
	function becomeStandby() {
		const other = standby?.other_active;
		if (!other) return;
		draft.set('standby_role', 'standby');
		if (!draft.values.standby_active_url) draft.set('standby_active_url', other.active_url);
		if (!draft.values.standby_target_id) draft.set('standby_target_id', other.target_id);
	}

	async function goOn() {
		const ok = await confirm({
			title: t('system.standby.go_on_title'),
			message: t('system.standby.go_on_message'),
			confirmLabel: t('system.standby.go_on')
		});
		if (!ok) return;
		standbyBusy = 'go-on';
		try {
			standby = await withStepUp(() => goOnActive());
			standbyActionLine = { message: '', tone: 'neutral' };
		} catch (err) {
			standbyActionLine = { message: failureText(err, t('system.save_failed')) ?? '', tone: 'error' };
		} finally {
			standbyBusy = '';
		}
	}

	async function runTakeOver() {
		const ok = await confirm({
			title: t('system.standby.take_over_title'),
			message: t('system.standby.take_over_message'),
			confirmLabel: t('system.standby.take_over_confirm'),
			danger: true
		});
		if (!ok) return;
		standbyBusy = 'take';
		try {
			standby = await withStepUp(() => takeOver());
			standbyActionLine = { message: t('system.standby.taking_over'), tone: 'ok' };
		} catch (err) {
			const text = failureText(err, t('system.standby.take_over_failed'));
			if (text) standbyActionLine = { message: text, tone: 'error' };
		} finally {
			standbyBusy = '';
		}
	}

	function toggleScheduleTarget(id: string, on: boolean) {
		const next = draft.values.sched_target_ids.filter((x) => x !== id);
		draft.set('sched_target_ids', on ? [...next, id] : next);
	}

	function topicHint(key: AlertTopicKey): string | undefined {
		const hint = TOPIC_KEY[key].hint;
		return hint ? t(hint) : undefined;
	}

	function toggleAlertTopic(key: string, on: boolean) {
		draft.set('alert_topics', { ...draft.values.alert_topics, [key]: on });
	}

	const frequencies = $derived(
		(['hourly', 'daily', 'weekly'] as const).map((f) => ({ value: f, label: t(FREQUENCY_KEY[f]) }))
	);
	const weekdays = $derived(
		[1, 2, 3, 4, 5, 6, 0].map((d) => ({ value: d, label: formatWeekday(d, { words: true }) }))
	);
	const targetOptions = $derived(targets.map((x) => ({ value: x.id, label: x.name })));
	const standbySaid = $derived(standby ? standbySummary(standby) : null);

	const areaColumns = $derived<Column<StorageArea>[]>([
		{ id: 'area', label: t('system.storage.col_area'), cell: areaCell, primary: true },
		{ id: 'size', label: t('system.storage.col_size'), cell: sizeCell, align: 'num' },
		{ id: 'rows', label: t('system.storage.col_rows'), cell: rowsCell, align: 'num' },
		{ id: 'retention', label: t('system.storage.col_retention'), cell: retentionCell, minWidth: '12rem' }
	]);
</script>

{#snippet areaCell(a: StorageArea)}{t(AREA_KEY[a.key])}{/snippet}
{#snippet sizeCell(a: StorageArea)}{a.size_bytes < 0 ? '' : formatBytes(a.size_bytes)}{/snippet}
{#snippet rowsCell(a: StorageArea)}{a.rows < 0 ? '' : formatNumber(a.rows)}{/snippet}
{#snippet retentionCell(a: StorageArea)}
	{@const r = retentionSaid(a)}
	{t(r.key, r.vars)}
	{#if a.settings_path}
		<a class="cell-link" href={link(a.settings_path)}>{t('system.storage.change')}</a>
	{/if}
{/snippet}

{#snippet diskItem(d: StorageDisk)}
	<li class="disk">
		<div class="disk-head">
			<span class="mono" dir="ltr">{d.path}</span>
			<Status tone={DISK_TONE[d.state]} label={t(DISK_KEY[d.state])} />
		</div>
		<Meter
			value={d.total_bytes - d.free_bytes}
			max={d.total_bytes}
			high={100 - (storage?.thresholds.low_free_percent ?? 15)}
			full={100 - (storage?.thresholds.full_free_percent ?? 5)}
			text={t('system.storage.free_of', {
				free: formatBytes(d.free_bytes),
				total: formatBytes(d.total_bytes)
			})}
		/>
	</li>
{/snippet}

{#snippet standbyActive()}<Status
		tone={ACTIVE_TONE[standby?.state.active ?? 'unknown']}
		label={t(ACTIVE_KEY[standby?.state.active ?? 'unknown'])}
	/>{/snippet}
{#snippet standbyProbed()}<Time value={standby?.state.probed_at} empty={t('system.never')} />{/snippet}
{#snippet standbySynced()}<Time value={standby?.state.synced_at} empty={t('system.never')} />{/snippet}
{#snippet standbySigns()}
	{@const s = standby?.state}
	{#if s?.witness_state === 'alive' || s?.witness_state === 'silent'}<Time
			value={s.witness_seen_at}
			empty={t('system.never')}
		/>{:else}{t(s?.witness_state === 'away' ? 'system.standby.signs_away' : 'system.standby.signs_none')}{/if}
	{s?.witness_error ?? ''}
{/snippet}
{#snippet standbyBackupMade()}<Time
		value={standby?.state.backup_created_at}
		empty={t('system.none')}
	/>{/snippet}

{#if !allowed}
	<NoAccess />
{:else if error}
	<States kind="error" message={error} onretry={() => void load()} />
{:else if !loaded}
	<States kind="loading" />
{:else}
	<div class="settings-unified">
		<SettingsBody>
			{#if hasBackupView}
				<RecentBackupsBlock
					canRun={canBackupRun}
					canRestore={canBackupRestore}
					onstatus={(st) => (backupStatus = st)}
				>
					{#snippet between(started)}
						{#if schedule}
							<SettingsGroup
								id="backup-schedule"
								title={t('backups.schedule_title')}
								consequence={schedule.next_run_at && schedule.enabled
									? t('backups.next_run', { at: formatDateTime(schedule.next_run_at) })
									: t('backups.schedule_off')}
								level={3}
							>
								<SettingRow
									id="backup-schedule-enabled"
									label={t('backups.schedule_enabled')}
									changed={draft.isChanged('sched_enabled')}
								>
									{#snippet control(f)}
										<RailToggle
											id={f.id}
											describedby={f.describedby}
											checked={draft.values.sched_enabled}
											disabled={!canBackupRun}
											onLabel={draft.values.sched_time}
											offLabel={t('settings_ui.off')}
											onchange={(on) => draft.set('sched_enabled', on)}
										/>
									{/snippet}
								</SettingRow>
								<SettingRow
									id="backup-frequency"
									label={t('backups.frequency')}
									changed={draft.isChanged('sched_frequency')}
								>
									{#snippet control(f)}
										<Select
											id={f.id}
											describedby={f.describedby}
											disabled={!canBackupRun}
											options={frequencies}
											value={draft.values.sched_frequency}
											{...showWhenControl(
												'backup-weekday-fields',
												draft.values.sched_frequency === 'weekly',
												{
													expanded: false
												}
											)}
											onchange={(e) =>
												draft.set(
													'sched_frequency',
													(e.currentTarget as HTMLSelectElement).value as BackupSchedule['frequency']
												)}
										/>
									{/snippet}
								</SettingRow>
								<ShowWhen
									id="backup-weekday-fields"
									when={draft.values.sched_frequency === 'weekly'}
									whenLabel={t(FREQUENCY_KEY.weekly)}
								>
									<SettingRow
										id="backup-weekday"
										label={t('backups.weekday')}
										changed={draft.isChanged('sched_weekday')}
									>
										{#snippet control(f)}
											<Select
												id={f.id}
												describedby={f.describedby}
												disabled={!canBackupRun}
												options={weekdays}
												value={draft.values.sched_weekday}
												onchange={(e) =>
													draft.set('sched_weekday', Number((e.currentTarget as HTMLSelectElement).value))}
											/>
										{/snippet}
									</SettingRow>
								</ShowWhen>
								<SettingRow
									id="backup-time"
									label={draft.values.sched_frequency === 'hourly' ? t('backups.minute') : t('backups.time')}
									help={t('backups.time_help', { zone: schedule.time_zone })}
									changed={draft.isChanged('sched_time')}
									error={schedErr('time')}
								>
									{#snippet control(f)}
										<Input
											id={f.id}
											describedby={f.describedby}
											invalid={f.invalid}
											type="time"
											width="medium"
											disabled={!canBackupRun}
											value={draft.values.sched_time}
											oninput={(e) => draft.set('sched_time', (e.currentTarget as HTMLInputElement).value)}
										/>
									{/snippet}
								</SettingRow>
								<SettingRow
									id="backup-keep-count"
									label={t('backups.keep_count')}
									help={t('backups.keep_count_help')}
									changed={draft.isChanged('sched_keep_count')}
									error={schedErr('keep_count')}
								>
									{#snippet control(f)}
										<Input
											id={f.id}
											describedby={f.describedby}
											invalid={f.invalid}
											type="number"
											width="short"
											min={0}
											max={1000}
											disabled={!canBackupRun}
											value={draft.values.sched_keep_count}
											oninput={(e) => draft.set('sched_keep_count', Number(e.currentTarget.value))}
										/>
									{/snippet}
								</SettingRow>
								<SettingRow
									id="backup-schedule-passphrase"
									label={t('backups.schedule_passphrase')}
									help={schedule.passphrase_set
										? t('backups.schedule_passphrase_set')
										: t('backups.schedule_passphrase_none')}
									changed={draft.isChanged('sched_passphrase') || draft.isChanged('sched_remove_passphrase')}
									error={schedErr('passphrase')}
								>
									{#snippet control(f)}
										<Input
											id={f.id}
											describedby={f.describedby}
											invalid={f.invalid}
											type="password"
											autocomplete="new-password"
											disabled={!canBackupRestore || draft.values.sched_remove_passphrase}
											value={draft.values.sched_passphrase}
											oninput={(e) =>
												draft.set('sched_passphrase', (e.currentTarget as HTMLInputElement).value)}
										/>
									{/snippet}
									{#if schedule.passphrase_set && canBackupRun}
										<Checkbox
											label={t('backups.schedule_passphrase_remove')}
											checked={draft.values.sched_remove_passphrase}
											onchange={(e) => draft.set('sched_remove_passphrase', e.currentTarget.checked)}
										/>
									{/if}
								</SettingRow>
							</SettingsGroup>

							<Disclosure
								id="backup-schedule-more"
								title={tf('settings.backup.more_schedule', 'More backup options')}
								level={4}
							>
								<div class="disclosure-body">
									<SettingsGroup
										id="backup-retention-more"
										title={tf('settings.backup.retention_targets', 'Age limit and copy targets')}
										level={3}
									>
										<SettingRow
											id="backup-keep-days"
											label={t('backups.keep_days')}
											help={t('backups.keep_days_help')}
											changed={draft.isChanged('sched_keep_days')}
											error={schedErr('keep_days')}
										>
											{#snippet control(f)}
												<Input
													id={f.id}
													describedby={f.describedby}
													invalid={f.invalid}
													type="number"
													width="short"
													min={0}
													max={3650}
													disabled={!canBackupRun}
													value={draft.values.sched_keep_days}
													oninput={(e) => draft.set('sched_keep_days', Number(e.currentTarget.value))}
												/>
											{/snippet}
										</SettingRow>
										{#if targets.length}
											<SettingRow
												id="backup-schedule-targets"
												label={t('backups.schedule_targets')}
												group
												changed={draft.isChanged('sched_target_ids')}
											>
												{#snippet control()}
													<div class="choices">
														{#each targets as tg (tg.id)}
															<Checkbox
																label={tg.name}
																disabled={!canBackupRun}
																checked={draft.values.sched_target_ids.includes(tg.id)}
																onchange={(e) => toggleScheduleTarget(tg.id, e.currentTarget.checked)}
															/>
														{/each}
													</div>
												{/snippet}
											</SettingRow>
										{/if}
									</SettingsGroup>
								</div>
							</Disclosure>
						{/if}

						<TargetsGroup level={3} onchanged={(list) => (targets = list)} onstarted={started} />
					{/snippet}
				</RecentBackupsBlock>
			{/if}

			{#if hasConfig}
				<div id="system-updates" class="updates-slot">
					<UpdatesTab bind:status={updates} />
					<SettingsGroup id="update-settings" title={t('system.tab_updates')} level={3}>
						<SettingRow
							id="update-channel"
							label={t('system.updates.channel')}
							changed={draft.isChanged('upd_channel')}
						>
							{#snippet control(f)}
								<Select
									id={f.id}
									describedby={f.describedby}
									options={CHANNELS.map((c) => ({ value: c, label: t(CHANNEL_KEY[c]) }))}
									disabled={!canWriteConfig}
									value={draft.values.upd_channel}
									onchange={(e) =>
										draft.set(
											'upd_channel',
											(e.currentTarget as HTMLSelectElement).value as (typeof CHANNELS)[number]
										)}
								/>
							{/snippet}
						</SettingRow>
						<SettingRow
							id="update-daily"
							label={t('system.updates.daily')}
							help={t('system.updates.daily_hint')}
							changed={draft.isChanged('upd_check_enabled')}
						>
							{#snippet control(f)}
								<RailToggle
									id={f.id}
									describedby={f.describedby}
									checked={draft.values.upd_check_enabled}
									disabled={!canWriteConfig}
									onchange={(on) => draft.set('upd_check_enabled', on)}
								/>
							{/snippet}
						</SettingRow>
					</SettingsGroup>
				</div>

				<Disclosure
					id="system-more"
					title={tf('settings.backup.more_system', 'More system settings')}
					level={4}
				>
					<div class="disclosure-body">
						{#if clock}
							<SettingsGroup id="system-clock" title={t('system.clock.title')} level={3}>
								<div class="group-body clock">
									<Status
										tone={CLOCK_TONE[clock.state]}
										label={t(CLOCK_KEY[clock.state], { seconds: formatNumber(secondsOff(clock)) })}
									/>
									{#if clock.time_server}<span class="mono" dir="ltr">{clock.time_server}</span>{/if}
									{#if clock.checked_at}<Time value={clock.checked_at} />{/if}
								</div>
							</SettingsGroup>
						{/if}

						{#if storage}
							<div id="system-storage" class="sub-block">
								<SettingsGroup id="storage-disks" title={t('system.storage.disks_title')} level={3}>
									<div class="group-body">
										{#if storage.disks.length === 0}
											<p class="note">{t('system.storage.no_disks')}</p>
										{:else}
											<ul class="disks">
												{#each storage.disks as d (d.path)}{@render diskItem(d)}{/each}
											</ul>
										{/if}
									</div>
								</SettingsGroup>

								<SettingsGroup id="storage-areas" title={t('system.storage.areas_title')} level={3}>
									{#snippet actions()}
										<Button size="sm" icon="refresh" busy={measuring} onclick={() => void measure()}
											>{t('system.storage.measure')}</Button
										>
									{/snippet}
									<div class="group-body">
										<p class="note">
											{t('system.storage.areas_desc')}
											<Time value={storage.measured_at} />
										</p>
										{#if measureLine.message}
											<div class="inline-status">
												<FormStatus message={measureLine.message} tone={measureLine.tone} />
											</div>
										{/if}
										<Table
											rows={storage.areas}
											columns={areaColumns}
											key={(a) => a.key}
											label={t('system.storage.areas_title')}
											emptyText={t('system.storage.areas_empty')}
										/>
									</div>
								</SettingsGroup>

								<SettingsGroup id="storage-thresholds" title={t('system.storage.thresholds_title')} level={3}>
									<SettingRow
										id="storage-low-percent"
										label={t('system.storage.low')}
										help={t('system.storage.low_hint')}
										changed={draft.isChanged('stor_low_free_percent')}
										error={storageError}
									>
										{#snippet control(f)}
											<Input
												id={f.id}
												describedby={f.describedby}
												invalid={f.invalid}
												type="number"
												width="short"
												min={2}
												max={50}
												disabled={!canWriteConfig}
												value={draft.values.stor_low_free_percent}
												oninput={(e) => draft.set('stor_low_free_percent', Number(e.currentTarget.value))}
											/>
										{/snippet}
									</SettingRow>
									<SettingRow
										id="storage-full-percent"
										label={t('system.storage.full')}
										help={t('system.storage.full_hint')}
										changed={draft.isChanged('stor_full_free_percent')}
									>
										{#snippet control(f)}
											<Input
												id={f.id}
												describedby={f.describedby}
												type="number"
												width="short"
												min={1}
												max={49}
												disabled={!canWriteConfig}
												value={draft.values.stor_full_free_percent}
												oninput={(e) => draft.set('stor_full_free_percent', Number(e.currentTarget.value))}
											/>
										{/snippet}
									</SettingRow>
								</SettingsGroup>
							</div>
						{/if}

						{#if alerts}
							<div id="system-alerts" class="sub-block">
								<SettingsGroup id="alerts-group" title={t('system.alerts.title')} level={3}>
									{#snippet actions()}
										<Button
											size="sm"
											icon="send"
											busy={testingAlert}
											disabled={!alerts?.mail_ready}
											onclick={() => void sendTestAlert()}>{t('system.alerts.test')}</Button
										>
									{/snippet}
									{#snippet note()}
										{#if alertTestLine.message}
											<FormStatus message={alertTestLine.message} tone={alertTestLine.tone} />
										{/if}
										{#if !alerts?.mail_ready}
											<Notice tone="warning">
												{t('system.alerts.no_mail')}
												<a href={link('/admin/settings/mail')}>{t('system.alerts.no_mail_link')}</a>
											</Notice>
										{/if}
									{/snippet}
									{#each alerts.topics as topic (topic.key)}
										<SettingRow
											id={`alert-topic-${topic.key}`}
											label={t(TOPIC_KEY[topic.key].label)}
											help={topicHint(topic.key)}
											changed={draft.isChanged('alert_topics') &&
												draft.values.alert_topics[topic.key] !== draft.loaded.alert_topics[topic.key]}
										>
											{#snippet control(f)}
												<RailToggle
													id={f.id}
													describedby={f.describedby}
													checked={!!draft.values.alert_topics[topic.key]}
													disabled={!canWriteConfig}
													onchange={(on) => toggleAlertTopic(topic.key, on)}
												/>
											{/snippet}
										</SettingRow>
									{/each}
									<SettingRow
										id="alert-to-admins"
										label={t('system.alerts.to_admins')}
										help={tn(
											'system.alerts.to_admins_hint_one',
											'system.alerts.to_admins_hint_other',
											alerts.admin_recipients
										)}
										changed={draft.isChanged('alert_to_admins')}
									>
										{#snippet control(f)}
											<RailToggle
												id={f.id}
												describedby={f.describedby}
												checked={draft.values.alert_to_admins}
												disabled={!canWriteConfig}
												onchange={(on) => draft.set('alert_to_admins', on)}
											/>
										{/snippet}
									</SettingRow>
									<SettingRow
										id="alert-addresses"
										label={t('system.alerts.addresses')}
										help={t('system.alerts.addresses_hint')}
										changed={draft.isChanged('alert_addresses')}
										error={alertAddressError}
									>
										{#snippet control(f)}
											<Textarea
												id={f.id}
												describedby={f.describedby}
												invalid={f.invalid}
												rows={3}
												spellcheck={false}
												disabled={!canWriteConfig}
												value={draft.values.alert_addresses}
												oninput={(e) =>
													draft.set('alert_addresses', (e.currentTarget as HTMLTextAreaElement).value)}
											/>
										{/snippet}
									</SettingRow>
									<SettingRow
										id="alert-interval"
										label={t('system.alerts.interval')}
										help={t('system.alerts.interval_hint')}
										changed={draft.isChanged('alert_interval_minutes')}
										error={alertIntervalError}
									>
										{#snippet control(f)}
											<Input
												id={f.id}
												describedby={f.describedby}
												invalid={f.invalid}
												type="number"
												width="short"
												min={5}
												max={1440}
												disabled={!canWriteConfig}
												value={draft.values.alert_interval_minutes}
												oninput={(e) => draft.set('alert_interval_minutes', Number(e.currentTarget.value))}
											/>
										{/snippet}
									</SettingRow>
								</SettingsGroup>
							</div>
						{/if}
						<div id="system-mail-texts" class="embedded-tab">
							<MailTextsTab />
						</div>

						{#if standby}
							<div id="system-standby" class="sub-block">
								<SettingsGroup id="standby-settings" title={t('system.standby.title')} level={3}>
									{#snippet note()}
										{#if !canBackupRestore}
											<ReadOnlyHint writable={false} writes={['backup.restore']} />
										{/if}
										{#if standby?.other_active}
											{@const back = standby.other_active.state === 'stepped_back'}
											<p class="summary">
												<Status
													tone="danger"
													label={t(
														back ? 'system.standby.other_back_title' : 'system.standby.other_both_title'
													)}
												/>
											</p>
											<p class="note">
												{t(back ? 'system.standby.other_back' : 'system.standby.other_both', {
													date: formatDateTime(standby.other_active.since)
												})}
											</p>
											{#if canBackupRestore}
												<div class="actions">
													<Button size="sm" onclick={becomeStandby}>{t('system.standby.become')}</Button>
													<Button size="sm" busy={standbyBusy === 'go-on'} onclick={() => void goOn()}
														>{t('system.standby.go_on')}</Button
													>
													<FormStatus message={standbyActionLine.message} tone={standbyActionLine.tone} />
												</div>
											{/if}
										{:else if standbySaid}
											<p class="summary">
												<Status tone={standbySaid.tone} label={t(standbySaid.key, standbySaid.vars)} />
											</p>
										{/if}
										{#if standby && (standby.role === 'standby' || standby.running)}
											<Facts
												label={t('system.standby.state_title')}
												items={[
													{ label: t('system.standby.active_server'), value: standbyActive },
													{ label: t('system.standby.last_check'), value: standbyProbed },
													...(standby.state.witness_state === 'off'
														? []
														: [{ label: t('system.standby.signs'), value: standbySigns }]),
													{ label: t('system.standby.newest_backup'), value: standbyBackupMade },
													{
														label: t('system.standby.backup_version'),
														value: standby.state.backup_version,
														empty: t('system.none')
													},
													{ label: t('system.standby.last_sync'), value: standbySynced },
													{
														label: t('system.standby.sync_error'),
														value: standby.state.sync_error,
														empty: t('system.none')
													}
												]}
											/>
											<div class="actions">
												<Button
													size="sm"
													icon="sync"
													busy={standbyBusy === 'sync'}
													onclick={() => void runStandbySync()}>{t('system.standby.sync')}</Button
												>
												<FormStatus message={standbyActionLine.message} tone={standbyActionLine.tone} />
											</div>
										{/if}
										{#if hasBackupView && targets.length === 0}
											<Notice message={t('system.standby.no_targets')} />
										{/if}
									{/snippet}
									<SettingRow
										id="standby-role"
										label={t('system.standby.role')}
										help={`${t('system.standby.role_hint')} ${t('system.standby.role_effect')}`}
										changed={draft.isChanged('standby_role')}
									>
										{#snippet control(f)}
											<Select
												id={f.id}
												describedby={f.describedby}
												options={ROLES.map((r) => ({ value: r, label: t(ROLE_KEY[r]) }))}
												disabled={!canBackupRestore}
												value={draft.values.standby_role}
												{...showWhenControl('standby-fields', draft.values.standby_role === 'standby', {
													expanded: false
												})}
												onchange={(e) =>
													draft.set(
														'standby_role',
														(e.currentTarget as HTMLSelectElement).value as StandbyRole
													)}
											/>
										{/snippet}
									</SettingRow>
									<ShowWhen
										id="standby-fields"
										when={draft.values.standby_role === 'standby'}
										whenLabel={t('system.standby.role_standby')}
									>
										<SettingRow
											id="standby-active-url"
											label={t('system.standby.active_url')}
											help={t('system.standby.active_url_hint')}
											changed={draft.isChanged('standby_active_url')}
											error={standbyUrlError}
										>
											{#snippet control(f)}
												<Input
													id={f.id}
													describedby={f.describedby}
													invalid={f.invalid}
													type="url"
													spellcheck={false}
													placeholder={URL_EXAMPLE}
													disabled={!canBackupRestore}
													value={draft.values.standby_active_url}
													oninput={(e) =>
														draft.set('standby_active_url', (e.currentTarget as HTMLInputElement).value)}
												/>
											{/snippet}
										</SettingRow>
										<SettingRow
											id="standby-target"
											label={t('system.standby.target')}
											help={t('system.standby.target_hint')}
											changed={draft.isChanged('standby_target_id')}
											error={standbyTargetError}
										>
											{#snippet control(f)}
												<Select
													id={f.id}
													describedby={f.describedby}
													options={[
														{ value: '', label: t('system.standby.target_choose') },
														...targetOptions
													]}
													disabled={!canBackupRestore}
													value={draft.values.standby_target_id}
													onchange={(e) =>
														draft.set('standby_target_id', (e.currentTarget as HTMLSelectElement).value)}
												/>
											{/snippet}
										</SettingRow>
										<SettingRow
											id="standby-passphrase"
											label={t('system.standby.passphrase')}
											help={standby.passphrase_set
												? t('system.standby.passphrase_stored')
												: t('system.standby.passphrase_hint')}
											changed={draft.isChanged('standby_passphrase')}
										>
											{#snippet control(f)}
												<Input
													id={f.id}
													describedby={f.describedby}
													type="password"
													autocomplete="new-password"
													disabled={!canBackupRestore}
													value={draft.values.standby_passphrase}
													oninput={(e) =>
														draft.set('standby_passphrase', (e.currentTarget as HTMLInputElement).value)}
												/>
											{/snippet}
										</SettingRow>
										<SettingRow
											id="standby-sync-minutes"
											label={t('system.standby.sync_minutes')}
											help={t('system.standby.sync_minutes_hint')}
											changed={draft.isChanged('standby_sync_minutes')}
										>
											{#snippet control(f)}
												<Input
													id={f.id}
													describedby={f.describedby}
													type="number"
													width="short"
													min={5}
													max={1440}
													disabled={!canBackupRestore}
													value={draft.values.standby_sync_minutes}
													oninput={(e) => draft.set('standby_sync_minutes', Number(e.currentTarget.value))}
												/>
											{/snippet}
										</SettingRow>
										<SettingRow
											id="standby-probe-seconds"
											label={t('system.standby.probe_seconds')}
											help={t('system.standby.probe_seconds_hint')}
											changed={draft.isChanged('standby_probe_seconds')}
										>
											{#snippet control(f)}
												<Input
													id={f.id}
													describedby={f.describedby}
													type="number"
													width="short"
													min={10}
													max={600}
													disabled={!canBackupRestore}
													value={draft.values.standby_probe_seconds}
													oninput={(e) => draft.set('standby_probe_seconds', Number(e.currentTarget.value))}
												/>
											{/snippet}
										</SettingRow>
										<SettingRow
											id="standby-failures"
											label={t('system.standby.failures')}
											help={t('system.standby.failures_hint')}
											changed={draft.isChanged('standby_failures_to_take_over')}
										>
											{#snippet control(f)}
												<Input
													id={f.id}
													describedby={f.describedby}
													type="number"
													width="short"
													min={2}
													max={100}
													disabled={!canBackupRestore}
													value={draft.values.standby_failures_to_take_over}
													oninput={(e) =>
														draft.set('standby_failures_to_take_over', Number(e.currentTarget.value))}
												/>
											{/snippet}
										</SettingRow>
										<SettingRow
											id="standby-auto"
											label={t('system.standby.auto')}
											help={t('system.standby.auto_hint')}
											changed={draft.isChanged('standby_auto_take_over')}
										>
											{#snippet control(f)}
												<RailToggle
													id={f.id}
													describedby={f.describedby}
													checked={draft.values.standby_auto_take_over}
													disabled={!canBackupRestore}
													onchange={(on) => draft.set('standby_auto_take_over', on)}
												/>
											{/snippet}
										</SettingRow>
										<ShowWhen
											id="standby-witness-field"
											when={draft.values.standby_auto_take_over}
											whenLabel={t('system.standby.auto')}
										>
											<SettingRow
												id="standby-witness"
												label={t('system.standby.witness')}
												help={t('system.standby.witness_hint')}
												changed={draft.isChanged('standby_witness')}
											>
												{#snippet control(f)}
													<RailToggle
														id={f.id}
														describedby={f.describedby}
														checked={draft.values.standby_witness}
														disabled={!canBackupRestore}
														onchange={(on) => draft.set('standby_witness', on)}
													/>
													{#if canBackupRestore && standby && !standby.witness_decided && !draft.values.standby_witness}
														<Button
															size="sm"
															busy={standbyBusy === 'witness'}
															onclick={() => void leaveWitnessOff()}
															>{t('system.standby.witness_leave_off')}</Button
														>
													{/if}
												{/snippet}
											</SettingRow>
										</ShowWhen>
										<SettingRow
											id="standby-hook"
											label={t('system.standby.hook')}
											help={t('system.standby.hook_hint')}
											changed={draft.isChanged('standby_hook')}
										>
											{#snippet control(f)}
												<Input
													id={f.id}
													describedby={f.describedby}
													spellcheck={false}
													placeholder={HOOK_EXAMPLE}
													disabled={!canBackupRestore}
													value={draft.values.standby_hook}
													oninput={(e) =>
														draft.set('standby_hook', (e.currentTarget as HTMLInputElement).value)}
												/>
											{/snippet}
										</SettingRow>
									</ShowWhen>
								</SettingsGroup>

								{#if canBackupRestore && standby.role === 'standby'}
									<section class="section danger-zone" aria-labelledby="standby-take-title">
										<h3 id="standby-take-title">{t('system.standby.take_over_section')}</h3>
										<p class="note">{t('system.standby.take_over_desc')}</p>
										<div class="actions">
											<Button
												variant="danger-quiet"
												busy={standbyBusy === 'take'}
												disabled={!standby.state.backup_id}
												onclick={() => void runTakeOver()}>{t('system.standby.take_over')}</Button
											>
										</div>
									</section>
								{/if}
							</div>
						{/if}

						<div id="system-advanced" class="embedded-tab">
							<AdvancedTab />
						</div>
					</div>
				</Disclosure>
			{/if}

			{#snippet bar()}
				{#if canBackupRun || canWriteConfig || canBackupRestore}
					<ChangesBar
						{draft}
						onsave={save}
						applies={tf(
							'settings.backup.applies',
							'Changes apply after saving; standby role changes need a restart. System changes ask for your password.'
						)}
					/>
				{/if}
			{/snippet}
		</SettingsBody>
	</div>
	<StepUpHost />
{/if}

<style>
	/* A block inside another one: that one's gap is enough */
	:global(#standby-witness-field) {
		margin-bottom: 0;
	}

	.sub-block {
		display: flex;
		flex-direction: column;
		gap: 20px;
		min-width: 0;
	}
	.updates-slot {
		display: flex;
		flex-direction: column;
		gap: 20px;
		max-width: var(--np-reading-w, 720px);
	}
	.updates-slot :global(h2) {
		font-size: 13px;
		font-weight: 600;
		color: var(--np-ink-2);
	}
	.embedded-tab {
		max-width: var(--np-reading-w, 720px);
	}
	.embedded-tab :global(h2) {
		font-size: 13px;
		font-weight: 600;
		color: var(--np-ink-2);
	}
	.choices {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
	}
	.disks {
		list-style: none;
		margin: 0;
		padding: 0;
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
		max-width: var(--measure);
	}
	.disk {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
	}
	.clock {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		gap: var(--space-1) var(--space-3);
	}
	.disk-head {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-3);
		justify-content: space-between;
		align-items: baseline;
	}
	.note {
		margin: 0 0 var(--space-3);
		color: var(--text-muted);
		font-size: var(--text-sm);
		max-width: var(--measure);
	}
	.inline-status {
		margin-bottom: var(--space-2);
	}
	.summary {
		margin: 0;
	}
	.cell-link {
		margin-inline-start: var(--space-2);
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
		align-items: center;
	}
</style>
