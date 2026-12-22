<!--
  The allowed countries: the chosen calling codes as a list with a remove
  button each, and a select to add one more. The names come from the
  browser in the console language (regionName).
-->
<script lang="ts">
	import type { Country } from '#lib/api/security.ts';
	import { collatorFor, regionName, formatWords } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import IconButton from '#lib/ui/IconButton.svelte';
	import Select from '#lib/ui/Select.svelte';
	import { ICONS } from '#lib/util/display.ts';

	let {
		id,
		describedby,
		countries,
		selected,
		onchange
	}: {
		id: string;
		describedby?: string | undefined;
		countries: readonly Country[];
		selected: readonly string[];
		onchange: (codes: string[]) => void;
	} = $props();

	function label(code: string): string {
		const c = countries.find((x) => x.code === code);
		const names = (c?.regions ?? []).slice(0, 2).map((r) => regionName(r, r));
		return t('security.country_label', { name: formatWords(names) || code, code });
	}

	const options = $derived(
		countries
			.filter((c) => !selected.includes(c.code))
			.map((c) => ({ value: c.code, label: label(c.code) }))
			.sort((a, b) => collatorFor().compare(a.label, b.label))
	);
	let pick = $state('');
</script>

<div class="country-picker">
	{#if selected.length}
		<ul class="chosen" aria-label={t('security.allowed_countries')}>
			{#each selected as code (code)}
				<li>
					<span>{label(code)}</span>
					<IconButton
						icon={ICONS.delete}
						label={t('security.country_remove', { name: label(code) })}
						onclick={() => onchange(selected.filter((c) => c !== code))}
					/>
				</li>
			{/each}
		</ul>
	{:else}
		<p class="none">{t('security.countries_all')}</p>
	{/if}
	<div class="add">
		<Select
			{id}
			{describedby}
			options={[{ value: '', label: t('security.country_choose') }, ...options]}
			bind:value={pick}
			width="medium"
		/>
		<Button
			icon={ICONS.add}
			disabled={!pick}
			onclick={() => {
				if (pick) onchange([...selected, pick]);
				pick = '';
			}}>{t('security.country_add')}</Button
		>
	</div>
</div>

<style>
	.country-picker {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
	}
	/* The chosen countries: rows with a hairline between them, Remove at the end */
	.chosen {
		display: flex;
		flex-direction: column;
		max-width: var(--measure);
		margin: 0;
		padding: 0;
		list-style: none;
	}
	.chosen li {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: var(--space-2);
		min-height: var(--control-h);
	}
	.chosen li + li {
		border-top: 1px solid var(--rule);
	}
	.none {
		margin: 0;
		color: var(--text-muted);
	}
	.add {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
		align-items: center;
	}
</style>
