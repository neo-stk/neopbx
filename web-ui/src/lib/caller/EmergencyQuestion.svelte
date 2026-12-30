<!--
  The person turned to another call beside their emergency call: do they
  take it? The emergency service hears them either way. It stands among the
  calls and covers nothing, so the emergency call's Hang up stays in reach.
  Focus starts on staying, and Escape stays. The other call rings on
  meanwhile. `small`: in the mini window.
-->
<script lang="ts">
	import { onMount } from 'svelte';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Btn from './Btn.svelte';
	import { ui } from './ui.svelte.ts';

	let { small = false }: { small?: boolean } = $props();

	const uid = $props.id();
	let element = $state<HTMLElement | null>(null);
	let stay = $state<HTMLElement | null>(null);

	onMount(() => {
		const doc = element?.ownerDocument ?? document;
		const mine = ui.question;
		stay?.focus({ preventScroll: true });
		const sight = () => mine?.shown?.(doc.visibilityState === 'visible');
		sight();
		doc.addEventListener('visibilitychange', sight);
		// Before the page's own Escape, which would decline the call or hang up
		const key = (e: KeyboardEvent) => {
			if (e.key !== 'Escape' || e.defaultPrevented) return;
			e.preventDefault();
			mine?.answer('stay');
		};
		doc.addEventListener('keydown', key, true);
		return () => {
			doc.removeEventListener('keydown', key, true);
			doc.removeEventListener('visibilitychange', sight);
			// Whatever takes the screen away: nobody waits for an answer that can't come
			mine?.answer('stay');
		};
	});
</script>

<div
	bind:this={element}
	class={['np-emergency-question', small && 'small']}
	role="alertdialog"
	aria-labelledby="{uid}-title"
	aria-describedby="{uid}-text"
>
	<div class="words">
		<strong id="{uid}-title">{t('mobile.call.emergency_title')}</strong>
		<p id="{uid}-text">{t('caller.emergency_other.text')}</p>
	</div>
	<div class="answers">
		<Btn variant="primary" bind:element={stay} onclick={() => ui.question?.answer('stay')}
			>{t('caller.emergency_other.stay')}</Btn
		>
		<Btn onclick={() => ui.question?.answer('take')}>{t('caller.emergency_other.take')}</Btn>
	</div>
</div>

<style>
	.np-emergency-question {
		display: flex;
		flex-wrap: wrap;
		gap: var(--np-space-3) var(--np-space-6);
		align-items: center;
		padding: var(--np-space-4) 28px;
		border-bottom: 1px solid var(--np-line);
		background: var(--np-raised);
		color: var(--np-ink);
		font-size: var(--np-size-2);
		line-height: var(--np-line-2);
	}
	.words {
		flex: 1 1 280px;
	}
	.words p {
		margin: 0;
	}
	.answers {
		display: flex;
		flex-wrap: wrap;
		gap: var(--np-space-3);
	}
	:global(.np-app.phone) .np-emergency-question {
		padding-inline: var(--np-space-4);
	}
	:global(.np-app.phone) .answers {
		display: grid;
		flex: 1 1 100%;
	}
	/* Under the call in 320 by 120: the call names the title, the words scroll, the answers stay */
	.small {
		flex: 1;
		flex-flow: column;
		align-items: stretch;
		gap: 4px;
		min-height: 0;
		padding: 4px var(--np-space-3);
		border: 0;
		background: none;
		font-size: var(--np-size-1);
		line-height: var(--np-line-1);
	}
	.small .words {
		flex: 1;
		min-height: 0;
		overflow-y: auto;
	}
	.small strong {
		position: absolute;
		clip-path: inset(50%);
	}
	.small .answers {
		display: grid;
		flex: none;
		grid-template-columns: 1fr 1fr;
		gap: var(--np-space-2);
	}
	.small .answers > :global(.np-btn) {
		min-height: 32px;
		padding: 2px var(--np-space-2);
		font-size: var(--np-size-1);
		line-height: 14px;
		white-space: normal;
	}
</style>
