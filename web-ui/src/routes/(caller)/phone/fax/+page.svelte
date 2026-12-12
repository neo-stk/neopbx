<!--
  /phone/fax: the faxes of the boxes one reads, received and sent, the
  opened fax with its pages, and the sender (lib/caller/FaxTab).
-->
<script lang="ts">
	import FaxTab from '#lib/caller/FaxTab.svelte';
	import { t } from '#lib/i18n/i18n.svelte.ts';
</script>

<h1 class="sr-only" tabindex="-1">{t('caller.tabs.fax')}</h1>
<FaxTab />
