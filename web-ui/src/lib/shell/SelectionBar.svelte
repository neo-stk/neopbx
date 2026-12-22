<!--
  The line above a list while rows are selected: how many, what to do with
  all of them (children, buttons), and Clear selection. Every list that
  acts on several rows at once uses it.
-->
<script lang="ts">
	import type { Snippet } from 'svelte';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import CountLine from '#lib/ui/CountLine.svelte';

	interface Props {
		/** The plural-aware sentence with {count} */
		text: string;
		count: number;
		onclear: () => void;
		children: Snippet;
	}

	let { text, count, onclear, children }: Props = $props();
</script>

<div class="selection-bar" aria-live="polite">
	<CountLine {text} values={{ count }} />
	{@render children()}
	<Button size="sm" variant="ghost" onclick={onclear}>{t('extensions.selection_clear')}</Button>
</div>

<style>
	.selection-bar {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-3);
	}
</style>
