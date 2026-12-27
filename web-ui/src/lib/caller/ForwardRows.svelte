<!--
  The call forwards that are on, each with where the calls go and a
  button that switches it off: on the dial pad and in the status sheet.
-->
<script lang="ts">
	import { ACTIVE_KEY } from '#lib/forwarding/forwarding.ts';
	import { formatPhone } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { myForwards } from '#lib/webcaller/forwards.svelte.ts';
	import Glyph from './Glyph.svelte';
	import { ui } from './ui.svelte.ts';

	/** Only the first one, where there is little room */
	let { one = false }: { one?: boolean } = $props();
	const active = $derived(one ? myForwards.active.slice(0, 1) : myForwards.active);
</script>

{#each active as f (f.case)}
	<div class="np-forward-row">
		<Glyph name="transfer" size={18} />
		<span class="text">{t(ACTIVE_KEY[f.case], { number: formatPhone(f.number) })}</span>
		<button
			type="button"
			disabled={myForwards.busy}
			onclick={async () => ui.say(await myForwards.turnOff(f.case))}>{t('forwarding.turn_off')}</button
		>
	</div>
{/each}

<style>
	.np-forward-row {
		display: flex;
		flex: none;
		align-items: center;
		gap: var(--np-space-3);
		min-height: var(--np-touch);
		padding-inline-start: var(--np-space-3);
	}
	.np-forward-row > :global(.np-glyph) {
		flex: none;
		color: var(--np-ink-2);
	}
	.text {
		flex: 1;
		min-width: 0;
		overflow-wrap: anywhere;
	}
	button {
		flex: none;
		min-height: var(--np-touch);
		padding: 0 var(--np-space-3);
		border: 0;
		border-radius: var(--np-radius-m);
		background: none;
		color: var(--np-ink);
		font: inherit;
		font-weight: 500;
		text-decoration: underline;
		cursor: pointer;
	}
	button:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: -2px;
	}
	@media (hover: hover) {
		button:hover {
			background: var(--np-hover);
		}
	}
</style>
