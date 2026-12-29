<!--
  Transfer for the running call to somebody: a small menu with "Transfer
  now" and "Ask first", so no single click gives the caller away. In a
  row of a list (`row`) it is an icon, with its word where the list is wide.
-->
<script lang="ts">
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import type { CallSnapshot } from '#lib/softphone/types.ts';
	import Menu from '#lib/ui/Menu.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Glyph from './Glyph.svelte';
	import { askFirst, canCall, transferNow } from './handover.ts';

	interface Props {
		call: CallSnapshot;
		number: string;
		name: string;
		/** What the other side can take now (takesCall) */
		takes: { now: boolean; ask: boolean };
		row?: boolean;
	}

	let { call, number, name, takes, row = false }: Props = $props();

	const uid = $props.id();
	let open = $state(false);
	let button = $state<HTMLButtonElement | null>(null);
	const ask = $derived(takes.ask && canCall());
</script>

<button
	bind:this={button}
	type="button"
	class={['np-transfer', row && 'row']}
	title={row ? t('caller.call.transfer') : undefined}
	aria-label={`${t('caller.call.transfer')} ${name}`.trim()}
	aria-haspopup="menu"
	aria-expanded={open}
	disabled={!takes.now && !ask}
	onclick={() => (open = !open)}
	><Glyph name="transfer" size={20} /><span class="word">{t('caller.call.transfer')}</span></button
>
<Menu
	bind:open
	anchor={button}
	align={row ? 'end' : 'start'}
	id={`${uid}-transfer`}
	label={t('caller.call.transfer')}
	onclose={(ret) => {
		if (ret) button?.focus();
	}}
>
	<MenuItem disabled={!takes.now} onselect={() => transferNow(call, number, name)}
		>{t('caller.transfer.send_now')}</MenuItem
	>
	<MenuItem disabled={!ask} onselect={() => askFirst(call, number)}
		>{t('webcaller.transfer.ask_first')}</MenuItem
	>
</Menu>

<style>
	.np-transfer {
		display: inline-flex;
		flex: none;
		align-items: center;
		justify-content: center;
		gap: var(--np-space-2);
		min-width: var(--np-touch);
		min-height: var(--np-touch);
		padding: 0 var(--np-space-4);
		border: 0;
		border-radius: var(--np-radius-round);
		background: var(--np-face);
		color: var(--np-ink);
		font: inherit;
		font-weight: 500;
		white-space: nowrap;
		cursor: pointer;
	}
	/* On a row that is pointed at or open, whose fill is close to a button's */
	.row {
		width: var(--np-touch);
		padding: 0;
		background: var(--np-face-hover);
	}
	.row .word {
		display: none;
	}
	.np-transfer:disabled {
		background: var(--np-fill);
		color: var(--np-ink-3);
		cursor: default;
	}
	.np-transfer:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: 2px;
	}
	@media (min-width: 1500px) {
		.row {
			width: auto;
			padding: 0 14px;
		}
		.row .word {
			display: inline;
		}
	}
	@media (hover: hover) {
		.np-transfer:not(:disabled):hover {
			background: var(--np-face-hover);
		}
		.row:not(:disabled):hover {
			background: color-mix(in srgb, var(--np-ink) 22%, var(--np-bg));
		}
	}
</style>
