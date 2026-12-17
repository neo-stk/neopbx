<!--
  One message of a thread: the author and time when a group of messages
  starts, the message it answers, the text with the names it mentions, its
  files (pictures inline), whether it was changed, and on a conversation
  with a contact how far it got. A system line is one quiet sentence. The
  row menu holds Reply, Edit and Delete as far as the reader may.
-->
<script lang="ts">
	import { fileAddress, type ChatMessage } from '#lib/api/chat.ts';
	import { formatBytes } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Avatar from '#lib/ui/Avatar.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Time from '#lib/ui/Time.svelte';
	import { authorAvatar, DELIVERY_KEY, isPicture, mentionsMe, systemText } from './logic.ts';

	interface Props {
		message: ChatMessage;
		/** The signed-in account */
		me: string;
		/** The first message of a group: shows the author and time */
		head: boolean;
		/** The author's avatar at the head of a group (not in a direct conversation, whose header shows the person) */
		avatar?: boolean;
		edit: boolean;
		remove: boolean;
		reply: boolean;
		/** Readers who have read up to this message (a direct conversation shows "Seen") */
		seen?: boolean;
		onreply?: () => void;
		onedit?: () => void;
		ondelete?: () => void;
	}

	let {
		message: m,
		me,
		head,
		avatar = false,
		edit,
		remove,
		reply,
		seen = false,
		onreply,
		onedit,
		ondelete
	}: Props = $props();

	const own = $derived(m.author.kind === 'account' && m.author.id === me);
	const pending = $derived(m.id.startsWith('pending-'));
	const named = $derived(mentionsMe(m, me));
	const author = $derived(own ? t('chat.you') : m.author.name || t('chat.someone'));

	/** The text in parts, with the @names it mentions marked */
	const parts = $derived.by(() => {
		if (!m.mentions.length) return [{ text: m.body, mention: false }];
		const names = new Set(m.mentions.map((x) => x.username.toLowerCase()));
		const out: { text: string; mention: boolean }[] = [];
		const re = /@([A-Za-z0-9][A-Za-z0-9._-]{0,63})/g;
		let last = 0;
		for (const hit of m.body.matchAll(re)) {
			const name = (hit[1] ?? '').replace(/\.+$/, '');
			if (!names.has(name.toLowerCase())) continue;
			const at = hit.index ?? 0;
			if (at > last) out.push({ text: m.body.slice(last, at), mention: false });
			out.push({ text: '@' + name, mention: true });
			last = at + 1 + name.length;
		}
		if (last < m.body.length) out.push({ text: m.body.slice(last), mention: false });
		return out;
	});
	const menu = $derived(!pending && !m.deleted && (reply || edit || remove));
</script>

