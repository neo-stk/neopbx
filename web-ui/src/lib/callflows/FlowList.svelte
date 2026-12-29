<!--
  The flow as a list (list.ts): the same steps, lines, settings, picker and
  keys as the map, read from top to bottom. A phone shows it first. Each
  step is one numbered sentence. A line leads from a step down along its
  ways, with the steps of each way beside it; a way folds. A way that goes on
  at a step that stands elsewhere names it by its number on one line, and a
  way that leads nowhere ends in Add step.

  Keyboard: Up and Down go from row to row, Left folds a branch or goes to
  the one above, Right unfolds, Enter opens, and the keys of keys.ts.
-->
<script lang="ts">
	import { tick, untrack } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Icon from '#lib/ui/Icon.svelte';
	import IconButton from '#lib/ui/IconButton.svelte';
	import { ICONS } from '#lib/util/display.ts';
	import type { Designer } from './designer.svelte.ts';
	import { stepIcon } from './icons.ts';
	import { stepKey } from './keys.ts';
	import { firstOf } from './group.ts';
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
	/** The numbers the steps go by, folded or not */
	const numbers = $derived(
		firstOf(
			d.rows.filter((r) => r.kind === 'step').map((r, i) => ({ id: r.node.id, n: formatNumber(i + 1) })),
			(x) => x.id
		)
	);
	const numbered = (id: string) => `${numbers.get(id)?.n ?? ''} ${d.nameOf(id)}`;

	/** What a screen reader hears for a way drawn on one line: also which way of which step it is (#1016) */
	function spoken(r: Row, way: boolean): string | undefined {
		if (r.kind !== 'jump' && (r.kind !== 'open' || !way || d.readonly)) return undefined;
		const from = { way: d.laneText(r.lane), step: d.nameOf(r.lane.from) };
		if (r.kind === 'open') {
			const add = t('callflows.add_on_way', from);
			return d.placing ? t('callflows.place_here', { where: add }) : add;
		}
		const goes = t('callflows.story.jump', { step: numbered(r.lane.to) });
		return way ? `${from.way}: ${goes} ${t('callflows.story.branch_of', from)}` : goes;
	}

	/** The rows as they are drawn: a way that only goes on elsewhere or nowhere is one line with where it goes */
	const lines = $derived(
		shown.flatMap((r, i) => {
			const next = shown[i + 1];
			const before = shown[i - 1];
			if (r.kind === 'branch' && next && (next.kind === 'jump' || next.kind === 'open')) return [];
			const way = (r.kind === 'jump' || r.kind === 'open') && before?.kind === 'branch' ? before : null;
			const depth = way?.depth ?? r.depth;
			// A way stands beside the line of the step it leaves, the steps after it one further in
			const level = Math.floor((r.kind === 'branch' || way ? depth + 1 : depth) / 2);
			return [{ r, way, level }];
		})
	);
	/** The rows the keyboard reaches: a heading is none */
	const stops = $derived(lines.flatMap(({ r }) => (r.kind === 'unreached' ? [] : [r])));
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
		return r.kind === 'open' || r.kind === 'jump' ? waysOf(r.lane) : null;
	}

	// A step dragged in from the sidebar goes on the line of the row it is over
	let overRow = $state('');
	function rowAt(p: { x: number; y: number }): Row | undefined {
		const area = list?.parentElement?.getBoundingClientRect();
		if (!area || p.x < area.left || p.x > area.right || p.y < area.top || p.y > area.bottom) return;
		let best: Row | undefined;
		let least = Infinity;
		for (const { r } of lines) {
			if (!d.fits(lineOf(r) ?? [])) continue;
			const el = list?.querySelector(`[data-key="${CSS.escape(r.key)}"]`)?.getBoundingClientRect();
			const away = el ? Math.abs(p.y - (el.top + el.bottom) / 2) : Infinity;
			if (away < least) [best, least] = [r, away];
		}
		return best;
	}
	$effect(() => {
		d.dropPlace = {
			over: (p) => (overRow = (p && rowAt(p)?.key) || ''),
			drop(p) {
				const at = rowAt(p);
				overRow = '';
				if (at) d.place(lineOf(at) ?? []);
				else d.placing = null;
			}
		};
		return () => (d.dropPlace = null);
	});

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
						const above = branchesAbove(d.rows, r.key).findLast((k) => stops.some((x) => x.key === k));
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
	{/if}
{/snippet}

