<!--
  Settings › Appearance (server.config): how the console looks for
  everyone (GET and PATCH /api/settings/appearance). The product name,
  the description and the line under the navigation; the console's
  default theme (each account may pick its own in the account menu); the
  theme in use, the built-in one or one of the admin's; an accent colour
  for each of the light and the dark palette; the logos and the favicon,
  which upload at once; and the admin's own themes. Colours that break
  the console's contrast rule are named while they are picked and
  refused by the server. A save shows on every page at its next load.
  Custom CSS is left out on purpose (console/branding/UPSTREAM.md).
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import {
		deleteTheme,
		getAppearance,
		saveAppearance,
		type Appearance,
		type Theme
	} from '#lib/api/appearance.ts';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import Button from '#lib/ui/Button.svelte';
	import ColorField from '#lib/ui/ColorField.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Input from '#lib/ui/Input.svelte';
	import ListRow from '#lib/ui/ListRow.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import RowList from '#lib/ui/RowList.svelte';
	import Select from '#lib/ui/Select.svelte';
	import States from '#lib/ui/States.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import ChangesBar from '#lib/ui/settings/ChangesBar.svelte';
	import SettingRow from '#lib/ui/settings/SettingRow.svelte';
	import SettingsBody from '#lib/ui/settings/SettingsBody.svelte';
	import SettingsGroup from '#lib/ui/settings/SettingsGroup.svelte';
	import SettingsMore from '#lib/settings/SettingsMore.svelte';
	import { SettingsDraft, saveAndConfirm } from '#lib/ui/settings/draft.svelte.ts';
	import PictureRow from '../PictureRow.svelte';
	import ThemePackagesSection from '../ThemePackagesSection.svelte';
	import ThemeSheet from '../ThemeSheet.svelte';
	import { canWrite } from '#lib/state/session.svelte.ts';
	import {
		TEXT_LIMITS,
		appearanceChange,
		appearanceValues,
		freeName,
		previewProblems,
		startColors,
		type AppearanceValues
	} from '../appearance.ts';
	import { TOKEN_KEY, type Problem } from '../contrast.ts';

	const MODE_KEY: Record<string, string> = {
		light: 'theme.light',
		dark: 'theme.dark',
		system: 'theme.system'
	};

	let current = $state.raw<Appearance | null>(null);
	let error = $state<string | null>(null);

	const themeName = (id: unknown) =>
		id
			? (current?.themes.find((x) => x.id === id)?.name ?? String(id))
			: t('settings.appearance.theme_builtin');
	const draft = new SettingsDraft<AppearanceValues>(appearanceValues(null), {
		app_name: { label: t('settings.appearance.app_name') },
		app_description: { label: t('settings.appearance.app_description') },
		footer_text: { label: t('settings.appearance.footer_text') },
		theme_mode: {
			label: t('settings.appearance.theme_mode'),
			format: (v) => t(MODE_KEY[String(v)] ?? 'theme.system')
		},
		theme_id: { label: t('settings.appearance.theme_in_use'), format: themeName },
		accent_light: {
			label: t('settings.appearance.accent_light'),
			format: (v) => (v ? String(v) : t('settings.appearance.accent_own'))
		},
		accent_dark: {
			label: t('settings.appearance.accent_dark'),
			format: (v) => (v ? String(v) : t('settings.appearance.accent_own'))
		}
	});
	$effect(() => draft.track());

	async function load() {
		try {
			current = await getAppearance();
			draft.load(appearanceValues(current));
			error = null;
		} catch (err) {
			error = err instanceof Error && err.message ? err.message : t('settings.load_failed');
		}
	}

	/** After an upload or a theme change: the pictures and themes again, the unsaved values kept */
	async function refresh() {
		try {
			const fresh = await getAppearance();
			const keep = draft.values;
			const changed = draft.changes.map((c) => c.field);
			current = fresh;
			draft.load(appearanceValues(fresh));
			for (const f of changed) draft.set(f, keep[f] as never);
		} catch {
			/* the page keeps what it shows; the next load brings it */
		}
	}

	$effect(() => {
		untrack(() => void load());
	});

	async function save() {
		await saveAndConfirm(draft, async (changes) => {
			current = await withStepUp(() =>
				saveAppearance(
					appearanceChange(
						draft.values,
						changes.map((c) => c.field)
					)
				)
			);
			draft.load(appearanceValues(current));
		});
	}

	const problems = $derived(current ? previewProblems(current, draft.values) : []);
	const words = (p: Problem) =>
		t('settings.appearance.contrast_pair', {
			front: t(TOKEN_KEY[p.front] ?? p.front),
			back: t(TOKEN_KEY[p.back] ?? p.back),
			ratio: formatNumber(p.ratio, { maximumFractionDigits: 1 }),
			min: formatNumber(p.min, { maximumFractionDigits: 1 })
		});
	const accentError = (theme: 'light' | 'dark') => {
		const first = problems.find((p) => p.theme === theme);
		return first ? words(first) : '';
	};

	const modeOptions = $derived(
		(['system', 'light', 'dark'] as const).map((m) => ({ value: m, label: t(MODE_KEY[m] ?? 'theme.system') }))
	);
	const themeOptions = $derived([
		{ value: '', label: t('settings.appearance.theme_builtin') },
		...(current?.themes ?? []).map((x) => ({ value: x.id, label: x.name }))
	]);
	const picture = (kind: string) => current?.files.find((f) => f.kind === kind);

	/* ── Your themes ── */
	let sheet = $state<{ theme: Theme | null } | null>(null);
	let themeMessage = $state('');
	let themeTone = $state<'ok' | 'error'>('ok');

	async function removeTheme(theme: Theme) {
		if (
			!(await confirm({
				title: t('settings.appearance.theme_delete_title', { name: theme.name }),
				message: t('settings.appearance.theme_delete_message'),
				confirmLabel: t('settings.appearance.theme_delete'),
				confirmIcon: 'delete',
				danger: true
			}))
		)
			return;
		try {
			await withStepUp(() => deleteTheme(theme.id));
			themeTone = 'ok';
			themeMessage = t('settings.appearance.theme_deleted', { name: theme.name });
			await refresh();
		} catch (err) {
			const message = failureText(err, t('settings.appearance.theme_failed'));
			if (message === null) return;
			themeTone = 'error';
			themeMessage = message;
		}
	}

	async function saved(theme: Theme, isNew: boolean) {
		sheet = null;
		themeTone = 'ok';
		themeMessage = isNew
			? t('settings.appearance.theme_created', { name: theme.name })
			: t('settings.appearance.theme_saved', { name: theme.name });
		await refresh();
	}