{#if m.system}
	<li class="msg system" data-id={m.id}>
		<span>{systemText(m.system, t)}</span>
		<Time value={m.created_at} kind="time" />
	</li>
{:else}
	<li class={['msg', own && 'own', head && 'head', named && 'named', pending && 'pending']} data-id={m.id}>
		{#if head}
			<div class="msg-head">
				{#if avatar}<Avatar user={authorAvatar(m.author)} />{/if}
				<span class="author">{author}</span>
				<Time value={m.created_at} kind="time" />
			</div>
		{/if}
		<div class="msg-body">
			{#if !head}<span class="sr-only">{author}</span>{/if}
			{#if m.reply_to}
				<blockquote class="reply-ref">
					<span class="reply-author">{m.reply_to.author_name}</span>
					<span class="reply-text">{m.reply_to.deleted ? t('chat.message_deleted') : m.reply_to.preview}</span
					>
				</blockquote>
			{/if}
			{#if m.deleted}
				<p class="text deleted">{t('chat.message_deleted')}</p>
			{:else}
				{#if m.body}
					<p class="text">
						{#each parts as p, i (i)}{#if p.mention}<strong class="mention">{p.text}</strong
								>{:else}{p.text}{/if}{/each}
					</p>
				{/if}
				{#if m.attachments.length}
					<ul class="files">
						{#each m.attachments as f (f.id)}
							<li>
								{#if isPicture(f.media_type)}
									<a href={fileAddress(f)} target="_blank" rel="noopener noreferrer" class="picture">
										<img
											src={fileAddress(f)}
											alt={f.name}
											width={f.width ?? undefined}
											height={f.height ?? undefined}
											loading="lazy"
										/>
									</a>
								{:else}
									<a href={fileAddress(f)} download={f.name} class="file">
										<Icon name="description" />
										<span class="file-name">{f.name}</span>
										<span class="file-size">{formatBytes(f.size_bytes)}</span>
									</a>
								{/if}
							</li>
						{/each}
					</ul>
				{/if}
			{/if}
			<div class="meta">
				{#if !head}<Time value={m.created_at} kind="time" />{/if}
				{#if m.edited_at && !m.deleted}<span>{t('chat.edited')}</span>{/if}
				{#if pending}<span>{t('chat.sending')}</span>{/if}
				{#if m.delivery && !pending}
					<span class={['delivery', m.delivery === 'failed' && 'failed']}
						>{t(DELIVERY_KEY[m.delivery] ?? '')}</span
					>
				{/if}
				{#if seen}<span>{t('chat.seen')}</span>{/if}
			</div>
		</div>
		{#if menu}
			<div class="msg-menu">
				<MenuButton label={t('chat.message_actions')} kebab align="end">
					{#if reply}<MenuItem icon="reply" onselect={onreply}>{t('chat.reply')}</MenuItem>{/if}
					{#if edit}<MenuItem icon="edit" onselect={onedit}>{t('chat.edit')}</MenuItem>{/if}
					{#if remove}<MenuItem icon="delete" danger onselect={ondelete}>{t('chat.delete_message')}</MenuItem
						>{/if}
				</MenuButton>
			</div>
		{/if}
	</li>
{/if}

<style>
	.msg {
		position: relative;
		display: grid;
		grid-template-columns: minmax(0, 1fr) auto;
		gap: 0 var(--space-2);
		padding: 2px var(--space-3);
		list-style: none;
	}
	.msg.head {
		margin-top: var(--space-3);
	}
	.msg:hover,
	.msg:focus-within {
		background: var(--hover);
	}
	.msg.pending {
		opacity: 0.7;
	}
	.msg-head {
		grid-column: 1;
		display: flex;
		align-items: center;
		gap: var(--space-2);
		font-size: var(--text-sm);
		color: var(--text-muted);
	}
	.author {
		font-weight: var(--strong);
		color: var(--text);
	}
	.msg-body {
		grid-column: 1;
		min-width: 0;
	}
	.msg-menu {
		grid-column: 2;
		grid-row: 1 / span 2;
		align-self: start;
	}
	.text {
		margin: 0;
		max-width: var(--measure);
		white-space: pre-wrap;
		overflow-wrap: anywhere;
	}
	.text.deleted {
		color: var(--text-muted);
		font-style: italic;
	}
	.mention {
		color: var(--accent);
	}
	.reply-ref {
		display: flex;
		flex-direction: column;
		margin: var(--space-1) 0;
		padding-inline-start: var(--space-2);
		border-inline-start: 1px solid var(--border);
		font-size: var(--text-sm);
		color: var(--text-muted);
	}
	.reply-author {
		font-weight: var(--strong);
	}
	.reply-text {
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.files {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
		margin: var(--space-1) 0 0;
		padding: 0;
		list-style: none;
	}
	.picture img {
		display: block;
		max-width: min(320px, 100%);
		max-height: 240px;
		width: auto;
		height: auto;
		border: 1px solid var(--rule);
		border-radius: var(--radius);
	}
	.file {
		display: inline-flex;
		align-items: center;
		gap: var(--space-2);
		min-height: 44px;
		padding: var(--space-1) var(--space-3);
		border: 1px solid var(--rule);
		border-radius: var(--radius);
		color: var(--text);
		text-decoration: none;
	}
	.file:hover {
		background: var(--hover);
	}
	.file-size {
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.meta {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
		font-size: var(--text-xs);
		color: var(--text-muted);
	}
	.meta:empty {
		display: none;
	}
	.delivery.failed {
		color: var(--danger);
	}
	.system {
		display: flex;
		flex-wrap: wrap;
		justify-content: center;
		gap: var(--space-2);
		margin: var(--space-3) 0;
		font-size: var(--text-sm);
		color: var(--text-muted);
	}
</style>
