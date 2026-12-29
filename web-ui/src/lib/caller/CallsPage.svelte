<!-- Calls: the list, and beside it the page of whoever is picked. -->
<script lang="ts">
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import CallList from './CallList.svelte';
	import PersonSide from './PersonSide.svelte';
	import Split from './Split.svelte';
	import { ui } from './ui.svelte.ts';
</script>

<h1 class="sr-only" tabindex="-1">{t('caller.menu.calls')}</h1>
<Split label={t('caller.menu.calls')} open={ui.selected?.kind === 'party'}>
	{#snippet list()}<CallList />{/snippet}
	{#snippet side()}<PersonSide />{/snippet}
</Split>
