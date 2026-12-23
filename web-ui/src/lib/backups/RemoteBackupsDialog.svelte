<!--
  The backups on a target that this server can open
  (GET /api/backup-targets/{id}/backups, backup.restore): each row says
  when and how the backup was made and whether this server's key or a
  passphrase opens it. A click on a row picks the backup to restore. Files
  this server cannot open are only counted.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { ApiError } from '#lib/api/client.ts';
	import {
		listRemoteBackups,
		type BackupTarget,
		type RemoteBackup,
		type RemoteBackupPage
	} from '#lib/api/backups.ts';
	import { formatBytes, formatDateTime, formatNumber } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Dialog from '#lib/ui/Dialog.svelte';
	import ListRow from '#lib/ui/ListRow.svelte';
	import Pagination from '#lib/ui/Pagination.svelte';
	import RowList from '#lib/ui/RowList.svelte';
	import States from '#lib/ui/States.svelte';
	import Status from '#lib/ui/Status.svelte';
	import { KIND_KEY, OPENS_KEY } from './backups.ts';

	interface Props {
		target: BackupTarget;
		onclose: () => void;
		onpick: (b: RemoteBackup, newestSigned: string | null) => void;
	}

	let { target, onclose, onpick }: Props = $props();

	const PAGE_SIZE = 20;
	let page = $state(1);
	let list = $state.raw<RemoteBackupPage | null>(null);
	let loading = $state(true);
	let error = $state<string | null>(null);

	async function load(to: number) {
		page = to;
		loading = true;
		error = null;
		try {
			list = await listRemoteBackups(target.id, { limit: PAGE_SIZE, offset: (to - 1) * PAGE_SIZE });
		} catch (err) {
			error = err instanceof ApiError && err.message ? err.message : t('backups.remote_failed');
		} finally {
			loading = false;
		}
	}

	$effect(() => {
		untrack(() => void load(1));
	});
	const title = $derived(t('backups.remote_title', { name: target.name }));
</script>

<Dialog open {title} {onclose}>
	{#if error}
		<States kind="error" message={error} onretry={() => void load(page)} />
	{:else if loading}
		<States kind="loading" message={t('backups.loading')} />
	{:else if list}
		<RowList label={title}>
			{#each list.items as r (r.backup.id)}
				<ListRow
					title={formatDateTime(r.backup.created_at)}
					onclick={() => onpick(r, list?.newest_signed_at ?? null)}
				>
					{#snippet sub()}{r.backup.name || t('backups.unnamed')}, {t(KIND_KEY[r.backup.kind])}, {formatBytes(
							r.backup.size_bytes
						)}{/snippet}
					{#snippet end()}
						<span class="opens">
							<span>{t(OPENS_KEY[r.opens_with])}</span>
							{#if !r.signed}<Status tone="warning" label={t('backups.unsigned')} />{/if}
						</span>
					{/snippet}
				</ListRow>
			{:else}
				<ListRow empty title={t('backups.remote_empty')} />
			{/each}
		</RowList>
		{#if list.left_out > 0}
			<p class="left-out">{t('backups.remote_left_out', { count: formatNumber(list.left_out) })}</p>
		{/if}
		{#if list.total > PAGE_SIZE}
			<Pagination {page} total={list.total} pageSize={PAGE_SIZE} onchange={(p) => void load(p)} />
		{/if}
	{/if}
</Dialog>

<style>
	.opens {
		display: flex;
		flex-direction: column;
		align-items: flex-end;
		gap: var(--space-1);
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.left-out {
		margin: var(--space-3) 0 0;
		max-width: var(--measure);
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
</style>
