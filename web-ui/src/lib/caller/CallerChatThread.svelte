<!--
  One conversation in the caller's Quiet design: header with person or group
  title, live presence or subtitle, round Call button and actions sheet;
  day-grouped message bubbles (incoming on --np-fill, outgoing outlined on
  --np-bg); and a compact Quiet composer at the bottom. A chat a queue
  offers the reader shows Take and Decline. A website visitor's
  conversation (channel "web") shows who the visitor is from the actions.
  Whoever draws it keys it by the open chat: the draft and a file that
  arrives late belong to the chat they were made in.
-->
<script lang="ts">
	import { tick } from 'svelte';
	import {
		closeConversation,
		declineConversation,
		deleteConversation,
		fileAddress,
		listPeople,
		reopenConversation,
		removeMember,
		takeConversation,
		updateConversation,
		uploadFile,
		type ChatFile,
		type ChatMessage
	} from '#lib/api/chat.ts';
	import { conversationVisitor, type Visitor } from '#lib/api/livechat.ts';
	import { dayBreaks, DELIVERY_KEY, startsGroup, STATE_KEY, systemText } from '#lib/chat/logic.ts';
	import VisitorFacts from '#lib/livechat/VisitorFacts.svelte';
	import { dayKey, formatBytes, formatNumber, formatPhone, formatTime } from '#lib/i18n/format.ts';
	import { joinParts } from '#lib/i18n/parts.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import { caller } from '#lib/webcaller/caller.svelte.ts';
	import Btn from './Btn.svelte';
	import { callerChatTitle, formatIfPhone, phonebookEntryOf } from './chat-peer.ts';
	import { bookVersion } from './contacts.svelte.ts';
	import Glyph from './Glyph.svelte';
	import LineRow from './LineRow.svelte';
	import ListState from './ListState.svelte';
	import PresenceMark from './PresenceMark.svelte';
	import Sheet from './Sheet.svelte';
	import { callerChat } from './chat.svelte.ts';
	import { canCall } from './handover.ts';
	import { colleagueParty, numberParty } from './party.ts';
	import { presenceOf } from './people.ts';
	import { ui } from './ui.svelte.ts';
	import { viewport } from './viewport.svelte.ts';
	import { dayWord } from './when.ts';

	/** The list has made room for the conversation: Back leads to it */
	const alone = $derived(!viewport.panes);

	const chat = callerChat.state;
	const c = $derived(chat.current);
	const title = $derived(
		c ? callerChatTitle(c, (n) => (bookName && n === smsAddress ? bookName : caller.nameOf(n))) : ''
	);
	const externalNumber = $derived(
		c?.kind === 'external' && c.channel === 'sms' && c.contact?.address ? formatPhone(c.contact.address) : ''
	);
	const externalSubtitle = $derived(
		c?.kind === 'external'
			? joinParts([
					externalNumber && externalNumber !== title ? externalNumber : '',
					t(STATE_KEY[c.state] ?? 'chat.state.active'),
					c.assignee ? t('chat.taken_by', { name: c.assignee.name }) : '',
					c.state !== 'waiting'
						? ''
						: c.offered_to_me
							? t('chat.offered_to_you')
							: c.offered_to
								? t('chat.offered_to', { name: c.offered_to.name })
								: ''
				])
			: ''
	);
	const me = $derived(session.raw?.user.id ?? '');
	// Resolve direct chat peer's extension so we show live presence and a Call button
	// (by value: every message and read mark replaces the conversation, and none of them asks again)
	const peerId = $derived(c?.kind === 'direct' ? (c.peer?.id ?? '') : '');
	const peerName = $derived(c?.kind === 'direct' ? (c.peer?.name ?? '') : '');
	const peerSearch = $derived(c?.kind === 'direct' ? c.peer?.username || peerName : '');
	let listedExtension = $state('');
	$effect(() => {
		const id = peerId;
		listedExtension = '';
		if (!id) return;
		const ac = new AbortController();
		listPeople(peerSearch, ac.signal)
			.then((res) => {
				if (ac.signal.aborted) return;
				listedExtension = res.items.find((p) => p.id === id)?.extension ?? '';
			})
			.catch(() => undefined);
		return () => ac.abort();
	});
	const peerExtension = $derived(
		listedExtension || (peerId && caller.colleagues.find((x) => x.name === peerName)?.number) || null
	);

	const peerColleague = $derived(
		peerExtension ? (caller.colleagues.find((x) => x.number === peerExtension) ?? null) : null
	);
	const peerPresence = $derived(peerColleague ? presenceOf(peerColleague) : null);

	// An SMS number: named from the phonebook, and added to it from here when it is not in one (#518)
	const smsAddress = $derived(
		c?.kind === 'external' && c.channel === 'sms' ? (c.contact?.address ?? '') : ''
	);
	let bookChecked = $state(false);
	let bookName = $state('');
	$effect(() => {
		void bookVersion.at;
		const num = smsAddress;
		bookChecked = false;
		bookName = '';
		if (!num) return;
		const ac = new AbortController();
		phonebookEntryOf(num, ac.signal)
			.then((entry) => {
				if (ac.signal.aborted) return;
				bookName = entry?.display_name ?? '';
				bookChecked = true;
			})
			.catch(() => undefined);
		return () => ac.abort();
	});
	const canAddContact = $derived(!!smsAddress && bookChecked && !bookName);
	/** The page of the one other side: a colleague, or who writes from a number */
	const party = $derived(
		peerColleague
			? colleagueParty(peerColleague)
			: smsAddress
				? numberParty(smsAddress, bookName || (c?.contact?.name ?? ''))
				: null
	);

	const callNumber = $derived.by(() => {
		if (!c) return '';
		if (c.kind === 'direct') return peerExtension ?? '';
		if (c.kind === 'external' && c.channel === 'sms' && c.contact?.address) return c.contact.address;
		return '';
	});

	const breaks = $derived(dayBreaks(chat.messages, dayKey));

	const typingText = $derived.by(() => {
		const now = Date.now();
		const names = [...chat.typing.values()].filter((x) => x.until > now).map((x) => x.name);
		if (names.length === 0) return '';
		if (names.length === 1) return t('chat.typing_one', { name: names[0] ?? '' });
		return t('chat.typing_many', { count: formatNumber(names.length) });
	});

	// Auto-scroll to bottom when opening a conversation or when new messages arrive
	let scroller = $state<HTMLElement | null>(null);
	let lastConvId = '';
	let lastMsgId = '';
	$effect(() => {
		const convId = c?.id ?? '';
		const newest = chat.messages.at(-1)?.id ?? '';
		if (convId !== lastConvId || newest !== lastMsgId) {
			lastConvId = convId;
			lastMsgId = newest;
			void tick().then(() => {
				if (scroller) scroller.scrollTop = scroller.scrollHeight;
			});
		}
	});

	// Composer state
	let draft = $state('');
	let attached = $state.raw<ChatFile[]>([]);
	let sending = $state(false);
	let uploading = $state(false);
	let sendError = $state('');
	let fileInput = $state<HTMLInputElement | null>(null);

	const canSend = $derived(
		Boolean(c?.can.write) && !sending && !uploading && (draft.trim().length > 0 || attached.length > 0)
	);

	async function send() {
		if (!c || !canSend) return;
		const sent = draft;
		const body = sent.trim();
		const file_ids = attached.map((f) => f.id);
		sending = true;
		sendError = '';
		try {
			await chat.send({ body, file_ids: file_ids.length ? file_ids : undefined });
			// What was written or attached meanwhile stays for the next message
			if (draft.startsWith(sent)) draft = draft.slice(sent.length);
			attached = attached.filter((f) => !file_ids.includes(f.id));
		} catch (err) {
			sendError = err instanceof Error && err.message ? err.message : t('chat.send_failed');
		} finally {
			sending = false;
		}
	}

	async function pickFiles() {
		const list = fileInput?.files;
		if (!list?.length) return;
		uploading = true;
		sendError = '';
		try {
			const added: ChatFile[] = [];
			for (const f of Array.from(list)) added.push(await uploadFile(f));
			attached = [...attached, ...added];
		} catch (err) {
			sendError = err instanceof Error && err.message ? err.message : t('chat.upload_failed');
		} finally {
			if (fileInput) fileInput.value = '';
			uploading = false;
		}
	}

	// The website visitor of a conversation on the channel "web"
	let visitorOpen = $state(false);
	let visitor = $state.raw<Visitor | null>(null);
	let visitorError = $state('');

	async function showVisitor() {
		if (!c) return;
		actionsOpen = false;
		visitorOpen = true;
		visitor = null;
		visitorError = '';
		const id = c.id;
		try {
			const v = await conversationVisitor(id);
			if (c?.id === id) visitor = v;
		} catch (err) {
			visitorError = err instanceof Error && err.message ? err.message : t('live_chat.visitor_failed');
		}
	}

	// Actions sheet & confirmation sheet
	let actionsOpen = $state(false);
	let actionsAnchor = $state<HTMLElement | null>(null);
	let confirmKind = $state<'close' | 'leave' | 'delete' | null>(null);
	let actionBusy = $state(false);

	async function toggleMute() {
		if (!c) return;
		actionsOpen = false;
		try {
			const next = await updateConversation(c.id, { muted: !c.muted });
			chat.replace(next);
			ui.say(next.muted ? t('chat.muted') : t('chat.unmuted'));
		} catch (err) {
			ui.say(err instanceof Error && err.message ? err.message : t('chat.action_failed'));
		}
	}

	async function doTake() {
		if (!c) return;
		actionsOpen = false;
		try {
			const next = await takeConversation(c.id);
			chat.replace(next);
			ui.say(t('chat.taken'));
		} catch (err) {
			ui.say(err instanceof Error && err.message ? err.message : t('chat.action_failed'));
		}
	}

	/** Hands a chat the queue offers on to the next agent; it leaves the list, as in the console */
	async function doDecline() {
		if (!c) return;
		const id = c.id;
		actionsOpen = false;
		try {
			const next = await declineConversation(id);
			ui.say(t('chat.declined'));
			if (next.can.write) chat.replace(next);
			else callerChat.gone(id);
		} catch (err) {
			ui.say(err instanceof Error && err.message ? err.message : t('chat.action_failed'));
		}
	}

	async function doReopen() {
		if (!c) return;
		actionsOpen = false;
		try {
			const next = await reopenConversation(c.id);
			chat.replace(next);
			ui.say(t('chat.reopened'));
		} catch (err) {
			ui.say(err instanceof Error && err.message ? err.message : t('chat.action_failed'));
		}
	}

	async function runConfirm() {
		if (!c || !confirmKind || actionBusy) return;
		const id = c.id;
		const what = confirmKind;
		actionBusy = true;
		try {
			if (what === 'close') {
				const next = await closeConversation(id);
				chat.replace(next);
				ui.say(t('chat.closed_done'));
			} else if (what === 'leave') {
				await removeMember(id, me);
				ui.say(t('chat.left'));
				callerChat.gone(id);
			} else if (what === 'delete') {
				await deleteConversation(id);
				ui.say(t('chat.deleted'));
				callerChat.gone(id);
			}
			confirmKind = null;
		} catch (err) {
			ui.say(err instanceof Error && err.message ? err.message : t('chat.action_failed'));
		} finally {
			actionBusy = false;
		}
	}

	function isMine(m: ChatMessage): boolean {
		return m.author.kind === 'account' && m.author.id === me;
	}

	function isImage(f: ChatFile): boolean {
		return f.media_type.startsWith('image/');
	}
