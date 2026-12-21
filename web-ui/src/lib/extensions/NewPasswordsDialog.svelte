<!--
  The SIP logins that New SIP passwords made for the devices of several
  extensions (POST /api/devices/passwords): per device its extension, its
  name, the user name (also the auth name) and the password, each with
  Copy. Provisioned phones fetch theirs by themselves; the others need it
  typed in. The page keeps nothing: closing the dialog forgets the
  passwords.
-->
<script lang="ts">
	import type { DeviceSecret } from '#lib/api/extensions.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Table from '#lib/ui/Table.svelte';
	import ValueCopy from '#lib/ui/ValueCopy.svelte';
	import type { Column } from '#lib/ui/table.ts';

	interface Props {
		secrets: DeviceSecret[];
		/** The extension's number by its id */
		number: (extensionId: string) => string;
		onclose: () => void;
	}

	let { secrets, number, onclose }: Props = $props();

	const columns = $derived<Column<DeviceSecret>[]>([
		{ id: 'extension', label: t('extensions.col_number'), cell: extensionCell, class: 'col-nowrap' },
		{ id: 'device', label: t('extensions.passwords_col_device'), cell: deviceCell },
		{ id: 'username', label: t('extensions.cred_username'), cell: userCell },
		{ id: 'password', label: t('extensions.cred_password'), cell: passwordCell }
	]);
</script>

{#snippet extensionCell(s: DeviceSecret)}{number(s.extension_id)}{/snippet}
{#snippet deviceCell(s: DeviceSecret)}{s.name}{/snippet}
{#snippet userCell(s: DeviceSecret)}<ValueCopy
		value={s.sip_username}
		label={t('extensions.cred_username')}
	/>{/snippet}
{#snippet passwordCell(s: DeviceSecret)}<ValueCopy
		value={s.sip_password}
		mono
		label={t('extensions.cred_password')}
	/>{/snippet}

<Dialog class="new-passwords-dialog" size="large" title={t('extensions.passwords_dialog_title')} {onclose}>
	<Notice tone="warning" message={t('extensions.passwords_once')} />
	<Table rows={secrets} {columns} key={(s) => s.id} label={t('extensions.passwords_dialog_title')} />
	{#snippet footer()}
		<Button variant="primary" onclick={onclose}>{t('extensions.done')}</Button>
	{/snippet}
</Dialog>
