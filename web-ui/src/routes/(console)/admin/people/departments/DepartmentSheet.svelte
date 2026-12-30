<!--
  Add a department (department.create) or change one (department.edit):
  name, language, time zone, whether other departments see it in their
  directories, and its number range. In multi-company mode the range is
  the company's extension range and may not overlap another's; the server
  checks that (number_ranges_overlap).
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { ApiError } from '#lib/api/client.ts';
	import {
		createDepartment,
		getDepartment,
		updateDepartment,
		type Department,
		type NamedLine
	} from '#lib/api/departments.ts';
	import LinesThatCannotHide from '#lib/callrules/LinesThatCannotHide.svelte';
	import { timeZones } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { rangeProblem } from '#lib/people/people.ts';
	import PromptSetField from '#lib/prompts/PromptSetField.svelte';
	import {
		clearDepartmentTheme,
		getDepartmentTheme,
		listThemePackages,
		saveDepartmentTheme,
		type ThemePackage
	} from '#lib/api/themes.ts';
	import { canWrite, holdsIn, session } from '#lib/state/session.svelte.ts';
	import { withStepUp, failureText } from '#lib/people/step-up.svelte.ts';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Button from '#lib/ui/Button.svelte';
	import Checkbox from '#lib/ui/Checkbox.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormSection from '#lib/ui/FormSection.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import { createForm, FormError } from '#lib/ui/form.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { changedFields } from '#lib/util/edits.ts';

	interface Props {
		/** null adds one */
		department: Department | null;
		/** Multi-company mode is on, when known */
		multiCompany?: boolean;
		onclose: () => void;
		onsaved: (d: Department) => void;
	}

	let { department, multiCompany = false, onclose, onsaved }: Props = $props();

	const adding = untrack(() => department === null);
	const locked = $derived(!adding && !department?.can_edit_company_settings);

	const languageOptions = $derived([
		{ value: '', label: t('departments.language_default') },
		...(session.raw?.lang.available ?? []).map((l) => ({ value: l.code, label: l.native }))
	]);
	const zoneOptions = $derived(
		timeZones({ none: t('departments.zone_default'), current: department?.time_zone })
	);

	const RANGE_TEXT: Record<string, string> = {
		both: 'departments.range_both',
		digits: 'departments.range_digits',
		length: 'api_errors.number_range_invalid',
		order: 'departments.range_order'
	};

	const form = createForm({
		initial: untrack(() => ({
			name: department?.name ?? '',
			language: department?.language ?? '',
			time_zone: department?.time_zone ?? '',
			published: department?.published ?? true,
			number_range_start: department?.number_range_start ?? '',
			number_range_end: department?.number_range_end ?? '',
			hide_number: department?.hide_number ?? false,
			video_calls: department?.video_calls ?? true,
			prompt_set_id: department?.prompt_set_id ?? ''
		})),
		validate: (v) => {
			const problem = rangeProblem(v.number_range_start, v.number_range_end);
			return {
				name: v.name.trim() ? undefined : t('departments.name_required'),
				number_range_end: problem ? t(RANGE_TEXT[problem] ?? '') : undefined
			};
		},
		submit: async (v) => {
			const body = {
				...v,
				name: v.name.trim(),
				number_range_start: v.number_range_start.trim(),
				number_range_end: v.number_range_end.trim()
			};
			let saved: Department;
			if (department) {
				// A company admin may not send the range or the published flag at all in multi-company mode (P22)
				const changes = changedFields(body, department);
				if (Object.keys(changes).length > 0 || !deptThemeDirty) {
					try {
						saved = await updateDepartment(department.id, changes);
					} catch (error) {
						if (error instanceof ApiError && error.code === 'company_settings_admin_only') {
							const field = ['published', 'number_range_start', 'number_range_end'].find(
								(key) => key in changes
							);
							throw new FormError(error.message, field);
						}
						throw error;
					}
				} else {
					saved = department;
				}
				if (deptThemeDirty) {
					await withStepUp(() =>
						saveDepartmentTheme(department.id, {
							theme_package_id: deptThemePkg || null,
							theme_mode: deptThemeMode,
							accent_light: deptThemeAccentLight.trim(),
							accent_dark: deptThemeAccentDark.trim()
						})
					);
					initThemePkg = deptThemePkg;
					initThemeMode = deptThemeMode;
					initThemeAccentLight = deptThemeAccentLight.trim();
					initThemeAccentDark = deptThemeAccentDark.trim();
				}
			} else {
				saved = await createDepartment(body);
			}
			toast.success(t(adding ? 'departments.added_done' : 'departments.saved_done', { name: saved.name }));
			onsaved(saved);
			onclose();
		}
	});
	// The lines a hidden call of the department's extensions never uses
	// (P161a (5)), named while hiding is on
	let linesThatCannotHide = $state<NamedLine[]>([]);
	let themePackages = $state<ThemePackage[]>([]);
	let deptThemePkg = $state('');
	let deptThemeMode = $state('');
	let deptThemeAccentLight = $state('');
	let deptThemeAccentDark = $state('');
	let initThemePkg = $state('');
	let initThemeMode = $state('');
	let initThemeAccentLight = $state('');
	let initThemeAccentDark = $state('');
	let deptThemeMessage = $state('');
	let deptThemeTone = $state<'ok' | 'error'>('ok');
	let deptThemeBusy = $state(false);
	const canTheme = $derived(
		!adding && !!department && canWrite('theme.department') && holdsIn('theme.department', department.id)
	);
	const deptThemeDirty = $derived(
		canTheme &&
			(deptThemePkg !== initThemePkg ||
				deptThemeMode !== initThemeMode ||
				deptThemeAccentLight.trim() !== initThemeAccentLight ||
				deptThemeAccentDark.trim() !== initThemeAccentDark)
	);

	$effect(() => {
		const id = department?.id;
		if (!id || !canTheme) return;
		let alive = true;
		Promise.all([getDepartmentTheme(id), listThemePackages()]).then(
			([ov, list]) => {
				if (!alive) return;
				themePackages = list.filter((p) => p.department_configurable);
				deptThemePkg = ov.theme_package_id ?? '';
				deptThemeMode = ov.theme_mode;
				deptThemeAccentLight = ov.accent_light;
				deptThemeAccentDark = ov.accent_dark;
				initThemePkg = deptThemePkg;
				initThemeMode = deptThemeMode;
				initThemeAccentLight = deptThemeAccentLight;
				initThemeAccentDark = deptThemeAccentDark;
			},
			() => {}
		);
		return () => {
			alive = false;
		};
	});

	async function resetDeptTheme() {
		if (!department) return;
		deptThemeBusy = true;
		deptThemeMessage = '';
		try {
			await withStepUp(() => clearDepartmentTheme(department.id));
			deptThemePkg = '';
			deptThemeMode = '';
			deptThemeAccentLight = '';
			deptThemeAccentDark = '';
			initThemePkg = '';
			initThemeMode = '';
			initThemeAccentLight = '';
			initThemeAccentDark = '';
			deptThemeTone = 'ok';
			deptThemeMessage = t('departments.theme_cleared');
		} catch (err) {
			const text = failureText(err, t('departments.theme_failed'));
			if (text !== null) {
				deptThemeTone = 'error';
				deptThemeMessage = text;
			}
		} finally {
			deptThemeBusy = false;
		}
	}
	$effect(() => {
		const id = department?.id;
		if (!id || !form.values.hide_number) {
			linesThatCannotHide = [];
			return;
		}
		let current = true;
		getDepartment(id).then(
			(answer) => {
				if (current) linesThatCannotHide = answer.lines_that_cannot_hide ?? [];
			},
			() => {}
		);
		return () => {
			current = false;
		};
	});
