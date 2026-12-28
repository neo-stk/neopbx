<!-- The editor's keys, for the map and the list -->
<script lang="ts">
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Dialog from '#lib/ui/Dialog.svelte';

	let { onclose }: { onclose: () => void } = $props();

	const KEYS = $derived([
		['Enter', t('callflows.step_edit')],
		['+', t('callflows.story.add_after')],
		['M', t('callflows.step_move')],
		['Shift+↑ ↓ ← →', t('callflows.place_by_hand')],
		['Ctrl+C', t('callflows.story.copy')],
		['Ctrl+X', t('callflows.story.cut')],
		['Ctrl+V', t('callflows.step_paste')],
		['Ctrl+D', t('callflows.step_duplicate')],
		['Delete', t('callflows.story.remove')],
		['Ctrl+Z', t('callflows.undo')],
		['Ctrl+Y', t('callflows.redo')],
		['Ctrl+S', t('callflows.save_draft')],
		['Ctrl+F', t('callflows.story.search')],
		['Ctrl+0', t('callflows.zoom_fit')]
	]);
</script>

<Dialog title={t('callflows.keys_title')} {onclose}>
	<dl>
		{#each KEYS as [key, what] (key)}
			<dt><kbd>{key}</kbd></dt>
			<dd>{what}</dd>
		{/each}
	</dl>
</Dialog>

<style>
	dl {
		display: grid;
		grid-template-columns: auto 1fr;
		gap: var(--space-2) var(--space-5);
		margin: 0;
	}
	dd {
		margin: 0;
	}
	kbd {
		font: inherit;
		font-weight: 600;
	}
</style>
