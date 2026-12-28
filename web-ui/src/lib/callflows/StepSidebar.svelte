<!--
  The steps beside the flow, to drag onto it: onto a + or a row to put the
  step on that line, onto free room of the map to leave it there. A click or
  Enter takes a step up; the + it can go to are marked then, as for Move.
-->
<script lang="ts">
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Icon from '#lib/ui/Icon.svelte';
	import SearchField from '#lib/ui/SearchField.svelte';
	import { portal } from '#lib/ui/portal.ts';
	import { stepChoices, type StepChoice } from './choices.ts';
	import type { Designer } from './designer.svelte.ts';
	import { stepIcon } from './icons.ts';

	let { d }: { d: Designer } = $props();

	const uid = $props.id();
	let query = $state('');
	const groups = $derived(stepChoices(d, query));
	/** The step under the pointer while it is dragged */
	let carried = $state.raw<{ step: StepChoice; x: number; y: number } | null>(null);
	let dragged = false;

	function ondown(e: PointerEvent, step: StepChoice) {
		dragged = false;
		if (e.button || step.reason) return;
		const from = { x: e.clientX, y: e.clientY };
		const move = (m: PointerEvent) => {
			const at = { x: m.clientX, y: m.clientY };
			if (!carried && Math.hypot(at.x - from.x, at.y - from.y) < 5) return;
			if (!carried) {
				dragged = true;
				d.dragging = true;
				d.placing = { kind: 'new', type: step.type };
			}
			carried = { step, ...at };
			d.dropPlace?.over(at);
		};
		const end = (u: PointerEvent | KeyboardEvent) => {
			if (u instanceof KeyboardEvent && u.key !== 'Escape') return;
			window.removeEventListener('pointermove', move);
			window.removeEventListener('pointerup', end);
			window.removeEventListener('pointercancel', end);
			window.removeEventListener('keydown', end, true);
			// The click that ends a drag comes right after it, if at all
			setTimeout(() => (dragged = false));
			if (!carried) return;
			carried = null;
			d.dragging = false;
			d.dropPlace?.over(null);
			if (u.type === 'pointerup' && u instanceof PointerEvent && d.dropPlace)
				d.dropPlace.drop({ x: u.clientX, y: u.clientY });
			else {
				u.preventDefault();
				d.placing = null;
			}
		};
		window.addEventListener('pointermove', move);
		window.addEventListener('pointerup', end);
		window.addEventListener('pointercancel', end);
		window.addEventListener('keydown', end, true);
	}

	function take(step: StepChoice) {
		// The click that ends a drag takes nothing up
		if (dragged) return;
		const { placing } = d;
		d.placing =
			placing?.kind === 'new' && placing.type === step.type ? null : { kind: 'new', type: step.type };
	}
</script>

<section class="steps" aria-label={t('callflows.steps_title')}>
	<SearchField
		label={t('callflows.steps_search')}
		value={query}
		oninput={(e) => (query = e.currentTarget.value)}
	/>
	<div class="groups">
		{#each groups as g, i (g.group)}
			<h2 id={`${uid}-${i}`}>{g.group}</h2>
			<ul aria-labelledby={`${uid}-${i}`}>
				{#each g.steps as s (s.type)}
					<li>
						<button
							type="button"
							class={[d.placing?.kind === 'new' && d.placing.type === s.type && 'is-taken']}
							disabled={!!s.reason}
							title={s.about || undefined}
							onpointerdown={(e) => ondown(e, s)}
							onclick={() => take(s)}
						>
							<Icon name={stepIcon(s.type)} /><span>{s.name}<small>{s.reason || s.short}</small></span>
						</button>
					</li>
				{/each}
			</ul>
		{:else}
			<p>{t('callflows.story.search_none')}</p>
		{/each}
	</div>
</section>
{#if carried}
	<div
		class="carried"
		style={`transform:translate(${carried.x}px,${carried.y}px) translate(-50%,-50%)`}
		aria-hidden="true"
		{@attach portal}
	>
		<Icon name={stepIcon(carried.step.type)} />{carried.step.name}
	</div>
{/if}

<style>
	.steps {
		display: flex;
		flex: none;
		flex-direction: column;
		gap: var(--space-2);
		box-sizing: border-box;
		inline-size: 244px;
		min-block-size: 0;
		padding-block-start: var(--space-3);
		border-inline-end: 1px solid var(--rule);
	}
	.steps > :global(.search-wrapper) {
		margin-inline: var(--space-3);
	}
	.groups {
		flex: 1;
		min-block-size: 0;
		padding-block-end: var(--space-3);
		overflow-y: auto;
	}
	h2 {
		margin: 0;
		padding: var(--space-3) var(--space-3) var(--space-1);
		color: var(--np-ink-2);
		font: 400 var(--text-sm) / 1.4 var(--np-font-text);
		letter-spacing: 0;
	}
	ul {
		margin: 0;
		padding: 0;
		list-style: none;
	}
	button {
		display: flex;
		align-items: flex-start;
		gap: 10px;
		box-sizing: border-box;
		inline-size: 100%;
		padding: 7px var(--space-3);
		border: 0;
		background: none;
		color: var(--np-ink);
		font: 400 14px/18px var(--np-font-text);
		text-align: start;
		cursor: grab;
		user-select: none;
		-webkit-user-select: none;
	}
	button:hover {
		background: var(--np-hover);
	}
	button.is-taken {
		background: var(--np-pressed);
	}
	button:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: -2px;
	}
	button:disabled {
		color: var(--np-ink-2);
		cursor: not-allowed;
	}
	button :global(.material-icons),
	.carried :global(.material-icons) {
		flex: none;
		color: var(--np-ink-2);
		font-size: 20px;
	}
	button span {
		min-inline-size: 0;
		overflow-wrap: anywhere;
	}
	small {
		display: block;
		color: var(--np-ink-2);
		font-size: 12px;
		line-height: 16px;
	}
	p {
		margin: var(--space-3);
		color: var(--np-ink-2);
	}
	.carried {
		position: fixed;
		z-index: var(--layer-menu);
		inset-block-start: 0;
		left: 0;
		display: flex;
		align-items: center;
		gap: 10px;
		padding: 10px 14px;
		border: 2px solid var(--np-blue);
		border-radius: var(--radius);
		background: var(--np-bg);
		color: var(--np-ink);
		font: 400 14px/18px var(--np-font-text);
		white-space: nowrap;
		pointer-events: none;
	}
</style>