</script>

<Sheet
	class="department-sheet"
	title={adding ? t('departments.add_title') : t('departments.edit_title', { name: department?.name ?? '' })}
	status={form.status.message}
	statusTone={form.status.state === 'error' ? 'error' : 'neutral'}
	beforeclose={() => !form.busy}
	{onclose}
>
	<form id={form.id} onsubmit={form.onsubmit} novalidate>
		<Field label={t('departments.name')} error={form.errors.name} required>
			{#snippet children(f)}<Input {...f} data-autofocus bind:value={form.values.name} />{/snippet}
		</Field>
		<Field label={t('departments.language')} hint={t('departments.language_hint')} width="medium">
			{#snippet children(f)}<Select
					{...f}
					options={languageOptions}
					bind:value={form.values.language}
				/>{/snippet}
		</Field>
		<Field label={t('departments.time_zone')} hint={t('departments.time_zone_hint')} width="host">
			{#snippet children(f)}<Select
					{...f}
					options={zoneOptions}
					bind:value={form.values.time_zone}
				/>{/snippet}
		</Field>
		<PromptSetField department={department?.id ?? ''} bind:value={form.values.prompt_set_id} />
		<Checkbox
			label={t('departments.published')}
			hint={locked
				? t('api_errors.company_settings_admin_only')
				: multiCompany
					? t('departments.published_hint_companies')
					: t('departments.published_hint')}
			disabled={locked}
			error={form.errors.published}
			bind:checked={form.values.published}
		/>
		<Checkbox
			label={t('departments.hide_number')}
			hint={t('departments.hide_number_hint')}
			error={form.errors.hide_number}
			bind:checked={form.values.hide_number}
		/>
		<LinesThatCannotHide lines={linesThatCannotHide} />
		<Checkbox
			label={t('departments.video_calls')}
			hint={t('departments.video_calls_hint')}
			error={form.errors.video_calls}
			bind:checked={form.values.video_calls}
		/>
		<FormSection title={t('departments.range_title')}>
			<p class="note">
				{multiCompany || locked ? t('departments.range_note_companies') : t('departments.range_note')}
			</p>
			<div class="range">
				<Field label={t('departments.range_start')} width="short" error={form.errors.number_range_start}>
					{#snippet children(f)}<Input
							{...f}
							inputmode="numeric"
							disabled={locked}
							bind:value={form.values.number_range_start}
						/>{/snippet}
				</Field>
				<Field label={t('departments.range_end')} width="short" error={form.errors.number_range_end}>
					{#snippet children(f)}<Input
							{...f}
							inputmode="numeric"
							disabled={locked}
							bind:value={form.values.number_range_end}
						/>{/snippet}
				</Field>
			</div>
		</FormSection>
		{#if canTheme}
			<FormSection title={t('departments.theme_title')}>
				<p class="note">{t('departments.theme_hint')}</p>
				<Field label={t('departments.theme_package')} width="medium">
					{#snippet children(f)}
						<Select
							{...f}
							options={[
								{ value: '', label: t('departments.theme_server_default') },
								...themePackages.map((p) => ({ value: p.id, label: `${p.name} ${p.version}` }))
							]}
							bind:value={deptThemePkg}
						/>
					{/snippet}
				</Field>
				<Field label={t('departments.theme_mode')} width="medium">
					{#snippet children(f)}
						<Select
							{...f}
							options={[
								{ value: '', label: t('departments.theme_server_default') },
								{ value: 'light', label: t('theme.light') },
								{ value: 'dark', label: t('theme.dark') },
								{ value: 'system', label: t('theme.system') }
							]}
							bind:value={deptThemeMode}
						/>
					{/snippet}
				</Field>
				<div class="range">
					<Field label={t('settings.appearance.accent_light')} width="short">
						{#snippet children(f)}<Input
								{...f}
								placeholder={t('departments.theme_accent_light_placeholder')}
								bind:value={deptThemeAccentLight}
							/>{/snippet}
					</Field>
					<Field label={t('settings.appearance.accent_dark')} width="short">
						{#snippet children(f)}<Input
								{...f}
								placeholder={t('departments.theme_accent_dark_placeholder')}
								bind:value={deptThemeAccentDark}
							/>{/snippet}
					</Field>
				</div>
				<div class="theme-actions">
					<Button size="sm" variant="ghost" disabled={deptThemeBusy} onclick={() => void resetDeptTheme()}
						>{t('departments.theme_reset')}</Button
					>
				</div>
				<FormStatus message={deptThemeMessage} tone={deptThemeTone} />
			</FormSection>
		{/if}
	</form>
	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" type="submit" form={form.id} busy={form.busy}
			>{adding ? t('departments.add') : t('departments.save')}</Button
		>
	{/snippet}
</Sheet>

<style>
	.note {
		margin: 0 0 var(--space-3);
		color: var(--text-muted);
		font-size: var(--text-sm);
		max-width: var(--measure);
	}
	.range {
		display: flex;
		flex-wrap: wrap;
		gap: 0 var(--space-4);
	}
	.theme-actions {
		display: flex;
		gap: var(--space-2);
		margin-top: var(--space-2);
	}
</style>
