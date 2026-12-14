<!--
  The published versions of a flow, newest first, with the one calls run
  marked. Edit again puts a version into the draft (asks first when the
  draft has changes); Publish again makes it the next version (asks
  first). Both need callflow.edit.
-->
<script lang="ts">
	import { ApiError } from '#lib/api/client.ts';
	import {
		listVersions,
		restoreVersion,
		rollback,
		type CallFlowDetail,
		type Version
	} from '#lib/api/callflows.ts';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Table from '#lib/ui/Table.svelte';
	import Time from '#lib/ui/Time.svelte';
	import type { Column } from '#lib/ui/table.ts';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';

	interface Props {
		flowId: string;
		current: number;
		dirty: boolean;
		canEdit: boolean;
		onclose: () => void;
		onrestored: (detail: CallFlowDetail) => void;
		onpublished: (version: number) => void;
	}

	let { flowId, current, dirty, canEdit, onclose, onrestored, onpublished }: Props = $props();

	let rows = $state.raw<Version[]>([]);
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let status = $state('');
	let tone = $state<'ok' | 'error'>('ok');

	async function load() {
		loading = true;
		try {
			rows = await listVersions(flowId);
			loadError = null;
		} catch (err) {
			loadError = err instanceof ApiError ? err.message : t('callflows.versions_failed');
		} finally {
			loading = false;
		}
	}

	$effect(() => {
		void flowId;
		void load();
	});

	async function restore(v: Version) {
		if (
			dirty &&
			!(await confirm({
				title: t('callflows.restore_title', { version: formatNumber(v.version) }),
				message: t('callflows.restore_message'),
				confirmLabel: t('callflows.restore'),
				danger: true
			}))
		)
			return;
		try {
			const detail = await restoreVersion(flowId, v.version);
			toast.success(t('callflows.restored_done', { version: formatNumber(v.version) }));
			onrestored(detail);
			onclose();
		} catch (err) {
			tone = 'error';
			status = err instanceof ApiError ? err.message : t('callflows.action_failed');
		}
	}

	async function publishAgain(v: Version) {
		if (
			!(await confirm({
				title: t('callflows.rollback_title', { version: formatNumber(v.version) }),
				message: t('callflows.rollback_message'),
				confirmLabel: t('callflows.rollback')
			}))
		)
			return;
		try {
			const version = await rollback(
				flowId,
				v.version,
				t('callflows.rollback_note', { version: formatNumber(v.version) })
			);
			tone = 'ok';
			status = t('callflows.rolled_back_done', {
				version: formatNumber(version),
				from: formatNumber(v.version)
			});
			onpublished(version);
			await load();
		} catch (err) {
			tone = 'error';
			status = err instanceof ApiError ? err.message : t('callflows.action_failed');
		}
	}

	const columns = $derived<Column<Version>[]>([
		{ id: 'version', label: t('callflows.version'), cell: versionCell, align: 'num' },
		{ id: 'note', label: t('callflows.note'), cell: noteCell, minWidth: '10rem' },
		{ id: 'when', label: t('callflows.published_at'), cell: whenCell },
		{ id: 'by', label: t('callflows.published_by'), cell: byCell },
		...(canEdit
			? [
					{
						id: 'actions',
						label: t('callflows.actions'),
						labelHidden: true,
						cell: actionsCell,
						align: 'actions' as const
					}
				]
			: [])
	]);
</script>

{#snippet versionCell(v: Version)}{formatNumber(v.version)}{#if v.version === current}
		<Status tone="good" label={t('callflows.version_live')} />{/if}{/snippet}
{#snippet noteCell(v: Version)}
	{v.note}
	{#if canEdit && v.sms_unavailable}<p>{v.sms_unavailable}</p>{/if}
{/snippet}
{#snippet whenCell(v: Version)}<Time value={v.published_at} />{/snippet}
{#snippet byCell(v: Version)}{v.published_by}{/snippet}
{#snippet actionsCell(v: Version)}
	<Button size="sm" icon={ICONS.edit} disabled={!!v.sms_unavailable} onclick={() => void restore(v)}
		>{t('callflows.restore_short')}</Button
	>
	{#if v.version !== current}
		<Button size="sm" icon={ICONS.history} disabled={!!v.sms_unavailable} onclick={() => void publishAgain(v)}
			>{t('callflows.rollback_short')}</Button
		>
	{/if}
{/snippet}

<Sheet class="versions-sheet" title={t('callflows.versions_title')} wide {onclose}>
	<FormStatus message={status} {tone} />
	<Table
		{rows}
		{columns}
		key={(v) => String(v.version)}
		label={t('callflows.versions_title')}
		loading={loading && !rows.length}
		loadingText={t('callflows.versions_loading')}
		error={loadError}
		onretry={() => void load()}
		emptyText={t('callflows.versions_empty')}
	/>
	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.close')}</Button>
	{/snippet}
</Sheet>
