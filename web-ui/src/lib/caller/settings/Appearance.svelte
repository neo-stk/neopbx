<!--
  Settings, Appearance: light or dark for the account, the options for
  accessibility, and whether the dial pad offers a number from the
  clipboard.
-->
<script lang="ts">
	import { setSmartPaste, smartPasteOn } from '#lib/caller/clipboard.ts';
	import DeviceSelect from '#lib/caller/DeviceSelect.svelte';
	import LineRow from '#lib/caller/LineRow.svelte';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { a11y } from '#lib/shell/a11y.svelte.ts';
	import { chooseTheme } from '#lib/shell/theme-choice.ts';
	import { theme, type ThemeChoice } from '#lib/state/theme.svelte.ts';

	let smartPaste = $state(smartPasteOn());
	const THEMES: readonly { value: ThemeChoice; key: string }[] = [
		{ value: 'default', key: 'theme.console_default' },
		{ value: 'system', key: 'theme.system' },
		{ value: 'light', key: 'theme.light' },
		{ value: 'dark', key: 'theme.dark' }
	];
</script>

<DeviceSelect
	label={t('theme.title')}
	value={theme.choice}
	options={THEMES.map((c) => ({ value: c.value, label: t(c.key) }))}
	onchange={(v) => void chooseTheme(v as ThemeChoice)}
/>
<LineRow label={t('accessibility.title')} glyph="tune" haspopup onclick={() => (a11y.open = true)} />
<LineRow
	label={t('mobile.settings.smart_paste')}
	glyph="paste"
	checked={smartPaste}
	onclick={() => {
		smartPaste = !smartPaste;
		setSmartPaste(smartPaste);
	}}
/>
