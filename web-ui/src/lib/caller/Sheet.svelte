<!--
  The caller's one sheet, for transfer, add a person, move this call,
  audio, status, the phone system, the keypad and a reply: a title, rows
  with hairlines in the body, one primary action in ink at the bottom end
  (full width on a phone).

  `mode` "bottom": it rises from the bottom over a scrim (the phone).
  `mode` "popover": a box next to `anchor` (the desktop), under or over it.

  Like the console's sheets it is a modal dialog: labelled by its title,
  focus starts on the first field or the chosen row, Tab stays inside,
  Escape and a click outside close it, focus goes back to the opener.
-->
<script lang="ts">
	import type { Snippet } from 'svelte';
	import { untrack } from 'svelte';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { focusables, trapTab } from '#lib/ui/focus.ts';
	import { openLayer } from '#lib/ui/layers.ts';
	import { portal } from '#lib/ui/portal.ts';
	import Glyph from './Glyph.svelte';

	interface Props {
		open: boolean;
		title: string;
		mode: 'bottom' | 'popover';
		anchor?: HTMLElement | null;
		/** A test id for the sheet's root, so specs find a sheet by kind */
		kind?: string;
		/** Room for a form beside a preview: a wide box in the middle, over a scrim */
		wide?: boolean;
		/** A wide box at the form's width while its preview has nothing to show yet */
		narrow?: boolean;
		/**
		 * Leaves a running call its keys and Hang up: the box stands beside
		 * `right`, or over the page and never under `bottom`. A line around it
		 * and no shadow. The page stays in use, so the dialog is not modal.
		 */
		clear?: () => { top: number; right: number; bottom: number } | null;
		/** With `clear`: where Tab goes on after the box, whose place in the order is behind its button */
		after?: () => HTMLElement | null | undefined;
		onclose: () => void;
		children: Snippet;
		foot?: Snippet;
	}

	let {
		open,
		title,
		mode,
		anchor = null,
		kind,
		wide = false,
		narrow = false,
		clear,
		after,
		onclose,
		children,
		foot
	}: Props = $props();

	const uid = `np-sheet-${Math.random().toString(36).slice(2, 8)}`;
	let element = $state<HTMLElement | null>(null);
	let layer = $state<HTMLElement | null>(null);
	/** The narrowest a list beside the call's keys gets before it goes over the page */
	const BESIDE_MIN = 256;
	let place = $state<{ left: number; top: number; maxHeight: number; width?: number; side: string } | null>(
		null
	);

	/** Where focus starts: a field, the chosen row, a row, the first control */
	function focusStart(el: HTMLElement) {
		const list = focusables(el);
		const pick =
			list.find((x) => x.matches('.np-sheet-body input')) ??
			list.find((x) => x.matches('[aria-checked="true"]')) ??
			list.find((x) => x.closest('.np-sheet-body') !== null) ??
			list[0];
		(pick ?? el).focus({ preventScroll: true });
	}

	/**
	 * Beside a call the page stays in use: a layer would make it inert, and
	 * Hang up has to work with the first click. Escape and a press outside
	 * close it; one on its own button is left to that.
	 */
	function besideCall(el: HTMLElement, close: () => void): () => void {
		const opener = anchor;
		const outside = (e: PointerEvent) => {
			const at = e.target as Node;
			if (!el.contains(at) && !opener?.contains(at)) close();
		};
		const escape = (e: KeyboardEvent) => {
			if (e.key !== 'Escape' || e.defaultPrevented) return;
			// Its own: the call's keys don't get it
			e.preventDefault();
			e.stopPropagation();
			close();
		};
		const tab = (e: KeyboardEvent) => {
			if (e.key !== 'Tab') return;
			const inside = focusables(el);
			const at = document.activeElement;
			let to: HTMLElement | null | undefined;
			if (at === opener) to = e.shiftKey ? null : inside[0];
			else if (e.shiftKey) to = at === inside[0] ? opener : at === after?.() ? inside.at(-1) : null;
			else if (at === inside.at(-1)) to = after?.();
			if (!to) return;
			e.preventDefault();
			to.focus();
		};
		document.addEventListener('pointerdown', outside);
		document.addEventListener('keydown', escape, true);
		document.addEventListener('keydown', tab);
		return () => {
			document.removeEventListener('pointerdown', outside);
			document.removeEventListener('keydown', escape, true);
			document.removeEventListener('keydown', tab);
			const at = document.activeElement;
			if (opener?.isConnected && (!at || at === document.body || el.contains(at))) {
				opener.focus({ preventScroll: true });
			}
		};
	}

	/** The popover's place: under or over its control, or off what has to stay free */
	function measure(el: HTMLElement, a: HTMLElement | null) {
		const margin = 12;
		const vw = window.innerWidth;
		const vh = window.innerHeight;
		const box = a?.getBoundingClientRect();
		const w = el.offsetWidth;
		if (!box) {
			place = { left: Math.max(margin, (vw - w) / 2), top: 72, maxHeight: vh - 72 - margin, side: 'below' };
			return;
		}
		const below = vh - box.bottom - margin - 8;
		const above = box.top - margin - 8;
		const h = el.scrollHeight;
		const free = clear?.();
		if (free) {
			const beside = free.right + 16;
			const width = Math.min(360, vw - 2 * margin, Math.max(BESIDE_MIN, vw - margin - beside));
			const fits = beside + width + margin <= vw;
			const lowest = fits ? vh - margin : free.bottom - 8;
			const top = Math.max(margin, Math.min(fits ? free.top : margin, lowest - h));
			place = {
				left: fits ? beside : Math.max(margin, (vw - Math.min(360, vw - 2 * margin)) / 2),
				top,
				width: fits ? width : undefined,
				maxHeight: lowest - top,
				side: fits ? 'beside' : 'above'
			};
			return;
		}
		const goBelow = below >= h || below >= above;
		const room = goBelow ? below : above;
		const height = Math.min(h, room);
		const left = Math.min(Math.max(box.left + box.width / 2 - w / 2, margin), vw - w - margin);
		const top = goBelow ? box.bottom + 8 : box.top - 8 - height;
		place = { left, top, maxHeight: room, side: goBelow ? 'below' : 'above' };
	}

	$effect(() => {
		const el = element;
		const back = layer;
		if (!open || !el || !back) return;
		return untrack(() => {
			const closed = clear
				? besideCall(el, onclose)
				: openLayer({
						kind: 'sheet',
						element: el,
						dismiss: onclose,
						replace: onclose,
						blocking: () => false
					});
			const down = (e: PointerEvent) => {
				if (e.target === back) onclose();
			};
			const key = (e: KeyboardEvent) => {
				if (!clear) trapTab(el, e);
			};
			back.addEventListener('pointerdown', down);
			el.addEventListener('keydown', key);
			const resize = () => mode === 'popover' && measure(el, anchor);
			window.addEventListener('resize', resize);
			// A sheet that changes its size while open, such as the fax sender
			// widening for its pages, is placed again: else it grows from
			// where its smaller self began and runs out of the window
			const grown = typeof ResizeObserver === 'function' ? new ResizeObserver(resize) : null;
			grown?.observe(el);
			return () => {
				grown?.disconnect();
				window.removeEventListener('resize', resize);
				back.removeEventListener('pointerdown', down);
				el.removeEventListener('keydown', key);
				closed();
			};
		});
	});

	$effect(() => {
		const el = element;
		const m = mode;
		const a = anchor;
		void kind;
		if (!open || !el) return;
		if (m === 'popover') untrack(() => measure(el, a));
	});

	$effect(() => {
		const el = element;
		void kind;
		if (!open || !el) return;
		untrack(() => focusStart(el));
	});
