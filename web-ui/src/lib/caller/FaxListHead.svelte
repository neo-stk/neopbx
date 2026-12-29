<!--
  The top of the fax list: Send fax, the search (a field that opens on
  demand) and what else the list offers (`more`), and the boxes as a filter
  when the person reads more than one.
-->
<script lang="ts">
	import { tick, untrack, type Snippet } from 'svelte';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Btn from './Btn.svelte';
	import Chips from './Chips.svelte';
	import { boxName, callerFax } from './fax.svelte.ts';
	import IconBtn from './IconBtn.svelte';
	import ListHead from './ListHead.svelte';
	import SearchField from './SearchField.svelte';

	let { more }: { more?: Snippet } = $props();

	let searching = $state(untrack(() => callerFax.query !== ''));
	let field = $state<HTMLInputElement | null>(null);
	async function toggleSearch() {
		searching = !searching;
		if (searching) {
			await tick();
			field?.focus();
		} else callerFax.query = '';
	}
</script>

<div>
	<ListHead>
		{#if callerFax.canSend}
			<Btn variant="plain" glyph="fax" haspopup onclick={() => callerFax.compose()}
				>{t('caller.fax.send')}</Btn
			>
		{/if}
		{#snippet end()}
			<IconBtn
				label={t('caller.fax.search')}
				glyph="search"
				expanded={searching}
				onclick={() => void toggleSearch()}
			/>
			{@render more?.()}
		{/snippet}
	</ListHead>
	{#if searching}
		<SearchField
			bind:element={field}
			bind:value={callerFax.query}
			label={t('caller.fax.search')}
			placeholder={t('caller.fax.search_placeholder')}
		/>
	{/if}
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
	.quiet {
		margin: var(--np-space-2) var(--np-space-3);
		color: var(--np-ink-2);
	}
</style>
