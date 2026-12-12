<!--
  The top of the fax list: the search, Send fax (the tab's one primary
  action), and the boxes as a filter when the person reads more than one.
-->
<script lang="ts">
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Btn from './Btn.svelte';
	import Chips from './Chips.svelte';
	import { boxName, callerFax } from './fax.svelte.ts';
	import SearchField from './SearchField.svelte';

	let { oncompose = () => callerFax.compose() }: { oncompose?: () => void } = $props();
</script>

<div class="np-fax-head">
	<div class="line">
		<SearchField
			bind:value={callerFax.query}
			label={t('caller.fax.search')}
			placeholder={t('caller.fax.search_placeholder')}
		/>
		{#if callerFax.canSend}
			<Btn variant="primary" glyph="fax" haspopup onclick={oncompose}>{t('caller.fax.send')}</Btn>
		{/if}
	</div>
	{#if !callerFax.canSend}
		<!-- A person without an extension reads their box but sends nothing: said once, where Send fax would be -->
		<p class="quiet">{t('caller.fax.refuse.no_extension')}</p>
	{/if}
	{#if callerFax.boxes.length > 1}
		<Chips
			label={t('caller.fax.boxes')}
			options={[
				{ value: '', label: t('caller.fax.all_boxes') },
				...callerFax.boxes.map((b) => ({ value: b.id, label: boxName(b) }))
			]}
			value={callerFax.box}
			onchange={(v) => (callerFax.box = v)}
		/>
	{/if}
</div>

<style>
	.np-fax-head {
		padding-block-start: var(--np-space-4);
	}
	.line {
		display: flex;
		align-items: center;
		gap: var(--np-space-2);
	}
	.quiet {
		margin: var(--np-space-2) 0 0;
		color: var(--np-ink-2);
	}
	.np-fax-head :global(.np-chips) {
		padding-block-end: var(--np-space-2);
	}
	.np-fax-head:not(:has(.np-chips)) {
		padding-block-end: var(--np-space-3);
	}
</style>
