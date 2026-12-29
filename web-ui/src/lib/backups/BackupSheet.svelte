<!--
  Back up now (backup.run): a name, a passphrase with its repeat, the
  optional groups to leave out (recordings, with their size) and the
  targets to copy the backup to. Without a passphrase the backup holds no
  keys and no settings file; the sheet says what a restore elsewhere then
  needs. Start sends POST /api/backups; the backup runs on the server.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import {
		createBackup,
		listBackupTargets,
		type BackupOperation,
		type BackupStatus,
		type BackupTarget
	} from '#lib/api/backups.ts';
	import { formatBytes } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Checkbox from '#lib/ui/Checkbox.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormSection from '#lib/ui/FormSection.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import { FormError, createForm } from '#lib/ui/form.svelte.ts';
	import { canWritePanel } from '#lib/state/session.svelte.ts';
	import { groupKey, passphraseProblem } from './backups.ts';

	interface Props {
		status: BackupStatus;
		onclose: () => void;
		onstarted: (op: BackupOperation) => void;
	}

	let { status, onclose, onstarted }: Props = $props();

	const min = untrack(() => status.passphrase_min_length);
	// A backup with keys holds the server secret: only with backup.restore
	const withKeys = canWritePanel('backup.restore', 'backup');
	const optional = untrack(() => status.contents.filter((g) => g.optional));
	// The settings file only where a backup holds one
	const withSettings = untrack(() => status.contents.some((g) => g.group === 'settings_file'));

	const form = createForm({
		initial: { name: '', passphrase: '', repeat: '', leave_out: [] as string[], target_ids: [] as string[] },
		validate: (v) => {
			const p = passphraseProblem(v.passphrase, v.repeat, min);
			return p ? { [p.field]: t(p.key, { min }) } : {};
		},
		submit: async (v) => {
			try {
				// A backup with keys asks for the password again
				const op = await withStepUp(() =>
					createBackup({
						name: v.name.trim(),
						...(v.passphrase ? { passphrase: v.passphrase } : {}),
						leave_out: v.leave_out,
						target_ids: v.target_ids
					})
				);
				onstarted(op);
				onclose();
			} catch (err) {
				throw new FormError(failureText(err, t('backups.start_failed')) ?? '');
			}
		}
	});

	let targets = $state.raw<BackupTarget[]>([]);
	$effect(() => {
		untrack(() =>
			listBackupTargets().then(
				(p) => (targets = p.items.filter((x) => x.enabled)),
				() => (targets = [])
			)
		);
	});

	function toggle(list: 'leave_out' | 'target_ids', value: string, on: boolean) {
		const now = form.values[list].filter((x) => x !== value);
		form.values[list] = on ? [...now, value] : now;
	}
</script>

<Sheet
	class="backup-sheet"
	title={t('backups.sheet_title')}
	status={form.status.message}
	statusTone={form.status.state === 'error' ? 'error' : 'neutral'}
	beforeclose={() => !form.busy}
	{onclose}
>
	<form id={form.id} onsubmit={form.onsubmit} novalidate>
		<FormSection title={t('backups.section_backup')}>
			<Field label={t('backups.name')} hint={t('backups.name_hint')} error={form.errors.name}>
				{#snippet children(f)}<Input
						{...f}
						data-autofocus
						maxlength={100}
						bind:value={form.values.name}
					/>{/snippet}
			</Field>
		</FormSection>
		<FormSection title={t('backups.section_passphrase')}>
			{#if !withKeys}
				<p class="note">{t('backups.no_keys_note')}</p>
			{:else}
				<p class="note">
					{t('backups.passphrase_note', { min })}
					{#if withSettings}{t('backups.settings_file_note')}{/if}
				</p>
				<Field label={t('backups.passphrase')} error={form.errors.passphrase}>
					{#snippet children(f)}<Input
							{...f}
							type="password"
							autocomplete="new-password"
							bind:value={form.values.passphrase}
						/>{/snippet}
				</Field>
				<Field label={t('backups.passphrase_repeat')} error={form.errors.repeat}>
					{#snippet children(f)}<Input
							{...f}
							type="password"
							autocomplete="new-password"
							bind:value={form.values.repeat}
						/>{/snippet}
				</Field>
				{#if !form.values.passphrase}
					<Notice tone="warning" message={t('backups.no_passphrase_warning')} />
				{/if}
			{/if}
		</FormSection>
		{#if optional.length}
			<FormSection title={t('backups.section_leave_out')}>
				{#each optional as g (g.group)}
					<Checkbox
						label={t(groupKey(g.group) ?? 'backups.group_other')}
						hint={g.size_bytes !== null ? formatBytes(g.size_bytes) : undefined}
						checked={form.values.leave_out.includes(g.group)}
						onchange={(e) => toggle('leave_out', g.group, e.currentTarget.checked)}
					/>
				{/each}
			</FormSection>
		{/if}
		{#if targets.length}
			<FormSection title={t('backups.section_copy')}>
				{#each targets as tg (tg.id)}
					<Checkbox
						label={tg.name}
						checked={form.values.target_ids.includes(tg.id)}
						onchange={(e) => toggle('target_ids', tg.id, e.currentTarget.checked)}
					/>
				{/each}
			</FormSection>
		{/if}
	</form>
	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" type="submit" form={form.id} busy={form.busy}>{t('backups.start')}</Button>
	{/snippet}
</Sheet>

<style>
	.note {
		margin: 0 0 var(--space-3);
		max-width: var(--measure);
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
</style>
