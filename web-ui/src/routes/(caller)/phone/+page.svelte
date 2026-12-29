<!--
  /phone, the caller's start: on a phone the keypad, elsewhere the calls,
  since the field and its dial pad stand above every page.
  /phone?dial=<number> puts a number into the field, /phone?answer=<call id>
  takes a call a push notification announced (the layout does both).
-->
<script lang="ts">
	import CallsPage from '#lib/caller/CallsPage.svelte';
	import DialPad from '#lib/caller/DialPad.svelte';
	import { viewport } from '#lib/caller/viewport.svelte.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
</script>

{#if viewport.layout === 'phone'}
	<h1 class="sr-only" tabindex="-1">{t('caller.call.keypad')}</h1>
	<DialPad />
{:else}
	<CallsPage />
{/if}
