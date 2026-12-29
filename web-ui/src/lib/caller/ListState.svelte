<!--
  The loading and error lines of a caller list: one quiet sentence each,
  the error with Try again.
-->
<script lang="ts">
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Btn from './Btn.svelte';

	interface Props {
		state: 'loading' | 'error';
		message?: string;
		onretry?: () => void;
	}

	let { state, message = '', onretry }: Props = $props();
</script>

{#if state === 'loading'}
	<p class="np-list-state" aria-busy="true">{t('caller.loading')}</p>
{:else}
	<div class="np-list-state error" role="alert">
		<p>{message}</p>
		{#if onretry}<Btn onclick={onretry}>{t('errors.try_again')}</Btn>{/if}
	</div>
{/if}

<style>
	.np-list-state {
		margin: 0;
		padding: var(--np-space-4) var(--np-state-inset, var(--np-space-1));
		color: var(--np-ink-2);
	}
	.error {
		display: flex;
		flex-direction: column;
		align-items: flex-start;
		gap: var(--np-space-3);
	}
	.error p {
		margin: 0;
	}
</style>
