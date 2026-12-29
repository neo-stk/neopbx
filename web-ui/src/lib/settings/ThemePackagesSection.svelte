<!--
  Installed theme packages and trust settings under Settings › Appearance
  (theme.manage). Uses flat rows, tags, and sheets without cards or gradients.
  Activating or resetting updates the live stylesheet revision immediately.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import {
		activateThemePackage,
		addDirectory,
		addTrustedKey,
		applyCallerLayout,
		applyStylesheetRevision,
		deleteDirectory,
		deleteThemePackage,
		deleteTrustedKey,
		getExtensionPolicy,
		liftPackageSigner,
		listDirectories,
		listPackageSigners,
		listThemePackages,
		listTrustedKeys,
		resetThemePackage,
		saveExtensionPolicy,
		type ExtensionDirectory,
		type PackageSigner,
		type ThemePackage,
		type TrustedKey
	} from '#lib/api/themes.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import Button from '#lib/ui/Button.svelte';
	import Disclosure from '#lib/ui/Disclosure.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Input from '#lib/ui/Input.svelte';
	import ListRow from '#lib/ui/ListRow.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import RowList from '#lib/ui/RowList.svelte';
	import States from '#lib/ui/States.svelte';
	import Switch from '#lib/ui/Switch.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import SettingsGroup from '#lib/ui/settings/SettingsGroup.svelte';
	import SettingRow from '#lib/ui/settings/SettingRow.svelte';
	import InstallThemeSheet from './InstallThemeSheet.svelte';

	let packages = $state<ThemePackage[]>([]);
	let directories = $state<ExtensionDirectory[]>([]);
	let keys = $state<TrustedKey[]>([]);
	let signers = $state<PackageSigner[]>([]);
	let requireSigned = $state(false);
	let loaded = $state(false);
	let message = $state('');
	let tone = $state<'ok' | 'error'>('ok');
	let installOpen = $state(false);

	// Add directory form state.
	let dirName = $state('');
	let dirURL = $state('');
	let dirKeyID = $state('');
	let dirPubKey = $state('');

	// Add trusted key form state.
	let keyID = $state('');
	let keyName = $state('');
	let keyPub = $state('');

	const hasActivePackage = $derived(packages.some((p) => p.active));

	async function loadAll() {
		try {
			const [pkgs, dirs, klist, slist, pol] = await Promise.all([
				listThemePackages(),
				listDirectories(),
				listTrustedKeys(),
				listPackageSigners(),
				getExtensionPolicy()
			]);
			packages = pkgs;
			directories = dirs;
			keys = klist;
			signers = slist;
			requireSigned = pol.require_signed_packages;
			loaded = true;
		} catch (err) {
			tone = 'error';
			message = err instanceof Error && err.message ? err.message : t('settings.load_failed');
		}
	}

	$effect(() => {
		untrack(() => void loadAll());
	});

	async function activate(pkg: ThemePackage) {
		try {
			const active = await withStepUp(() => activateThemePackage(pkg.id));
			applyStylesheetRevision(active.css_url, active.source === 'package', active.revision);
			applyCallerLayout(active.caller?.layout);
			tone = 'ok';
			message = t('settings.appearance.packages_activated', { name: pkg.name });
			await loadAll();
		} catch (err) {
			const text = failureText(err, t('settings.appearance.theme_failed'));
			if (text !== null) {
				tone = 'error';
				message = text;
			}
		}
	}

	async function resetDefault() {
		try {
			const active = await withStepUp(() => resetThemePackage());
			applyStylesheetRevision(active.css_url, active.source === 'package', active.revision);
			applyCallerLayout(active.caller?.layout);
			tone = 'ok';
			message = t('settings.appearance.packages_reset_done');
			await loadAll();
		} catch (err) {
			const text = failureText(err, t('settings.appearance.theme_failed'));
			if (text !== null) {
				tone = 'error';
				message = text;
			}
		}
	}

	async function remove(pkg: ThemePackage) {
		if (
			!(await confirm({
				title: t('settings.appearance.theme_delete_title', { name: pkg.name }),
				message: t('settings.appearance.packages_delete_message'),
				confirmLabel: t('settings.appearance.theme_delete'),
				confirmIcon: ICONS.delete,
				danger: true
			}))
		)
			return;
		try {
			await withStepUp(() => deleteThemePackage(pkg.id));
			tone = 'ok';
			message = t('settings.appearance.theme_deleted', { name: pkg.name });
			await loadAll();
			if (pkg.active) {
				applyStylesheetRevision('/css/branding.css?v=' + Date.now(), false);
				applyCallerLayout();
			}
		} catch (err) {
			const text = failureText(err, t('settings.appearance.theme_failed'));
			if (text !== null) {
				tone = 'error';
				message = text;
			}
		}
	}

	async function toggleRequireSigned(next: boolean) {
		try {
			const saved = await withStepUp(() => saveExtensionPolicy(next));
			requireSigned = saved.require_signed_packages;
			tone = 'ok';
			message = t('settings.appearance.packages_policy_saved');
		} catch (err) {
			const text = failureText(err, t('settings.appearance.theme_failed'));
			if (text !== null) {
				tone = 'error';
				message = text;
			}
		}
	}

	async function submitDirectory() {
		try {
			await withStepUp(() =>
				addDirectory({
					name: dirName.trim(),
					url: dirURL.trim(),
					key_id: dirKeyID.trim(),
					public_key: dirPubKey.trim()
				})
			);
			dirName = '';
			dirURL = '';
			dirKeyID = '';
			dirPubKey = '';
			tone = 'ok';
			message = t('settings.appearance.packages_dir_added');
			await loadAll();
		} catch (err) {
			const text = failureText(err, t('settings.appearance.theme_failed'));
			if (text !== null) {
				tone = 'error';
				message = text;
			}
		}
	}

	async function removeDir(d: ExtensionDirectory) {
		try {
			await withStepUp(() => deleteDirectory(d.id));
			await loadAll();
		} catch (err) {
			const text = failureText(err, t('settings.appearance.theme_failed'));
			if (text !== null) {
				tone = 'error';
				message = text;
			}
		}
	}

	async function submitKey() {
		try {
			await withStepUp(() =>
				addTrustedKey({
					key_id: keyID.trim(),
					name: keyName.trim(),
					public_key: keyPub.trim()
				})
			);
			keyID = '';
			keyName = '';
			keyPub = '';
			tone = 'ok';
			message = t('settings.appearance.packages_key_added');
			await loadAll();
		} catch (err) {
			const text = failureText(err, t('settings.appearance.theme_failed'));
			if (text !== null) {
				tone = 'error';
				message = text;
			}
		}
	}

	async function removeKey(k: TrustedKey) {
		try {
			await withStepUp(() => deleteTrustedKey(k.id));
			await loadAll();
		} catch (err) {
			const text = failureText(err, t('settings.appearance.theme_failed'));
			if (text !== null) {
				tone = 'error';
				message = text;
			}
		}
	}

	async function liftSigner(ps: PackageSigner) {
		try {
			await withStepUp(() => liftPackageSigner(ps.package_id));
			tone = 'ok';
			message = t('settings.appearance.packages_signer_lifted', { id: ps.package_id });
			await loadAll();
		} catch (err) {
			const text = failureText(err, t('settings.appearance.theme_failed'));
			if (text !== null) {
				tone = 'error';
				message = text;
			}
		}
	}

	function packageSub(pkg: ThemePackage): string {
		if (pkg.active) {
			if (pkg.verified) return t('settings.appearance.packages_verified_used');
			if (pkg.source_kind === 'builtin') return t('settings.appearance.packages_builtin_used');
			return t('settings.appearance.packages_unsigned_used');
		}
		if (pkg.verified) return t('settings.appearance.packages_verified');
		if (pkg.source_kind === 'builtin') return t('settings.appearance.packages_builtin');
		return t('settings.appearance.packages_unsigned');
	}
