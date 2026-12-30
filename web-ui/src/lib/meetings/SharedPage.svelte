<!--
  What the meeting looks at together: a page of a document or a whiteboard,
  as large as there is room, with what people drew on it. Under it the
  page's number, and for whoever may draw a pen with its colours and widths,
  Erase and Undo. Lines are drawn with a mouse, a pen or a finger.
-->
<script lang="ts">
	import type { Shape } from '#lib/api/meetings.ts';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import IconButton from '#lib/ui/IconButton.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import {
		BOARD_HEIGHT,
		COLORS,
		MOST_POINTS,
		PAGE_WIDTH,
		WIDTHS,
		colorOf,
		isNews,
		pathOf,
		pointAt,
		strokeAt,
		wayTo,
		widthOf
	} from './drawing.ts';
	import { savePage } from './savepage.ts';
	import type { SharedView } from './shown.svelte.ts';

	/** recorded: the meeting is being recorded, which this page is not part of */
	let { view, recorded = false }: { view: SharedView; recorded?: boolean } = $props();

	const shown = $derived(view.now);
	/** The document's page as it is, once its picture is there */
	let size = $state<{ width: number; height: number } | null>(null);
	const height = $derived(
		shown?.kind === 'document' && size ? Math.round((size.height / size.width) * PAGE_WIDTH) : BOARD_HEIGHT
	);

	let pen = $state(false);
	let erasing = $state(false);
	let color = $state(0);
	let width = $state(0);
	/** The line being drawn */
	let line = $state.raw<number[]>([]);
	/** Where the eraser was last */
	let rubbed: [number, number] = [0, 0];

	// A whiteboard is there to be drawn on. Only another page takes the pen away, not each line on it
	const id = $derived(shown ? `${shown.kind}/${shown.id}` : '');
	const at = $derived(`${id}/${shown?.page}`);
	$effect(() => {
		pen = id.startsWith('board/');
		erasing = false;
	});
	$effect(() => {
		void at;
		line = [];
	});
	const drawing = $derived(!!shown?.may_draw && pen);
	const label = $derived(
		shown?.kind === 'board'
			? t('meet.board')
			: `${shown?.name}, ${pageOf(shown?.page ?? 1, shown?.pages ?? 1)}`
	);

	function pageOf(page: number, pages: number) {
		return t('pagination.page_of', { page: formatNumber(page), pages: formatNumber(pages) });
	}

	async function go(fn: () => Promise<void>) {
		try {
			await fn();
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('meet.action_failed'));
		}
	}

	type Drawn = PointerEvent & { currentTarget: SVGSVGElement };

	function points(e: Drawn): [number, number][] {
		const box = e.currentTarget.getBoundingClientRect();
		// What the mouse did since the last picture, not only where it is now
		const all = e.getCoalescedEvents?.() ?? [];
		return (all.length ? all : [e]).map((x) => pointAt(box, x.clientX, x.clientY));
	}

	function down(e: Drawn) {
		if (!drawing || e.button !== 0 || !e.isPrimary) return;
		e.preventDefault();
		e.currentTarget.setPointerCapture(e.pointerId);
		const [at] = points(e);
		if (!at) return;
		if (erasing) rub((rubbed = at));
		else line = at;
	}

	function move(e: Drawn) {
		if (!drawing || !e.isPrimary || !e.currentTarget.hasPointerCapture(e.pointerId)) return;
		if (erasing) {
			for (const at of points(e)) {
				wayTo(rubbed, at).forEach(rub);
				rubbed = at;
			}
			return;
		}
		const next = [...line];
		for (const [x, y] of points(e)) if (isNews(next, x, y)) next.push(x, y);
		line = next;
		if (next.length / 2 >= MOST_POINTS - 50) {
			// As long as the server takes; the next one begins where this ends
			finish();
			line = next.slice(-2);
		}
	}

	function finish() {
		if (!line.length) return;
		const shape: Shape = { color, width, points: line.slice(0, 2 * MOST_POINTS) };
		line = [];
		void go(() => view.draw(shape));
	}

	function rub([x, y]: [number, number]) {
		const mine = (shown?.strokes ?? []).filter((s) => s.mine || shown?.may_turn);
		const hit = strokeAt(mine, x, y);
		if (hit) void go(() => view.erase(hit));
	}

	async function clear() {
		const ok = await confirm({
			title: t('meet.clear_title'),
			message: t('meet.clear_confirm'),
			confirmLabel: t('meet.clear'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (ok) await go(view.clear);
	}

	async function end() {
		if (shown?.strokes.length) {
			const ok = await confirm({
				title: t('meet.show_stop_title'),
				message: t('meet.show_stop_confirm'),
				confirmLabel: t('meet.show_stop'),
				confirmIcon: 'close',
				danger: true
			});
			if (!ok) return;
		}
		await go(view.end);
	}

	const save = () =>
		go(async () => {
			if (shown) await savePage(shown, view.picture, height, t('meet.board'));
		});
</script>

{#if shown}
	<div class="shared" style:--ratio={PAGE_WIDTH / height}>
		<div class="room">
			<div class="page" class:waiting={shown.kind === 'document' && !view.picture}>
				{#if view.picture}
					<img
						src={view.picture}
						alt=""
						onload={(e) => {
							const i = e.currentTarget as HTMLImageElement;
							size = { width: i.naturalWidth, height: i.naturalHeight };
						}}
					/>
				{/if}
				{#if view.pictureFailed}
					<div class="failed" role="alert">
						<p>{t('meet.page_failed')}</p>
						<Button size="sm" onclick={() => void view.retry()}>{t('errors.try_again')}</Button>
					</div>
				{:else if shown.kind === 'board' || view.picture}
					<svg
						class="lines"
						class:drawing
						class:erasing={drawing && erasing}
						viewBox="0 0 {PAGE_WIDTH} {height}"
						role="img"
						aria-label={label}
						onpointerdown={down}
						onpointermove={move}
						onpointerup={finish}
						onpointercancel={finish}
					>
						{#each shown.strokes as s (s.id)}
							<path d={pathOf(s.points)} stroke={colorOf(s)} stroke-width={widthOf(s)} />
						{/each}
						{#if line.length}
							<path d={pathOf(line)} stroke={COLORS[color]?.value} stroke-width={WIDTHS[width]?.value} />
						{/if}
					</svg>
				{/if}
			</div>
		</div>
		<div role="status">
			{#if shown.may_turn && shown.kind === 'document'}
				<p class="said">{t('meet.show_name', { name: shown.name })}</p>
			{/if}
			{#if recorded && shown.may_turn}<p class="said">{t('meet.show_not_recorded')}</p>{/if}
		</div>
		<div class="tools">
			{#if shown.pages > 1}
				<div class="group">
					{#if shown.may_turn}
						<IconButton
							class="page-back"
							icon="chevron_left"
							label={t('pagination.previous')}
							disabled={shown.page <= 1}
							onclick={() => void go(() => view.turn(shown.page - 1))}
						/>
					{/if}
					<span class="page-of" role="status">{pageOf(shown.page, shown.pages)}</span>
					{#if shown.may_turn}
						<IconButton
							class="page-on"
							icon="chevron_right"
							label={t('pagination.next')}
							disabled={shown.page >= shown.pages}
							onclick={() => void go(() => view.turn(shown.page + 1))}
						/>
					{/if}
				</div>
			{/if}
			{#if shown.may_draw}
				<Button
					class="draw-on"
					size="sm"
					icon="edit"
					aria-pressed={pen}
					onclick={() => {
						pen = !pen;
						erasing = false;
					}}>{t('meet.draw')}</Button
				>
				{#if pen}
					<div class="group" role="radiogroup" aria-label={t('live_chat.field_color')}>
						{#each COLORS as c, i (c.key)}
							<label class="dot" title={t(c.key)}
								><input
									type="radio"
									class="sr-only"
									name="pen-color"
									aria-label={t(c.key)}
									checked={color === i && !erasing}
									onchange={() => {
										color = i;
										erasing = false;
									}}
								/><span class="ink" style:--ink={c.value}></span></label
							>
						{/each}
					</div>
					<div class="group" role="radiogroup" aria-label={t('meet.draw_width')}>
						{#each WIDTHS as w, i (w.key)}
							<label class="dot" title={t(w.key)}
								><input
									type="radio"
									class="sr-only"
									name="pen-width"
									aria-label={t(w.key)}
									checked={width === i && !erasing}
									onchange={() => {
										width = i;
										erasing = false;
									}}
								/><span class="ink line" style:--thick="{2 + 3 * i}px"></span></label
							>
						{/each}
					</div>
					<div class="group">
						<Button class="draw-erase" size="sm" aria-pressed={erasing} onclick={() => (erasing = !erasing)}
							>{t('meet.erase')}</Button
						>
						<Button
							class="draw-undo"
							size="sm"
							icon="undo"
							disabled={!shown.strokes.some((s) => s.mine)}
							onclick={() => void go(view.undo)}>{t('callflows.undo')}</Button
						>
						{#if shown.may_turn}
							<Button
								class="draw-clear"
								size="sm"
								disabled={!shown.strokes.length}
								onclick={() => void clear()}>{t('meet.clear')}</Button
							>
						{/if}
					</div>
				{/if}
			{/if}
			<div class="group last">
				<IconButton
					class="page-save"
					icon={ICONS.download}
					label={t('meet.show_save')}
					onclick={() => void save()}
				/>
				{#if shown.may_turn}
					<Button class="show-stop" size="sm" icon="close" onclick={() => void end()}
						>{t('meet.show_stop')}</Button
					>
				{/if}
			</div>
		</div>
	</div>
{/if}

<style>
	.shared {
		flex: 1;
		min-height: 14rem;
		display: grid;
		grid-template-rows: minmax(0, 1fr) auto auto;
	}
	/* The page is as large as fits both ways */
	.room {
		container-type: size;
		display: grid;
		place-items: center;
		min-height: 0;
	}
	.page {
		position: relative;
		width: min(100cqw, 100cqh * var(--ratio));
		aspect-ratio: var(--ratio);
		/* Paper, also in the dark theme: the lines' colours are made for it */
		background: #fff;
		outline: 1px solid var(--rule);
		outline-offset: -1px;
	}
	.page.waiting {
		background: var(--bg-subtle);
	}
	.page img,
	.lines {
		position: absolute;
		inset: 0;
		width: 100%;
		height: 100%;
	}
	.lines path {
		fill: none;
		stroke-linecap: round;
		stroke-linejoin: round;
	}
	.lines.drawing {
		cursor: crosshair;
		touch-action: none;
	}
	.lines.erasing {
		cursor: cell;
	}
	.failed {
		position: absolute;
		inset: 0;
		display: grid;
		place-content: center;
		justify-items: center;
		gap: var(--space-2);
	}
	.failed p {
		margin: 0;
	}
	.tools,
	.said {
		margin: 0;
		padding-block-start: var(--space-2);
	}
	.said {
		color: var(--text-muted);
	}
	.tools,
	.group {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-1) var(--space-3);
	}
	.group {
		column-gap: 0;
	}
	/* The pen and the eraser say that they are on */
	.tools :global(button[aria-pressed='true']) {
		background: var(--accent-tint);
	}
	.last {
		margin-inline-start: auto;
	}
	.page-of {
		color: var(--text-muted);
	}
	.dot {
		display: grid;
		place-items: center;
		width: var(--icon-btn-size);
		height: var(--icon-btn-size);
		border-radius: 50%;
		cursor: pointer;
	}
	.ink {
		width: 18px;
		height: 18px;
		border-radius: 50%;
		background: var(--ink);
		/* The black one on the dark theme's ground */
		border: 1px solid var(--border);
	}
	.ink.line {
		height: var(--thick);
		border-radius: var(--thick);
		background: var(--text);
		border: 0;
	}
	.dot input:checked + .ink {
		outline: 2px solid var(--text);
		outline-offset: 3px;
	}
	.dot:has(input:focus-visible) {
		outline: 2px solid var(--accent);
	}
</style>
