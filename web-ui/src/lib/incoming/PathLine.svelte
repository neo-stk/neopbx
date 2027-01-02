<!--
  A number's path as readable lines (design/console Rail, "Call path as a
  readable line"): per condition (always, or open hours and outside them)
  the first step, a menu's keys or the step after it. The server computes
  the steps (docs/incoming-paths.md); path.ts names them. Each line is also
  one sentence for screen readers.
-->
<script lang="ts">
	import type { IncomingPath } from '#lib/api/incoming.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { CONDITION_KEY, rows, sentence } from './path.ts';

	let { path }: { path: IncomingPath } = $props();

	const lines = $derived(rows(path, t));
</script>

<div class="path-tracks">
	{#each lines as r (r.cond)}
		<p class="path-line">
			<span class="sr-only">{sentence(r, t)}</span>
			<span class="path-cond" aria-hidden="true">{t(CONDITION_KEY[r.cond])}</span>
			<span class={['path-node', r.first.tone]} aria-hidden="true">{r.first.text}</span>
			{#if r.branches.length || r.next}
				<span class="path-then" aria-hidden="true">
					<span class="path-arrow">→</span>
					{#if r.branches.length}
						<span class="path-branches">
							{#each r.branches as b (b.key)}
								<span class="path-branch"><b>{b.key}</b>{b.text}</span>
							{/each}
						</span>
					{:else if r.next}
						<span class="path-node subtle">{r.next.text}</span>
					{/if}
				</span>
			{/if}
		</p>
	{/each}
</div>

<style>
	.path-tracks {
		display: grid;
		gap: 8px;
		min-width: 0;
	}
	.path-line {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 6px 8px;
		min-width: 0;
		margin: 0;
		/* A step that needs a second line starts under the first step */
		padding-inline-start: 102px;
		font-size: 13px;
	}
	.path-cond {
		flex: none;
		width: 94px;
		margin-inline-start: -102px;
		color: var(--np-ink-2);
		font-size: 12px;
		font-weight: 500;
	}
	/* Each step is a word between arrows: no frame, no fill */
	.path-node {
		display: inline-flex;
		align-items: center;
		max-width: 100%;
		color: var(--np-ink);
		font-weight: 500;
		overflow-wrap: anywhere;
	}
	.path-node.subtle {
		color: var(--np-ink-2);
		font-weight: 400;
	}
	.path-node.warn {
		color: var(--np-amber);
	}
	.path-node.danger {
		color: var(--np-red-ink);
	}
	/* The arrow stays with the step it points to */
	.path-then {
		display: inline-flex;
		align-items: baseline;
		gap: 8px;
		min-width: 0;
		max-width: 100%;
	}
	.path-arrow {
		color: var(--np-ink-2);
		user-select: none;
	}
	.path-branches {
		display: inline-flex;
		flex-wrap: wrap;
		gap: 4px 10px;
		color: var(--np-ink-2);
	}
	.path-branch b {
		margin-inline-end: 3px;
		color: var(--np-ink);
		font-weight: 600;
	}
	@media (max-width: 640px) {
		.path-line {
			padding-inline-start: 0;
		}
		.path-cond {
			width: 100%;
			margin-inline-start: 0;
		}
	}
</style>
