<!--
  Pages outside the console (sign-in, setup): no shell, no session. Loads
  the strings and follows the theme; the page draws itself once the strings
  are there (they were requested in <head>). When they don't come, one
  sentence and Try again.
-->
<script lang="ts">
	import type { Snippet } from 'svelte';
	import { onMount } from 'svelte';
	import { tf } from '#lib/i18n/i18n.svelte.ts';
	import { publicPage, startPublic } from '#lib/public/boot.svelte.ts';
	import StartError from '#lib/public/StartError.svelte';
	import { announce } from '#lib/ui/announce.svelte.ts';

	let { children }: { children: Snippet } = $props();

	// Nothing is drawn until the strings are there: when that takes a moment,
	// screen readers hear that the page loads
	onMount(() => {
		const slow = setTimeout(() => {
			if (!publicPage.ready) announce(tf('common.loading', 'Loading…'));
		}, 400);
		void startPublic();
		return () => clearTimeout(slow);
	});
</script>

{#if publicPage.ready}
	{@render children()}
{:else if publicPage.failed}
	<StartError onretry={startPublic} />
{/if}
