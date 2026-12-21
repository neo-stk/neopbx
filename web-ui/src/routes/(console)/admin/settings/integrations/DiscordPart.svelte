<!--
  Discord (integration.view): the bots the phone system joins Discord voice
  channels with (docs/discord.md). Without a bot the part says in three
  steps how to make one. A row names the bot, whether Discord accepts it,
  and the servers it is in; its menu copies the invitation link, tests a
  channel, replaces the token and removes the bot. Changes ask for the
  password again (step-up); the token is never shown again.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { ApiError } from '#lib/api/client.ts';
	import { listBots, removeBot, type DiscordBot } from '#lib/api/discord.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { joinParts } from '#lib/i18n/parts.ts';
	import { BOT_STATE_KEY, BOT_STATE_TONE } from '#lib/discord/discord.ts';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import { can, canWrite } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuDivider from '#lib/ui/MenuDivider.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Table from '#lib/ui/Table.svelte';
	import { copyText } from '#lib/ui/clipboard.svelte.ts';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import type { Column } from '#lib/ui/table.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import BotDialog from './discord/BotDialog.svelte';
	import TestDialog from './discord/TestDialog.svelte';

	const allowed = can('integration.view');
	const canEdit = canWrite('integration.edit');

	let rows = $state.raw<DiscordBot[]>([]);
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let generation = 0;

	async function load() {
		const gen = ++generation;
		loading = true;
		try {
			const list = await listBots();
			if (gen !== generation) return;
			rows = list;
			loadError = null;
		} catch (err) {
			if (gen !== generation) return;
			loadError = err instanceof ApiError && err.status === 403 ? err.message : t('discord.bots_failed');
		} finally {
			if (gen === generation) loading = false;
		}
	}

	$effect(() => {
		if (!allowed) return;
		untrack(() => void load());
	});

	let connecting = $state<DiscordBot | 'new' | null>(null);
	let testing = $state.raw<DiscordBot | null>(null);

	async function remove(b: DiscordBot) {
		const ok = await confirm({
			title: t('discord.remove_title'),
			message: t('discord.remove_confirm', { name: b.name }),
			confirmLabel: t('discord.remove'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		try {
			await withStepUp(() => removeBot(b.id));
			toast.success(t('discord.removed_done', { name: b.name }));
			void load();
		} catch (err) {
			const msg = failureText(err, t('discord.action_failed'));
			if (msg) toast.error(msg);
		}
	}

	async function copyInvite(b: DiscordBot) {
		if (await copyText(b.invite_url)) toast.success(t('discord.invite_copied'));
	}

	const columns = $derived<Column<DiscordBot>[]>([
		{ id: 'name', label: t('discord.bot'), cell: nameCell, primary: true, minWidth: '12rem' },
		{ id: 'state', label: t('discord.connection'), cell: stateCell, class: 'col-nowrap' },
		{ id: 'servers', label: t('discord.servers'), cell: serversCell },
		{
			id: 'actions',
			label: t('discord.actions'),
			labelHidden: true,
			cell: actionsCell,
			align: 'actions' as const
		}
	]);
</script>

{#snippet nameCell(b: DiscordBot)}{b.name}{#if b.username && b.username !== b.name}<span class="cell-sub"
			>{b.username}</span
		>{/if}{/snippet}
{#snippet stateCell(b: DiscordBot)}<Status
		tone={BOT_STATE_TONE[b.state]}
		label={t(BOT_STATE_KEY[b.state])}
	/>{/snippet}
{#snippet serversCell(b: DiscordBot)}{b.servers.length
		? joinParts(b.servers.map((s) => s.name))
		: t('discord.no_servers')}{/snippet}
{#snippet actionsCell(b: DiscordBot)}
	<MenuButton kebab label={t('discord.actions_for', { name: b.name })}>
		{#if b.invite_url}
			<MenuItem class="act-invite" icon={ICONS.copy} onselect={() => void copyInvite(b)}
				>{t('discord.copy_invite')}</MenuItem
			>
		{/if}
		{#if canEdit}
			<MenuItem class="act-test" icon={ICONS.send} onselect={() => (testing = b)}
				>{t('discord.test_menu')}</MenuItem
			>
			<MenuItem class="act-token" icon={ICONS.edit} onselect={() => (connecting = b)}
				>{t('discord.replace_token')}</MenuItem
			>
			<MenuDivider />
			<MenuItem class="act-delete" icon={ICONS.delete} danger onselect={() => void remove(b)}
				>{t('discord.remove')}</MenuItem
			>
		{/if}
	</MenuButton>
{/snippet}

{#if allowed}
	<section class="settings-part discord-part" id="discord" aria-labelledby="discord-title">
		<div class="page-head">
			<h3 class="part-title" id="discord-title">{t('discord.title')}</h3>
			{#if canEdit}
				<div class="page-actions">
					<Button class="connect-bot" icon={ICONS.add} onclick={() => (connecting = 'new')}
						>{t('discord.connect')}</Button
					>
				</div>
			{/if}
		</div>
		{#if !loading && !loadError && !rows.length}
			<ol class="steps">
				<li>{t('discord.step_portal')}</li>
				<li>{t('discord.step_token')}</li>
				<li>{t('discord.step_invite')}</li>
			</ol>
		{:else}
			<div class="discord-table">
				<Table
					{rows}
					{columns}
					key={(b) => b.id}
					label={t('discord.title')}
					loading={loading && !rows.length}
					loadingText={t('discord.loading')}
					error={loadError}
					onretry={() => void load()}
					emptyText={t('discord.no_bot')}
				/>
			</div>
		{/if}
	</section>

	{#if connecting}
		<BotDialog
			bot={connecting === 'new' ? null : connecting}
			onclose={() => (connecting = null)}
			onsaved={(b, added) => {
				connecting = null;
				toast.success(t(added ? 'discord.connected_done' : 'discord.token_replaced_done', { name: b.name }));
				void load();
			}}
		/>
	{/if}
	{#if testing}
		<TestDialog bot={testing} onclose={() => (testing = null)} />
	{/if}
	<StepUpHost />
{/if}

<style>
	.steps {
		margin: 0;
		padding-inline-start: var(--space-5);
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		max-width: 720px;
	}
	.discord-table :global(.cell-sub) {
		display: block;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.discord-table :global(td.col-nowrap) {
		white-space: nowrap;
	}
</style>
