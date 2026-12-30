<!--
  Install a theme package (.neopkg/.zip) from a local file, an HTTPS URL, or a
  signed directory feed. Unsigned uploads require explicit confirmation and
  are blocked when require_signed_packages is enabled on the server.
-->
<script lang="ts">
	import {
		getDirectoryCatalog,
		installThemeFromDirectory,
		installThemeFromURL,
		parseInstallConflict,
		uploadThemePackage,
		type DirectoryEntry,
		type ExtensionDirectory,
		type ThemeInstallConflict,
		type ThemePackage,
		type ThemeSignerSummary
	} from '#lib/api/themes.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Checkbox from '#lib/ui/Checkbox.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Input from '#lib/ui/Input.svelte';
	import ListRow from '#lib/ui/ListRow.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import RowList from '#lib/ui/RowList.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import Tabs from '#lib/ui/Tabs.svelte';

	interface Props {
		requireSigned: boolean;
		directories: readonly ExtensionDirectory[];
		onclose: () => void;
		oninstalled: (pkg: ThemePackage) => void;
	}

	let { requireSigned, directories, onclose, oninstalled }: Props = $props();

	let tab = $state('upload');
	let busy = $state(false);
	let message = $state('');
	let tone = $state<'ok' | 'error'>('ok');

	// Upload tab state.
	let file = $state<File | null>(null);
	let allowUnsigned = $state(false);

	// URL tab state.
	let url = $state('');

	// Directory tab state.
	let selectedDirId = $state('');
	let catalog = $state<DirectoryEntry[]>([]);
	let loadingCatalog = $state(false);

	// Replacement or unsigned confirmation state (pins SHA-256 digest).
	type InstallAttempt = (flags?: {
		allowUnsigned?: boolean;
		allowDowngrade?: boolean;
		allowSignerChange?: boolean;
		expectedSha256?: string;
	}) => Promise<ThemePackage>;
	let pendingConflict = $state<{ conflict: ThemeInstallConflict; retry: InstallAttempt } | null>(null);

	const tabs = $derived([
		{ id: 'upload', label: t('settings.appearance.packages_tab_upload') },
		{ id: 'url', label: t('settings.appearance.packages_tab_url') },
		{ id: 'directory', label: t('settings.appearance.packages_tab_directory') }
	]);

	const dirOptions = $derived([
		{ value: '', label: t('settings.appearance.packages_dir_pick') },
		...directories.filter((d) => d.enabled).map((d) => ({ value: d.id, label: d.name }))
	]);

	function formatSigner(s: ThemeSignerSummary): string {
		if (!s.signed) return t('settings.appearance.packages_unsigned');
		const label = s.name || s.key_id || '';
		const details = [s.key_id && s.name ? s.key_id : '', s.key_fingerprint ?? ''].filter(Boolean).join(', ');
		return details ? `${label} (${details})` : label;
	}

	async function runInstall(attempt: InstallAttempt) {
		busy = true;
		message = '';
		try {
			const saved = await withStepUp(() => attempt());
			pendingConflict = null;
			oninstalled(saved);
		} catch (err) {
			const conflict = parseInstallConflict(err);
			if (conflict) {
				pendingConflict = { conflict, retry: attempt };
				return;
			}
			pendingConflict = null;
			const text = failureText(err, t('settings.appearance.packages_install_failed'));
			if (text !== null) {
				tone = 'error';
				message = text;
			}
		} finally {
			busy = false;
		}
	}

	async function confirmConflict() {
		const current = pendingConflict;
		if (!current || (current.conflict.requires_owner && !session.isOwner)) return;
		const { conflict, retry } = current;
		busy = true;
		message = '';
		try {
			const saved = await withStepUp(() =>
				retry({
					allowUnsigned: conflict.unsigned || !conflict.next_signer.signed || undefined,
					allowDowngrade: conflict.downgrade,
					allowSignerChange: conflict.signer_changed,
					expectedSha256: conflict.next_sha256
				})
			);
			pendingConflict = null;
			oninstalled(saved);
		} catch (err) {
			const next = parseInstallConflict(err);
			if (next) {
				pendingConflict = { conflict: next, retry };
				return;
			}
			pendingConflict = null;
			const text = failureText(err, t('settings.appearance.packages_install_failed'));
			if (text !== null) {
				tone = 'error';
				message = text;
			}
		} finally {
			busy = false;
		}
	}

	function installFile() {
		const chosen = file;
		if (!chosen) {
			tone = 'error';
			message = t('settings.appearance.packages_file_required');
			return;
		}
		const unsigned = !requireSigned && allowUnsigned;
		void runInstall((flags) => uploadThemePackage(chosen, { allowUnsigned: unsigned, ...flags }));
	}

	function installURL() {
		const trimmed = url.trim();
		if (!trimmed) {
			tone = 'error';
			message = t('settings.appearance.packages_url_required');
			return;
		}
		void runInstall((flags) => installThemeFromURL(trimmed, Boolean(flags?.allowUnsigned), flags));
	}

	async function loadCatalog(id: string) {
		selectedDirId = id;
		catalog = [];
		message = '';
		if (!id) return;
		loadingCatalog = true;
		try {
			const res = await getDirectoryCatalog(id);
			catalog = res.index.packages.filter((p) => p.kind === 'theme');
		} catch (err) {
			tone = 'error';
			message =
				err instanceof Error && err.message ? err.message : t('settings.appearance.packages_dir_failed');
		} finally {
			loadingCatalog = false;
		}
	}

	function installFromDir(entry: DirectoryEntry) {
		const dirId = selectedDirId;
		if (!dirId) return;
		void runInstall((flags) => installThemeFromDirectory(dirId, entry.id, flags));
	}
</script>