</script>

{#snippet text(
	field: 'app_name' | 'app_description' | 'footer_text',
	f: { id: string; describedby: string | undefined }
)}
	<Input
		id={f.id}
		describedby={f.describedby}
		width="host"
		maxlength={TEXT_LIMITS[field]}
		placeholder={field === 'app_name' ? 'NeoPBX' : undefined}
		value={draft.values[field]}
		oninput={(e) => draft.set(field, e.currentTarget.value)}
	/>
{/snippet}

{#snippet accent(
	field: 'accent_light' | 'accent_dark',
	f: { id: string; describedby: string | undefined; invalid: boolean }
)}
	{@const theme = field === 'accent_light' ? 'light' : 'dark'}
	<div class="accent">
		<ColorField
			id={f.id}
			describedby={f.describedby}
			invalid={f.invalid}
			label={t(
				field === 'accent_light' ? 'settings.appearance.accent_light' : 'settings.appearance.accent_dark'
			)}
			fallback={current?.palettes[theme]?.accentBlue ?? ''}
			bind:value={() => draft.values[field], (v) => draft.set(field, v.trim().toLowerCase())}
		/>
		{#if draft.values[field]}
			<Button size="sm" variant="ghost" onclick={() => draft.set(field, '')}
				>{t('settings.appearance.accent_reset')}</Button
			>
		{/if}
	</div>
{/snippet}

{#if error}
	<States kind="error" message={error} onretry={() => void load()} />
{:else if !current}
	<States kind="loading" />
{:else}
	<SettingsBody>
		<SettingsGroup
			id="brand-group"
			title={t('settings.appearance.brand_title')}
			description={t('settings.appearance.brand_desc')}
			consequence={t('settings.appearance.next_page')}
		>
			<SettingRow
				id="app-name"
				label={t('settings.appearance.app_name')}
				help={t('settings.appearance.app_name_help')}
				keyName="branding.app_name"
				changed={draft.isChanged('app_name')}
			>
				{#snippet control(f)}{@render text('app_name', f)}{/snippet}
			</SettingRow>
			<SettingRow
				id="app-description"
				label={t('settings.appearance.app_description')}
				help={t('settings.appearance.app_description_help')}
				keyName="branding.app_description"
				changed={draft.isChanged('app_description')}
			>
				{#snippet control(f)}{@render text('app_description', f)}{/snippet}
			</SettingRow>
			<SettingRow
				id="footer-text"
				label={t('settings.appearance.footer_text')}
				help={t('settings.appearance.footer_text_help')}
				keyName="branding.footer_text"
				changed={draft.isChanged('footer_text')}
			>
				{#snippet control(f)}{@render text('footer_text', f)}{/snippet}
			</SettingRow>
		</SettingsGroup>

		<SettingsGroup
			id="theme-group"
			title={t('settings.appearance.theme_title')}
			description={t('settings.appearance.theme_desc')}
			consequence={t('settings.appearance.next_page')}
		>
			<SettingRow
				id="theme-mode"
				label={t('settings.appearance.theme_mode')}
				help={t('settings.appearance.theme_mode_help')}
				keyName="branding.theme_mode"
				changed={draft.isChanged('theme_mode')}
			>
				{#snippet control(f)}
					<Select
						id={f.id}
						describedby={f.describedby}
						width="medium"
						options={modeOptions}
						value={draft.values.theme_mode}
						onchange={(e) => draft.set('theme_mode', e.currentTarget.value)}
					/>
				{/snippet}
			</SettingRow>
			<SettingRow
				id="theme-in-use"
				label={t('settings.appearance.theme_in_use')}
				keyName="branding.theme_id"
				changed={draft.isChanged('theme_id')}
			>
				{#snippet control(f)}
					<Select
						id={f.id}
						describedby={f.describedby}
						width="medium"
						options={themeOptions}
						value={draft.values.theme_id}
						onchange={(e) => draft.set('theme_id', e.currentTarget.value)}
					/>
				{/snippet}
			</SettingRow>
			<SettingRow
				id="accent-light"
				label={t('settings.appearance.accent_light')}
				help={t('settings.appearance.accent_help')}
				keyName="branding.accent_light"
				changed={draft.isChanged('accent_light')}
				error={accentError('light')}
			>
				{#snippet control(f)}{@render accent('accent_light', f)}{/snippet}
			</SettingRow>
			<SettingRow
				id="accent-dark"
				label={t('settings.appearance.accent_dark')}
				help={t('settings.appearance.accent_help')}
				keyName="branding.accent_dark"
				changed={draft.isChanged('accent_dark')}
				error={accentError('dark')}
			>
				{#snippet control(f)}{@render accent('accent_dark', f)}{/snippet}
			</SettingRow>
		</SettingsGroup>

		<SettingsMore id="appearance-more" title={t('settings.appearance.more')}>
			<SettingsGroup
				id="pictures-group"
				title={t('settings.appearance.pictures_title')}
				description={t('settings.appearance.pictures_desc')}
				consequence={t('settings.appearance.pictures_now')}
			>
				<PictureRow
					kind="logo"
					id="logo"
					label={t('settings.appearance.logo')}
					help={t('settings.appearance.logo_help')}
					fallback={link('/img/brand/logo-on-light.svg')}
					picture={picture('logo')}
					onchange={() => void refresh()}
				/>
				<PictureRow
					kind="logo_dark"
					id="logo-dark"
					label={t('settings.appearance.logo_dark')}
					help={t('settings.appearance.logo_dark_help')}
					fallback={link('/img/brand/logo-on-dark.svg')}
					dark
					picture={picture('logo_dark')}
					onchange={() => void refresh()}
				/>
				<PictureRow
					kind="favicon"
					id="favicon"
					label={t('settings.appearance.favicon')}
					help={t('settings.appearance.favicon_help')}
					fallback="/branding/favicon.svg"
					picture={picture('favicon')}
					onchange={() => void refresh()}
				/>
			</SettingsGroup>

			<SettingsGroup
				id="themes-group"
				title={t('settings.appearance.themes_title')}
				description={t('settings.appearance.themes_desc')}
				consequence={t('settings.appearance.themes_effect')}
			>
				{#snippet actions()}
					<Button icon="add" onclick={() => (sheet = { theme: null })}
						>{t('settings.appearance.theme_new')}</Button
					>
				{/snippet}
				{#if current.themes.length === 0}
					<States kind="empty" message={t('settings.appearance.themes_empty')} />
				{:else}
					<RowList label={t('settings.appearance.themes_title')}>
						{#each current.themes as th (th.id)}
							<ListRow
								title={th.name}
								sub={th.id === current.theme_id ? t('settings.appearance.theme_used') : ''}
							>
								{#snippet start()}
									<span class="swatches" aria-hidden="true">
										<span class="swatch" style:background={th.light.bgPrimary}
											><span class="dot" style:background={th.light.accentBlue}></span></span
										>
										<span class="swatch" style:background={th.dark.bgPrimary}
											><span class="dot" style:background={th.dark.accentBlue}></span></span
										>
									</span>
								{/snippet}
								{#snippet actions()}
									<MenuButton kebab label={t('settings.appearance.theme_actions', { name: th.name })}>
										<MenuItem icon={ICONS.edit} haspopup="dialog" onselect={() => (sheet = { theme: th })}
											>{t('settings.appearance.theme_edit', { name: th.name })}</MenuItem
										>
										<MenuItem
											icon={ICONS.delete}
											danger
											disabled={th.id === current?.theme_id}
											onselect={() => void removeTheme(th)}
											>{t('settings.appearance.theme_delete_named', { name: th.name })}</MenuItem
										>
									</MenuButton>
								{/snippet}
							</ListRow>
						{/each}
					</RowList>
				{/if}
				<FormStatus message={themeMessage} tone={themeTone} />
			</SettingsGroup>

			{#if canWrite('theme.manage')}
				<ThemePackagesSection />
			{/if}
		</SettingsMore>
		{#snippet bar()}<ChangesBar {draft} onsave={save} />{/snippet}
	</SettingsBody>
	{#if sheet}
		<ThemeSheet
			theme={sheet.theme}
			start={startColors(current, draft.values.theme_id)}
			name={freeName(t('settings.appearance.theme_default_name'), current.themes)}
			onclose={() => (sheet = null)}
			onsaved={(th) => void saved(th, !sheet?.theme)}
		/>
	{/if}
	<StepUpHost />
{/if}

<style>
	.accent {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
	}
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
</style>
