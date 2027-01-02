<!-- The page of whoever is picked, for the side of a list; a new page for each. -->
<script lang="ts">
	import PersonPage from './PersonPage.svelte';
	import { ui } from './ui.svelte.ts';

	let { back = false }: { back?: boolean } = $props();

	const s = $derived(ui.selected?.kind === 'party' ? ui.selected : null);
</script>

{#if s}
	{#key s}
		<PersonPage party={s.party} editing={s.editing ?? false} {back} onback={() => (ui.selected = null)} />
	{/key}
{/if}
