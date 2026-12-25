<!--
  The head of the open conversation: its title and line, the state of a
  conversation with a contact, Take as the one primary action while it
  waits (with Decline beside it while a queue offers it to the reader),
  and the menu with what the reader may do: members, rename, mute,
  hand on, close or open again, export, leave and delete (apart, asking
  first). A website visitor's conversation also shows who the visitor is. Each action says near here that it worked or why not.
  While the server archives the chats of colleagues (archived), a team
  conversation says so in its line.
-->
<script lang="ts">
	import {
		closeConversation,
		declineConversation,
		deleteConversation,
		exportAddress,
		removeMember,
		reopenConversation,
		takeConversation,
		updateConversation,
		type ChatConversation
	} from '#lib/api/chat.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import { confirm, prompt } from '#lib/ui/dialogs.svelte.ts';
	import Avatar from '#lib/ui/Avatar.svelte';
	import IconButton from '#lib/ui/IconButton.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuDivider from '#lib/ui/MenuDivider.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Status from '#lib/ui/Status.svelte';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import ConversationVisitorSheet from '#lib/livechat/ConversationVisitorSheet.svelte';
	import { conversationSub, conversationTitle, STATE_KEY, STATE_TONE } from './logic.ts';

	interface Props {
		conversation: ChatConversation;
		me: string;
		/** Shows a back button (narrow screens, where the list and thread take turns) */
		back?: () => void;
		onchange: (c: ChatConversation) => void;
		/** The reader no longer has this conversation: declined, left or deleted */
		ongone: (id: string) => void;
		onmembers: () => void;
		ontransfer: () => void;
		/** The server archives the chats of colleagues with each other */
		archived?: boolean;
	}

	let {
		conversation: c,
		me,
		back,
		onchange,
		ongone,
		onmembers,
		ontransfer,
		archived = false
	}: Props = $props();

	let busy = $state(false);
	let showVisitor = $state(false);
	const sub = $derived(conversationSub(c, t));

	async function run(action: () => Promise<ChatConversation | undefined>, done: string) {
		busy = true;
		try {
			const out = await action();
			if (out) onchange(out);
			toast.success(done);
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('chat.action_failed'));
		} finally {
			busy = false;
		}
	}

	/** Hands a chat the queue offers on to the next agent; it leaves this list */
	async function decline() {
		const id = c.id;
		busy = true;
		try {
			const out = await declineConversation(id);
			toast.success(t('chat.declined'));
			if (out.can.write) onchange(out);
			else ongone(id);
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('chat.action_failed'));
		} finally {
			busy = false;
		}
	}

	// A dialog acts on the conversation it was opened for, also when another
	// one is open by the time it is answered.

	async function rename() {
		const id = c.id;
		const old = c.title;
		const title = await prompt({
			title: t('chat.rename_title'),
			label: t('chat.group_title'),
			value: c.title,
			confirmLabel: t('chat.rename')
		});
		if (title === null || title.trim() === '' || title === old) return;
		await run(() => updateConversation(id, { title }), t('chat.renamed'));
	}

	async function close() {
		const id = c.id;
		const to = await prompt({
			title: t('chat.close_title', { title: conversationTitle(c) }),
			message: t('chat.close_text'),
			label: t('chat.transcript_to'),
			hint: t('chat.transcript_hint'),
			value: '',
			type: 'email',
			confirmLabel: t('chat.close'),
			required: false
		});
		if (to === null) return;
		await run(async () => {
			const out = await closeConversation(id, to.trim() || undefined);
			if (out.transcript_queued) toast.info(t('chat.transcript_queued', { address: to.trim() }));
			const { transcript_queued: _queued, ...rest } = out;
			return rest;
		}, t('chat.closed_done'));
	}

	async function leave() {
		const id = c.id;
		const ok = await confirm({
			title: t('chat.leave_title', { title: c.title }),
			message: t('chat.leave_text'),
			confirmLabel: t('chat.leave'),
			danger: true
		});
		if (!ok) return;
		busy = true;
		try {
			await removeMember(id, me);
			toast.success(t('chat.left'));
			ongone(id);
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('chat.action_failed'));
		} finally {
			busy = false;
		}
	}

	async function remove() {
		const id = c.id;
		const ok = await confirm({
			title: t('chat.delete_title', { title: c.title }),
			message: t('chat.delete_text'),
			confirmLabel: t('chat.delete'),
			danger: true
		});
		if (!ok) return;
		busy = true;
		try {
			await deleteConversation(id);
			toast.success(t('chat.deleted'));
			ongone(id);
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('chat.action_failed'));
		} finally {
			busy = false;
		}
	}
</script>

