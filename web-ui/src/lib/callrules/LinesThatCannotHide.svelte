<!--
  @component
  Names the lines a hidden call never uses, as their provider has no way to
  hide a number (P161a (5)). The extension and department sheets show it
  while hiding is on; it shows nothing when there are none.
-->
<script lang="ts">
	import type { NamedLine } from '#lib/api/departments.ts';
	import { formatWords } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';

	let { lines }: { lines: readonly NamedLine[] } = $props();

	const names = $derived(
		formatWords(lines.map((l) => l.name || t('incoming.step_hidden', { kind: t('numbers.trunk') })))
	);
</script>

{#if lines.length}
	<p class="note">{t('callrules.lines_cannot_hide', { lines: names })}</p>
{/if}

<style>
	.note {
		margin: 0;
		color: var(--text-muted);
		font-size: var(--text-sm);
		max-width: var(--measure);
	}
</style>
