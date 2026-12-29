<!--
  The person's other pages that belong to this list (the call log and the
  recordings with the calls, the meetings with the chat), behind one quiet
  button at the end of the words above it. Only pages the server lists for
  them; without any, and without `children`, nothing is drawn.
-->
<script lang="ts">
	import type { Snippet } from 'svelte';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import { phoneMoreEntries } from '#lib/shell/phone-nav.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import Menu from '#lib/ui/Menu.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import IconBtn from './IconBtn.svelte';
	import { leavesCall } from './menu.svelte.ts';

	interface Props {
		/** The entries of the server's Phone area, in this order */
		ids: readonly string[];
		/** More items above the pages */
		children?: Snippet;
		element?: HTMLButtonElement | null;
	}

	let { ids, children, element = $bindable(null) }: Props = $props();

	const uid = $props.id();
	let open = $state(false);
	const entries = $derived(
		phoneMoreEntries(session.nav)
			.filter((e) => ids.includes(e.id))
			.sort((a, b) => ids.indexOf(a.id) - ids.indexOf(b.id))
	);
</script>

{#if entries.length || children}
	<IconBtn
		bind:element
		label={t('phone.more')}
		glyph="more"
		haspopup="menu"
		expanded={open}
		onclick={() => (open = !open)}
	/>
	<Menu
		bind:open
		anchor={element}
		align="end"
		id={`${uid}-pages`}
		label={t('phone.more')}
		onclose={(ret) => {
			if (ret) element?.focus();
		}}
	>
		{@render children?.()}
		{#each entries as e (e.id)}
			<!-- Another page ends the call here: while one is up it opens in a window of its own -->
			<MenuItem
				href={leavesCall() ? undefined : link(e.href)}
				onselect={() => leavesCall() && window.open(link(e.href), '_blank', 'noopener')}>{e.text}</MenuItem
			>
		{/each}
	</Menu>
{/if}
