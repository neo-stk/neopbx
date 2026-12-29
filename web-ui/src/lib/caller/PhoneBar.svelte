<!--
  The one bar of a phone, at the bottom: Keypad, Calls, People, Chat, and
  More for the rest of the menu (the sheet "more"). The count on More is
  that of the places behind it.
-->
<script lang="ts">
	import { formatNumber } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import Glyph from './Glyph.svelte';
	import { arrive, menuPlaces, placeCount } from './menu.svelte.ts';
	import { KEYPAD_PLACE, type CallerPlace } from './places.ts';
	import { ui } from './ui.svelte.ts';

	let { here, covered = false }: { here: CallerPlace; covered?: boolean } = $props();

	const IN_BAR: readonly CallerPlace[] = ['calls', 'people', 'chat'];
	const places = $derived([KEYPAD_PLACE, ...menuPlaces().filter((p) => IN_BAR.includes(p.id))]);
	const behind = $derived(menuPlaces().filter((p) => !IN_BAR.includes(p.id)));
	const more = $derived(behind.reduce((sum, p) => sum + placeCount(p.id, here).count, 0));
	const inMore = $derived(!covered && !places.some((p) => p.id === here));
</script>

{#snippet number(count: number, key: string)}
	{#if count}<b aria-hidden="true">{formatNumber(count)}</b><span class="sr-only"
			>{` ${formatNumber(count)} ${t(key)}`}</span
		>{/if}
{/snippet}

<nav class="np-tabbar" aria-label={t('caller.sections')}>
	{#each places as p (p.id)}
		{@const n = placeCount(p.id, here)}
		<a
			class="tab"
			href={link(p.href)}
			aria-current={here === p.id && !covered ? 'page' : undefined}
			onclick={arrive}><Glyph name={p.glyph} /><span>{t(p.key)}</span>{@render number(n.count, n.key)}</a
		>
	{/each}
	<button
		type="button"
		class={['tab', inMore && 'in']}
		aria-haspopup="dialog"
		onclick={(e) => ui.openSheet('more', e.currentTarget)}
		><Glyph name="more" /><span>{t('phone.more')}</span>{@render number(more, 'caller.fax.unread')}</button
	>
</nav>

<style>
	.np-tabbar {
		display: grid;
		grid-auto-columns: minmax(0, 1fr);
		grid-auto-flow: column;
		padding: 0 var(--np-space-2) calc(var(--np-space-1) + env(safe-area-inset-bottom));
		border-top: 1px solid var(--np-line);
		background: var(--np-bg);
	}
	.tab {
		position: relative;
		display: flex;
		flex-direction: column;
		align-items: center;
		justify-content: center;
		gap: 2px;
		min-height: 60px;
		padding: 0;
		border: 0;
		background: none;
		color: var(--np-ink-2);
		font: inherit;
		font-size: var(--np-size-1);
		line-height: var(--np-line-1);
		text-decoration: none;
		white-space: nowrap;
		cursor: pointer;
	}
	.tab > span:not(.sr-only) {
		overflow: hidden;
		max-width: 100%;
		text-overflow: ellipsis;
	}
	.tab[aria-current='page'],
	.tab.in {
		color: var(--np-ink);
		font-weight: 600;
	}
	b {
		position: absolute;
		inset-block-start: 4px;
		inset-inline-start: calc(50% + 11px);
		min-width: 16px;
		padding: 0 4px;
		border-radius: var(--np-radius-round);
		background: var(--np-ink);
		color: var(--np-inverse);
		font-size: 11px;
		font-weight: 600;
		line-height: 16px;
		text-align: center;
	}
	.tab:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: -2px;
	}
</style>
