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
		uploadThemePackage,
		type DirectoryEntry,
		type ExtensionDirectory,
		type ThemePackage
	} from '#lib/api/themes.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Checkbox from '#lib/ui/Checkbox.svelte';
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
	let urlAllowUnsigned = $state(false);

	// Directory tab state.
	let selectedDirId = $state('');
	let catalog = $state<DirectoryEntry[]>([]);
	let loadingCatalog = $state(false);

	const tabs = $derived([
		{ id: 'upload', label: t('settings.appearance.packages_tab_upload') },
		{ id: 'url', label: t('settings.appearance.packages_tab_url') },
		{ id: 'directory', label: t('settings.appearance.packages_tab_directory') }
	]);

	const dirOptions = $derived([
		{ value: '', label: t('settings.appearance.packages_dir_pick') },
		...directories.filter((d) => d.enabled).map((d) => ({ value: d.id, label: d.name }))
	]);

	async function installFile() {
		const chosen = file;
		if (!chosen) {
			tone = 'error';
			message = t('settings.appearance.packages_file_required');
			return;
		}
		busy = true;
		message = '';
		try {
			const saved = await withStepUp(() => uploadThemePackage(chosen, !requireSigned && allowUnsigned));
			oninstalled(saved);
		} catch (err) {
			const text = failureText(err, t('settings.appearance.packages_install_failed'));
			if (text !== null) {
				tone = 'error';
				message = text;
			}
		} finally {
			busy = false;
		}
	}

	async function installURL() {
		if (!url.trim()) {
			tone = 'error';
			message = t('settings.appearance.packages_url_required');
			return;
		}
		busy = true;
		message = '';
		try {
			const saved = await withStepUp(() =>
				installThemeFromURL(url.trim(), !requireSigned && urlAllowUnsigned)
			);
			oninstalled(saved);
		} catch (err) {
			const text = failureText(err, t('settings.appearance.packages_install_failed'));
			if (text !== null) {
				tone = 'error';
				message = text;
			}
		} finally {
			busy = false;
		}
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

	async function installFromDir(entry: DirectoryEntry) {
		if (!selectedDirId) return;
		busy = true;
		message = '';
		try {
			const saved = await withStepUp(() => installThemeFromDirectory(selectedDirId, entry.id));
			oninstalled(saved);
		} catch (err) {
			const text = failureText(err, t('settings.appearance.packages_install_failed'));
			if (text !== null) {
				tone = 'error';
				message = text;
			}
		} finally {
			busy = false;
		}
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
				<Checkbox label={t('settings.appearance.packages_allow_unsigned')} bind:checked={urlAllowUnsigned} />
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
</style>
