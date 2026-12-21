<!--
  One voicemail message: who left it, when and from which number, the
  play bar (playing marks it heard), the transcript when the speech part
  made one (#604) with its summary, Call back, and Delete apart and confirmed.
-->
<script lang="ts">
	import { deleteMessage, markMessage, messageAudioURL, type Message } from '#lib/api/voicemail.ts';
	import { getTranscript } from '#lib/api/speech.ts';
	import { formatPhone } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { phoneText } from '#lib/i18n/phone.ts';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import { caller } from '#lib/webcaller/caller.svelte.ts';
	import Btn from './Btn.svelte';
	import DetailHead from './DetailHead.svelte';
	import PlayBar from './PlayBar.svelte';
	import { ui, upCalls } from './ui.svelte.ts';
	import { voicemail } from './voicemail.svelte.ts';
	import { whenText } from './when.ts';

	interface Props {
		message: Message;
		side: boolean;
		/** Inside the phone's list: no head of its own */
		inline?: boolean;
	}

	let { message, side, inline = false }: Props = $props();

	const name = $derived(
		message.caller_name ||
			(message.caller_number ? formatPhone(message.caller_number) : t('webcaller.history.hidden_number'))
	);
	const busy = $derived(
		caller.phone?.snapshot.registration !== 'registered' || upCalls(caller.phone?.snapshot ?? null).length > 0
	);
	const subtitle = $derived(
		message.caller_name && message.caller_number
			? t('caller.voicemail.when_from', {
					when: whenText(message.received_at),
					number: phoneText(message.caller_number)
				})
			: whenText(message.received_at)
	);

	/** What the speech part made of the message; a message without a transcript has none */
	let summary = $state.raw<{ id: string; state: string; text: string } | null>(null);
	$effect(() => {
		const id = message.id;
		if (!message.transcript) return;
		const ctrl = new AbortController();
		getTranscript('voicemail', id, ctrl.signal).then(
			(r) => (summary = { id, state: r.summary_state, text: r.summary }),
			// The message plays and reads without its summary
			() => undefined
		);
		return () => ctrl.abort();
	});

	function heard() {
		if (message.heard) return;
		markMessage(message.id, true)
			.then((m) => voicemail.replace(m))
			.catch(() => undefined);
	}

	async function remove() {
		const yes = await confirm({
			title: t('caller.voicemail.delete_title', { name }),
			message: t('caller.voicemail.delete_message'),
			confirmLabel: t('caller.voicemail.delete'),
			danger: true
		});
		if (!yes) return;
		try {
			await deleteMessage(message.id);
			voicemail.remove(message.id);
			ui.selected = null;
			ui.say(t('caller.voicemail.deleted'));
		} catch (err) {
			ui.say(ui.errorText(err));
		}
	}
</script>

<section class={['np-detail', inline && 'inline']}>
	{#if !inline}
		<DetailHead title={name} back={t('caller.voicemail.back')} {side} onclose={() => (ui.selected = null)}>
			{#snippet sub()}{subtitle}{/snippet}
		</DetailHead>
	{/if}
	<PlayBar src={messageAudioURL(message.id)} length={Math.round(message.duration_ms / 1000)} onplay={heard} />
	{#if message.transcript}
		{#if !inline}<h3 class="group">{t('caller.voicemail.transcript')}</h3>{/if}
		<p class="transcript">{message.transcript}</p>
		{#if summary?.id === message.id && summary.state === 'done'}
			<h3 class="group">{t('speech.summary_title')}</h3>
			<p class="summary">{summary.text}</p>
		{:else if summary?.id === message.id && summary.state === 'pending'}
			<p class="quiet">{t('speech.summary_pending')}</p>
		{/if}
	{:else if message.transcript_status === 'pending'}
		<p class="quiet">{t('caller.voicemail.transcript_pending')}</p>
	{/if}
	<div class="actions">
		{#if message.caller_number}
			<Btn
				variant={side ? 'plain' : 'lime'}
				glyph="call"
				disabled={busy}
				onclick={() => void ui.dial(message.caller_number)}>{t('webcaller.history.call_back')}</Btn
			>
		{/if}
		<span class="apart"
			><Btn variant="text" onclick={() => void remove()}>{t('caller.voicemail.delete_ask')}</Btn></span
		>
	</div>
</section>

<style>
	.np-detail {
		padding: 0 var(--np-space-5) var(--np-space-5);
	}
	.np-detail.inline {
		padding: 0 var(--np-space-1) 0 calc(var(--np-avatar-row) + var(--np-space-4));
	}
	.group {
		margin: 0;
		padding: var(--np-space-4) var(--np-space-1) var(--np-space-2);
		color: var(--np-ink-2);
		font-size: var(--np-size-1);
		font-weight: 500;
		line-height: var(--np-line-1);
	}
	.transcript {
		margin: var(--np-space-2) 0 0;
		padding-inline-start: var(--np-space-3);
		border-inline-start: 2px solid var(--np-line-strong);
		unicode-bidi: plaintext;
	}
	.summary {
		margin: var(--np-space-2) 0 0;
		unicode-bidi: plaintext;
		white-space: pre-line;
	}
	.quiet {
		margin: var(--np-space-2) 0 0;
		color: var(--np-ink-2);
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--np-space-2);
		margin: var(--np-space-5) 0 0;
	}
	.inline .actions {
		margin-top: var(--np-space-4);
	}
	.apart {
		margin-inline-start: auto;
	}
</style>
