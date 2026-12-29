<!--
  /phone/contacts: People, the contacts. ?tab=personal and ?tab=company show
  one of the two phonebooks; ?tab=colleagues is the team.
-->
<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import PeoplePage from '#lib/caller/PeoplePage.svelte';
	import { link } from '#lib/nav.ts';

	const tab = $derived(page.url.searchParams.get('tab'));

	$effect(() => {
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		if (tab === 'colleagues') void goto(link('/phone/team'), { replace: true });
	});
</script>

<PeoplePage
	list="contacts"
	scope={tab === 'personal' || tab === 'company' ? tab : ''}
	onscope={(s) =>
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(link('/phone/contacts' + (s ? '?tab=' + s : '')), { replace: true, reset: false })}
/>