<header class="conversation-head">
	{#if back}<IconButton icon="arrow_back" label={t('chat.back_to_list')} onclick={back} />{/if}
	{#if c.kind === 'direct' && c.peer}<Avatar
			user={{ id: c.peer.id, display_name: c.peer.name }}
			size="md"
		/>{/if}
	<div class="titles">
		<h2 id="conversation-title">{conversationTitle(c)}</h2>
		<p class="sub">
			{#if c.kind === 'external' && STATE_KEY[c.state]}<Status
					tone={STATE_TONE[c.state] ?? 'neutral'}
					label={t(STATE_KEY[c.state] ?? '')}
				/>{/if}
			{#if sub}<span>{sub}</span>{/if}
			{#if c.contact?.opted_out}<span class="opted-out">{t('chat.contact_opted_out')}</span>{/if}
			{#if archived && c.kind !== 'external'}<span>{t('chat.team_archived')}</span>{/if}
		</p>
	</div>
	<div class="actions">
		{#if c.can.take}
			<Button
				variant={c.can.write ? 'secondary' : 'primary'}
				icon="check"
				{busy}
				onclick={() => void run(() => takeConversation(c.id), t('chat.taken'))}>{t('chat.take')}</Button
			>
		{/if}
		{#if c.can.decline}
			<Button variant="secondary" icon="close" {busy} onclick={() => void decline()}
				>{t('chat.decline')}</Button
			>
		{/if}
		{#if true}
			<MenuButton label={t('chat.conversation_actions')} kebab align="end">
				{#if c.kind === 'group' || c.kind === 'department'}
					<MenuItem icon="group" onselect={onmembers}>{t('chat.members')}</MenuItem>
				{/if}
				{#if c.channel === 'web'}
					<MenuItem icon="person" haspopup="dialog" onselect={() => (showVisitor = true)}
						>{t('live_chat.facts_label')}</MenuItem
					>
				{/if}
				{#if c.kind === 'group' && c.can.manage}
					<MenuItem icon="drive_file_rename_outline" haspopup="dialog" onselect={() => void rename()}
						>{t('chat.rename_ellipsis')}</MenuItem
					>
				{/if}
				<MenuItem
					icon={c.muted ? 'volume_up' : 'volume_off'}
					onselect={() =>
						void run(
							() => updateConversation(c.id, { muted: !c.muted }),
							c.muted ? t('chat.unmuted') : t('chat.muted')
						)}>{c.muted ? t('chat.unmute') : t('chat.mute')}</MenuItem
				>
				{#if c.can.transfer}
					<MenuItem icon="swap_horiz" haspopup="dialog" onselect={ontransfer}
						>{t('chat.transfer_ellipsis')}</MenuItem
					>
				{/if}
				{#if c.can.close}
					<MenuItem icon="task_alt" haspopup="dialog" onselect={() => void close()}
						>{t('chat.close_ellipsis')}</MenuItem
					>
				{/if}
				{#if c.can.reopen}
					<MenuItem
						icon="replay"
						onselect={() => void run(() => reopenConversation(c.id), t('chat.reopened'))}
						>{t('chat.reopen')}</MenuItem
					>
				{/if}
				<MenuItem icon="download" href={exportAddress(c.id, 'text')} download
					>{t('chat.export_text')}</MenuItem
				>
				<MenuItem icon="download" href={exportAddress(c.id, 'json')} download
					>{t('chat.export_json')}</MenuItem
				>
				{#if c.can.leave || c.can.delete}
					<MenuDivider />
					{#if c.can.leave}
						<MenuItem icon="logout" danger haspopup="dialog" onselect={() => void leave()}
							>{t('chat.leave_ellipsis')}</MenuItem
						>
					{/if}
					{#if c.can.delete}
						<MenuItem icon="delete" danger haspopup="dialog" onselect={() => void remove()}
							>{t('chat.delete_ellipsis')}</MenuItem
						>
					{/if}
				{/if}
			</MenuButton>
		{/if}
	</div>
</header>

{#if showVisitor}
	<ConversationVisitorSheet conversationId={c.id} onclose={() => (showVisitor = false)} />
{/if}

<style>
	.conversation-head {
		display: flex;
		align-items: center;
		gap: var(--space-2);
		padding: var(--space-3);
		border-bottom: 1px solid var(--rule);
	}
	.titles {
		flex: 1;
		min-width: 0;
	}
	h2 {
		margin: 0;
		font-size: var(--text-lg);
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.sub {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
		margin: 0;
		font-size: var(--text-sm);
		color: var(--text-muted);
	}
	.opted-out {
		color: var(--warning);
	}
	.actions {
		display: flex;
		align-items: center;
		gap: var(--space-2);
	}
</style>
