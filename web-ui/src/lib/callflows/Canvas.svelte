<!--
  The designer's canvas: the nodes of a flow where they were placed, the
  edges from their output ports to the nodes they lead to, the problems
  the server's check found and the path of a test run.

  Mouse: drag a node to move it, drag from an output to a node to connect
  them, click an edge and press Delete to take it away.
  Keyboard (every action has a way): Tab reaches the selected node (one
  tab stop for the canvas), the arrow keys go to the nearest node in that
  direction, Shift with an arrow moves the node, Home goes to the start,
  Enter opens the node's properties, Delete asks to delete it, Ctrl+Z and
  Ctrl+Y undo and redo. Connections are made in the properties panel,
  whose outputs are selects. The edges are drawn for the eye only; the
  story view says the same in order, for screen readers too.
-->
<script lang="ts">
	import type { Catalogue, Finding, FlowNode } from '#lib/api/callflows.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { joinParts } from '#lib/i18n/parts.ts';
	import type { FlowEditor } from './editor.svelte.ts';
	import {
		GRID,
		NODE_H,
		NODE_W,
		bounds,
		connect,
		findingsByNode,
		moveNode,
		nearest,
		portsOf,
		startOf,
		targetOf,
		type Direction
	} from './model.ts';
	import { portLabel, typeName } from './labels.ts';

	interface Props {
		editor: FlowEditor;
		catalogue: Catalogue | null;
		findings: readonly Finding[];
		/** The nodes of the last test run's path, in order */
		path?: readonly string[];
		readonly?: boolean;
		/** Enter on a node: show its properties */
		onopen?: (id: string) => void;
		/** Delete on a node: ask, then delete it */
		ondelete?: (id: string) => void;
		describedby?: string;
	}

	let {
		editor,
		catalogue,
		findings,
		path = [],
		readonly = false,
		onopen,
		ondelete,
		describedby
	}: Props = $props();

	const doc = $derived(editor.doc);
	const size = $derived(bounds(doc));
	const byNode = $derived(findingsByNode(findings));
	const onPath = $derived(new Set(path));
	const focusId = $derived(editor.selected ?? startOf(doc) ?? doc.nodes[0]?.id ?? '');

	const uid = $props.id();
	let svg = $state<SVGSVGElement | null>(null);
	let selectedEdge = $state<{ from: string; port: string } | null>(null);
	let drag = $state<{ id: string; dx: number; dy: number; x0: number; y0: number; moved: boolean } | null>(
		null
	);
	let linking = $state<{ from: string; port: string; x: number; y: number } | null>(null);

	interface Chip {
		port: string;
		label: string;
		x: number;
		y: number;
		w: number;
	}

	const CHIP_H = 20;

	/** Where the output ports of a node sit: chips in a row under it, as wide as their words */
	function chipsOf(n: FlowNode): Chip[] {
		const ports = portsOf(n, catalogue);
		const widths = ports.map((p) => Math.max(28, portLabel(n, p).length * 6.6 + 14));
		const gap = 6;
		const total = widths.reduce((a, b) => a + b, 0) + gap * Math.max(0, ports.length - 1);
		let x = n.x + NODE_W / 2 - total / 2;
		return ports.map((p, i) => {
			const c = { port: p, label: portLabel(n, p), x, y: n.y + NODE_H + 8, w: widths[i] ?? 28 };
			x += (widths[i] ?? 28) + gap;
			return c;
		});
	}

	const chips = $derived(new Map(doc.nodes.map((n) => [n.id, chipsOf(n)])));

	function edgePath(x1: number, y1: number, x2: number, y2: number): string {
		const bend = Math.max(48, Math.abs(y2 - y1) / 2);
		return `M ${x1} ${y1} C ${x1} ${y1 + bend}, ${x2} ${y2 - bend}, ${x2} ${y2}`;
	}

	const edges = $derived.by(() => {
		const out: { key: string; from: string; port: string; d: string; hot: boolean }[] = [];
		const byId = new Map(doc.nodes.map((n) => [n.id, n]));
		for (const n of doc.nodes) {
			for (const c of chips.get(n.id) ?? []) {
				const to = byId.get(targetOf(doc, n.id, c.port));
				if (!to) continue;
				const x1 = c.x + c.w / 2;
				const y1 = c.y + CHIP_H;
				const hot = onPath.has(n.id) && onPath.has(to.id) && path.indexOf(to.id) === path.indexOf(n.id) + 1;
				out.push({
					key: `${n.id}:${c.port}`,
					from: n.id,
					port: c.port,
					d: edgePath(x1, y1, to.x + NODE_W / 2, to.y),
					hot
				});
			}
		}
		return out;
	});

	function nodeName(n: FlowNode): string {
		return n.label || typeName(n.type);
	}

	function nodeDescription(n: FlowNode): string {
		const parts = [n.label ? typeName(n.type) : '', t('callflows.node_id', { id: n.id })].filter(Boolean);
		const errors = (byNode.get(n.id) ?? []).filter((f) => f.severity === 'error').length;
		const warnings = (byNode.get(n.id) ?? []).length - errors;
		const open = (chips.get(n.id) ?? []).filter((c) => !targetOf(doc, n.id, c.port)).length;
		parts.push(t('callflows.canvas_outputs', { count: String((chips.get(n.id) ?? []).length) }));
		if (open) parts.push(t('callflows.canvas_open', { count: String(open) }));
		if (errors) parts.push(t('callflows.canvas_errors', { count: String(errors) }));
		if (warnings) parts.push(t('callflows.canvas_warnings', { count: String(warnings) }));
		if (onPath.has(n.id)) parts.push(t('callflows.canvas_on_path'));
		return joinParts(parts);
	}

	function point(e: PointerEvent): { x: number; y: number } {
		const r = svg?.getBoundingClientRect() ?? { left: 0, top: 0 };
		return { x: e.clientX - r.left, y: e.clientY - r.top };
	}

	function focusNode(id: string) {
		if (!id) return;
		editor.selected = id;
		selectedEdge = null;
		requestAnimationFrame(() => {
			const el = svg?.querySelector<SVGGElement>(`[data-node="${CSS.escape(id)}"]`);
			el?.focus();
			el?.scrollIntoView?.({ block: 'nearest', inline: 'nearest' });
		});
	}

	function nodeDown(e: PointerEvent, n: FlowNode) {
		if (e.button !== 0) return;
		editor.selected = n.id;
		selectedEdge = null;
		if (readonly) return;
		const p = point(e);
		drag = { id: n.id, dx: p.x - n.x, dy: p.y - n.y, x0: p.x, y0: p.y, moved: false };
		(e.currentTarget as Element).setPointerCapture?.(e.pointerId);
	}

	function chipDown(e: PointerEvent, n: FlowNode, c: Chip) {
		if (e.button !== 0 || readonly) return;
		e.stopPropagation();
		editor.selected = n.id;
		const p = point(e);
		linking = { from: n.id, port: c.port, x: p.x, y: p.y };
		(e.currentTarget as Element).setPointerCapture?.(e.pointerId);
	}

	function move(e: PointerEvent) {
		if (drag) {
			const p = point(e);
			if (!drag.moved && Math.hypot(p.x - drag.x0, p.y - drag.y0) < 4) return;
			drag.moved = true;
			editor.apply(moveNode(editor.doc, drag.id, p.x - drag.dx, p.y - drag.dy), `move:${drag.id}`);
		} else if (linking) {
			const p = point(e);
			linking = { ...linking, x: p.x, y: p.y };
		}
	}

	function up(e: PointerEvent) {
		if (drag) {
			editor.breakMerge();
			drag = null;
		}
		if (linking) {
			const p = point(e);
			const target = doc.nodes.find(
				(n) => p.x >= n.x && p.x <= n.x + NODE_W && p.y >= n.y && p.y <= n.y + NODE_H && n.type !== 'start'
			);
			if (target && target.id !== linking.from) {
				editor.apply(connect(editor.doc, linking.from, linking.port, target.id));
			}
			linking = null;
		}
	}

	const ARROWS: Record<string, Direction> = {
		ArrowUp: 'up',
		ArrowDown: 'down',
		ArrowLeft: 'left',
		ArrowRight: 'right'
	};

	function nodeKey(e: KeyboardEvent, n: FlowNode) {
		const dir = ARROWS[e.key];
		if (dir && e.shiftKey && !readonly) {
			e.preventDefault();
			const step = GRID * 2;
			const dx = dir === 'left' ? -step : dir === 'right' ? step : 0;
			const dy = dir === 'up' ? -step : dir === 'down' ? step : 0;
			editor.apply(moveNode(editor.doc, n.id, n.x + dx, n.y + dy), `move:${n.id}`);
			return;
		}
		if (dir) {
			e.preventDefault();
			editor.breakMerge();
			const next = nearest(doc, n.id, dir);
			if (next) focusNode(next);
			return;
		}
		switch (e.key) {
			case 'Home':
				e.preventDefault();
				focusNode(startOf(doc));
				return;
			case 'Enter':
			case ' ':
				e.preventDefault();
				onopen?.(n.id);
				return;
			case 'Delete':
			case 'Backspace':
				if (readonly || n.type === 'start') return;
				e.preventDefault();
				ondelete?.(n.id);
				return;
		}
	}

	function canvasKey(e: KeyboardEvent) {
		if (readonly) return;
		const mod = e.ctrlKey || e.metaKey;
		if (mod && e.key.toLowerCase() === 'z' && !e.shiftKey) {
			e.preventDefault();
			editor.undo();
		} else if (mod && (e.key.toLowerCase() === 'y' || (e.key.toLowerCase() === 'z' && e.shiftKey))) {
			e.preventDefault();
			editor.redo();
		} else if ((e.key === 'Delete' || e.key === 'Backspace') && selectedEdge) {
			e.preventDefault();
			editor.apply(connect(editor.doc, selectedEdge.from, selectedEdge.port, ''));
			selectedEdge = null;
		} else if (e.key === 'Escape') {
			linking = null;
			selectedEdge = null;
		}
	}

	/** Keeps a node in sight and focused when another part of the page selects it */
	export function show(id: string) {
		focusNode(id);
	}
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<div
	class="canvas"
	role="group"
	aria-label={t('callflows.canvas_label')}
	aria-describedby={describedby}
	onkeydown={canvasKey}
	onpointermove={move}
	onpointerup={up}
	onpointercancel={up}
