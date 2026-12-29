<!--
  A page outside the console whose strings did not come: one sentence and
  Try again, in English when no language file is there. `onretry` asks for
  them again.
-->
<script lang="ts">
	import { tf } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';

	let { onretry }: { onretry: () => Promise<void> } = $props();

	let starting = $state(false);

	async function retry() {
		starting = true;
		await onretry();
		starting = false;
	}
</script>

<main class="start-error" role="alert">
	<p>{tf('errors.network', 'Could not reach the server. Check your connection and try again.')}</p>
	<Button onclick={() => void retry()} busy={starting}>{tf('errors.try_again', 'Try again')}</Button>
</main>

<style>
	.start-error {
		display: flex;
		flex-direction: column;
		align-items: flex-start;
		gap: var(--space-3);
		max-width: calc(var(--measure) + 2 * var(--space-4));
		margin: 0 auto;
		padding: 12vh var(--space-4) var(--space-6);
	}
	.start-error p {
		color: var(--danger);
	}
</style>
