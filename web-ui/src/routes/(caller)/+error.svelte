<!--
  Errors in the web caller, inside its layout: the call that is up here
  stays up under the page (keep-page.ts), as it would not under the app's
  own error page, which replaces the caller's layout and with it the
  softphone.
-->
<script lang="ts">
	import { page } from '$app/state';
	import { link } from '#lib/nav.ts';
	import ErrorView from '#lib/public/ErrorView.svelte';
	import { session } from '#lib/state/session.svelte.ts';

	const user = $derived(
		session.user ? { username: session.user.username, roleLabel: session.user.role_label } : null
	);
</script>

<!-- A page loading once more by itself shows nothing meanwhile -->
{#if page.error?.connection !== 'retrying'}
	<ErrorView
		status={page.status === 403 || page.status === 404 ? page.status : 500}
		connection={page.error?.connection === 'dropped'}
		details={import.meta.env.DEV ? (page.error?.message ?? '') : ''}
		{user}
		home={link('/phone')}
	/>
{/if}