>
	<svg bind:this={svg} width={size.width} height={size.height} viewBox={`0 0 ${size.width} ${size.height}`}>
		<defs>
			<marker
				id="flow-arrow"
				viewBox="0 0 10 10"
				refX="9"
				refY="5"
				markerUnits="userSpaceOnUse"
				markerWidth="10"
				markerHeight="10"
				orient="auto"
			>
				<path d="M 0 0 L 10 5 L 0 10 z" class="arrow-head" />
			</marker>
		</defs>
		<g aria-hidden="true">
			{#each edges as e (e.key)}
				<path class={['edge', e.hot && 'is-hot']} d={e.d} marker-end="url(#flow-arrow)" />
				<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
				<path
					class={[
						'edge-hit',
						selectedEdge?.from === e.from && selectedEdge?.port === e.port && 'is-selected'
					]}
					d={e.d}
					onclick={() => {
						selectedEdge = { from: e.from, port: e.port };
						editor.selected = null;
					}}
				/>
			{/each}
			{#if linking}
				{@const fromChip = (chips.get(linking.from) ?? []).find((c) => c.port === linking?.port)}
				{#if fromChip}
					<path
						class="edge is-linking"
						d={edgePath(fromChip.x + fromChip.w / 2, fromChip.y + CHIP_H, linking.x, linking.y)}
					/>
				{/if}
			{/if}
		</g>
		{#each doc.nodes as n (n.id)}
			{@const errs = (byNode.get(n.id) ?? []).filter((f) => f.severity === 'error').length}
			{@const warns = (byNode.get(n.id) ?? []).length - errs}
			<g
				class={[
					'node',
					editor.selected === n.id && 'is-selected',
					onPath.has(n.id) && 'is-on-path',
					errs > 0 && 'has-errors',
					warns > 0 && !errs && 'has-warnings'
				]}
				data-node={n.id}
				role="button"
				tabindex={n.id === focusId ? 0 : -1}
				aria-describedby={`${uid}-${n.id}`}
				aria-pressed={editor.selected === n.id}
				onpointerdown={(e) => nodeDown(e, n)}
				onkeydown={(e) => nodeKey(e, n)}
				onfocus={() => {
					if (editor.selected !== n.id) editor.selected = n.id;
				}}
				ondblclick={() => onopen?.(n.id)}
			>
				<rect class="node-box" x={n.x} y={n.y} width={NODE_W} height={NODE_H} rx="4" />
				<text class="node-title" x={n.x + 12} y={n.y + 25}>{nodeName(n)}</text>
				<text class="node-type" aria-hidden="true" x={n.x + 12} y={n.y + 46}
					>{n.label ? typeName(n.type) : n.id}</text
				>
				{#if errs || warns}
					<g aria-hidden="true">
						<circle class="node-mark" cx={n.x + NODE_W - 16} cy={n.y + 16} r="9" />
						<text class="node-mark-text" x={n.x + NODE_W - 16} y={n.y + 20} text-anchor="middle"
							>{errs || warns}</text
						>
					</g>
				{/if}
				{#each chips.get(n.id) ?? [] as c (c.port)}
					{@const open = !targetOf(doc, n.id, c.port)}
					<g aria-hidden="true" class={['chip', open && 'is-open']} onpointerdown={(e) => chipDown(e, n, c)}>
						<rect x={c.x} y={c.y} width={c.w} height={CHIP_H} rx="3" />
						<text x={c.x + c.w / 2} y={c.y + 14} text-anchor="middle">{c.label}</text>
					</g>
				{/each}
			</g>
		{/each}
	</svg>
	<div class="sr-only">
		{#each doc.nodes as n (n.id)}<span id={`${uid}-${n.id}`} dir="auto">{nodeDescription(n)}</span>{/each}
	</div>
</div>

<style>
	.canvas {
		overflow: auto;
		max-block-size: 70vh;
		min-block-size: 320px;
		border: 1px solid var(--border);
		border-radius: var(--radius);
		background-color: var(--bg-subtle);
		background-image: radial-gradient(var(--rule) 1px, transparent 1px);
		background-size: 16px 16px;
		touch-action: none;
		/* The graph runs left to right in every language, so the start is in
		   sight in right-to-left pages too */
		direction: ltr;
	}
	/* SVG coordinates run left to right in every language */
	svg {
		display: block;
		max-width: none;
		direction: ltr;
		user-select: none;
	}
	.edge {
		fill: none;
		stroke: var(--text-muted);
		stroke-width: 1.5;
	}
	.edge.is-hot {
		stroke: var(--accent);
		stroke-width: 3;
	}
	.edge.is-linking {
		stroke: var(--accent);
		stroke-dasharray: 4 4;
	}
	.arrow-head {
		fill: var(--text-muted);
	}
	.edge-hit {
		fill: none;
		stroke: transparent;
		stroke-width: 12;
		cursor: pointer;
	}
	.edge-hit.is-selected {
		stroke: var(--accent-tint);
	}
	.node {
		cursor: grab;
		outline: none;
	}
	.node-box {
		fill: var(--bg-float);
		stroke: var(--border);
		stroke-width: 1;
	}
	.node.is-on-path .node-box {
		fill: var(--accent-tint);
	}
	.node.is-selected .node-box {
		stroke: var(--accent);
		stroke-width: 2;
	}
	.node:focus-visible .node-box {
		stroke: var(--focus);
		stroke-width: 3;
	}
	.node.has-errors .node-box {
		stroke: var(--danger);
	}
	.node-title {
		fill: var(--text);
		font-size: 14px;
		font-weight: var(--strong);
	}
	.node-type {
		fill: var(--text-muted);
		font-size: 12px;
	}
	.node-mark {
		fill: var(--warning);
	}
	.node.has-errors .node-mark {
		fill: var(--danger);
	}
	.node-mark-text {
		fill: var(--on-accent);
		font-size: 11px;
		font-weight: 600;
	}
	.chip rect {
		fill: var(--bg);
		stroke: var(--border);
	}
	.chip text {
		fill: var(--text);
		font-size: 11px;
	}
	.chip.is-open rect {
		stroke: var(--danger);
		stroke-dasharray: 3 2;
	}
	.chip {
		cursor: crosshair;
	}
</style>
