<!--
  One voicemail message, on the page of whoever left it: the play bar
  (playing marks it heard), the transcript when the speech part made one
  (#604) with its summary, and Delete, which asks first.
-->
<script lang="ts">
	import { deleteMessage, markMessage, messageAudioURL, type Message } from '#lib/api/voicemail.ts';
	import { getTranscript } from '#lib/api/speech.ts';
	import { formatPhone } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import Btn from './Btn.svelte';
	import { counts } from './counts.svelte.ts';
	import PlayBar from './PlayBar.svelte';
	import { ui } from './ui.svelte.ts';
	import { voicemail } from './voicemail.svelte.ts';

	interface Props {
		message: Message;
		ondeleted: () => void;
	}

	let { message, ondeleted }: Props = $props();

	const name = $derived(
		message.caller_name ||
			(message.caller_number ? formatPhone(message.caller_number) : t('webcaller.history.hidden_number'))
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
			.then((m) => {
				voicemail.replace(m);
				if (ui.selected?.kind === 'voicemail' && ui.selected.message.id === m.id)
					ui.selected = { kind: 'voicemail', message: m };
				void counts.load();
			})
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
			void counts.load();
			ui.say(t('caller.voicemail.deleted'));
			ondeleted();
		} catch (err) {
			ui.say(ui.errorText(err));
		}
	}
</script>

<div class="np-message">
	<PlayBar src={messageAudioURL(message.id)} length={Math.round(message.duration_ms / 1000)} onplay={heard} />
	{#if message.transcript}
		<p class="transcript">{message.transcript}</p>
		{#if summary?.id === message.id && summary.state === 'done'}
			<h4>{t('speech.summary_title')}</h4>
			<p class="summary">{summary.text}</p>
		{:else if summary?.id === message.id && summary.state === 'pending'}
			<p class="quiet">{t('speech.summary_pending')}</p>
		{/if}
	{:else if message.transcript_status === 'pending'}
		<p class="quiet">{t('caller.voicemail.transcript_pending')}</p>
	{/if}
	<div class="actions">
		<Btn variant="text" glyph="trash" onclick={() => void remove()}>{t('caller.voicemail.delete_ask')}</Btn>
	</div>
</div>

<style>
	.np-message {
		margin-top: var(--np-space-5);
	}
	h4 {
		margin: 0;
		padding: var(--np-space-4) 0 var(--np-space-1);
		color: var(--np-ink-2);
		font-size: 13px;
		font-weight: 400;
		line-height: 18px;
	}
	.transcript,
	.summary {
		max-width: 68ch;
		margin: var(--np-space-2) 0 0;
		font-size: 15px;
		line-height: 22px;
		text-align: var(--np-start);
		unicode-bidi: plaintext;
		white-space: pre-line;
	}
	.quiet {
		margin: var(--np-space-2) 0 0;
		color: var(--np-ink-2);
	}
	.actions {
		margin: var(--np-space-2) calc(var(--np-space-3) * -1) 0;
	}
</style>
