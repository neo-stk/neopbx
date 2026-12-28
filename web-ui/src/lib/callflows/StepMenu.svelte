<!-- What can be done with a step: opened by a right-click, the step's menu button or the menu key -->
<script lang="ts">
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Menu from '#lib/ui/Menu.svelte';
	import MenuDivider from '#lib/ui/MenuDivider.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import { ICONS } from '#lib/util/display.ts';
	import type { Designer } from './designer.svelte.ts';

	export interface MenuAt {
		id: string;
		anchor: HTMLElement;
		at: { x: number; y: number } | null;
	}

	let { d, menu = $bindable() }: { d: Designer; menu: MenuAt | null } = $props();

	// An item runs after the menu has closed: the step it was opened for holds until the next one
	let id = $state('');
	$effect.pre(() => {
		if (menu) id = menu.id;
	});
	const start = $derived(d.shape.nodes.get(id)?.type === 'start');

	function closed(back: boolean) {
		const from = menu?.anchor;
		menu = null;
		if (back) from?.focus({ preventScroll: true });
	}
</script>

{#if menu}
	<Menu
		open
		anchor={menu.anchor}
		at={menu.at}
		label={t('callflows.step_actions', { step: d.nameOf(id) })}
		onclose={closed}
	>
		<MenuItem icon={ICONS.edit} onselect={() => d.select(id)}>{t('callflows.step_edit')}</MenuItem>
		{#if !d.readonly && !start}
			<MenuItem icon="open_with" onselect={() => (d.placing = { kind: 'move', id })}
				>{t('callflows.step_move')}</MenuItem
			>
			{#if d.offsets.has(id)}
				<MenuItem icon="undo" onselect={() => d.placeStep(id, { x: 0, y: 0 })}
					>{t('callflows.step_home')}</MenuItem
				>
			{/if}
		{/if}
		{#if !start}
			<MenuItem icon={ICONS.copy} onselect={() => void d.copy(id)}>{t('callflows.story.copy')}</MenuItem>
		{/if}
		{#if !d.readonly}
			{#if !start}
				<MenuItem icon="content_cut" onselect={() => void d.cut(id)}>{t('callflows.story.cut')}</MenuItem>
				<MenuItem
					icon={ICONS.duplicate}
					disabled={!d.canPaste(d.fragment(id))}
					onselect={() => d.duplicate(id)}>{t('callflows.step_duplicate')}</MenuItem
				>
			{/if}
			<MenuItem icon="content_paste" disabled={!d.canPaste()} onselect={() => d.pasteAfter(id)}
				>{t('callflows.step_paste')}</MenuItem
			>
			{#if !start}
				<MenuDivider />
				<MenuItem icon={ICONS.delete} danger onselect={() => void d.remove(id)}
					>{t('callflows.story.remove')}</MenuItem
				>
			{/if}
		{/if}
	</Menu>
{/if}
