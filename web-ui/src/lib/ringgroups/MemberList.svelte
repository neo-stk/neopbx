<!--
  The members of a group, in order: each row can be dragged by its handle
  (mouse, pen or touch), moved with Alt and the arrow keys while it has
  focus, or moved and removed through its row menu. Below the list a
  picker adds an extension. `ordered` off (the senders of a paging group)
  leaves out everything about the order. Every move is announced.
-->
<script lang="ts">
	import type { Destination, DestinationOption } from '#lib/api/trunks.ts';
	import DestinationPicker from '#lib/callrules/DestinationPicker.svelte';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import {
		addItem,
		dropIndex,
		label as nameOf,
		moveItem,
		removeItem,
		type MemberItem
	} from '#lib/ringgroups/groups.ts';
	import { announce } from '#lib/ui/announce.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import MenuDivider from '#lib/ui/MenuDivider.svelte';
	import { ICONS } from '#lib/util/display.ts';

	interface Props {
		items: MemberItem[];
		/** The list's name for screen readers */
		label: string;
		emptyText: string;
		pickLabel: string;
		ordered?: boolean;
		disabled?: boolean;
		class?: string;
	}

	let {
		items = $bindable(),
		label,
		emptyText,
		pickLabel,
		ordered = true,
		disabled = false,
		class: cls = ''
	}: Props = $props();

	/** The extension the field shows, and its number and name */
	let pick = $state<Destination | null>(null);
	let found = $state.raw<DestinationOption | null>(null);
	/** The row picked up with Space or Enter: the arrow keys move it until it is put down */
	let grabbed = $state('');
	const hintId = $props.id();

	let list = $state<HTMLOListElement | null>(null);
	/** The row being dragged and where it started */
	let dragging = $state<{ id: string; pointer: number } | null>(null);

	function move(from: number, to: number, focus = true) {
		const next = moveItem(items, from, to);
		const moved = next.findIndex((m) => m.id === items[from]?.id);
		if (moved === from || moved < 0) return;
		items = next;
		const item = next[moved];
		if (!item) return;
		announce(
			t('ring_groups.member_moved', {
				name: nameOf(item),
				position: formatNumber(moved + 1),
				count: formatNumber(next.length)
			})
		);
		if (focus) queueMicrotask(() => rowEl(item.id)?.focus());
	}

	/** The focusable part of a row: the button that moves it, or its menu */
	function rowEl(id: string): HTMLElement | null {
		return list?.querySelector<HTMLElement>(`[data-member="${CSS.escape(id)}"] button`) ?? null;
	}

	function remove(index: number) {
		const item = items[index];
		if (!item) return;
		items = removeItem(items, item.id);
		announce(t('ring_groups.member_removed', { name: nameOf(item) }));
		queueMicrotask(() => {
			const next = items[Math.min(index, items.length - 1)];
			(next ? rowEl(next.id) : list?.parentElement?.querySelector<HTMLElement>('.add input'))?.focus();
		});
	}

	function add() {
		const x = found;
		if (!x) return;
		items = addItem(items, { id: x.id, number: x.number, name: x.name });
		pick = found = null;
		announce(t('ring_groups.member_added', { name: nameOf(x), count: formatNumber(items.length) }));
	}

	function onkeydown(e: KeyboardEvent, index: number, id: string) {
		if (!ordered || disabled) return;
		if (e.key === 'Escape' && grabbed === id) {
			grabbed = '';
			e.preventDefault();
			e.stopPropagation();
			return;
		}
		if (!e.altKey && grabbed !== id) return;
		if (e.key === 'ArrowUp') move(index, index - 1);
		else if (e.key === 'ArrowDown') move(index, index + 1);
		else if (e.key === 'Home') move(index, 0);
		else if (e.key === 'End') move(index, items.length - 1);
		else return;
		e.preventDefault();
	}

	function startDrag(e: PointerEvent, item: MemberItem) {
		if (disabled || !ordered || e.button !== 0) return;
		e.preventDefault();
		(e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
		dragging = { id: item.id, pointer: e.pointerId };
	}

	function dragMove(e: PointerEvent) {
		if (!dragging || e.pointerId !== dragging.pointer || !list) return;
		const rows = [...list.querySelectorAll<HTMLElement>('[data-member]')];
		const mids = rows.map((r) => {
			const box = r.getBoundingClientRect();
			return box.top + box.height / 2;
		});
		const id = dragging.id;
		const from = items.findIndex((m) => m.id === id);
		const to = dropIndex(mids, from, e.clientY);
		if (to !== from) move(from, to, false);
	}

	function endDrag(e: PointerEvent) {
		if (!dragging || e.pointerId !== dragging.pointer) return;
		const id = dragging.id;
		dragging = null;
		rowEl(id)?.focus();
	}
</script>

<div class={['member-list', cls]}>
	{#if items.length}
		<ol class="rows" bind:this={list} aria-label={label}>
			{#each items as item, i (item.id)}
				<li
					class={['row', (dragging?.id === item.id || grabbed === item.id) && 'dragging']}
					data-member={item.id}
				>
					{#if ordered}
						<span
							class="handle"
							role="presentation"
							title={t('ring_groups.member_drag')}
							onpointerdown={(e) => startDrag(e, item)}
							onpointermove={dragMove}
							onpointerup={endDrag}
							onpointercancel={endDrag}><Icon name="menu" /></span
						>
						<span class="position" aria-hidden="true">{formatNumber(i + 1)}</span>
					{/if}
					{#if ordered && !disabled}
						<button
							type="button"
							class="grab"
							aria-label={t('ring_groups.member_row', {
								name: nameOf(item),
								position: formatNumber(i + 1),
								count: formatNumber(items.length)
							})}
							aria-pressed={grabbed === item.id}
							aria-describedby={hintId}
							aria-keyshortcuts="Alt+ArrowUp Alt+ArrowDown"
							onclick={() => (grabbed = grabbed === item.id ? '' : item.id)}
							onblur={() => {
								if (grabbed === item.id && !dragging) grabbed = '';
							}}
							onkeydown={(e) => onkeydown(e, i, item.id)}
							><span class="number">{item.number}</span> <span class="name">{item.name}</span></button
						>
					{:else}
						<span class="number">{item.number}</span>
						<span class="name">{item.name}</span>
					{/if}
					{#if !disabled}
						<span class="actions">
							<MenuButton kebab label={t('ring_groups.actions_for', { name: nameOf(item) })}>
								{#if ordered}
									<MenuItem class="act-up" disabled={i === 0} onselect={() => move(i, i - 1)}
										>{t('ring_groups.move_up')}</MenuItem
									>
									<MenuItem class="act-down" disabled={i === items.length - 1} onselect={() => move(i, i + 1)}
										>{t('ring_groups.move_down')}</MenuItem
									>
									<MenuDivider />
								{/if}
								<MenuItem class="act-remove" icon="remove" danger onselect={() => remove(i)}
									>{t('ring_groups.member_remove')}</MenuItem
								>
							</MenuButton>
						</span>
					{/if}
				</li>
			{/each}
		</ol>
		{#if ordered && !disabled}
			<p class="hint" id={hintId}>{t('ring_groups.members_order_hint')}</p>
		{/if}
	{:else}
		<p class="empty">{emptyText}</p>
	{/if}
	{#if !disabled}
		<div class="add">
			<DestinationPicker
				class="pick"
				aria-label={pickLabel}
				placeholder={pickLabel}
				kinds={['extension']}
				skip={(o) => items.some((m) => m.id === o.id)}
				bind:value={pick}
				onchange={(_, o) => (found = o)}
			/>
			<Button class="add-member" icon={ICONS.add} disabled={!found} onclick={add}
				>{t('ring_groups.member_add')}</Button
			>
		</div>
	{/if}
</div>

<style>
	.rows {
		list-style: none;
		margin: 0;
		padding: 0;
		border: 1px solid var(--border);
		border-radius: var(--radius);
	}
	.row {
		display: flex;
		align-items: center;
		gap: var(--space-3);
		min-height: 44px;
		padding-block: var(--space-1);
		padding-inline: var(--space-2);
		border-block-end: 1px solid var(--border);
		background: var(--bg);
	}
	.row:last-child {
		border-block-end: 0;
	}
	.row.dragging {
		background: var(--hover);
	}
	.handle {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		min-width: 44px;
		min-height: 44px;
		margin-inline-start: calc(-1 * var(--space-2));
		color: var(--text-muted);
		cursor: grab;
		touch-action: none;
	}
	.dragging .handle {
		cursor: grabbing;
	}
	.position {
		min-width: 1.5em;
		color: var(--text-muted);
		font-variant-numeric: tabular-nums;
	}
	.number {
		font-variant-numeric: tabular-nums;
	}
	.grab {
		display: flex;
		flex: 1;
		gap: var(--space-3);
		align-items: center;
		min-width: 0;
		min-height: 44px;
		padding: 0;
		border: 0;
		background: none;
		color: inherit;
		font: inherit;
		text-align: start;
		cursor: grab;
	}
	.grab:focus-visible {
		outline: var(--focus-ring);
		outline-offset: 2px;
	}
	.name {
		flex: 1;
		min-width: 0;
		overflow-wrap: anywhere;
	}
	.actions {
		margin-inline-start: auto;
	}
	.hint,
	.empty {
		margin: var(--space-2) 0 0;
		color: var(--text-muted);
		font-size: var(--text-sm);
		max-width: var(--measure);
	}
	.empty {
		margin-top: 0;
	}
	.add {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
		margin-top: var(--space-3);
	}
	.add :global(.pick) {
		flex: 1 1 14rem;
		min-width: 0;
	}
</style>
