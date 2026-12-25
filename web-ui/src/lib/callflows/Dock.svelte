<!--
  A panel docked at one side of the map, as wide as the person drags its
  edge (or sets it with the arrow keys); kept for the next visit. On a phone
  it covers the flow, or its lower part with `half`.
-->
<script lang="ts">
	import type { Snippet } from 'svelte';
	import { untrack } from 'svelte';
	import { readStored, writeStored } from './stored.ts';

	interface Props {
		side: 'start' | 'end';
		/** The width is kept under this name */
		name: string;
		/** What the edge is called */
		label: string;
		half?: boolean;
		children: Snippet;
	}

	let { side, name, label, half = false, children }: Props = $props();

	const MIN = 300;
	const MAX = 680;
	const clamp = (w: number) => Math.round(Math.min(MAX, Math.max(MIN, w)));
	let width = $state(clamp(Number(readStored(untrack(() => name))) || 360));
	let el = $state<HTMLElement | null>(null);

	/** Which way the edge grows the panel on the screen */
	const sign = () => ((side === 'start') === (getComputedStyle(el as Element).direction !== 'rtl') ? 1 : -1);

	function set(w: number) {
		width = clamp(w);
		writeStored(name, String(width));
	}

	function onpointerdown(e: PointerEvent) {
		if (e.button) return;
		e.preventDefault();
		const edge = e.currentTarget as HTMLElement;
		edge.setPointerCapture(e.pointerId);
		const from = e.clientX;
		const was = width;
		const by = sign();
		const move = (m: PointerEvent) => set(was + (m.clientX - from) * by);
		const up = () => {
			edge.removeEventListener('pointermove', move);
			edge.removeEventListener('pointerup', up);
			edge.removeEventListener('pointercancel', up);
		};
		edge.addEventListener('pointermove', move);
		edge.addEventListener('pointerup', up);
		edge.addEventListener('pointercancel', up);
	}

	function onkeydown(e: KeyboardEvent) {
		if (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight') return;
		e.preventDefault();
		set(width + (e.key === 'ArrowRight' ? 20 : -20) * sign());
	}
</script>

<div bind:this={el} class={['dock', `at-${side}`, half && 'is-half']} style={`--w:${width}px`}>
	{@render children()}
	<!-- A window splitter: it takes the keyboard and says its value -->
	<!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
	<div
		class="edge"
		role="separator"
		aria-orientation="vertical"
		aria-label={label}
		aria-valuemin={MIN}
		aria-valuemax={MAX}
		aria-valuenow={width}
		tabindex="0"
		{onpointerdown}
		{onkeydown}
	></div>
</div>

<style>
	.dock {
		position: relative;
		display: flex;
		flex: none;
		inline-size: min(var(--w), 50vw);
		min-block-size: 0;
		background: var(--np-bg);
	}
	.at-end {
		border-inline-start: 1px solid var(--rule);
	}
	.at-start {
		border-inline-end: 1px solid var(--rule);
	}
	.edge {
		position: absolute;
		z-index: 2;
		inset-block: 0;
		inline-size: 9px;
		cursor: col-resize;
		touch-action: none;
	}
	.at-end .edge {
		inset-inline-start: -5px;
	}
	.at-start .edge {
		inset-inline-end: -5px;
	}
	.edge:is(:hover, :focus-visible) {
		background: linear-gradient(var(--np-blue), var(--np-blue)) center / 2px 100% no-repeat;
		outline: none;
	}
	@media (max-width: 767px) {
		.dock {
			position: absolute;
			z-index: 4;
			inset: 0;
			inline-size: auto;
			border: 0;
		}
		.dock.is-half {
			inset-block-start: 40%;
			border-block-start: 1px solid var(--rule);
		}
		.edge {
			display: none;
		}
	}
</style>
