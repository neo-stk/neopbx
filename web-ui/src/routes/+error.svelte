<!--
  Errors inside the app: an address no page has (404) or a page that
  failed to load, in the look of the server's error pages
  (lib/public/ErrorPage).
-->
<script lang="ts">
	import { page } from '$app/state';
	import ErrorPage from '#lib/public/ErrorPage.svelte';
</script>

<!-- A page loading once more by itself shows nothing meanwhile -->
{#if page.error?.connection !== 'retrying'}
	<ErrorPage
		status={page.status === 403 || page.status === 404 ? page.status : 500}
		connection={page.error?.connection === 'dropped'}
		details={import.meta.env.DEV ? (page.error?.message ?? '') : ''}
	/>
{/if}
