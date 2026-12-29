<!--
  Stands where somebody's voicemail messages or chats would: an admin who is
  signed in as them does not get to see those (docs/accounts.md).
-->
<script lang="ts">
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import States from '#lib/ui/States.svelte';
</script>

<States kind="empty" message={t('api_errors.not_while_impersonating')} />
