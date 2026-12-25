<!-- Finds steps by their words, names and settings; Enter goes to the next, Shift+Enter to the one before -->
<script lang="ts">
	import { formatNumber } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import IconButton from '#lib/ui/IconButton.svelte';
	import SearchField from '#lib/ui/SearchField.svelte';
	import type { Designer } from './designer.svelte.ts';
	import { saysLine } from './sentence.ts';

	let { d, onclose }: { d: Designer; onclose: () => void } = $props();

	let query = $state('');
	let at = $state(-1);
	let input = $state<HTMLInputElement | null>(null);
	const hits = $derived.by(() => {
		const q = query.trim().toLocaleLowerCase();
		if (!q) return [];
		return d.rows.flatMap((r) =>
			r.kind === 'step' &&
			`${r.node.label} ${d.say(r.node)} ${saysLine(r.node, d.names, t)} ${JSON.stringify(r.node.config)}`
				.toLocaleLowerCase()
				.includes(q)
				? [r.node.id]
				: []
		);
	});

	export function focus() {
		input?.focus();
		input?.select();
	}
	$effect(focus);

	function onkeydown(e: KeyboardEvent) {
		if (e.key === 'Escape') {
			e.preventDefault();
			onclose();
			const id = hits[at];
			if (id) d.focus = { key: `step:${id}` };
		} else if (e.key === 'Enter' && hits.length) {
			e.preventDefault();
			at = (at + (e.shiftKey ? hits.length - 1 + +(at < 0) : 1)) % hits.length;
			d.found = hits[at] ?? '';
		}
	}
	$effect(() => () => {
		d.found = '';
	});
</script>

<div class="find">
	<SearchField
		bind:element={input}
		label={t('callflows.story.search')}
		value={query}
		oninput={(e) => {
			query = e.currentTarget.value;
			at = -1;
		}}
		{onkeydown}
	/>
	{#if query.trim()}
		<span aria-live="polite"
			>{hits.length
				? t('callflows.story.search_count', {
						n: formatNumber(Math.max(1, at + 1)),
						count: formatNumber(hits.length)
					})
				: t('callflows.story.search_none')}</span
		>
	{/if}
	<IconButton icon="close" label={t('common.close')} onclick={onclose} />
</div>

<style>
	.find {
		position: absolute;
		z-index: 3;
		inset-block-start: var(--space-2);
		inset-inline-start: var(--space-3);
		display: flex;
		align-items: center;
		gap: var(--space-2);
		max-inline-size: calc(100% - 2 * var(--space-3));
		background: var(--np-bg);
	}
	span {
		color: var(--np-ink-2);
		font-size: var(--text-sm);
		white-space: nowrap;
	}
</style>
