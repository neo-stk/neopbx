<!--
  The flow as a list (list.ts): the same steps, lines, settings, picker and
  keys as the map, read from top to bottom. A phone shows it first. Each
  step is one sentence; the ways of a step head branches that fold; "go on
  at" leads to the step where ways meet; a way that leads nowhere is a
  visible Add step.

  Keyboard: Up and Down go from row to row, Left folds a branch or goes to
  the one above, Right unfolds, Enter opens, and the keys of keys.ts.
-->
<script lang="ts">
	import { tick, untrack } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { t, tn } from '#lib/i18n/i18n.svelte.ts';
	import Icon from '#lib/ui/Icon.svelte';
	import IconButton from '#lib/ui/IconButton.svelte';
	import { ICONS } from '#lib/util/display.ts';
	import type { Designer } from './designer.svelte.ts';
	import { stepIcon } from './icons.ts';
	import { stepKey } from './keys.ts';
	import { waysOf, type Way } from './lanes.ts';
	import { branchesAbove, visibleRows, type Row } from './list.ts';
	import { saysLine } from './sentence.ts';

	interface Props {
		d: Designer;
		onmenu: (id: string, anchor: HTMLElement, at: { x: number; y: number } | null) => void;
	}

	let { d, onmenu }: Props = $props();

	const folded = new SvelteSet<string>();
	let cursor = $state('');
	let list = $state<HTMLOListElement | null>(null);
	const shown = $derived(visibleRows(d.rows, folded));
	/** The rows the keyboard reaches: a heading is none */
	const stops = $derived(shown.filter((r) => r.kind !== 'unreached'));
	const tab = $derived(stops.some((r) => r.key === cursor) ? cursor : (stops[0]?.key ?? ''));

	async function focusRow(key: string) {
		for (const k of branchesAbove(d.rows, key)) folded.delete(k);
		cursor = key;
		await tick();
		const el = list?.querySelector<HTMLElement>(`[data-key="${CSS.escape(key)}"]`);
		el?.focus({ preventScroll: true });
		el?.scrollIntoView({ block: 'nearest' });
	}

	$effect(() => {
		const f = d.focus;
		if (f) untrack(() => void focusRow(f.key.replace(/^end:/, 'open:')));
	});

	$effect(() => {
		const id = d.found || d.at;
		if (!id) return;
		untrack(() => {
			for (const k of branchesAbove(d.rows, `step:${id}`)) folded.delete(k);
		});
		void tick().then(() =>
			list?.querySelector(`[data-key="${CSS.escape(`step:${id}`)}"]`)?.scrollIntoView({ block: 'nearest' })
		);
	});

	const toggle = (key: string) => void (folded.has(key) ? folded.delete(key) : folded.add(key));

	/** The line a row's + is on */
	function lineOf(r: Row): Way[] | null {
		if (r.kind === 'step') return r.next && r.next.kind !== 'open' ? waysOf(r.next) : null;
		if (r.kind === 'branch' && r.lane.kind !== 'open') return waysOf(r.lane);
		return r.kind === 'open' ? waysOf(r.lane) : null;
	}

	function onkeydown(e: KeyboardEvent, r: Row) {
		const i = stops.findIndex((x) => x.key === r.key);
		const go = (x: Row | undefined) => {
			e.preventDefault();
			if (x) void focusRow(x.key);
		};
		if (!e.ctrlKey && !e.metaKey && !e.altKey)
			switch (e.key) {
				case 'ArrowDown':
					return go(stops[i + 1]);
				case 'ArrowUp':
					return go(stops[i - 1]);
				case 'Home':
					return go(stops[0]);
				case 'End':
					return go(stops[stops.length - 1]);
				case 'ArrowLeft':
				case 'ArrowRight': {
					e.preventDefault();
					// Left leads towards the start of the line
					const back =
						(e.key === 'ArrowLeft') === (getComputedStyle(e.currentTarget as Element).direction !== 'rtl');
					if (r.kind === 'branch' && folded.has(r.key) !== back) toggle(r.key);
					else if (back) {
						const above = branchesAbove(d.rows, r.key).at(-1);
						if (above) void focusRow(above);
					}
					return;
				}
			}
		if (r.kind === 'step') stepKey(d, e, r.node.id, e.currentTarget as HTMLElement, onmenu);
		else if ((e.key === 'Insert' || e.key === '+') && lineOf(r)) {
			e.preventDefault();
			put(lineOf(r) ?? [], e.currentTarget as HTMLElement);
		}
	}

	function onpaste(e: ClipboardEvent, r: Row) {
		const frag = d.clipboard(e);
		if (!frag || d.readonly) return;
		e.preventDefault();
		if (r.kind === 'step') d.pasteAfter(r.node.id, frag);
		else d.paste(lineOf(r) ?? [], frag);
	}

	const put = (ways: readonly Way[], el: HTMLElement) => (d.placing ? d.place(ways) : d.pick(ways, el));

	function activate(r: Row, el: HTMLElement) {
		cursor = r.key;
		// What waits for a place goes on the line of the row it is put at
		const ways = d.placing ? lineOf(r) : null;
		if (ways && d.fits(ways)) d.place(ways);
		else if (r.kind === 'step') d.select(r.node.id);
		else if (r.kind === 'branch') toggle(r.key);
		else if (r.kind === 'jump') {
			d.select(null);
			void focusRow(`step:${r.lane.to}`);
		} else if (r.kind === 'open' && !d.readonly) put(waysOf(r.lane), el);
	}
