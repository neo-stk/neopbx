<!--
  Add or change a backup target (backup.restore): its name and kind, then the
  fields of the kind (a folder's path; an SFTP server's host, port, user,
  password or key, folder and trusted host key; S3 storage's endpoint,
  region, bucket, prefix and keys), and the private networks it may reach.
  A folder on the server's own disk is refused until somebody confirms that it
  is meant to be there. Secrets are write-only: the sheet says whether one is stored, and an
  empty field keeps it.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { ApiError } from '#lib/api/client.ts';
	import {
		createBackupTarget,
		updateBackupTarget,
		type BackupTarget,
		type TargetKind
	} from '#lib/api/backups.ts';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Checkbox from '#lib/ui/Checkbox.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormSection from '#lib/ui/FormSection.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import Switch from '#lib/ui/Switch.svelte';
	import Textarea from '#lib/ui/Textarea.svelte';
	import ListEditor from '#lib/ui/settings/ListEditor.svelte';
	import { FormError, createForm } from '#lib/ui/form.svelte.ts';
	import { askOwnDisk } from './own-disk.ts';
	import { askOpenLine } from './open-line.ts';
	import {
		passwordStays,
		TARGET_KIND_KEY,
		usualPort,
		fieldOfTargetCode,
		secretsStay,
		targetBody,
		targetProblems,
		targetValues
	} from './backups.ts';

	interface Props {
		/** The target to change; null adds one */
		target: BackupTarget | null;
		/** A host key or certificate to trust from now on, which a test showed */
		trust?: string;
		onclose: () => void;
		onsaved: (t: BackupTarget) => void;
	}

	let { target, trust = '', onclose, onsaved }: Props = $props();
	const editing = untrack(() => target);
	const trusted = untrack(() => trust);

	const form = createForm({
		initial: { ...targetValues(editing), ...(trusted && { host_key: trusted }) },
		validate: (v) => {
			const out: Record<string, string> = {};
			for (const [field, key] of Object.entries(targetProblems(v, editing))) out[field] = t(key);
			return out;
		},
		submit: async (v) => {
			try {
				const body = targetBody(v);
				const open = body.tls === 'none' && editing?.tls !== 'none';
				if (open && !(await askOpenLine())) throw new FormError(t('backups.tls_none_not_saved'), 'tls');
				const save = (more = {}) =>
					withStepUp(() =>
						editing
							? updateBackupTarget(editing.id, { ...body, ...more })
							: createBackupTarget({ ...body, ...more })
					);
				const saved = await save().catch(async (err: unknown) => {
					if (!(err instanceof ApiError) || err.code !== 'backup_target_own_disk') throw err;
					if (!(await askOwnDisk(body.path ?? '')))
						throw new FormError(t('backups.own_disk_not_saved'), 'path');
					return save({ own_disk: true });
				});
				onsaved(saved);
				onclose();
			} catch (err) {
				if (err instanceof FormError) throw err;
				const message = failureText(err, t('backups.target_save_failed')) ?? '';
				const field = err instanceof ApiError ? fieldOfTargetCode(err.code ?? undefined) : null;
				throw new FormError(message, field ?? undefined);
			}
		}
	});

	const kinds = $derived(
		(['folder', 'smb', 'sftp', 'ftp', 's3'] as const).map((k: TargetKind) => ({
			value: k,
			label: t(TARGET_KIND_KEY[k])
		}))
	);
	/** Another kind has another port */
	function kindIs(kind: TargetKind) {
		form.values.kind = kind;
		form.values.port = editing?.kind === kind ? targetValues(editing).port : '';
	}
	const encryption = $derived(
		(['explicit', 'implicit', 'none'] as const).map((value) => ({
			value,
			label: {
				explicit: t('settings.fax.mail_security_tls'),
				implicit: t('backups.tls_implicit'),
				none: t('providers.variants.unencrypted')
			}[value]
		}))
	);
	const same = $derived(secretsStay(form.values, editing));
	const keepsPassword = $derived(passwordStays(form.values, editing));
</script>

