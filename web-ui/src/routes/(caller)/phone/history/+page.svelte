<!--
  /phone/history is now /phone/recent; old links, bookmarks and the
  notification of a missed call (?show=missed) land there.
-->
<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { link } from '#lib/nav.ts';

	onMount(() => {
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(link('/phone/recent') + page.url.search, { replaceState: true });
	});
</script>