</script>

{#snippet plus(ways: Way[] | null, label: string)}
	{#if ways && !d.readonly && (!d.placing || d.fits(ways))}
		<IconButton
			icon={ICONS.add}
			class={d.placing ? 'row-add is-target' : 'row-add'}
			label={d.placing ? t('callflows.place_here', { where: label }) : label}
			tabindex={-1}
			onclick={(e) => put(ways, e.currentTarget)}
		/>
	{:else}<span class="row-add-gap" aria-hidden="true"></span>{/if}
{/snippet}

<div class="scroller">
	<ol class="list" bind:this={list} aria-label={t('callflows.story.label')}>
		{#each shown as r (r.key)}
			{#if r.kind === 'unreached'}
				<li><h2 class="unreached">{t('callflows.story.unreached')}</h2></li>
			{:else}
				{@const problems = r.kind === 'step' ? (d.problems.get(r.node.id) ?? []) : []}
				{@const bad = problems.some((f) => f.severity === 'error')
					? 'error'
					: problems.length
						? 'warning'
						: ''}
				<li class={['row', `is-${r.kind}`]} style={`--depth:${r.depth}`}>
					<button
						type="button"
						class={[
							'main',
							r.kind === 'step' && d.editor.selected === r.node.id && 'is-selected',
							r.kind === 'step' && d.passed.has(r.node.id) && 'is-passed',
							r.kind === 'step' && (d.found || d.at) === r.node.id && 'is-here'
						]}
						data-key={r.key}
						tabindex={r.key === tab ? 0 : -1}
						aria-expanded={r.kind === 'branch' ? !folded.has(r.key) : undefined}
						aria-current={r.kind === 'step' && d.editor.selected === r.node.id ? 'true' : undefined}
						onclick={(e) => activate(r, e.currentTarget)}
						onkeydown={(e) => onkeydown(e, r)}
						onpaste={(e) => onpaste(e, r)}
						onfocus={() => (cursor = r.key)}
						oncontextmenu={(e) => {
							if (r.kind !== 'step') return;
							e.preventDefault();
							onmenu(r.node.id, e.currentTarget, { x: e.clientX, y: e.clientY });
						}}
					>
						{#if r.kind === 'step'}
							{@const says = saysLine(r.node, d.names, t)}
							<Icon name={d.at === r.node.id ? 'call' : stepIcon(r.node.type)} />
							<span class="text">
								{#if r.node.label}<b>{r.node.label}</b>{/if}
								<span>{d.say(r.node)}</span>
								{#if says}<span class="quiet">{says}</span>{/if}
								{#each problems as f, i (i)}<span class={['problem', f.severity]}>{f.message}</span>{/each}
							</span>
							{#if bad}
								<span class={['mark', bad]} aria-hidden="true">{bad === 'error' ? '!' : '?'}</span>
								<span class="sr-only"
									>{tn('callflows.story.problems_one', 'callflows.story.problems_other', problems.length, {
										count: formatNumber(problems.length)
									})}</span
								>
							{/if}
							{#if d.passed.has(r.node.id)}<span class="sr-only">{t('callflows.story.on_path')}</span>{/if}
							{#if d.figures}<span class="calls">{d.stepCalls(r.node.id)}</span>{/if}
						{:else if r.kind === 'branch'}
							<Icon name={folded.has(r.key) ? 'chevron_right' : 'expand_more'} />
							<span class="text">{d.laneText(r.lane)}</span>
							<!-- A screen reader hears whose way it is (#1016) -->
							<span class="sr-only">{t('callflows.story.branch_of', { step: d.nameOf(r.node.id) })}</span>
							{#if d.figures && r.lane.to}<span class="calls">{d.laneCalls(r.lane)}</span>{/if}
						{:else if r.kind === 'jump'}
							<Icon name={r.lane.kind === 'back' ? 'reply' : 'arrow_forward'} />
							<span class="text quiet">{t('callflows.story.jump', { step: d.nameOf(r.lane.to) })}</span>
						{:else if d.readonly}
							<span class="text quiet">{t('callflows.story.open')}</span>
						{:else}
							<Icon name="add" />
							<span class="text open">{d.placing ? t('callflows.put_here') : t('callflows.add_step')}</span>
							{#if d.openEnds.has(r.lane.key)}
								<span class="mark" aria-hidden="true">!</span>
								<span class="sr-only">{d.openEnds.get(r.lane.key)?.message}</span>
							{/if}
						{/if}
					</button>
					{#if r.kind === 'step'}
						{@render plus(lineOf(r), t('callflows.story.add_after_step', { step: d.nameOf(r.node.id) }))}
						<IconButton
							icon="more_vert"
							class="row-more"
							tabindex={-1}
							aria-haspopup="menu"
							label={t('callflows.step_actions', { step: d.nameOf(r.node.id) })}
							onclick={(e) => onmenu(r.node.id, e.currentTarget, null)}
						/>
					{:else if r.kind === 'branch'}
						{@render plus(
							lineOf(r),
							t('callflows.add_on_way', { way: d.laneText(r.lane), step: d.nameOf(r.node.id) })
						)}
						<span class="row-add-gap" aria-hidden="true"></span>
					{/if}
				</li>
			{/if}
		{/each}
	</ol>
</div>

<style>
	.scroller {
		flex: 1 1 auto;
		min-inline-size: 0;
		min-block-size: 0;
		padding: var(--space-3) var(--space-3) var(--space-6);
		overflow-y: auto;
	}
	.list {
		max-inline-size: 60rem;
		margin: 0 auto;
		padding: 0;
		list-style: none;
	}
	.row {
		--step: 1.25rem;
		display: flex;
		align-items: center;
		padding-inline-start: calc(var(--depth) * var(--step));
	}
	.main {
		display: flex;
		flex: 1 1 auto;
		align-items: center;
		gap: var(--space-3);
		min-inline-size: 0;
		min-block-size: 44px;
		padding: var(--space-1) var(--space-2);
		border: 0;
		border-radius: var(--radius);
		background: none;
		color: var(--np-ink);
		font: inherit;
		text-align: start;
		cursor: pointer;
	}
	.main:hover {
		background: var(--np-hover);
	}
	.main:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: -2px;
	}
	.main.is-selected {
		background: var(--np-pressed);
	}
	.main.is-passed .text > :first-child {
		font-weight: 600;
	}
	.main.is-here {
		background: color-mix(in srgb, var(--np-blue) 12%, var(--np-bg));
	}
	.main.is-here > :global(.material-icons) {
		color: var(--np-blue-ink);
	}
	.main > :global(.material-icons) {
		flex: none;
		color: var(--np-ink-2);
		font-size: 20px;
	}
	.text {
		display: grid;
		gap: 1px;
		min-inline-size: 0;
		overflow-wrap: anywhere;
	}
	.is-branch .text {
		color: var(--np-ink-2);
		font-weight: 600;
	}
	.quiet {
		color: var(--np-ink-2);
		font-size: var(--text-sm);
	}
	.open {
		color: var(--np-blue-ink);
		font-weight: 500;
	}
	.problem {
		font-size: var(--text-sm);
	}
	.problem.error {
		color: var(--danger);
	}
	.problem.warning {
		color: var(--np-amber);
	}
	.mark {
		display: grid;
		flex: none;
		place-items: center;
		inline-size: 20px;
		block-size: 20px;
		margin-inline-start: auto;
		border-radius: var(--np-radius-round);
		background: var(--np-red);
		color: var(--np-inverse);
		font-size: 13px;
		font-weight: 700;
	}
	.mark.warning {
		background: var(--np-amber);
	}
	.calls {
		margin-inline-start: auto;
		color: var(--np-ink-2);
		font-size: var(--text-sm);
		font-variant-numeric: tabular-nums;
		white-space: nowrap;
	}
	.mark + .sr-only + .calls {
		margin-inline-start: 0;
	}
	/* Pressed all the time: full touch targets */
	.row :global(:is(.row-add, .row-more)),
	.row-add-gap {
		flex: none;
		inline-size: 44px;
		block-size: 44px;
	}
	.row :global(.row-add.is-target) {
		color: var(--np-blue-ink);
	}
	.unreached {
		margin: var(--space-5) 0 var(--space-1) var(--space-2);
		font-size: var(--text-base);
		color: var(--np-ink-2);
	}
	@media (max-width: 767px) {
		.scroller {
			padding-inline: var(--space-1);
		}
		.row {
			--step: 0.625rem;
		}
		.main {
			gap: var(--space-2);
		}
		.row :global(:is(.row-add, .row-more)),
		.row-add-gap {
			inline-size: 40px;
		}
	}
</style>