<div class="scroller">
	<ol class="list" bind:this={list} aria-label={t('callflows.story.label')}>
		{#each lines as { r, way, level } (r.key)}
			{#if r.kind === 'unreached'}
				<li><h2 class="unreached">{t('callflows.story.unreached')}</h2></li>
			{:else}
				{@const problems = r.kind === 'step' ? (d.problems.get(r.node.id) ?? []) : []}
				<li
					class={[
						'row',
						way ? 'is-branch' : `is-${r.kind}`,
						r.kind === 'step' && d.editor.selected === r.node.id && 'is-selected',
						r.kind === 'step' && (d.found || d.at) === r.node.id && 'is-here',
						overRow === r.key && 'is-over'
					]}
				>
					{#each { length: level }, i (i)}<span class="guide" aria-hidden="true"></span>{/each}
					{#if r.kind === 'step'}<span class="number">{numbers.get(r.node.id)?.n}</span>{/if}
					<div class="line">
						{#if way}<span class="way">{d.laneText(way.lane)}</span>{/if}
						<button
							type="button"
							class={['main', r.kind === 'step' && d.passed.has(r.node.id) && 'is-passed']}
							data-key={r.key}
							tabindex={r.key === tab ? 0 : -1}
							aria-label={spoken(r, !!way)}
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
									<span class={{ quiet: r.node.label }}>{d.say(r.node)}</span>
									{#if says}<span class="quiet">{says}</span>{/if}
									{#each problems as f, i (i)}<span class={['problem', f.severity]}>{f.message}</span>{/each}
								</span>
								{#if d.passed.has(r.node.id)}<span class="sr-only">{t('callflows.story.on_path')}</span>{/if}
								{#if d.figures}<span class="calls">{d.stepCalls(r.node.id)}</span>{/if}
							{:else if r.kind === 'branch'}
								<span class="text">{d.laneText(r.lane)}</span>
								<!-- A screen reader hears whose way it is (#1016) -->
								<span class="sr-only">{t('callflows.story.branch_of', { step: d.nameOf(r.node.id) })}</span>
								<Icon name={folded.has(r.key) ? 'chevron_right' : 'expand_more'} />
								{#if d.figures && r.lane.to}<span class="calls">{d.laneCalls(r.lane)}</span>{/if}
							{:else if r.kind === 'jump'}
								<Icon name={r.lane.kind === 'back' ? 'reply' : 'arrow_forward'} />
								<span class="text">{numbered(r.lane.to)}</span>
								{#if d.figures}<span class="calls">{d.laneCalls(r.lane)}</span>{/if}
							{:else if d.readonly}
								<span class="text quiet">{t('callflows.story.open')}</span>
							{:else}
								<Icon name="add" />
								<span class={['text', 'open', d.openEnds.has(r.lane.key) && 'is-missing']}
									>{d.placing ? t('callflows.put_here') : t('callflows.add_step')}</span
								>
								{#if d.openEnds.has(r.lane.key)}
									<span class="sr-only">{d.openEnds.get(r.lane.key)?.message}</span>
								{/if}
							{/if}
						</button>
					</div>
					<span class="tools">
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
						{:else if r.kind === 'branch' || (r.kind === 'jump' && way)}
							{@render plus(
								lineOf(r),
								t('callflows.add_on_way', { way: d.laneText(r.lane), step: d.nameOf(r.lane.from) })
							)}
							<span class="no-menu"></span>
						{/if}
					</span>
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
		padding: var(--space-4) var(--space-5) var(--space-6);
		overflow-y: auto;
	}
	.list {
		--step: 32px;
		--number: 28px;
		max-inline-size: 52rem;
		margin: 0 auto;
		padding: 0;
		list-style: none;
	}
	.row {
		position: relative;
		display: flex;
		align-items: stretch;
		border-radius: var(--radius);
	}
	/* The line from a step down along its ways, under the step's number */
	.guide {
		position: relative;
		flex: none;
		inline-size: var(--step);
	}
	.guide::before {
		position: absolute;
		inset-block: 0;
		inset-inline-start: calc(var(--number) - 5px);
		border-inline-start: 1px solid var(--np-line-strong);
		content: '';
	}
	.number {
		flex: none;
		box-sizing: border-box;
		inline-size: var(--number);
		padding-block-start: 11px;
		color: var(--np-ink-2);
		font-size: var(--text-sm);
		font-variant-numeric: tabular-nums;
		line-height: 20px;
		text-align: end;
	}
	/* A way and where it goes, or a step */
	.line {
		display: flex;
		flex: 0 1 auto;
		min-inline-size: 0;
	}
	.is-step .line {
		flex: 1 1 auto;
	}
	.main {
		display: flex;
		flex: 0 1 auto;
		align-items: flex-start;
		gap: 10px;
		min-inline-size: 0;
		min-block-size: 42px;
		padding: 10px var(--space-2);
		border: 0;
		border-radius: var(--radius);
		background: none;
		color: var(--np-ink);
		font: 400 var(--text-base) / 22px var(--np-font-text);
		text-align: start;
		cursor: pointer;
	}
	.is-step .main {
		flex: 1 1 auto;
	}
	.is-branch :is(.main, .way) {
		min-block-size: 34px;
		padding: 6px var(--space-2);
		line-height: 22px;
	}
	.way {
		flex: none;
		box-sizing: border-box;
		max-inline-size: 60%;
		overflow-wrap: anywhere;
	}
	.is-branch .way,
	.is-branch .main[aria-expanded] {
		color: var(--np-ink-2);
		font-weight: 600;
	}
	.main:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: -2px;
	}
	.row.is-selected .main {
		background: var(--np-pressed);
	}
	.main.is-passed .text > :first-child {
		font-weight: 600;
	}
	.row.is-here .main {
		background: color-mix(in srgb, var(--np-blue) 12%, var(--np-bg));
	}
	.row.is-here .main > :global(.material-icons) {
		color: var(--np-blue-ink);
	}
	/* Where a dragged step goes: after this row */
	.row.is-over::after {
		position: absolute;
		inset-block-end: -1px;
		inset-inline: 0;
		border-block-end: 2px solid var(--np-blue);
		content: '';
	}
	.main > :global(.material-icons) {
		flex: none;
		color: var(--np-ink-2);
		font-size: 20px;
		line-height: 22px;
	}
	.text {
		display: grid;
		gap: 1px;
		min-inline-size: 0;
		overflow-wrap: anywhere;
	}
	.text b {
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
	.open.is-missing,
	.problem.error {
		color: var(--danger);
	}
	.problem {
		font-size: var(--text-sm);
	}
	.problem.warning {
		color: var(--np-amber);
	}
	.calls {
		margin-inline-start: auto;
		padding-inline-start: var(--space-3);
		color: var(--np-ink-2);
		font-size: var(--text-sm);
		font-variant-numeric: tabular-nums;
		white-space: nowrap;
	}
	.tools {
		display: flex;
		flex: none;
		align-items: center;
		margin-inline-start: auto;
	}
	/* The + of a way stands under those of the steps, which have a menu beside it */
	.no-menu {
		inline-size: 30px;
	}
	.row :global(.row-add.is-target) {
		color: var(--np-blue-ink);
	}
	.unreached {
		margin: var(--space-5) 0 var(--space-1);
		font-size: var(--text-base);
		color: var(--np-ink-2);
	}
	@media (hover: hover) {
		.row:not(.is-here, .is-selected) .main:hover {
			background: var(--np-hover);
		}
		/* Only where they are used, so the flow reads as text */
		.row:not(:hover, :focus-within, .is-selected) .tools :global(.icon-btn:not(.is-target)) {
			opacity: 0;
		}
	}
	@media (max-width: 767px) {
		.scroller {
			padding-inline: var(--space-1);
		}
		.list {
			--step: 20px;
			--number: 22px;
		}
		.main {
			gap: var(--space-2);
		}
		/* Where a way goes stands under its words when both do not fit */
		.line {
			flex: 1 1 auto;
			flex-wrap: wrap;
		}
		.way {
			flex: 0 1 auto;
			max-inline-size: 100%;
		}
		.way + .main {
			flex: 1 1 9rem;
		}
	}
	@media (max-width: 767px), (pointer: coarse) {
		.main {
			min-block-size: 44px;
		}
		.is-branch :is(.main, .way) {
			min-block-size: 44px;
			padding-block: 11px;
		}
		.tools :global(.icon-btn) {
			inline-size: 40px;
			block-size: 44px;
		}
		.no-menu {
			inline-size: 40px;
		}
	}
</style>