</script>

<SettingsGroup
	id="theme-packages-group"
	title={t('settings.appearance.packages_title')}
	description={t('settings.appearance.packages_desc')}
>
	{#snippet actions()}
		{#if hasActivePackage}
			<Button data-theme-reset data-theme-protected onclick={() => void resetDefault()}
				>{t('settings.appearance.packages_reset')}</Button
			>
		{/if}
		<Button icon="add" onclick={() => (installOpen = true)}
			>{t('settings.appearance.packages_install')}</Button
		>
	{/snippet}

	{#if !loaded}
		<States kind="loading" />
	{:else if packages.length === 0}
		<States kind="empty" message={t('settings.appearance.packages_empty')} />
	{:else}
		<RowList label={t('settings.appearance.packages_title')}>
			{#each packages as pkg (pkg.id)}
				<ListRow title={`${pkg.name} ${pkg.version}`} sub={packageSub(pkg)}>
					{#snippet start()}
						<span class="swatches" aria-hidden="true">
							<span class="swatch" style:background={pkg.light_swatches?.[0] ?? '#ffffff'}
								><span class="dot" style:background={pkg.light_swatches?.[2] ?? '#1b62cf'}></span></span
							>
							<span class="swatch" style:background={pkg.dark_swatches?.[0] ?? '#141616'}
								><span class="dot" style:background={pkg.dark_swatches?.[2] ?? '#58a6ff'}></span></span
							>
						</span>
					{/snippet}
					{#snippet actions()}
						{#if !pkg.active}
							<Button size="sm" variant="primary" onclick={() => void activate(pkg)}
								>{t('settings.appearance.packages_activate')}</Button
							>
						{/if}
						<MenuButton kebab label={t('settings.appearance.theme_actions', { name: pkg.name })}>
							<MenuItem
								icon={ICONS.export}
								href={`/api/themes/${encodeURIComponent(pkg.id)}/export`}
								download={`${pkg.package_id}-${pkg.version}.neopkg`}
								>{t('settings.appearance.packages_export')}</MenuItem
							>
							{#if pkg.source_kind !== 'builtin'}
								<MenuItem icon={ICONS.delete} danger onselect={() => void remove(pkg)}
									>{t('settings.appearance.theme_delete')}</MenuItem
								>
							{/if}
						</MenuButton>
					{/snippet}
				</ListRow>
			{/each}
		</RowList>
	{/if}

	<Disclosure title={t('settings.appearance.packages_trust_title')} class="trust-disclosure">
		<div class="trust">
			<SettingRow
				id="require-signed-packages"
				label={t('settings.appearance.packages_require_signed')}
				help={t('settings.appearance.packages_require_signed_help')}
				keyName="extensions.require_signed"
			>
				{#snippet control()}
					<Switch
						label={t('settings.appearance.packages_require_signed')}
						checked={requireSigned}
						disabled={!session.isOwner}
						onchange={(e) => void toggleRequireSigned(e.currentTarget.checked)}
					/>
				{/snippet}
			</SettingRow>

			<div class="sub-block">
				<h4>{t('settings.appearance.packages_dirs_title')}</h4>
				{#if directories.length > 0}
					<RowList label={t('settings.appearance.packages_dirs_title')}>
						{#each directories as d (d.id)}
							<ListRow title={d.name} sub={`${d.url} (${d.key_id})`}>
								{#snippet actions()}
									{#if session.isOwner}
										<Button size="sm" variant="ghost" onclick={() => void removeDir(d)}
											>{t('settings.appearance.theme_delete')}</Button
										>
									{/if}
								{/snippet}
							</ListRow>
						{/each}
					</RowList>
				{/if}
				{#if session.isOwner}
					<div class="inline-form">
						<Field label={t('settings.appearance.packages_name')}
							>{#snippet children(f)}<Input {...f} bind:value={dirName} />{/snippet}</Field
						>
						<Field label={t('settings.appearance.packages_url_label')}
							>{#snippet children(f)}<Input {...f} type="url" bind:value={dirURL} />{/snippet}</Field
						>
						<Field label={t('settings.appearance.packages_key_id')}
							>{#snippet children(f)}<Input {...f} bind:value={dirKeyID} />{/snippet}</Field
						>
						<Field label={t('settings.appearance.packages_public_key')}
							>{#snippet children(f)}<Input {...f} bind:value={dirPubKey} />{/snippet}</Field
						>
						<Button onclick={() => void submitDirectory()}>{t('settings.appearance.packages_dir_add')}</Button
						>
					</div>
				{/if}
			</div>

			<div class="sub-block">
				<h4>{t('settings.appearance.packages_keys_title')}</h4>
				{#if keys.length > 0}
					<RowList label={t('settings.appearance.packages_keys_title')}>
						{#each keys as k (k.id)}
							<ListRow title={k.name} sub={k.key_id}>
								{#snippet actions()}
									{#if session.isOwner}
										<Button size="sm" variant="ghost" onclick={() => void removeKey(k)}
											>{t('settings.appearance.theme_delete')}</Button
										>
									{/if}
								{/snippet}
							</ListRow>
						{/each}
					</RowList>
				{/if}
				{#if session.isOwner}
					<div class="inline-form">
						<Field label={t('settings.appearance.packages_key_id')}
							>{#snippet children(f)}<Input {...f} bind:value={keyID} />{/snippet}</Field
						>
						<Field label={t('settings.appearance.packages_name')}
							>{#snippet children(f)}<Input {...f} bind:value={keyName} />{/snippet}</Field
						>
						<Field label={t('settings.appearance.packages_public_key')}
							>{#snippet children(f)}<Input {...f} bind:value={keyPub} />{/snippet}</Field
						>
						<Button onclick={() => void submitKey()}>{t('settings.appearance.packages_key_add')}</Button>
					</div>
				{/if}
			</div>

			{#if signers.length > 0}
				<div class="sub-block">
					<h4>{t('settings.appearance.packages_signers_title')}</h4>
					<RowList label={t('settings.appearance.packages_signers_title')}>
						{#each signers as ps (ps.package_id)}
							<ListRow
								title={ps.package_id}
								sub={[ps.key_name || ps.signer_key_id, ps.key_fingerprint].filter(Boolean).join(', ')}
							>
								{#snippet actions()}
									{#if session.isOwner}
										<Button size="sm" variant="ghost" onclick={() => void liftSigner(ps)}
											>{t('settings.appearance.packages_signer_lift')}</Button
										>
									{/if}
								{/snippet}
							</ListRow>
						{/each}
					</RowList>
				</div>
			{/if}
		</div>
	</Disclosure>

	<FormStatus {message} {tone} />
</SettingsGroup>

{#if installOpen}
	<InstallThemeSheet
		{requireSigned}
		{directories}
		onclose={() => (installOpen = false)}
		oninstalled={(pkg) => {
			installOpen = false;
			tone = 'ok';
			message = t('settings.appearance.packages_installed', { name: pkg.name });
			void loadAll();
		}}
	/>
{/if}

<style>
	.swatches {
		display: inline-flex;
		gap: var(--space-1);
	}
	.swatch {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		width: 24px;
		height: 24px;
		border: 1px solid var(--rule);
		border-radius: var(--radius);
	}
	.dot {
		width: 10px;
		height: 10px;
		border-radius: 50%;
	}
	:global(.trust-disclosure.disclosure) {
		border-bottom: 0;
	}
	.trust {
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
	}
	.sub-block {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
	}
	.sub-block h4 {
		margin: 0;
		font-size: var(--text-sm);
		font-weight: 600;
	}
	.inline-form {
		display: flex;
		flex-wrap: wrap;
		align-items: flex-end;
		gap: var(--space-3);
	}
</style>