</script>

{#if open}
	<div class={['np-sheet-layer', mode, wide && 'wide', clear && 'open']} bind:this={layer} {@attach portal}>
		<div
			bind:this={element}
			class={['np-sheet', mode, wide && 'wide', wide && narrow && 'narrow', clear && 'flat']}
			role="dialog"
			aria-modal={clear ? undefined : 'true'}
			aria-labelledby="{uid}-title"
			data-sheet={kind}
			data-side={place?.side}
			style:left={mode === 'popover' && place ? `${place.left}px` : undefined}
			style:top={mode === 'popover' && place ? `${place.top}px` : undefined}
			style:width={mode === 'popover' && place?.width ? `${place.width}px` : undefined}
			style:max-height={mode === 'popover' && place ? `${place.maxHeight}px` : undefined}
			tabindex="-1"
		>
			{#if mode === 'bottom'}<span class="grabber" aria-hidden="true"></span>{/if}
			<header class="head">
				<h2 id="{uid}-title">{title}</h2>
				<button type="button" class="close" aria-label={t('caller.close')} onclick={onclose}
					><Glyph name="close" /></button
				>
			</header>
			<div class="np-sheet-body">{@render children()}</div>
			{#if foot}<footer class="foot">{@render foot()}</footer>{/if}
		</div>
	</div>
{/if}

<style>
	.np-sheet-layer {
		position: fixed;
		inset: 0;
		z-index: var(--layer-dialog, 60);
	}
	.np-sheet-layer.open {
		pointer-events: none;
	}
	.np-sheet-layer.bottom,
	.np-sheet-layer.wide {
		background: var(--np-scrim);
		animation: fade-in var(--np-motion-sheet) var(--np-ease-out);
	}
	.np-sheet {
		position: absolute;
		display: flex;
		flex-direction: column;
		min-height: 0;
		background: var(--np-raised);
		box-shadow: var(--np-shadow);
		color: var(--np-ink);
		font-family: var(--np-font-text);
		font-size: var(--np-size-2);
		font-variant-numeric: var(--np-numbers);
		line-height: var(--np-line-2);
		outline: none;
	}
	.np-sheet.bottom {
		inset-inline: 0;
		bottom: 0;
		max-height: 86%;
		padding: var(--np-space-2) var(--np-space-5) calc(var(--np-space-5) + env(safe-area-inset-bottom));
		border-radius: var(--np-radius-l) var(--np-radius-l) 0 0;
		animation: sheet-up var(--np-motion-sheet) var(--np-ease-out);
	}
	.np-sheet.popover {
		width: min(360px, calc(100vw - 24px));
		padding: var(--np-space-2) var(--np-space-4) var(--np-space-4);
		border: 1px solid var(--np-line);
		border-radius: var(--np-radius-l);
		animation: pop-in var(--np-motion-sheet) var(--np-ease-out);
	}
	.np-sheet.flat {
		box-shadow: none;
		pointer-events: auto;
	}
	.np-sheet.popover.wide {
		width: min(960px, calc(100vw - 48px));
		padding: var(--np-space-2) var(--np-space-5) var(--np-space-5);
	}
	.np-sheet.popover.wide.narrow {
		width: min(440px, calc(100vw - 48px));
	}
	.np-sheet.bottom.wide {
		max-height: calc(100% - 24px);
	}
	.grabber {
		align-self: center;
		width: 36px;
		height: 4px;
		margin-bottom: var(--np-space-1);
		border-radius: 2px;
		background: var(--np-line-strong);
	}
	.head {
		display: flex;
		flex: none;
		align-items: center;
		justify-content: space-between;
		gap: var(--np-space-2);
		min-height: 52px;
	}
	h2 {
		overflow: hidden;
		margin: 0;
		font-size: var(--np-size-3);
		font-weight: 600;
		line-height: var(--np-line-3);
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.close {
		display: inline-grid;
		place-items: center;
		width: var(--np-touch);
		height: var(--np-touch);
		margin-inline-end: calc(var(--np-space-3) * -1);
		border: 0;
		border-radius: var(--np-radius-m);
		background: none;
		color: var(--np-ink-2);
		cursor: pointer;
	}
	.close:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: 2px;
	}
	.np-sheet-body {
		display: flex;
		flex: 1;
		flex-direction: column;
		gap: var(--np-space-2);
		min-height: 0;
		/* Room for a field's focus ring, which the edge would cut */
		margin: 0 -4px;
		padding: 4px;
		overflow: auto;
		scrollbar-width: thin;
	}
	.foot {
		display: flex;
		flex: none;
		justify-content: flex-end;
		gap: var(--np-space-2);
		padding-top: var(--np-space-4);
	}
	.bottom .foot > :global(*) {
		flex: 1;
		min-height: 48px;
	}
	@media (hover: hover) {
		.close:hover {
			background: var(--np-hover);
		}
	}
	@keyframes fade-in {
		from {
			opacity: 0;
		}
	}
	@keyframes sheet-up {
		from {
			transform: translateY(100%);
		}
	}
	@keyframes pop-in {
		from {
			opacity: 0;
			transform: translateY(4px);
		}
	}
</style>
