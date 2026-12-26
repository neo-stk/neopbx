<!--
  Each line's page starts afresh: a link from one line to another (the same
  provider's lines) carries over neither the first line's state nor its answers.
-->
<script lang="ts">
	import type { Snippet } from 'svelte';
	import { page } from '$app/state';

	let { children }: { children: Snippet } = $props();
</script>

{#key page.params.id}{@render children()}{/key}