<Sheet
	class="target-sheet"
	wide
	title={editing ? t('backups.target_edit_title') : t('backups.target_add_title')}
	subtitle={editing?.name}
	status={form.status.message}
	statusTone={form.status.state === 'error' ? 'error' : 'neutral'}
	beforeclose={() => !form.busy}
	{onclose}
>
	<form id={form.id} onsubmit={form.onsubmit} novalidate>
		<FormSection title={t('backups.section_target')}>
			<Field label={t('backups.target_name')} error={form.errors.name} required>
				{#snippet children(f)}<Input
						{...f}
						data-autofocus
						maxlength={100}
						bind:value={form.values.name}
					/>{/snippet}
			</Field>
			<Field label={t('backups.target_kind')} width="medium">
				{#snippet children(f)}<Select
						{...f}
						options={kinds}
						bind:value={() => form.values.kind, kindIs}
					/>{/snippet}
			</Field>
			<Switch
				label={t('backups.target_enabled')}
				hint={t('backups.target_enabled_hint')}
				bind:checked={form.values.enabled}
			/>
		</FormSection>

		{#if form.values.kind === 'folder'}
			<FormSection title={t('backups.section_folder')}>
				<Field label={t('backups.path')} hint={t('backups.path_hint')} error={form.errors.path} required>
					{#snippet children(f)}<Input
							{...f}
							class="mono"
							spellcheck={false}
							bind:value={form.values.path}
						/>{/snippet}
				</Field>
			</FormSection>
		{:else if form.values.kind !== 's3'}
			{@const kind = form.values.kind}
			<FormSection title={kind === 'sftp' ? t('backups.section_sftp') : t(TARGET_KIND_KEY[kind])}>
				<Field label={t('backups.host')} error={form.errors.host} required>
					{#snippet children(f)}<Input
							{...f}
							class="mono"
							spellcheck={false}
							autocomplete="off"
							bind:value={form.values.host}
						/>{/snippet}
				</Field>
				{#if kind === 'smb'}
					<Field label={t('backups.share')} error={form.errors.share} required width="medium">
						{#snippet children(f)}<Input
								{...f}
								class="mono"
								spellcheck={false}
								autocomplete="off"
								bind:value={form.values.share}
							/>{/snippet}
					</Field>
				{:else}
					<Field label={t('backups.port')} error={form.errors.port} width="short">
						{#snippet children(f)}<Input
								{...f}
								type="number"
								min={1}
								max={65535}
								placeholder={String(usualPort(form.values))}
								bind:value={form.values.port}
							/>{/snippet}
					</Field>
				{/if}
				{#if kind === 'ftp'}
					<Field
						label={t('settings.fax.mail_security')}
						hint={form.values.tls === 'none' ? t('backups.tls_none_hint') : undefined}
						error={form.errors.tls}
						width="medium"
					>
						{#snippet children(f)}<Select
								{...f}
								options={encryption}
								bind:value={form.values.tls}
							/>{/snippet}
					</Field>
				{/if}
				<Field label={t('backups.user')} error={form.errors.user} required width="medium">
					{#snippet children(f)}<Input
							{...f}
							class="mono"
							spellcheck={false}
							autocomplete="off"
							bind:value={form.values.user}
						/>{/snippet}
				</Field>
				<Field
					label={t('backups.password')}
					hint={keepsPassword
						? t('backups.secret_kept')
						: kind === 'sftp'
							? t('backups.password_hint')
							: undefined}
					error={form.errors.password}
					required={!keepsPassword && (kind !== 'sftp' || (same && !!editing?.password_set))}
				>
					{#snippet children(f)}<Input
							{...f}
							type="password"
							autocomplete="new-password"
							bind:value={form.values.password}
						/>{/snippet}
				</Field>
				{#if kind === 'sftp'}
					<Field
						label={t('backups.private_key')}
						hint={same && editing?.private_key_set ? t('backups.secret_kept') : t('backups.private_key_hint')}
					>
						{#snippet children(f)}<Textarea
								{...f}
								class="mono"
								rows={4}
								spellcheck={false}
								bind:value={form.values.private_key}
							/>{/snippet}
					</Field>
				{:else if kind === 'smb'}
					<Field label={t('backups.domain')} hint={t('backups.domain_hint')} width="medium">
						{#snippet children(f)}<Input
								{...f}
								class="mono"
								spellcheck={false}
								autocomplete="off"
								bind:value={form.values.domain}
							/>{/snippet}
					</Field>
				{/if}
				<Field
					label={kind === 'sftp' ? t('backups.folder_on_server') : t('backups.section_folder')}
					hint={t('backups.folder_on_server_hint')}
				>
					{#snippet children(f)}<Input
							{...f}
							class="mono"
							spellcheck={false}
							bind:value={form.values.folder}
						/>{/snippet}
				</Field>
				{#if kind === 'sftp' || (kind === 'ftp' && form.values.tls !== 'none')}
					<Field
						label={kind === 'ftp' ? t('backups.certificate') : t('backups.host_key')}
						hint={kind === 'ftp' ? t('backups.certificate_hint') : t('backups.host_key_hint')}
					>
						{#snippet children(f)}<Textarea
								{...f}
								class="mono"
								rows={2}
								spellcheck={false}
								bind:value={form.values.host_key}
							/>{/snippet}
					</Field>
				{/if}
			</FormSection>
		{:else}
			<FormSection title={t('backups.section_s3')}>
				<Field
					label={t('backups.endpoint')}
					hint={t('backups.endpoint_hint')}
					error={form.errors.endpoint}
					required
				>
					{#snippet children(f)}<Input
							{...f}
							type="url"
							inputmode="url"
							class="mono"
							spellcheck={false}
							bind:value={form.values.endpoint}
						/>{/snippet}
				</Field>
				<Field label={t('backups.region')} hint={t('backups.region_hint')} width="medium">
					{#snippet children(f)}<Input
							{...f}
							class="mono"
							spellcheck={false}
							bind:value={form.values.region}
						/>{/snippet}
				</Field>
				<Field label={t('backups.bucket')} error={form.errors.bucket} required width="medium">
					{#snippet children(f)}<Input
							{...f}
							class="mono"
							spellcheck={false}
							bind:value={form.values.bucket}
						/>{/snippet}
				</Field>
				<Field label={t('backups.prefix')} hint={t('backups.prefix_hint')} width="medium">
					{#snippet children(f)}<Input
							{...f}
							class="mono"
							spellcheck={false}
							bind:value={form.values.prefix}
						/>{/snippet}
				</Field>
				<Checkbox
					label={t('backups.path_style')}
					hint={t('backups.path_style_hint')}
					bind:checked={form.values.path_style}
				/>
				<Field label={t('backups.access_key_id')} error={form.errors.access_key_id} required width="medium">
					{#snippet children(f)}<Input
							{...f}
							class="mono"
							spellcheck={false}
							autocomplete="off"
							bind:value={form.values.access_key_id}
						/>{/snippet}
				</Field>
				<Field
					label={t('backups.secret_access_key')}
					hint={same && editing?.secret_access_key_set ? t('backups.secret_kept') : undefined}
					error={form.errors.secret_access_key}
				>
					{#snippet children(f)}<Input
							{...f}
							type="password"
							autocomplete="new-password"
							bind:value={form.values.secret_access_key}
						/>{/snippet}
				</Field>
			</FormSection>
		{/if}
		{#if form.values.kind !== 'folder'}
			<FormSection title={t('backups.section_networks')}>
				<p class="note" id="target-networks-hint">{t('backups.networks_hint')}</p>
				<ListEditor
					id="target-networks"
					describedby="target-networks-hint"
					items={form.values.allowed_networks}
					onchange={(items) => (form.values.allowed_networks = items)}
					itemLabel={(n) => t('backups.network_n', { n: formatNumber(n) })}
					addLabel={t('backups.network_add')}
				/>
			</FormSection>
		{/if}
	</form>
	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" type="submit" form={form.id} busy={form.busy}
			>{editing ? t('backups.target_save') : t('backups.target_add')}</Button
		>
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
