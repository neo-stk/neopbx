<!--
  Restore a backup (backup.restore, step-up): says what happens (everything is
  replaced, a safety backup comes first, the server restarts, everyone
  signs in again), asks for the passphrase of an encrypted backup, and for
  a backup without keys from another server the old server's secret.
  Restore sends POST /api/backups/{id}/restore; the check runs on the
  server and the page follows it; a wrong passphrase shows here. With
  `remote` the backup is only on that target. A backup without a signature
  says so and takes its name typed.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { restoreBackup, restoreRemoteBackup, type Backup, type BackupOperation } from '#lib/api/backups.ts';
	import { formatDateTime } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import { ICONS } from '#lib/util/display.ts';

	interface Props {
		backup: Backup;
		remote?: { target: string; signed: boolean; newestSigned: string | null };
		onclose: () => void;
		onstarted: (op: BackupOperation) => void;
	}

	let { backup, remote, onclose, onstarted }: Props = $props();
	const b = untrack(() => backup);
	const from = untrack(() => remote);
	const signed = from ? from.signed : b.signed;
	const needsSecret = !from && !b.encrypted && !b.secret_matches;

	let passphrase = $state('');
	let secret = $state('');
	/** What has to be typed to restore a backup without a signature */
	const confirmName = b.name.trim() || b.id;
	let confirm = $state('');
	let busy = $state(false);
	let message = $state('');

	async function go() {
		if (b.encrypted && !passphrase) {
			message = t('backups.passphrase_needed');
			return;
		}
		if (needsSecret && !secret.trim()) {
			message = t('backups.secret_needed');
			return;
		}
		if (!signed && confirm.trim() !== confirmName) {
			message = t('backups.unsigned_confirm', { name: confirmName });
			return;
		}
		busy = true;
		message = '';
		try {
			const op = await withStepUp(() =>
				from
					? restoreRemoteBackup(from.target, b.id, {
							...(b.encrypted ? { passphrase } : {}),
							...(signed ? {} : { confirm: confirm.trim() })
						})
					: restoreBackup(b.id, {
							...(b.encrypted ? { passphrase } : {}),
							...(needsSecret ? { secret: secret.trim() } : {}),
							...(signed ? {} : { confirm: confirm.trim() })
						})
			);
			onstarted(op);
			onclose();
		} catch (err) {
			message = failureText(err, t('backups.restore_failed')) ?? '';
		} finally {
			busy = false;
		}
	}
</script>

<Dialog open title={t('backups.restore_title')} {onclose} beforeclose={() => !busy}>
	<p class="text">
		{t('backups.restore_what', { date: formatDateTime(b.created_at), version: b.product_version })}
	</p>
	<p class="text">{t('backups.restore_consequences')}</p>
	{#if !signed}
		<Notice tone="warning" message={t(from ? 'backups.unsigned_note' : 'api_errors.backup_unsigned')} />
		{#if from?.newestSigned}
			<p class="text">{t('backups.unsigned_newest', { date: formatDateTime(from.newestSigned) })}</p>
		{/if}
	{/if}
	{#if b.encrypted}
		<Field label={t('backups.passphrase')}>
			{#snippet children(f)}<Input
					{...f}
					data-autofocus
					type="password"
					autocomplete="off"
					bind:value={passphrase}
				/>{/snippet}
		</Field>
	{:else if needsSecret}
		<p class="text">{t('backups.secret_note')}</p>
		<Field label={t('backups.secret')}>
			{#snippet children(f)}<Input
					{...f}
					data-autofocus
					type="password"
					class="mono"
					autocomplete="off"
					bind:value={secret}
				/>{/snippet}
		</Field>
	{/if}
	{#if !signed}
		<Field label={t('backups.unsigned_confirm', { name: confirmName })}>
			{#snippet children(f)}<Input {...f} autocomplete="off" bind:value={confirm} />{/snippet}
		</Field>
	{/if}
	<FormStatus {message} tone="error" />
	{#snippet footer()}
		<Button onclick={onclose} disabled={busy}>{t('common.cancel')}</Button>
		<Button class="restore-go" variant="danger" icon={ICONS.history} {busy} onclick={() => void go()}
			>{t('backups.restore_go')}</Button
		>
	{/snippet}
</Dialog>

<style>
	.text {
		margin: 0 0 var(--space-3);
		max-width: var(--measure);
	}
</style>
