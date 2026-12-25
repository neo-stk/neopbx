<!--
  Status and forwarding of one extension (/statuses/<id>): the same parts
  as My status, for an admin. Setting the status needs status.edit, changing
  the rules forwarding.edit, or extension.edit for both, in the extension's
  department; reading the rules needs one of them or extension.view. The
  server decides; a 404 or 403 shows the server's sentence.
-->
<script lang="ts">
	import { page } from '$app/state';
	import type { ExtensionStatus } from '#lib/api/forwarding.ts';
	import ForwardingEditor from '#lib/forwarding/ForwardingEditor.svelte';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import { setPageTitle } from '#lib/shell/page.svelte.ts';
	import { canWrite } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import { ICONS } from '#lib/util/display.ts';
	import { mayEditOthers, maySetStatusOfOthers } from '#lib/forwarding/forwarding.ts';

	const id = $derived(page.params.id ?? '');
	let status = $state.raw<ExtensionStatus | null>(null);
	const writable = mayEditOthers(canWrite);
	const statusWritable = maySetStatusOfOthers(canWrite);

	$effect(() =>
		setPageTitle(status ? t('forwarding.of_extension', { number: status.number, name: status.name }) : null)
	);
</script>

<div class="page extension-status-page">
	<div class="page-head">
		<h1>
			{status
				? t('forwarding.of_extension', { number: status.number, name: status.name })
				: t('server.nav.statuses')}
		</h1>
	</div>
	<p>
		<Button href={link('/supervisor/live/statuses')} icon={ICONS.open}>{t('forwarding.back_to_list')}</Button>
	</p>
	{#key id}
		<ForwardingEditor extensionId={id} {writable} {statusWritable} onstatus={(s) => (status = s)} />
	{/key}
</div>
