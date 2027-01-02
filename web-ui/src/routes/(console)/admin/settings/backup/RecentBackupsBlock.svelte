<!--
  Recent backups list, backup/restore status banners, Back up now, Upload,
  Download, Restore and Delete actions for Settings > Backup and updates
  (backup.view / backup.run / backup.restore). Polls status only while a
  backup or restore operation is actively running (zero idle polling).
-->
<script lang="ts">
	import { untrack, type Snippet } from 'svelte';
	import { ApiError } from '#lib/api/client.ts';
	import {
		backupDownloadHref,
		checkBackupDownload,
		deleteBackup,
		getBackupStatus,
		listBackups,
		uploadBackup,
		type Backup,
		type BackupOperation,
		type BackupStatus
	} from '#lib/api/backups.ts';
	import BackupSheet from '#lib/backups/BackupSheet.svelte';
	import FoundFilesGroup from '#lib/backups/FoundFilesGroup.svelte';
	import RestoreDialog from '#lib/backups/RestoreDialog.svelte';
	import { KIND_KEY, groupKey, leftOut, operationFailed, operationLine } from '#lib/backups/backups.ts';
	import { formatBytes, formatDateTime, formatWords } from '#lib/i18n/format.ts';
	import { t, tf } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import { settingsAlerts } from '#lib/settings/alerts.svelte.ts';
	import { poll } from '#lib/state/live.ts';
	import AttentionRow from '#lib/ui/AttentionRow.svelte';
	import Button from '#lib/ui/Button.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import FilePicker from '#lib/ui/FilePicker.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Status from '#lib/ui/Status.svelte';
	import ListRow from '#lib/ui/ListRow.svelte';
	import RowList from '#lib/ui/RowList.svelte';
	import States from '#lib/ui/States.svelte';
	import Time from '#lib/ui/Time.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import SettingsGroup from '#lib/ui/settings/SettingsGroup.svelte';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';

	interface Props {
		canRun: boolean;
		canRestore: boolean;
		onstatus?: (st: BackupStatus) => void;
		/** What shows between the notices and the list (the schedule and the targets); it tells of a restore it started */
		between?: Snippet<[(op: BackupOperation) => void]>;
	}

	let { canRun, canRestore, onstatus, between }: Props = $props();

	/** What a restore could not compare with the server from before (last_restore.not_compared) */
	const PART = {
		api_tokens: 'audit.area_token',
		accounts: 'audit.area_account',
		passkeys: 'account.passkeys'
	} as const;

	let rows = $state.raw<Backup[]>([]);
	let status = $state.raw<BackupStatus | null>(null);
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let generation = 0;

	function applyStatus(st: BackupStatus) {
		status = st;
		settingsAlerts.backupFailed = st.last?.state === 'failed';
		onstatus?.(st);
	}

	async function load() {
		const gen = ++generation;
		loading = true;
		try {
			const [page, st] = await Promise.all([listBackups({ limit: 200, offset: 0 }), getBackupStatus()]);
			if (gen !== generation) return;
			rows = page.items;
			applyStatus(st);
			loadError = null;
		} catch (err) {
			if (gen !== generation) return;
			loadError = err instanceof ApiError && err.status === 403 ? err.message : t('backups.list_failed');
		} finally {
			if (gen === generation) loading = false;
		}
	}

	$effect(() => {
		untrack(() => void load());
	});

	let watching = $state<string | null>(null);
	const running = $derived(status?.running ?? null);
	const lastFailed = $derived(status?.last?.state === 'failed' ? status.last : null);

	async function refreshStatus() {
		const st = await getBackupStatus();
		const was = watching;
		applyStatus(st);
		if (was && (!st.running || st.running.id !== was)) {
			watching = null;
			const last = st.last;
			if (last && last.id === was) finished(last);
			void load();
		}
	}

	function finished(op: BackupOperation) {
		if (op.state === 'failed') {
			toast.error(op.error ?? t('backups.failed'));
		} else if (op.kind === 'backup' && operationFailed(op)) {
			toast.warning(t('backups.done_copy_failed'));
		} else if (op.kind === 'backup') {
			toast.success(t('backups.done'));
		}
	}

	$effect(() => {
		if (!running) return;
		if (!watching) untrack(() => (watching = running.id));
		return poll(refreshStatus, { every: 2000, immediate: false, essential: true });
	});

	let creating = $state(false);
	let restoring = $state<Backup | null>(null);

	function started(op: BackupOperation) {
		watching = op.id;
		status = status ? { ...status, running: op } : status;
		if (op.kind === 'restore') return;
		toast.info(t('backups.started'));
	}

	async function download(b: Backup) {
		try {
			await withStepUp(() => checkBackupDownload(b.id));
			location.assign(link(backupDownloadHref(b.id)));
		} catch (err) {
			const message = failureText(err, t('backups.download_failed'));
			if (message) toast.error(message);
		}
	}

	async function remove(b: Backup) {
		const ok = await confirm({
			title: t('backups.delete_title'),
			message: t('backups.delete_confirm', { name: b.name || b.id }),
			confirmLabel: t('backups.delete'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		try {
			await deleteBackup(b.id);
			toast.success(t('backups.deleted'));
			void load();
		} catch (err) {
			toast.error(failureText(err, t('backups.delete_failed')) ?? t('backups.delete_failed'));
		}
	}

	let uploadOpen = $state(false);
	let uploadFiles = $state<FileList | null>(null);
	let uploading = $state(false);
	let uploadMessage = $state('');

	async function upload() {
		const file = uploadFiles?.[0];
		if (!file) {
			uploadMessage = t('backups.upload_pick');
			return;
		}
		if (status && file.size > status.upload_max_bytes) {
			uploadMessage = t('backups.upload_too_large', { size: formatBytes(status.upload_max_bytes) });
			return;
		}
		uploading = true;
		uploadMessage = t('backups.uploading');
		try {
			const b = await withStepUp(() => uploadBackup(file));
			uploadOpen = false;
			uploadFiles = null;
			uploadMessage = '';
			toast.success(t('backups.uploaded', { name: b.name || b.id }));
			void load();
		} catch (err) {
			uploadMessage = failureText(err, t('backups.upload_failed')) ?? '';
		} finally {
			uploading = false;
		}
	}

	const contents = $derived(
		(status?.contents ?? []).map((g) => ({ ...g, key: groupKey(g.group) })).filter((g) => g.key !== null)
	);
</script>

{#if lastFailed && !running}
	<div role="status">
		<AttentionRow
			tone="critical"
			title={tf('settings.backup.last_failed_title', 'The last backup failed')}
			detail={lastFailed.error || t('backups.failed')}
			action={canRun ? t('backups.backup_now') : undefined}
			onclick={canRun ? () => (creating = true) : undefined}
		/>
	</div>
{/if}

{#if running}
	{@const line = operationLine(running)}
	<Notice tone="info" title={t(line.title)} class="op-running">
		{#if line.step}<p class="notice-text"><Status tone="waiting" label={t(line.step, line.vars)} /></p>{/if}
		{#if running.kind === 'restore'}<p class="notice-text">{t('backups.restore_running_note')}</p>{/if}
	</Notice>
{/if}

{#if status?.last_restore}
	{@const lr = status.last_restore}
	{#if lr.restart_pending}
		<Notice
			tone="warning"
			title={t('backups.restore_pending_title')}
			message={t('backups.restore_pending_text')}
		/>
	{:else if lr.outcome === 'rolled_back' || lr.outcome === 'stopped'}
		<Notice tone="warning" title={t('backups.restore_not_done_title')} class="restore-not-done">
			<p class="notice-text">{lr.error}</p>
		</Notice>
	{:else}
		<Notice tone={lr.not_compared.length ? 'warning' : 'ok'} title={t('backups.restored_title')}>
			<p class="notice-text">
				{t('backups.restored_text', { by: lr.requested_by || t('backups.someone') })}
				<Time value={lr.restored_at} kind="dateTime" />
			</p>
			{#if lr.not_compared.length}<p class="notice-text">
					{t('backups.restored_not_compared', {
						parts: formatWords(lr.not_compared.map((p) => t(PART[p])))
					})}
				</p>{/if}
			{#if lr.safety_backup_id}<p class="notice-text">
					{t('backups.restored_safety', { id: lr.safety_backup_id })}
				</p>{/if}
			{#if lr.restored_env_file}<p class="notice-text">
					{t('backups.restored_env', { path: lr.restored_env_file })}
				</p>{/if}
			{#if leftOut(lr.skipped_postgres_lines)}<p class="notice-text">
					{t('backups.restored_left_out', { lines: leftOut(lr.skipped_postgres_lines) })}
				</p>{/if}
			{#if lr.adjusted_postgres_sequences.length > 0}<p class="notice-text">
					{t('backups.restored_sequences', { names: formatWords(lr.adjusted_postgres_sequences) })}
				</p>{/if}
		</Notice>
	{/if}
{/if}

<FoundFilesGroup {canRestore} />

{@render between?.(started)}

<SettingsGroup id="backups-list" title={t('backups.list_title')} level={3}>
	{#snippet actions()}
		{#if canRestore}
			<Button class="upload-backup" size="sm" icon={ICONS.upload} onclick={() => (uploadOpen = true)}
				>{t('backups.upload')}</Button
			>
		{/if}
		{#if canRun}
			<Button
				class="backup-now"
				size="sm"
				icon={ICONS.add}
				disabled={!!running}
				onclick={() => (creating = true)}>{t('backups.backup_now')}</Button
			>
		{/if}
	{/snippet}
	<div class="group-body">
		{#if status}
			<p class="note">
				{#if status.free_bytes !== null}
					{t('backups.folder_free', { folder: status.folder, free: formatBytes(status.free_bytes) })}
				{:else}
					{t('backups.folder', { folder: status.folder })}
				{/if}
			</p>
		{/if}
		{#if loadError}
			<States kind="error" message={loadError} onretry={() => void load()} />
		{:else if loading && !rows.length}
			<States kind="loading" message={t('backups.loading')} />
		{:else}
			<RowList label={t('backups.list_title')}>
				{#each rows as b (b.id)}
					<ListRow title={formatDateTime(b.created_at)}>
						{#snippet sub()}{b.name || t('backups.unnamed')}, {t(KIND_KEY[b.kind])}, {formatBytes(
								b.size_bytes
							)}{#if b.left_out.some((l) => l.group === 'settings_file' && l.reason === 'unreadable')}, {t(
									'backups.settings_unreadable'
								)}{/if}{/snippet}
						{#snippet end()}<Status
								tone={b.encrypted ? 'good' : 'neutral'}
								label={b.encrypted ? t('backups.with_keys') : t('backups.without_keys')}
								title={b.encrypted ? t('backups.with_keys_hint') : t('backups.without_keys_hint')}
							/>{/snippet}
						{#snippet actions()}
							{#if canRun}
								<MenuButton kebab label={t('backups.actions_for', { name: b.name || b.id })}>
									{#if canRestore || !b.encrypted}
										<MenuItem icon={ICONS.download} onselect={() => void download(b)}
											>{t('backups.download')}</MenuItem
										>
									{/if}
									{#if canRestore}
										<MenuItem icon={ICONS.history} haspopup="dialog" onselect={() => (restoring = b)}
											>{t('backups.restore_menu')}</MenuItem
										>
									{/if}
									<MenuItem class="act-delete" icon={ICONS.delete} danger onselect={() => void remove(b)}
										>{t('backups.delete_menu')}</MenuItem
									>
								</MenuButton>
							{/if}
						{/snippet}
					</ListRow>
				{:else}
					<ListRow empty title={t('backups.empty')} />
				{/each}
			</RowList>
		{/if}
		{#if contents.length}
			<dl class="contents">
				<dt>{t('backups.contents_title')}</dt>
				{#each contents as g (g.group)}
					<dd>
						{t(g.key ?? '')}{#if g.size_bytes !== null}: {formatBytes(g.size_bytes)}{/if}
						{#if g.group === 'keys'}<span class="key-note">({t('backups.keys_need_passphrase')})</span>{/if}
					</dd>
				{/each}
			</dl>
		{/if}
	</div>
</SettingsGroup>

{#if creating && status}
	<BackupSheet {status} onclose={() => (creating = false)} onstarted={started} />
{/if}
{#if restoring}
	<RestoreDialog backup={restoring} onclose={() => (restoring = null)} onstarted={started} />
{/if}
<Dialog
	open={uploadOpen}
	title={t('backups.upload_title')}
	onclose={() => (uploadOpen = false)}
	beforeclose={() => !uploading}
>
	<p class="note">{t('backups.upload_note')}</p>
	<label class="file-label" for="backup-file">{t('backups.upload_file')}</label>
	<FilePicker id="backup-file" accept=".tar,application/x-tar" bind:files={uploadFiles} />
	<FormStatus message={uploadMessage} tone={uploading ? 'neutral' : 'error'} />
	{#snippet footer()}
		<Button onclick={() => (uploadOpen = false)} disabled={uploading}>{t('common.cancel')}</Button>
		<Button variant="primary" icon={ICONS.upload} busy={uploading} onclick={() => void upload()}
			>{t('backups.upload_go')}</Button
		>
	{/snippet}
</Dialog>

<style>
	.note {
		margin: 0 0 var(--space-3);
		max-width: var(--measure);
		color: var(--text-muted);
		font-size: var(--text-sm);
		overflow-wrap: anywhere;
	}
	.notice-text {
		margin: 0 0 var(--space-2);
		overflow-wrap: anywhere;
	}
	.contents {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-1) var(--space-3);
		margin: var(--space-3) 0 0;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.contents dt {
		flex-basis: 100%;
		font-weight: var(--strong);
		color: var(--text);
	}
	.contents dd {
		margin: 0;
	}
	.key-note {
		margin-inline-start: var(--space-1);
	}
	.file-label {
		display: block;
		margin-block-end: var(--space-1);
		font-weight: var(--strong);
	}
</style>
