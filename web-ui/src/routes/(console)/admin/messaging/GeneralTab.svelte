<!--
  The chat's own settings: how long messages are kept, when quiet
  conversations with contacts close, how long a message can be changed,
  the largest file and the malware check, the mail about missed
  messages, and how long website visitors of the live chat are kept. They are the server's: a system role with chat.edit saves them
  (after the password again in a browser), everyone else reads them.
  The malware scanner's address also needs server.config: without it the
  field stays read only.
  The daily archive to a backup target also needs backup.view: without
  it the select and the box stay read only. Turning the archive off asks
  first when days with chats are not archived yet, since retention may
  delete them then; an archive that stopped because the backup schedule
  lost its passphrase goes on unencrypted only with its box ticked.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { getChatSettings, saveChatSettings, type ChatSettings } from '#lib/api/chat.ts';
	import { formatDate, formatNumber, formatWords } from '#lib/i18n/format.ts';
	import { t, tn } from '#lib/i18n/i18n.svelte.ts';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import { can } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Checkbox from '#lib/ui/Checkbox.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import Field from '#lib/ui/Field.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Select from '#lib/ui/Select.svelte';
	import States from '#lib/ui/States.svelte';

	let settings = $state.raw<ChatSettings | null>(null);
	let loading = $state(true);
	let loadError = $state('');
	let busy = $state(false);
	let status = $state('');
	let tone = $state<'ok' | 'error'>('ok');
	let values = $state<
		Record<
			'retention' | 'closeAfter' | 'edit' | 'maxMB' | 'digest' | 'clamd' | 'visitors' | 'archive',
			string | number
		>
	>({
		retention: '0',
		visitors: '30',
		closeAfter: '0',
		edit: '60',
		maxMB: '25',
		digest: '0',
		clamd: '',
		archive: ''
	});
	let archiveTeam = $state(false);
	let archivePlain = $state(false);

	/** The saved archive stopped: saved encrypted, and the schedule lost its passphrase */
	const archiveStopped = $derived(
		!!settings &&
			!!settings.archive_target_id &&
			values.archive === settings.archive_target_id &&
			settings.archive.stays_encrypted &&
			!settings.archive.encrypted
	);

	/** Off, then the backup targets; a target the reader may not see keeps a plain name */
	const archiveOptions = $derived.by(() => {
		if (!settings) return [];
		const out = [
			{ value: '', label: t('chat.settings.archive_off') },
			...settings.archive_targets.map((x) => ({ value: x.id, label: x.name }))
		];
		const id = settings.archive_target_id;
		if (id && !settings.archive_targets.some((x) => x.id === id)) {
			out.push({ value: id, label: t('chat.settings.archive_hidden_target') });
		}
		return out;
	});

	/** The saved archive's last run, in one line; the error itself only with backup.view */
	const archiveStatus = $derived.by(() => {
		const a = settings?.archive;
		if (!a) return '';
		if (a.failed)
			return settings?.can_edit_archive && a.last_error
				? t('chat.settings.archive_failed', { error: a.last_error })
				: t('chat.settings.archive_failed_hidden');
		if (!a.last_run_at || !a.archived_through) return t('chat.settings.archive_waiting');
		const date = formatDate(a.archived_through, { style: 'long' });
		return a.encrypted
			? t('chat.settings.archive_through', { date })
			: t('chat.settings.archive_through_plain', { date });
	});

	function fill(s: ChatSettings) {
		settings = s;
		values = {
			retention: String(s.retention_days),
			visitors: String(s.visitor_retention_days),
			closeAfter: String(s.close_after_days),
			edit: String(s.edit_minutes),
			maxMB: String(Math.round((s.max_file_bytes / (1024 * 1024)) * 10) / 10),
			digest: String(s.digest_minutes),
			clamd: s.clamd_address,
			archive: s.archive_target_id
		};
		archiveTeam = s.archive_team_chats;
		archivePlain = false;
	}

	async function load() {
		loading = true;
		try {
			fill(await getChatSettings());
			loadError = '';
		} catch (err) {
			loadError = err instanceof Error && err.message ? err.message : t('chat.settings.load_failed');
		} finally {
			loading = false;
		}
	}
	$effect(() => untrack(() => void load()));

	/** What each whole number may be, as the server takes it */
	const RANGE = {
		retention: [0, 36500],
		visitors: [1, 3650],
		closeAfter: [0, 3650],
		edit: [0, 10080],
		digest: [0, 10080]
	} as const;
	type NumberField = keyof typeof RANGE;
	/** What is wrong with a number; an emptied field is null and not 0, which means for ever or off */
	function rangeError(field: NumberField): string {
		const [min, max] = RANGE[field];
		const text = String(values[field] ?? '').trim();
		return /^\d+$/.test(text) && Number(text) >= min && Number(text) <= max
			? ''
			: t('logs.retention_range', { min: formatNumber(min), max: formatNumber(max) });
	}

	async function save(e: SubmitEvent) {
		e.preventDefault();
		if ((Object.keys(RANGE) as NumberField[]).some(rangeError)) {
			status = t('certs.fix_fields');
			tone = 'error';
			return;
		}
		const behind = settings?.archive.not_archived_days ?? 0;
		if (settings?.can_edit_archive && settings.archive_target_id && !values.archive && behind > 0) {
			const yes = await confirm({
				title: t('chat.settings.archive_off_title'),
				message: tn(
					'chat.settings.archive_off_message_one',
					'chat.settings.archive_off_message_other',
					behind
				),
				confirmLabel: t('chat.settings.archive_off_confirm'),
				danger: true
			});
			if (!yes) return;
		}
		busy = true;
		status = '';
		try {
			const s = await withStepUp(() =>
				saveChatSettings({
					retention_days: Number(values.retention),
					visitor_retention_days: Number(values.visitors),
					close_after_days: Number(values.closeAfter),
					edit_minutes: Number(values.edit),
					max_file_bytes: Math.round(Number(values.maxMB || 0) * 1024 * 1024),
					digest_minutes: Number(values.digest),
					clamd_address: String(values.clamd).trim(),
					...(settings?.can_edit_archive
						? {
								archive_target_id: String(values.archive),
								archive_team_chats: archiveTeam,
								...(archiveStopped && archivePlain ? { archive_without_encryption: true } : {})
							}
						: {})
				})
			);
			fill(s);
			status = t('chat.settings.saved');
			tone = 'ok';
		} catch (err) {
			const text = failureText(err, t('chat.settings.save_failed'));
			if (text) {
				status = text;
				tone = 'error';
			}
		} finally {
			busy = false;
		}
	}
