<!--
  Your account › Language and formats (#preferences): the console language
  (applies at once, as in the language menu), and how dates, times and
  numbers read: Formats, Clock and Time zone (PATCH /api/me, then the
  console's format settings follow without a reload).
-->
<script lang="ts">
	import { keepPage } from '#lib/state/keep-page.ts';
	import { untrack } from 'svelte';
	import { updateMe, type Me } from '#lib/api/me.ts';
	import { formatsChoices, timeZones } from '#lib/i18n/format.ts';
	import { i18n, t } from '#lib/i18n/i18n.svelte.ts';
	import { formatPrefs, setFormatPrefs } from '#lib/i18n/prefs.svelte.ts';
	import { chooseLanguage } from '#lib/shell/language.ts';
	import Field from '#lib/ui/Field.svelte';
	import SaveBar from '#lib/ui/SaveBar.svelte';
	import Select from '#lib/ui/Select.svelte';
	import { createForm, warnOnLeave } from '#lib/ui/form.svelte.ts';

	let { me, onchange }: { me: Me; onchange: (me: Me) => void } = $props();

	const languageOptions = $derived(i18n.available.map((l) => ({ value: l.code, label: l.native || l.name })));
	const formatOptions = $derived([
		{ value: '', label: t('account.formats_language') },
		...formatsChoices(formatPrefs.offered).map((c) => ({
			value: c.value,
			label: `${c.label} (${c.example})`
		}))
	]);
	const clockOptions = $derived([
		{ value: '', label: t('account.clock_auto') },
		{ value: '24h', label: t('account.clock_24') },
		{ value: '12h', label: t('account.clock_12') }
	]);
	const zoneOptions = $derived(
		timeZones({ none: t('account.zone_browser'), current: me.time_zone, offsets: true })
	);

	const form = createForm({
		id: 'preferences-form',
		initial: untrack(() => ({ formats: me.formats, clock: me.clock as string, time_zone: me.time_zone })),
		submit: async (v) => {
			const saved = await updateMe(v);
			setFormatPrefs({ formats: saved.formats, clock: saved.clock, timeZone: saved.time_zone });
			onchange(saved);
			return { formats: saved.formats, clock: saved.clock as string, time_zone: saved.time_zone };
		},
		savedMessage: t('account.preferences_saved')
	});

	$effect(() => warnOnLeave(() => form.dirty));
	// Unsaved changes: the page never loads again by itself
	$effect(() => {
		if (form.dirty) return keepPage();
	});
</script>

<section class="section account-part" id="preferences" aria-labelledby="preferences-title">
	<h2 id="preferences-title">{t('account.preferences')}</h2>
	<Field id="account-language" label={t('account.language')} hint={t('account.language_hint')} width="medium">
		{#snippet children(f)}<Select
				{...f}
				options={languageOptions}
				value={i18n.lang}
				onchange={(e) => void chooseLanguage(e.currentTarget.value)}
			/>{/snippet}
	</Field>
	<form id={form.id} class="part-form" onsubmit={form.onsubmit} novalidate>
		<Field id="account-formats" label={t('account.formats')} hint={t('account.formats_hint')} width="host">
			{#snippet children(f)}<Select
					{...f}
					options={formatOptions}
					bind:value={form.values.formats}
				/>{/snippet}
		</Field>
		<Field id="account-clock" label={t('account.clock')} width="medium">
			{#snippet children(f)}<Select {...f} options={clockOptions} bind:value={form.values.clock} />{/snippet}
		</Field>
		<Field id="account-zone" label={t('account.time_zone')} hint={t('account.time_zone_hint')} width="host">
			{#snippet children(f)}<Select
					{...f}
					options={zoneOptions}
					bind:value={form.values.time_zone}
				/>{/snippet}
		</Field>
		<SaveBar {form} label={t('account.save_preferences')} />
	</form>
</section>