</script>

{#snippet takeOrDecline()}
	{#if c && (c.can.take || c.can.decline)}
		<div class="banner-actions">
			{#if c.can.take}
				<Btn variant="primary" onclick={() => void doTake()}>{t('chat.take')}</Btn>
			{/if}
			{#if c.can.decline}
				<Btn onclick={() => void doDecline()}>{t('chat.decline')}</Btn>
			{/if}
		</div>
	{/if}
{/snippet}

<section class="np-chat-thread" aria-label={c ? title : t('chat.no_conversation')}>
	{#if c}
		<header class="head">
			{#if alone}
				<button
					type="button"
					class="icon-btn"
					aria-label={t('chat.back_to_list')}
					onclick={() => callerChat.open(null)}
				>
					<Glyph name="back" size={20} />
				</button>
			{/if}
			<div class="title-col">
				<h2>
					{#if party}
						<button type="button" class="who" onclick={() => ui.open(party)}>{title}</button>
					{:else}{title}{/if}
				</h2>
				{#if peerPresence}
					<p class="sub">
						<PresenceMark mark={peerPresence.mark} />
						<span>{t(peerPresence.key)}</span>
					</p>
				{:else if c.kind === 'group' || c.kind === 'department'}
					<p class="sub">{t('chat.members_count', { count: formatNumber(c.member_count) })}</p>
				{:else if c.kind === 'external'}
					<p class="sub">{externalSubtitle}</p>
				{/if}
			</div>
			<div class="head-actions">
				{#if callNumber}
					<button
						type="button"
						class="call-btn"
						disabled={!canCall()}
						aria-label={t('webcaller.favourites.call_name', { name: title })}
						onclick={() => void ui.dial(callNumber)}
					>
						<Glyph name="call" size={20} />
					</button>
				{/if}
				<button
					type="button"
					class="icon-btn"
					aria-label={t('chat.conversation_actions')}
					aria-haspopup="dialog"
					onclick={(e) => {
						actionsAnchor = e.currentTarget;
						actionsOpen = true;
					}}
				>
					<Glyph name="more" size={20} />
				</button>
			</div>
		</header>

		<!-- The thread scrolls when it is long: a keyboard must reach it (#810) -->
		<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
		<div
			class="scroll"
			bind:this={scroller}
			tabindex="0"
			role="region"
			aria-label={t('chat.messages_label', { title })}
		>
			{#if chat.threadLoading && chat.messages.length === 0}
				<ListState state="loading" />
			{:else if chat.threadError && chat.messages.length === 0}
				<ListState
					state="error"
					message={chat.threadError}
					onretry={() => void chat.select(c.id, t('chat.load_failed'))}
				/>
			{:else}
				{#if chat.hasMore}
					<div class="older">
						<Btn onclick={() => void chat.loadOlder(t('chat.load_failed'))}>{t('chat.load_older')}</Btn>
					</div>
				{/if}
				{#if chat.messages.length === 0}
					<p class="empty">{t('chat.no_messages')}</p>
				{:else}
					<ol class="messages" aria-label={t('chat.messages_label', { title })}>
						{#each chat.messages as m, i (m.id)}
							{@const prev = chat.messages[i - 1]}
							{@const mine = isMine(m)}
							{@const showAuthor =
								!mine &&
								c.kind !== 'direct' &&
								!(c.kind === 'external' && m.author.kind === 'contact') &&
								startsGroup(prev, m)}
							{@const deliveryKey = m.delivery ? DELIVERY_KEY[m.delivery] : undefined}
							{#if breaks.has(m.id)}
								<li class="day" aria-hidden="true">{dayWord(m.created_at)}</li>
							{/if}
							{#if m.system}
								<li class="sys">{systemText(m.system, t)}</li>
							{:else}
								<li class={['msg', mine ? 'mine' : 'theirs', m.id.startsWith('pending-') && 'pending']}>
									{#if showAuthor && m.author.name}
										<span class="author">{formatIfPhone(m.author.name)}</span>
									{/if}
									<div class="bubble">
										{#if m.deleted}
											<p class="body deleted">{t('chat.message_deleted')}</p>
										{:else}
											{#if m.body}
												<p class="body">{m.body}</p>
											{/if}
											{#if m.attachments.length > 0}
												<div class="files">
													{#each m.attachments as f (f.id)}
														{#if isImage(f)}
															<a
																href={fileAddress(f)}
																target="_blank"
																rel="noopener noreferrer"
																class="img-link"
															>
																<img src={fileAddress(f)} alt={f.name} loading="lazy" />
															</a>
														{:else}
															<a href={fileAddress(f)} download={f.name} class="file-link">
																<Glyph name="attach" size={16} />
																<span>{f.name}</span>
																<span class="size">{formatBytes(f.size_bytes)}</span>
															</a>
														{/if}
													{/each}
												</div>
											{/if}
										{/if}
										<div class="stamp">
											{#if m.edited_at && !m.deleted}<span>{t('chat.edited')}</span>{/if}
											{#if deliveryKey}
												<span>{t(deliveryKey)}</span>
											{/if}
											<time datetime={m.created_at}>{formatTime(m.created_at)}</time>
										</div>
									</div>
								</li>
							{/if}
						{/each}
					</ol>
				{/if}
			{/if}
		</div>

		{#if typingText}
			<p class="typing" role="status">{typingText}</p>
		{/if}

		{#if c.state === 'closed'}
			<div class="banner">
				<p>{t('chat.closed_notice')}</p>
				{#if c.can.reopen}
					<Btn onclick={() => void doReopen()}>{t('chat.reopen')}</Btn>
				{/if}
			</div>
		{:else if !c.can.write}
			<div class="banner">
				<p>{t('chat.read_only_notice')}</p>
				{@render takeOrDecline()}
			</div>
		{:else}
			<!-- A waiting chat the reader may answer: answering takes it, Take and Decline stay at hand -->
			{#if c.state === 'waiting' && (c.can.take || c.can.decline)}
				<div class="banner offer">{@render takeOrDecline()}</div>
			{/if}
			<form
				class="composer"
				onsubmit={(e) => {
					e.preventDefault();
					void send();
				}}
			>
				{#if attached.length > 0}
					<ul class="attached" aria-label={t('chat.attached_files')}>
						{#each attached as f (f.id)}
							<li>
								<span class="fname">{f.name}</span>
								<button
									type="button"
									class="rm"
									aria-label={t('chat.remove_file', { name: f.name })}
									onclick={() => (attached = attached.filter((x) => x.id !== f.id))}
								>
									<Glyph name="close" size={16} />
								</button>
							</li>
						{/each}
					</ul>
				{/if}
				{#if sendError}<p class="err" role="alert">{sendError}</p>{/if}
				<div class="compose-row">
					{#if c.kind !== 'external' && callerChat.accept}
						<input
							bind:this={fileInput}
							type="file"
							class="sr-only"
							tabindex="-1"
							aria-label={t('chat.attach')}
							multiple
							accept={callerChat.accept}
							onchange={() => void pickFiles()}
						/>
						<button
							type="button"
							class="icon-btn"
							disabled={uploading}
							aria-label={t('chat.attach')}
							onclick={() => fileInput?.click()}
						>
							<Glyph name="attach" size={20} />
						</button>
					{/if}
					<textarea
						bind:value={draft}
						rows="1"
						placeholder={t('caller.chat.write')}
						aria-label={t('chat.message_to', { title })}
						oninput={() => chat.typed()}
						onkeydown={(e) => {
							if (e.key === 'Enter' && !e.shiftKey) {
								e.preventDefault();
								void send();
							}
						}}></textarea>
					<button type="submit" class="send-btn" disabled={!canSend} aria-label={t('chat.send')}>
						<Glyph name="send" size={20} />
					</button>
				</div>
			</form>
		{/if}
	{:else if chat.threadError}
		<div class="pad">
			<ListState
				state="error"
				message={chat.threadError}
				onretry={() => void chat.select(chat.selectedId, t('chat.load_failed'))}
			/>
		</div>
	{:else if chat.threadLoading}
		<div class="pad"><ListState state="loading" /></div>
	{:else}
		<p class="empty">{t('chat.pick')}</p>
	{/if}
</section>

<Sheet
	open={actionsOpen && c !== null}
	title={t('chat.conversation_actions')}
	kind="chat-actions"
	mode={viewport.sheetMode}
	anchor={actionsAnchor}
	onclose={() => (actionsOpen = false)}
>
	{#if c}
		{#if c.channel === 'web'}
			<LineRow label={t('live_chat.facts_label')} glyph="contacts" onclick={() => void showVisitor()} />
		{/if}
		{#if canAddContact}
			<LineRow
				label={t('caller.recent.add_contact')}
				glyph="person_add"
				haspopup
				onclick={() => {
					actionsOpen = false;
					if (party) ui.open(party, true);
				}}
			/>
		{/if}
		<LineRow
			label={c.muted ? t('chat.unmute') : t('chat.mute')}
			glyph={c.muted ? 'bell' : 'bell_off'}
			onclick={() => void toggleMute()}
		/>
		{#if c.can.take}
			<LineRow label={t('chat.take')} glyph="check" onclick={() => void doTake()} />
		{/if}
		{#if c.can.decline}
			<LineRow label={t('chat.decline')} glyph="close" onclick={() => void doDecline()} />
		{/if}
		{#if c.can.close}
			<LineRow
				label={t('chat.close_ellipsis')}
				glyph="check"
				onclick={() => {
					actionsOpen = false;
					confirmKind = 'close';
				}}
			/>
		{/if}
		{#if c.can.reopen}
			<LineRow label={t('chat.reopen')} glyph="redial" onclick={() => void doReopen()} />
		{/if}
		{#if c.can.leave}
			<LineRow
				label={t('chat.leave_ellipsis')}
				glyph="close"
				onclick={() => {
					actionsOpen = false;
					confirmKind = 'leave';
				}}
			/>
		{/if}
		{#if c.can.delete}
			<LineRow
				label={t('chat.delete_ellipsis')}
				glyph="trash"
				onclick={() => {
					actionsOpen = false;
					confirmKind = 'delete';
				}}
			/>
		{/if}
	{/if}
</Sheet>

<Sheet
	open={visitorOpen && c !== null}
	title={visitor?.name || t('live_chat.facts_label')}
	kind="chat-visitor"
	mode={viewport.sheetMode}
	onclose={() => (visitorOpen = false)}
>
	{#if visitor}
		<div class="visitor-facts"><VisitorFacts {visitor} /></div>
	{:else if visitorError}
		<ListState state="error" message={visitorError} onretry={() => void showVisitor()} />
	{:else}
		<ListState state="loading" />
	{/if}
</Sheet>

{#snippet confirmFoot()}
	<Btn onclick={() => (confirmKind = null)}>{t('actions.cancel')}</Btn>
	<Btn variant="primary" disabled={actionBusy} onclick={() => void runConfirm()}>
		{confirmKind === 'close' ? t('chat.close') : confirmKind === 'leave' ? t('chat.leave') : t('chat.delete')}
	</Btn>
{/snippet}

<Sheet
	open={confirmKind !== null && c !== null}
	title={c
		? confirmKind === 'close'
			? t('chat.close_title', { title })
			: confirmKind === 'leave'
				? t('chat.leave_title', { title })
				: t('chat.delete_title', { title })
		: ''}
	kind="chat-confirm"
	mode={viewport.sheetMode}
	onclose={() => (confirmKind = null)}
	foot={confirmFoot}
>
	<p class="confirm-copy">
		{confirmKind === 'close'
			? t('chat.close_text')
			: confirmKind === 'leave'
				? t('chat.leave_text')
				: t('chat.delete_text')}
	</p>
</Sheet>

<style>
	/* The sheet is narrow: each label above its value, as on a phone */
	.visitor-facts :global(.facts) {
		grid-template-columns: minmax(0, 1fr);
		margin: 0;
	}
	.visitor-facts :global(.facts > dt) {
		min-height: 0;
		padding-bottom: 0;
		border-bottom: 0;
		font-size: var(--text-sm);
	}
	.visitor-facts :global(.facts > dd) {
		padding-top: var(--space-1);
	}
	.np-chat-thread {
		display: flex;
		flex: 1 1 0;
		flex-direction: column;
		height: 100%;
		min-height: 0;
		background: var(--np-bg);
	}
	.head {
		display: flex;
		flex: none;
		align-items: center;
		gap: var(--np-space-2);
		min-height: 72px;
		padding: var(--np-space-3) var(--np-space-4);
		border-bottom: 1px solid var(--np-line);
	}
	.who {
		max-width: 100%;
		padding: 0;
		overflow: hidden;
		border: 0;
		background: none;
		color: inherit;
		font: inherit;
		letter-spacing: inherit;
		text-overflow: ellipsis;
		white-space: nowrap;
		unicode-bidi: plaintext;
		cursor: pointer;
	}
	.who:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: 2px;
	}
	@media (hover: hover) {
		.who:hover {
			text-decoration: underline;
			text-decoration-thickness: 1px;
			text-underline-offset: 4px;
		}
	}
	.title-col {
		flex: 1;
		min-width: 0;
	}
	h2 {
		margin: 0;
		overflow: hidden;
		font: 500 var(--np-size-4) / var(--np-line-4) var(--np-font-display);
		letter-spacing: -0.02em;
		text-overflow: ellipsis;
		white-space: nowrap;
		text-align: var(--np-start);
		unicode-bidi: plaintext;
	}
	.sub {
		display: flex;
		align-items: center;
		gap: 6px;
		margin: 2px 0 0;
		color: var(--np-ink-2);
		font-size: var(--np-size-2);
		line-height: var(--np-line-2);
	}
	.head-actions {
		display: flex;
		flex: none;
		align-items: center;
		gap: var(--np-space-1);
	}
	.call-btn,
	.send-btn {
		display: inline-grid;
		flex: none;
		place-items: center;
		width: var(--np-touch);
		height: var(--np-touch);
		padding: 0;
		border: 1px solid var(--np-line-strong);
		border-radius: var(--np-radius-round);
		background: none;
		color: var(--np-ink);
		cursor: pointer;
	}
	.call-btn:hover:not(:disabled),
	.send-btn:hover:not(:disabled) {
		background: var(--np-hover);
	}
	.call-btn:disabled,
	.send-btn:disabled {
		opacity: 0.4;
		cursor: default;
	}
	.icon-btn {
		display: inline-grid;
		flex: none;
		place-items: center;
		width: var(--np-touch);
		height: var(--np-touch);
		padding: 0;
		border: 0;
		border-radius: var(--np-radius-round);
		background: none;
		color: var(--np-ink-2);
		cursor: pointer;
	}
	.icon-btn:hover:not(:disabled) {
		background: var(--np-hover);
		color: var(--np-ink);
	}
	.call-btn:focus-visible,
	.send-btn:focus-visible,
	.icon-btn:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: 2px;
	}
	.scroll {
		flex: 1 1 0;
		min-height: 0;
		padding: var(--np-space-4);
		overflow-y: auto;
		scrollbar-width: thin;
	}
	.scroll:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: -2px;
	}
	.older {
		display: flex;
		justify-content: center;
		margin-bottom: var(--np-space-4);
	}
	.messages {
		display: flex;
		flex-direction: column;
		gap: var(--np-space-3);
		margin: 0;
		padding: 0;
		list-style: none;
	}
	.day {
		margin: var(--np-space-2) 0;
		color: var(--np-ink-2);
		font-size: var(--np-size-1);
		text-align: center;
	}
	.sys {
		color: var(--np-ink-2);
		font-size: var(--np-size-1);
		text-align: center;
	}
	.msg {
		display: flex;
		flex-direction: column;
		max-width: 85%;
	}
	.msg.theirs {
		align-self: flex-start;
	}
	.msg.mine {
		align-self: flex-end;
	}
	.msg.pending {
		opacity: 0.7;
	}
	.author {
		margin: 0 0 2px var(--np-space-2);
		color: var(--np-ink-2);
		font-size: var(--np-size-1);
		font-weight: 500;
	}
	.bubble {
		padding: var(--np-space-3) var(--np-space-4);
		border-radius: var(--np-radius-l);
		background: var(--np-fill);
		color: var(--np-ink);
	}
	.msg.mine .bubble {
		border: 1px solid var(--np-line-strong);
		background: var(--np-bg);
	}
	.body {
		margin: 0;
		font-size: var(--np-size-2);
		line-height: var(--np-line-2);
		white-space: pre-wrap;
		overflow-wrap: anywhere;
		text-align: var(--np-start);
		unicode-bidi: plaintext;
	}
	.body.deleted {
		color: var(--np-ink-2);
		font-style: italic;
	}
	.files {
		display: flex;
		flex-direction: column;
		gap: var(--np-space-2);
		margin-top: var(--np-space-2);
	}
	.img-link img {
		display: block;
		max-width: 100%;
		max-height: 220px;
		border-radius: var(--np-radius-m);
	}
	.file-link {
		display: inline-flex;
		align-items: center;
		gap: var(--np-space-2);
		color: var(--np-ink);
		font-size: var(--np-size-2);
		text-decoration: none;
	}
	.file-link:hover {
		text-decoration: underline;
	}
	.size {
		color: var(--np-ink-2);
		font-size: var(--np-size-1);
	}
	.stamp {
		display: flex;
		justify-content: flex-end;
		gap: var(--np-space-2);
		margin-top: var(--np-space-1);
		color: var(--np-ink-2);
		font-size: var(--np-size-1);
		font-variant-numeric: var(--np-numbers);
	}
	.typing {
		flex: none;
		margin: 0;
		padding: 0 var(--np-space-4) var(--np-space-2);
		color: var(--np-ink-2);
		font-size: var(--np-size-1);
	}
	.banner {
		display: flex;
		flex: none;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: var(--np-space-2);
		padding: var(--np-space-3) var(--np-space-4);
		border-top: 1px solid var(--np-line);
		color: var(--np-ink-2);
		font-size: var(--np-size-2);
	}
	.banner p {
		margin: 0;
	}
	.banner-actions {
		display: flex;
		gap: var(--np-space-2);
	}
	.banner.offer {
		justify-content: flex-end;
	}
	.composer {
		flex: none;
		padding: var(--np-space-3) var(--np-space-4);
		border-top: 1px solid var(--np-line);
	}
	.compose-row {
		display: flex;
		align-items: flex-end;
		gap: var(--np-space-2);
	}
	textarea {
		flex: 1;
		min-width: 0;
		min-height: var(--np-touch);
		max-height: 120px;
		padding: 11px var(--np-space-3);
		border: 1px solid var(--np-line-strong);
		border-radius: var(--np-radius-m);
		background: var(--np-bg);
		color: var(--np-ink);
		font: inherit;
		line-height: var(--np-line-2);
		resize: none;
	}
	textarea::placeholder {
		color: var(--np-ink-2);
		opacity: 1;
	}
	textarea:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: 2px;
	}
	.attached {
		display: flex;
		flex-wrap: wrap;
		gap: var(--np-space-1);
		margin: 0 0 var(--np-space-2);
		padding: 0;
		list-style: none;
	}
	.attached li {
		display: inline-flex;
		align-items: center;
		gap: var(--np-space-1);
		padding: 4px var(--np-space-2);
		border: 1px solid var(--np-line-strong);
		border-radius: var(--np-radius-round);
		font-size: var(--np-size-1);
	}
	.fname {
		max-width: 160px;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.rm {
		position: relative;
		display: inline-grid;
		place-items: center;
		width: 24px;
		height: 24px;
		padding: 0;
		border: 0;
		border-radius: var(--np-radius-round);
		background: none;
		color: var(--np-ink-2);
		cursor: pointer;
	}
	.rm::after {
		position: absolute;
		inset: -10px;
		content: '';
	}
	.rm:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: 2px;
	}
	.empty {
		margin: var(--np-space-6) var(--np-space-4);
		color: var(--np-ink-2);
		text-align: center;
	}
	.pad {
		padding: var(--np-space-4);
	}
	.err {
		margin: 0 0 var(--np-space-2);
		color: var(--np-red);
		font-size: var(--np-size-2);
	}
	.confirm-copy {
		margin: 0;
		color: var(--np-ink-2);
	}
	/* The bubbles and the field stop at a readable width; the lines go on */
	@media (min-width: 720px) {
		.head,
		.scroll,
		.typing,
		.banner,
		.composer {
			padding-inline: 44px max(44px, 100% - 44px - 860px);
		}
	}
	@media (min-width: 720px) and (max-width: 1099px) {
		.head,
		.scroll,
		.typing,
		.banner,
		.composer {
			padding-inline: var(--np-space-5);
		}
	}
</style>
