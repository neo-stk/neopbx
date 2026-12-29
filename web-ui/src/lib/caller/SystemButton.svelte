<!--
  The phone system the caller is on, by its name, as a quiet button that
  opens the phone system sheet. In the desktop app with several configured
  systems, it shows the active system's name and a subtle dot when another
  system has a ringing call, live call or unread items.
-->
<script lang="ts">
	import { desktopSystems } from '#lib/desktop/systems.svelte.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import Glyph from './Glyph.svelte';
	import { ui } from './ui.svelte.ts';

	let { narrow = false }: { narrow?: boolean } = $props();

	const label = $derived(desktopSystems.active?.name || session.appName);
	const dot = $derived(desktopSystems.hasOtherActivity);
</script>

<button
	type="button"
	class={['np-system-button', narrow && 'narrow']}
	aria-haspopup="dialog"
	aria-label={t('caller.system.button', { name: label })}
	onclick={(e) => ui.openSheet('system', e.currentTarget)}
>
	{#if dot}<span class="dot" aria-hidden="true"></span>{/if}
	{#if narrow}<Glyph name="system" />{:else}<span class="name">{label}</span><Glyph
			name="down"
			size={18}
		/>{/if}
</button>

<style>
	.np-system-button {
		display: inline-flex;
		align-items: center;
		gap: var(--np-space-2);
		min-width: 0;
		min-height: var(--np-touch);
		padding: 0 var(--np-space-2);
		border: 0;
		border-radius: var(--np-radius-m);
		background: none;
		color: var(--np-ink);
		font: inherit;
		font-weight: 500;
		white-space: nowrap;
		cursor: pointer;
	}
	.narrow {
		position: relative;
		justify-content: center;
		width: 100%;
	}
	.narrow .dot {
		position: absolute;
		inset-block-start: 8px;
		inset-inline-start: calc(50% + 10px);
	}
	.dot {
		flex: none;
		width: 7px;
		height: 7px;
		border-radius: 50%;
		background: var(--np-ink);
	}
	.name {
		overflow: hidden;
		max-width: 190px;
		text-overflow: ellipsis;
	}
	.np-system-button > :global(.np-glyph) {
		color: var(--np-ink-2);
	}
	.np-system-button:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: 2px;
	}
	@media (hover: hover) {
		.np-system-button:hover {
			background: var(--np-hover);
		}
	}
</style>
