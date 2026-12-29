<!--
  Admin > Messaging > Discord (/admin/messaging/discord, discord.view): the
  Discord voice channels people can dial (docs/discord.md). A row names the
  channel and its number, the Discord server and voice channel, who gets
  in from inside and from outside, and how many callers are in it now.
  Add a channel opens the sheet (discord.edit); the row menu changes it,
  ends its calls and deletes it. The bot itself is connected in Settings >
  Integrations and API.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { ApiError } from '#lib/api/client.ts';
	import { allDepartments, type Department } from '#lib/api/departments.ts';
	import { deleteChannel, endChannel, listChannels, type DiscordChannel } from '#lib/api/discord.ts';
	import { pluralKey, t } from '#lib/i18n/i18n.svelte.ts';
	import { accessLines } from '#lib/discord/discord.ts';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { can, canWrite } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuDivider from '#lib/ui/MenuDivider.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Table from '#lib/ui/Table.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import type { Column } from '#lib/ui/table.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import ChannelSheet from './ChannelSheet.svelte';

	const PAGE_SIZE = 200;
	const allowed = can('discord.view');
	const canEdit = canWrite('discord.edit');

	let rows = $state.raw<DiscordChannel[]>([]);
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let departments = $state.raw<Department[]>([]);
	let generation = 0;

	async function load() {
		const gen = ++generation;
		loading = true;
		try {
			const page = await listChannels({ limit: PAGE_SIZE, offset: 0 });
			if (gen !== generation) return;
			rows = page.items;
			loadError = null;
		} catch (err) {
			if (gen !== generation) return;
			loadError = err instanceof ApiError && err.status === 403 ? err.message : t('discord.channels_failed');
		} finally {
			if (gen === generation) loading = false;
		}
	}

	$effect(() => {
		if (!allowed) return;
		untrack(() => void load());
		if (!can('department.view')) return;
		const ctrl = new AbortController();
		allDepartments(ctrl.signal).then(
			(list) => (departments = list),
			() => {}
		);
		return () => ctrl.abort();
	});

	const departmentName = (id: string) => departments.find((d) => d.id === id)?.name ?? id;

	let editing = $state<DiscordChannel | 'new' | null>(null);

	async function run(action: () => Promise<unknown>, done: string) {
		try {
			await action();
			toast.success(done);
			void load();
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('discord.action_failed'));
		}
	}

	async function endCalls(c: DiscordChannel) {
		const ok = await confirm({
			title: t('discord.end_title'),
			message: t('discord.end_confirm', { name: c.name }),
			confirmLabel: t('discord.end'),
			danger: true
		});
		if (ok) void run(() => endChannel(c.id), t('discord.ended_done', { name: c.name }));
	}

	async function remove(c: DiscordChannel) {
		const ok = await confirm({
			title: t('discord.delete_title'),
			message: t('discord.delete_confirm', { name: c.name, number: c.number }),
			confirmLabel: t('discord.delete'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (ok) void run(() => deleteChannel(c.id), t('discord.deleted_done', { name: c.name }));
	}

	const columns = $derived<Column<DiscordChannel>[]>([
		{ id: 'number', label: t('discord.number'), cell: numberCell, class: 'col-nowrap' },
		{ id: 'name', label: t('discord.name'), cell: nameCell, primary: true, minWidth: '12rem' },
		{ id: 'access', label: t('discord.who_gets_in'), cell: accessCell },
		{ id: 'calls', label: t('discord.calls_now'), cell: callsCell, class: 'col-nowrap' },
		{
			id: 'actions',
			label: t('discord.actions'),
			labelHidden: true,
			cell: actionsCell,
			align: 'actions' as const
		}
	]);
</script>

{#snippet numberCell(c: DiscordChannel)}<span class="mono">{c.number}</span>{/snippet}
{#snippet nameCell(c: DiscordChannel)}{c.name}<span class="cell-sub"
		>{t('discord.channel_in_server', { channel: c.channel_name, server: c.guild_name })}</span
	>{/snippet}
{#snippet accessCell(c: DiscordChannel)}{#each accessLines(c, departmentName, t) as line, i (i)}<span
			class="cell-line">{line}</span
		>{/each}{/snippet}
{#snippet callsCell(c: DiscordChannel)}{#if c.calls > 0}<Status
			tone="good"
			label={t(pluralKey('discord.callers_one', 'discord.callers_other', c.calls), { count: c.calls })}
		/>{:else}{t('discord.no_callers')}{/if}{/snippet}
{#snippet actionsCell(c: DiscordChannel)}
	{#if canEdit}
		<MenuButton kebab label={t('discord.actions_for', { name: c.name })}>
			<MenuItem class="act-edit" icon={ICONS.edit} onselect={() => (editing = c)}
				>{t('discord.edit')}</MenuItem
			>
			{#if c.calls > 0}
				<MenuItem class="act-end" icon="call_end" onselect={() => void endCalls(c)}
					>{t('discord.end')}</MenuItem
				>
			{/if}
			<MenuDivider />
			<MenuItem class="act-delete" icon={ICONS.delete} danger onselect={() => void remove(c)}
				>{t('discord.delete')}</MenuItem
			>
		</MenuButton>
	{/if}
{/snippet}

{#if allowed}
	<div class="page discord-page">
		<div class="page-head">
			<h1>{t('server.nav.discord')}</h1>
			{#if canEdit}
				<div class="page-actions">
					<Button variant="primary" class="add-channel" icon={ICONS.add} onclick={() => (editing = 'new')}
						>{t('discord.add_channel')}</Button
					>
				</div>
			{/if}
		</div>
		<section class="section" aria-label={t('discord.channels')}>
			{#if !loading && !loadError && !rows.length}
				<p class="empty">{t('discord.no_channels')}</p>
			{:else}
				<div class="discord-table">
					<Table
						{rows}
						{columns}
						key={(c) => c.id}
						label={t('discord.channels')}
						loading={loading && !rows.length}
						loadingText={t('discord.loading')}
						error={loadError}
						onretry={() => void load()}
						emptyText={t('discord.no_channels')}
						onrowclick={canEdit ? (c) => (editing = c) : undefined}
					/>
				</div>
			{/if}
		</section>
	</div>
	{#if editing}
		<ChannelSheet
			channel={editing === 'new' ? null : editing}
			{departments}
			onclose={() => (editing = null)}
			onsaved={(c, added) => {
				editing = null;
				toast.success(t(added ? 'discord.created_done' : 'discord.saved_done', { name: c.name }));
				void load();
			}}
		/>
	{/if}
{:else}
	<NoAccess />
{/if}

<style>
	.empty {
		margin: 0;
		color: var(--text-muted);
	}
	.discord-table :global(.cell-sub),
	.discord-table :global(.cell-line) {
		display: block;
	}
	.discord-table :global(.cell-sub) {
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.discord-table :global(td.col-nowrap) {
		white-space: nowrap;
	}
</style>
