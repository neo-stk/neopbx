<!--
  The server's voicemail settings (server.config): how long a message may
  be and what ends it, how many a box keeps and how they go out by mail,
  the PIN rules, how long messages stay and the quota, and whether the
  dial-in menu may call a caller back (GET and PATCH
  /api/voicemail/settings, GET /api/voicemail/usage). A save from a
  browser session needs a step-up.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { listBackupTargets, type BackupTarget } from '#lib/api/backups.ts';
	import {
		DELIVERIES,
		getSettings,
		getUsage,
		purgeMessages,
		saveSettings,
		type Settings,
		type Delivery,
		type Usage
	} from '#lib/api/voicemail.ts';
	import { formatBytes, formatPercent } from '#lib/i18n/format.ts';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import { withStepUp } from '#lib/people/step-up.svelte.ts';
	import { pluralKey, t } from '#lib/i18n/i18n.svelte.ts';
	import { can, canWrite } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import States from '#lib/ui/States.svelte';
	import ChangesBar from '#lib/ui/settings/ChangesBar.svelte';
	import SettingRow from '#lib/ui/settings/SettingRow.svelte';
	import SettingsBody from '#lib/ui/settings/SettingsBody.svelte';
	import SettingsGroup from '#lib/ui/settings/SettingsGroup.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import { SettingsDraft, saveAndConfirm } from '#lib/ui/settings/draft.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import { DELIVERY_KEY, serverChange, serverProblem, serverValues, type ServerValues } from './voicemail.ts';

	const draft = new SettingsDraft<ServerValues>(serverValues(null), {
		max_message_seconds: { label: t('voicemail.srv_max_length') },
		min_message_seconds: { label: t('voicemail.srv_min_length') },
		silence_seconds: { label: t('voicemail.srv_silence') },
		max_messages: { label: t('voicemail.srv_max_messages') },
		default_delivery: { label: t('voicemail.srv_default_delivery') },
		attach_max_mib: { label: t('voicemail.srv_attach_max') },
		pin_min_length: { label: t('voicemail.srv_pin_length') },
		pin_max_failures: { label: t('voicemail.srv_pin_failures') },
		pin_lockout_seconds: { label: t('voicemail.srv_pin_lockout') },
		retention_days: { label: t('voicemail.srv_retention') },
		quota_mib: { label: t('voicemail.srv_quota') },
		warn_percent: { label: t('voicemail.srv_warn') },
		callback: { label: t('voicemail.srv_callback') },
		callback_outside: { label: t('voicemail.srv_callback_outside') },
		archive_target_id: {
			label: t('voicemail.srv_archive_target'),
			format: (v) => targetOptions.find((o) => o.value === v)?.label ?? String(v)
		},
		archive_after_days: { label: t('voicemail.srv_archive_after') },
		archive_keep: { label: t('voicemail.srv_archive_keep') }
	});
	$effect(() => draft.track());

	let loaded = $state(false);
	let error = $state<string | null>(null);
	let usage = $state.raw<Usage | null>(null);
	let archive = $state.raw<Settings['archive'] | null>(null);
	let targets = $state.raw<BackupTarget[]>([]);
	/** The archive sends messages to a backup target: choosing it takes the right to see them */
	const canArchive = can('backup.view');

	async function load() {
		try {
			const s = await getSettings();
			draft.load(serverValues(s));
			archive = s.archive;
			loaded = true;
			error = null;
		} catch (err) {
			error = err instanceof Error && err.message ? err.message : t('settings.load_failed');
		}
		try {
			usage = await getUsage();
		} catch {
			usage = null;
		}
		if (canArchive) {
			try {
				targets = (await listBackupTargets()).items;
			} catch {
				targets = [];
			}
		}
	}

	let purging = $state(false);

	async function purge() {
		const ok = await confirm({
			title: t('voicemail.purge_title'),
			message: t('voicemail.purge_text'),
			check: { label: t('voicemail.purge_check'), required: true },
			confirmLabel: t('voicemail.purge_confirm'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		purging = true;
		try {
			const { messages } = await withStepUp(() => purgeMessages());
			toast.success(
				t(pluralKey('voicemail.purge_done_one', 'voicemail.purge_done_other', messages), { count: messages })
			);
			usage = await getUsage();
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('voicemail.action_failed'));
		} finally {
			purging = false;
		}
	}

	$effect(() => {
		untrack(() => void load());
	});

	async function save() {
		await saveAndConfirm(draft, async (changes) => {
			const saved = await withStepUp(() =>
				saveSettings(
					serverChange(
						draft.values,
						changes.map((c) => c.field)
					)
				)
			);
			draft.load(serverValues(saved));
			archive = saved.archive;
		});
	}

	const problem = (field: string) => {
		const key = serverProblem(draft.values, field);
		return key ? t(key) : '';
	};
	const deliveryOptions = $derived(DELIVERIES.map((d) => ({ value: d, label: t(DELIVERY_KEY[d]) })));
	const targetOptions = $derived([
		{ value: '', label: t('voicemail.srv_archive_none') },
		...targets.map((x) => ({ value: x.id, label: x.name }))
	]);
	const usageText = $derived(
		usage
			? usage.quota_bytes
				? t('voicemail.srv_usage_quota', {
						size: formatBytes(usage.size_bytes),
						quota: formatBytes(usage.quota_bytes),
						percent: formatPercent(usage.used_percent)
					})
				: t('voicemail.srv_usage', { size: formatBytes(usage.size_bytes), count: usage.messages })
			: ''
	);
</script>

{#snippet number(
	field: keyof ServerValues & string,
	f: { id: string; describedby: string | undefined; invalid: boolean },
	min: number,
	max: number
)}
	<Input
		id={f.id}
		describedby={f.describedby}
		invalid={f.invalid}
		type="number"
		width="short"
		{min}
		{max}
		value={draft.values[field] as number}
		oninput={(e) => draft.set(field, Number(e.currentTarget.value))}
	/>
{/snippet}

{#if error}
	<States kind="error" message={error} onretry={() => void load()} />
{:else if !loaded}
	<States kind="loading" />
{:else}
	<SettingsBody>
		<SettingsGroup
			id="vm-srv-recording"
			title={t('voicemail.srv_recording_title')}
			consequence={t('voicemail.srv_new_messages')}
		>
			<SettingRow
				id="vm-srv-max-length"
				label={t('voicemail.srv_max_length')}
				help={t('voicemail.srv_max_length_help')}
				changed={draft.isChanged('max_message_seconds')}
				error={problem('max_message_seconds')}
			>
				{#snippet control(f)}{@render number('max_message_seconds', f, 10, 3600)}{/snippet}
			</SettingRow>
			<SettingRow
				id="vm-srv-min-length"
				label={t('voicemail.srv_min_length')}
				help={t('voicemail.srv_min_length_help')}
				changed={draft.isChanged('min_message_seconds')}
				error={problem('min_message_seconds')}
			>
				{#snippet control(f)}{@render number('min_message_seconds', f, 0, 30)}{/snippet}
			</SettingRow>
			<SettingRow
				id="vm-srv-silence"
				label={t('voicemail.srv_silence')}
				help={t('voicemail.srv_silence_help')}
				changed={draft.isChanged('silence_seconds')}
				error={problem('silence_seconds')}
			>
				{#snippet control(f)}{@render number('silence_seconds', f, 0, 60)}{/snippet}
			</SettingRow>
		</SettingsGroup>

		<SettingsGroup
			id="vm-srv-boxes"
			title={t('voicemail.srv_boxes_title')}
			consequence={t('voicemail.applies_now')}
		>
			<SettingRow
				id="vm-srv-max-messages"
				label={t('voicemail.srv_max_messages')}
				help={t('voicemail.srv_max_messages_help')}
				changed={draft.isChanged('max_messages')}
				error={problem('max_messages')}
			>
				{#snippet control(f)}{@render number('max_messages', f, 1, 10000)}{/snippet}
			</SettingRow>
			<SettingRow
				id="vm-srv-delivery"
				label={t('voicemail.srv_default_delivery')}
				help={t('voicemail.srv_default_delivery_help')}
				changed={draft.isChanged('default_delivery')}
			>
				{#snippet control(f)}<Select
						id={f.id}
						describedby={f.describedby}
						width="medium"
						options={deliveryOptions}
						value={draft.values.default_delivery}
						onchange={(e) => draft.set('default_delivery', e.currentTarget.value as Delivery)}
					/>{/snippet}
			</SettingRow>
			<SettingRow
				id="vm-srv-attach"
				label={t('voicemail.srv_attach_max')}
				help={t('voicemail.srv_attach_max_help')}
				changed={draft.isChanged('attach_max_mib')}
				error={problem('attach_max_mib')}
			>
				{#snippet control(f)}{@render number('attach_max_mib', f, 0, 25)}{/snippet}
			</SettingRow>
			<SettingRow
				id="vm-srv-callback"
				label={t('voicemail.srv_callback')}
				help={t('voicemail.srv_callback_help')}
				checked={draft.values.callback}
				changed={draft.isChanged('callback')}
				onchange={(on) => draft.set('callback', on)}
			/>
			{#if draft.values.callback}
				<SettingRow
					id="vm-srv-callback-outside"
					label={t('voicemail.srv_callback_outside')}
					help={t('voicemail.srv_callback_outside_help')}
					checked={draft.values.callback_outside}
					changed={draft.isChanged('callback_outside')}
					onchange={(on) => draft.set('callback_outside', on)}
				/>
			{/if}
		</SettingsGroup>

		<SettingsGroup
			id="vm-srv-pin"
			title={t('voicemail.srv_pin_title')}
			description={t('voicemail.srv_pin_desc')}
			consequence={t('voicemail.applies_now')}
		>
			<SettingRow
				id="vm-srv-pin-length"
				label={t('voicemail.srv_pin_length')}
				changed={draft.isChanged('pin_min_length')}
				error={problem('pin_min_length')}
			>
				{#snippet control(f)}{@render number('pin_min_length', f, 4, 12)}{/snippet}
			</SettingRow>
			<SettingRow
				id="vm-srv-pin-failures"
				label={t('voicemail.srv_pin_failures')}
				changed={draft.isChanged('pin_max_failures')}
			>
				{#snippet control(f)}{@render number('pin_max_failures', f, 1, 20)}{/snippet}
			</SettingRow>
			<SettingRow
				id="vm-srv-pin-lockout"
				label={t('voicemail.srv_pin_lockout')}
				help={t('voicemail.srv_pin_lockout_help')}
				changed={draft.isChanged('pin_lockout_seconds')}
			>
				{#snippet control(f)}{@render number('pin_lockout_seconds', f, 60, 86400)}{/snippet}
			</SettingRow>
		</SettingsGroup>

		<SettingsGroup
			id="vm-srv-keeping"
			title={t('voicemail.srv_keeping_title')}
			description={usageText}
			consequence={t('voicemail.srv_hourly')}
		>
			<SettingRow
				id="vm-srv-retention"
				label={t('voicemail.srv_retention')}
				help={t('voicemail.srv_retention_help')}
				changed={draft.isChanged('retention_days')}
				error={problem('retention_days')}
			>
				{#snippet control(f)}{@render number('retention_days', f, 0, 3650)}{/snippet}
			</SettingRow>
			<SettingRow
				id="vm-srv-quota"
				label={t('voicemail.srv_quota')}
				help={t('voicemail.srv_quota_help')}
				changed={draft.isChanged('quota_mib')}
				error={problem('quota_mib')}
			>
				{#snippet control(f)}{@render number('quota_mib', f, 0, 10_000_000)}{/snippet}
			</SettingRow>
			<SettingRow
				id="vm-srv-warn"
				label={t('voicemail.srv_warn')}
				help={t('voicemail.srv_warn_help')}
				changed={draft.isChanged('warn_percent')}
			>
				{#snippet control(f)}{@render number('warn_percent', f, 1, 100)}{/snippet}
			</SettingRow>
			{#if canWrite('voicemail.edit')}
				<div class="purge">
					<Button class="vm-purge" icon={ICONS.delete} busy={purging} onclick={() => void purge()}
						>{t('voicemail.purge')}</Button
					>
				</div>
			{/if}
		</SettingsGroup>

		{#if canArchive}
			<SettingsGroup
				id="vm-srv-archive"
				title={t('voicemail.srv_archive_title')}
				consequence={t('voicemail.srv_hourly')}
			>
				{#if archive?.failed}
					<FormStatus
						tone="error"
						message={t('voicemail.srv_archive_failed', { error: archive.last_error })}
					/>
				{/if}
				<SettingRow
					id="vm-srv-archive-target"
					label={t('voicemail.srv_archive_target')}
					help={targets.length ? undefined : t('voicemail.srv_archive_no_targets')}
					changed={draft.isChanged('archive_target_id')}
				>
					{#snippet control(f)}<Select
							id={f.id}
							describedby={f.describedby}
							width="medium"
							options={targetOptions}
							value={draft.values.archive_target_id}
							onchange={(e) => draft.set('archive_target_id', e.currentTarget.value)}
						/>{/snippet}
				</SettingRow>
				{#if draft.values.archive_target_id}
					<SettingRow
						id="vm-srv-archive-after"
						label={t('voicemail.srv_archive_after')}
						help={t('voicemail.srv_archive_after_help')}
						changed={draft.isChanged('archive_after_days')}
						error={problem('archive_after_days')}
					>
						{#snippet control(f)}{@render number('archive_after_days', f, 0, 3650)}{/snippet}
					</SettingRow>
					<SettingRow
						id="vm-srv-archive-keep"
						label={t('voicemail.srv_archive_keep')}
						help={t('voicemail.srv_archive_keep_help')}
						checked={draft.values.archive_keep}
						changed={draft.isChanged('archive_keep')}
						onchange={(on) => draft.set('archive_keep', on)}
					/>
				{/if}
			</SettingsGroup>
		{/if}
	</SettingsBody>
	<ChangesBar {draft} onsave={save} />
{/if}
<StepUpHost />

<style>
	.purge {
		margin-block-start: var(--space-4);
	}
</style>
