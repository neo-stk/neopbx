<!--
  Settings, Status and forwarding: the person's status, what it does with
  calls, the forwards, exceptions and times, and their PIN for shared desk
  phones; the same parts as the page /phone/status, which stays.
-->
<script lang="ts">
	import MyDeskPin from '#lib/callfeatures/MyDeskPin.svelte';
	import ListState from '#lib/caller/ListState.svelte';
	import { myStatus } from '#lib/caller/status.svelte.ts';
	import ForwardingEditor from '#lib/forwarding/ForwardingEditor.svelte';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { caller } from '#lib/webcaller/caller.svelte.ts';

	const extension = $derived(caller.profile?.extension?.id ?? '');

	// A status changed here shows in the menu too
	$effect(() => () => void myStatus.load());
</script>

{#if extension}
	<ForwardingEditor extensionId={extension} writable />
	<MyDeskPin extensionId={extension} />
{:else if caller.profile}
	<p>{t('forwarding.no_extension')}</p>
{:else}
	<ListState state="loading" />
{/if}