<Sheet title={t('settings.appearance.packages_install_title')} beforeclose={() => !busy} {onclose}>
	<div class="stack">
		<Tabs {tabs} bind:value={tab} label={t('settings.appearance.packages_install_title')} />
		{#if tab === 'upload'}
			<Field label={t('settings.appearance.packages_file_label')}>
				{#snippet children(f)}
					<input
						id={f.id}
						type="file"
						accept=".neopkg,.zip,application/zip"
						onchange={(e) => {
							file = e.currentTarget.files?.[0] ?? null;
						}}
					/>
				{/snippet}
			</Field>
			{#if requireSigned}
				<Notice tone="info" message={t('settings.appearance.packages_signed_required')} />
			{:else}
				<Notice tone="warning" message={t('settings.appearance.packages_unsigned_warning')} />
				<Checkbox label={t('settings.appearance.packages_allow_unsigned')} bind:checked={allowUnsigned} />
			{/if}
		{:else if tab === 'url'}
			<Field label={t('settings.appearance.packages_url_label')}>
				{#snippet children(f)}
					<Input
						{...f}
						type="url"
						placeholder={t('settings.appearance.packages_url_placeholder')}
						bind:value={url}
					/>
				{/snippet}
			</Field>
			{#if requireSigned}
				<Notice tone="info" message={t('settings.appearance.packages_signed_required')} />
			{:else}
				<Notice tone="warning" message={t('settings.appearance.packages_unsigned_warning')} />
			{/if}
		{:else}
			<Field label={t('settings.appearance.packages_dir_label')}>
				{#snippet children(f)}
					<Select
						{...f}
						options={dirOptions}
						value={selectedDirId}
						onchange={(e) => void loadCatalog(e.currentTarget.value)}
					/>
				{/snippet}
			</Field>
			{#if loadingCatalog}
				<p class="muted">{t('common.loading')}</p>
			{:else if selectedDirId && catalog.length === 0}
				<p class="muted">{t('settings.appearance.packages_dir_empty')}</p>
			{:else if catalog.length > 0}
				<RowList label={t('settings.appearance.packages_dir_label')}>
					{#each catalog as entry (entry.id)}
						<ListRow title={`${entry.name} ${entry.version}`} sub={entry.description ?? entry.id}>
							{#snippet actions()}
								<Button size="sm" variant="primary" disabled={busy} onclick={() => void installFromDir(entry)}
									>{t('settings.appearance.packages_install')}</Button
								>
							{/snippet}
						</ListRow>
					{/each}
				</RowList>
			{/if}
		{/if}
		<FormStatus {message} {tone} />
	</div>

	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		{#if tab === 'upload'}
			<Button variant="primary" {busy} onclick={() => void installFile()}
				>{t('settings.appearance.packages_install')}</Button
			>
		{:else if tab === 'url'}
			<Button variant="primary" {busy} onclick={() => void installURL()}
				>{t('settings.appearance.packages_install')}</Button
			>
		{/if}
	{/snippet}
</Sheet>

{#if pendingConflict}
	{@const conflict = pendingConflict.conflict}
	{@const blockedForRole = conflict.requires_owner && !session.isOwner}
	<Dialog
		over
		size="small"
		title={conflict.signer_changed
			? t('settings.appearance.packages_confirm_signer_title')
			: conflict.unsigned
				? t('settings.appearance.packages_unsigned')
				: t('settings.appearance.packages_confirm_downgrade_title')}
		beforeclose={() => !busy}
		onclose={() => (pendingConflict = null)}
	>
		<div class="stack">
			<dl class="conflict-facts">
				<dt>{t('settings.appearance.packages_confirm_package')}</dt>
				<dd>{conflict.package_name} ({conflict.package_id})</dd>
				{#if conflict.current_version}
					<dt>{t('settings.appearance.packages_confirm_current_version')}</dt>
					<dd>{conflict.current_version}</dd>
				{/if}
				<dt>{t('settings.appearance.packages_confirm_new_version')}</dt>
				<dd>{conflict.next_version}</dd>
				<dt>{t('settings.appearance.packages_confirm_digest')}</dt>
				<dd><code title={conflict.next_sha256}>{conflict.next_sha256.slice(0, 16)}</code></dd>
				{#if conflict.signer_changed}
					<dt>{t('settings.appearance.packages_confirm_current_signer')}</dt>
					<dd>{formatSigner(conflict.current_signer)}</dd>
					<dt>{t('settings.appearance.packages_confirm_new_signer')}</dt>
					<dd>{formatSigner(conflict.next_signer)}</dd>
				{/if}
			</dl>
			{#if blockedForRole}
				<Notice tone="warning" message={t('settings.appearance.packages_confirm_owner_only')} />
			{/if}
		</div>
		{#snippet footer()}
			{#if blockedForRole}
				<Button onclick={() => (pendingConflict = null)}>{t('common.close')}</Button>
			{:else}
				<Button disabled={busy} onclick={() => (pendingConflict = null)}>{t('common.cancel')}</Button>
				<Button
					variant={conflict.signer_changed ? 'danger' : 'primary'}
					{busy}
					onclick={() => void confirmConflict()}>{t('settings.appearance.packages_confirm_replace')}</Button
				>
			{/if}
		{/snippet}
	</Dialog>
{/if}

<style>
	.stack {
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
	}
	.muted {
		margin: 0;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.conflict-facts {
		display: grid;
		grid-template-columns: max-content 1fr;
		gap: var(--space-2) var(--space-4);
		margin: 0;
		font-size: var(--text-sm);
	}
	.conflict-facts dt {
		color: var(--text-muted);
	}
	.conflict-facts dd {
		margin: 0;
		overflow-wrap: anywhere;
	}
</style>
