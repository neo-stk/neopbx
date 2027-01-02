<!--
  What happened with this person: calls, voicemail messages, faxes and chat
  messages, newest first (GET /api/me/history). A recorded call and a
  voicemail message open in place with their player; a fax and a message
  lead to theirs. For a hidden number the server can find nothing: the
  calls the person was picked by stand here instead.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { audioHref, listRecordings, type Recording } from '#lib/api/recordings.ts';
	import { listHistory, type HistoryEvent } from '#lib/api/history.ts';
	import { getMessage, type Message } from '#lib/api/voicemail.ts';
	import { formatClock } from '#lib/i18n/format.ts';
	import { joinParts } from '#lib/i18n/parts.ts';
	import { t, tn } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import type { HistoryRow } from '#lib/webcaller/history.ts';
	import Btn from './Btn.svelte';
	import Glyph, { type GlyphName } from './Glyph.svelte';
	import ListState from './ListState.svelte';
	import PlayBar from './PlayBar.svelte';
	import { recent } from './recent.svelte.ts';
	import { ui } from './ui.svelte.ts';
	import VoicemailMessage from './VoicemailMessage.svelte';
	import { whenText } from './when.ts';

	interface Props {
		numbers: readonly string[];
		extensionId: string;
		calls: readonly HistoryRow[];
		/** A voicemail message shown above already */
		without?: string;
	}

	let { numbers, extensionId, calls, without = '' }: Props = $props();

	const PAGE = 20;
	let items = $state.raw<HistoryEvent[]>([]);
	let total = $state(0);
	let phase = $state<'loading' | 'ready' | 'error'>('loading');
	let gen = 0;

	const asked = $derived(JSON.stringify([extensionId, [...numbers].sort()]));
	const nobody = $derived(!extensionId && !numbers.length);

	async function load(more = false): Promise<void> {
		const my = ++gen;
		if (nobody) {
			items = calls.map(fromCall);
			total = items.length;
			phase = 'ready';
			return;
		}
		if (!more && !items.length) phase = 'loading';
		try {
			const page = await listHistory({
				number: numbers,
				extension_id: extensionId || undefined,
				limit: PAGE,
				offset: more ? items.length : 0
			});
			if (my !== gen) return;
			items = more ? withOlder(items, page.items) : withNewer(items, page.items);
			total = page.total;
			phase = 'ready';
		} catch {
			if (my === gen) phase = 'error';
		}
	}

	const key = (e: HistoryEvent) => e.kind + e.id;
	function withOlder(have: HistoryEvent[], older: HistoryEvent[]): HistoryEvent[] {
		const known = new Set(have.map(key));
		return [...have, ...older.filter((e) => !known.has(key(e)))];
	}
	/**
	 * The first page anew; what was loaded of the pages after it stays, unless
	 * so much is new that the two don't meet: between them would be a hole
	 */
	function withNewer(have: HistoryEvent[], first: HistoryEvent[]): HistoryEvent[] {
		const last = first.at(-1);
		if (!last || first.length < PAGE) return first;
		const known = new Set(first.map(key));
		if (!have.some((e) => known.has(key(e)))) return first;
		const end = Date.parse(last.at);
		return [...first, ...have.filter((e) => !known.has(key(e)) && Date.parse(e.at) <= end)];
	}

	let shownFor = '';
	$effect(() => {
		// A call that ended loads the recent calls again: then this list has news too
		void recent.calls;
		if (asked !== shownFor) {
			shownFor = asked;
			items = [];
			openId = '';
		}
		untrack(() => void load());
	});

	function fromCall(r: HistoryRow): HistoryEvent {
		return {
			id: r.id,
			kind: 'call',
			at: r.at,
			direction: r.kind === 'outgoing' ? 'out' : 'in',
			failed: r.kind === 'missed' || (r.kind === 'outgoing' && r.talk_seconds === 0),
			seconds: r.talk_seconds,
			pages: 0,
			text: '',
			line: r.line,
			recorded: false,
			conversation_id: ''
		};
	}

	const shown = $derived(items.filter((x) => !(x.kind === 'voicemail' && x.id === without)));

	function glyph(e: HistoryEvent): GlyphName {
		if (e.kind === 'call') return e.direction === 'out' ? 'outgoing' : e.failed ? 'missed' : 'incoming';
		return e.kind === 'message' ? 'chat' : e.kind;
	}

	function words(e: HistoryEvent): string {
		const time = formatClock(e.seconds, { pad: false });
		switch (e.kind) {
			case 'voicemail':
				return joinParts([t('caller.tabs.voicemail'), time]);
			case 'fax':
				return joinParts([
					t(
						e.failed
							? 'caller.person.fax_failed'
							: e.direction === 'in'
								? 'caller.person.fax_in'
								: 'caller.person.fax_out'
					),
					...(e.pages ? [tn('caller.fax.pages_one', 'caller.fax.pages_other', e.pages)] : [])
				]);
			case 'message':
				return e.direction === 'out' ? t('caller.person.you_wrote', { text: e.text }) : e.text;
			default:
				if (e.direction === 'out')
					return e.failed ? t('caller.person.you_called_none') : t('caller.person.you_called', { time });
				if (e.failed)
					return e.line ? t('caller.recent.line_missed_on', { line: e.line }) : t('webcaller.push.missed');
				return e.line
					? t('caller.person.called_you_on', { line: e.line, time })
					: t('caller.person.called_you', { time });
		}
	}

	function href(e: HistoryEvent): string {
		if (e.kind === 'fax') return link(`/phone/fax?fax=${encodeURIComponent(e.id)}`);
		if (e.kind === 'message') return link(`/phone/chat?c=${encodeURIComponent(e.conversation_id)}`);
		return '';
	}
	const opens = (e: HistoryEvent) => e.kind === 'voicemail' || (e.kind === 'call' && e.recorded);

	/* One open at a time: its recording or its message */
	let openId = $state('');
	let recordings = $state.raw<Recording[] | null>(null);
	let message = $state.raw<Message | null>(null);
	let openFailed = $state(false);
	const ready = $derived(recordings?.find((r) => r.state === 'ready') ?? null);

	async function toggle(e: HistoryEvent) {
		const id = key(e);
		if (openId === id) {
			openId = '';
			return;
		}
		openId = id;
		recordings = null;
		message = null;
		openFailed = false;
		try {
			if (e.kind === 'voicemail') {
				const m = await getMessage(e.id);
				if (openId === id) message = m;
			} else {
				const p = await listRecordings({ call_id: e.id, limit: 5, offset: 0 });
				if (openId === id) recordings = p.items;
			}
		} catch {
			if (openId === id) openFailed = true;
		}
	}
