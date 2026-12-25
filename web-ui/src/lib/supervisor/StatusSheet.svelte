<!--
  Sets someone's status from Supervisor > Live: the status section of the
  person's status page in a sheet, so the board stays open behind it. The
  server checks status.edit or extension.edit in the extension's
  department and writes who set it into the audit log.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { getStatus, type ExtensionStatus } from '#lib/api/forwarding.ts';
	import StatusSection from '#lib/forwarding/StatusSection.svelte';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';

	interface Props {
		extensionId: string;
		onclose: () => void;
	}

	let { extensionId, onclose }: Props = $props();

	const noCodes = new Map<string, string>();
	let status = $state.raw<ExtensionStatus | null>(null);
	let failed = $state<string | null>(null);

	async function load() {
		failed = null;
		try {
			status = await getStatus(extensionId);
		} catch (err) {
			failed = err instanceof Error && err.message ? err.message : t('forwarding.list_failed');
		}
	}
	$effect(() => untrack(() => void load()));
</script>

<Sheet open title={status ? `${status.number} ${status.name}` : t('forwarding.set_status')} {onclose}>
	{#if status}
		<StatusSection
			{extensionId}
			{status}
			names={status.names}
			codes={noCodes}
			writable
			onchanged={(s) => (status = s)}
		/>
	{:else if failed}
		<div role="alert">
			<p>{failed}</p>
			<Button onclick={() => void load()}>{t('errors.try_again')}</Button>
		</div>
	{:else}
		<p role="status">{t('forwarding.loading')}</p>
	{/if}
</Sheet>