</script>

{#if loading && !settings}
	<States kind="loading" message={t('chat.settings.loading')} />
{:else if loadError}
	<States kind="error" message={loadError} onretry={() => void load()} />
{:else if settings}
	{#if !settings.can_edit}
		<Notice message={t('chat.settings.read_only')} />
	{/if}
	<form class="settings-form" onsubmit={save} novalidate>
		<fieldset disabled={!settings.can_edit}>
			<Field
				label={t('chat.settings.retention')}
				error={rangeError('retention')}
				hint={t('chat.settings.retention_hint')}
				effect={t('chat.settings.applies_hourly')}
				width="short"
			>
				{#snippet children(f)}<Input
						{...f}
						type="number"
						min={RANGE.retention[0]}
						max={RANGE.retention[1]}
						inputmode="numeric"
						bind:value={values.retention}
					/>{/snippet}
			</Field>
			<Field
				label={t('chat.settings.visitor_retention')}
				error={rangeError('visitors')}
				hint={t('chat.settings.visitor_retention_hint')}
				effect={t('chat.settings.applies_hourly')}
				width="short"
			>
				{#snippet children(f)}<Input
						{...f}
						type="number"
						min={RANGE.visitors[0]}
						max={RANGE.visitors[1]}
						inputmode="numeric"
						bind:value={values.visitors}
					/>{/snippet}
			</Field>
			<Field
				label={t('chat.settings.close_after')}
				error={rangeError('closeAfter')}
				hint={t('chat.settings.close_after_hint')}
				effect={t('chat.settings.applies_hourly')}
				width="short"
			>
				{#snippet children(f)}<Input
						{...f}
						type="number"
						min={RANGE.closeAfter[0]}
						max={RANGE.closeAfter[1]}
						inputmode="numeric"
						bind:value={values.closeAfter}
					/>{/snippet}
			</Field>
			<Field
				label={t('chat.settings.edit_minutes')}
				error={rangeError('edit')}
				hint={t('chat.settings.edit_minutes_hint')}
				effect={t('chat.settings.applies_now')}
				width="short"
			>
				{#snippet children(f)}<Input
						{...f}
						type="number"
						min={RANGE.edit[0]}
						max={RANGE.edit[1]}
						inputmode="numeric"
						bind:value={values.edit}
					/>{/snippet}
			</Field>
			<Field
				label={t('chat.settings.max_file')}
				hint={t('chat.settings.max_file_hint', { types: formatWords(settings.file_types) })}
				effect={t('chat.settings.applies_now')}
				width="short"
			>
				{#snippet children(f)}<Input
						{...f}
						type="number"
						min="1"
						max="100"
						step="0.5"
						inputmode="decimal"
						bind:value={values.maxMB}
					/>{/snippet}
			</Field>
			<Field
				label={t('chat.settings.clamd')}
				hint={t('chat.settings.clamd_hint')}
				effect={t('chat.settings.applies_now')}
				width="medium"
			>
				{#snippet children(f)}<Input
						{...f}
						autocomplete="off"
						spellcheck="false"
						readonly={!can('server.config')}
						bind:value={values.clamd}
					/>{/snippet}
			</Field>
			<Field
				label={t('chat.settings.digest')}
				error={rangeError('digest')}
				hint={t('chat.settings.digest_hint')}
				effect={t('chat.settings.applies_now')}
				width="short"
			>
				{#snippet children(f)}<Input
						{...f}
						type="number"
						min={RANGE.digest[0]}
						max={RANGE.digest[1]}
						inputmode="numeric"
						bind:value={values.digest}
					/>{/snippet}
			</Field>
			<div class="archive">
				<Field
					label={t('chat.settings.archive')}
					hint={settings.can_edit_archive
						? t('chat.settings.archive_hint')
						: t('chat.settings.archive_needs_backup_view')}
					width="medium"
				>
					{#snippet children(f)}<Select
							{...f}
							options={archiveOptions}
							disabled={!settings?.can_edit_archive}
							bind:value={values.archive}
						/>{/snippet}
				</Field>
				{#if archiveStopped}
					<p class="archive-line is-warning">{t('chat.settings.archive_stopped_plain')}</p>
				{:else if values.archive && !settings.archive.encrypted}
					<p class="archive-line is-warning">{t('chat.settings.archive_plain')}</p>
				{/if}
				{#if settings.archive_target_id && values.archive === settings.archive_target_id}
					<!-- Stopped, the line above says why: its run's error would say it twice -->
					{#if !archiveStopped}
						<p class={['archive-line', settings.archive.failed && 'is-error']}>{archiveStatus}</p>
					{/if}
					{#if settings.archive.second_name}
						<p class="archive-line is-warning">
							{t('chat.settings.archive_second_name', { name: settings.archive.second_name })}
						</p>
					{/if}
				{/if}
			</div>
			{#if archiveStopped}
				<Checkbox
					label={t('chat.settings.archive_plain_confirm')}
					hint={t('chat.settings.archive_plain')}
					disabled={!settings.can_edit_archive}
					bind:checked={archivePlain}
				/>
			{/if}
			{#if values.archive}
				<Checkbox
					label={t('chat.settings.archive_team')}
					hint={t('chat.settings.archive_team_hint')}
					disabled={!settings.can_edit_archive}
					bind:checked={archiveTeam}
				/>
			{/if}
		</fieldset>
		{#if settings.can_edit}
			<div class="form-actions">
				<Button type="submit" variant="primary" {busy}>{t('chat.settings.save')}</Button>
				{#if status}<FormStatus {tone} message={status} />{/if}
			</div>
		{/if}
	</form>
{/if}

<style>
	.settings-form,
	fieldset {
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
		max-width: var(--measure);
	}
	fieldset {
		margin: 0;
		padding: 0;
		border: 0;
	}
	/* The lines under the select belong to it: no field gap before them */
	.archive {
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
		margin-bottom: var(--space-4);
	}
	.archive :global(.form-group) {
		margin-bottom: 0;
	}
	.archive-line {
		margin: 0;
		font-size: var(--text-sm);
		color: var(--text-muted);
	}
	.archive-line.is-warning {
		color: var(--warning);
	}
	.archive-line.is-error {
		color: var(--danger);
	}
	.form-actions {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-3);
	}
</style>