</script>

{#snippet line(e: HistoryEvent)}
	<Glyph name={glyph(e)} size={21} /><span class="words">{words(e)}</span><time datetime={e.at}
		>{whenText(e.at)}</time
	>
{/snippet}

{#if phase !== 'ready' || shown.length}
	<h3 class="title">{t('caller.person.recent')}</h3>
{/if}
{#if phase === 'loading'}
	<ListState state="loading" />
{:else if phase === 'error'}
	<ListState state="error" message={t('forwarding.load_failed')} onretry={() => void load()} />
{:else if shown.length}
	<ul>
		{#each shown as e (key(e))}
			{@const id = key(e)}
			<li class={[openId === id && 'open']}>
				{#if href(e)}
					<!-- eslint-disable-next-line svelte/no-navigation-without-resolve -->
					<a class="event" href={href(e)} onclick={() => (ui.selected = null)}>{@render line(e)}</a>
				{:else if opens(e)}
					<button type="button" class="event" aria-expanded={openId === id} onclick={() => void toggle(e)}
						>{@render line(e)}</button
					>
				{:else}
					<div class="event">{@render line(e)}</div>
				{/if}
				{#if openId === id}
					<div class="more">
						{#if openFailed}
							<ListState state="error" message={t('forwarding.load_failed')} />
						{:else if message}
							<VoicemailMessage
								{message}
								ondeleted={() => {
									openId = '';
									items = items.filter((x) => key(x) !== id);
									total--;
								}}
							/>
						{:else if ready}
							<PlayBar src={audioHref(ready.id)} length={Math.round(ready.duration_ms / 1000)} />
						{:else if recordings}
							<p class="quiet">
								{t(
									recordings.some((r) => r.state === 'failed')
										? 'caller.recent.recording_failed'
										: 'caller.recent.recording_pending'
								)}
							</p>
						{:else}
							<ListState state="loading" />
						{/if}
					</div>
				{/if}
			</li>
		{/each}
	</ul>
	{#if total > items.length}
		<div class="rest">
			<Btn variant="text" onclick={() => void load(true)}>{t('account.events_more')}</Btn>
		</div>
	{/if}
{/if}

<style>
	.title {
		margin: 30px 0 6px;
		font-size: 15px;
		font-weight: 600;
		line-height: 20px;
		text-align: var(--np-start);
		unicode-bidi: plaintext;
	}
	ul {
		margin: 0;
		padding: 0;
		list-style: none;
	}
	li {
		border-bottom: 1px solid var(--np-line);
	}
	.event {
		display: grid;
		grid-template-columns: 24px minmax(0, 1fr) auto;
		align-items: center;
		gap: var(--np-space-3);
		width: 100%;
		min-height: 52px;
		padding: var(--np-space-1) 0;
		border: 0;
		background: none;
		color: var(--np-ink);
		font: inherit;
		font-size: 15px;
		text-align: start;
		text-decoration: none;
	}
	button.event {
		cursor: pointer;
	}
	.event > :global(.np-glyph) {
		color: var(--np-ink-2);
	}
	.words {
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
		text-align: var(--np-start);
		unicode-bidi: plaintext;
	}
	time {
		color: var(--np-ink-2);
		font-size: var(--np-size-2);
		font-variant-numeric: var(--np-numbers);
		white-space: nowrap;
	}
	.more {
		padding: 0 0 var(--np-space-4) 36px;
	}
	.rest {
		margin: var(--np-space-2) calc(var(--np-space-3) * -1);
	}
	.quiet {
		margin: 0;
		color: var(--np-ink-2);
	}
	.event:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: -2px;
	}
	@media (hover: hover) {
		button.event:hover,
		a.event:hover {
			background: var(--np-hover);
		}
	}
</style>
