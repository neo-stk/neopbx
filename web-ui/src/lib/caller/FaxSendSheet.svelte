<!--
  Concept A's sender: a sheet over the page with the fields beside the
  pages as the recipient gets them (under them on a phone), and Send with
  the page count. Files dropped anywhere on the sheet join the fax.
-->
<script lang="ts">
	import { t, tn } from '#lib/i18n/i18n.svelte.ts';
	import Btn from './Btn.svelte';
	import { callerFax, callerPrintouts, defaultBox, faxByMail } from './fax.svelte.ts';
	import { link } from '#lib/nav.ts';
	import { dropFiles } from '#lib/fax/drop.ts';
	import FaxPreviewPages from '#lib/fax/FaxPreviewPages.svelte';
	import FaxSenderForm from '#lib/fax/FaxSenderForm.svelte';
	import FaxSendViewer from '#lib/fax/FaxSendViewer.svelte';
	import { FaxSend } from '#lib/fax/send.svelte.ts';
	import Sheet from './Sheet.svelte';
	import { ui } from './ui.svelte.ts';
	import { viewport } from './viewport.svelte.ts';

	const send = $derived(callerFax.draft ? new FaxSend(callerFax.draft, callerFax) : null);
	const wide = $derived(viewport.sheetMode === 'popover');
	// The preview takes room only once there is something for it: before the first pages the dialog is
	// the fields' width, and nothing empty is announced. Pages in the fax count before their preview is
	// drawn (printouts the desktop app hands over come that way), so Send stays beside them in view
	const pages = $derived(!!(send && (send.files.length > 0 || send.preview || send.previewing)));

	$effect(() => {
		const s = send;
		return () => s?.stop();
	});
	// Whether the person may also send by mail, asked once when the sender first opens
	$effect(() => {
		if (send) void faxByMail.load();
	});

	// A printout made while this fax is written joins it
	$effect(() => {
		const files = callerPrintouts.pending;
		if (!send || !files.length) return;
		send.addFiles(files);
		callerPrintouts.pending = [];
	});

	// The box it goes out from: the one it was opened with when one may send from it, else one's own
	$effect(() => {
		const list = callerFax.sendable;
		if (!send || !list.length || list.some((b) => b.id === send.boxId)) return;
		send.boxId = defaultBox(list)?.id ?? '';
		send.schedule(0);
	});

	async function go() {
		if (!send) return;
		const pages = send.pages;
		const sent = await send.send();
		if (!sent) return;
		// The printouts in it went out: the app lets them go
		callerPrintouts.done(true, sent.id, send.files);
		callerFax.draft = null;
		// To another box's internal number it arrived at once, without a call
		ui.say(
			sent.status === 'sent'
				? t('fax.sent_delivered', { number: sent.remote_number })
				: tn('caller.fax.queued_one', 'caller.fax.queued_other', pages)
		);
	}
</script>

<Sheet
	open={!!send}
	title={t('caller.fax.new')}
	kind="fax-send"
	mode={viewport.sheetMode}
	wide
	narrow={!pages}
	onclose={() => {
		callerPrintouts.done(false);
		callerFax.draft = null;
	}}
>
	{#if send && send.viewing !== null}
		<FaxSendViewer {send} />
	{:else if send}
		<div class={['np-fax-send', wide && pages && 'side']} use:dropFiles={send}>
			<div class="fields">
				<FaxSenderForm {send} autofocus />
				{#if callerPrintouts.held.length && callerPrintouts.waiting}
					<p class="printouts">
						<span
							>{tn(
								'caller.fax.printouts_more_one',
								'caller.fax.printouts_more_other',
								callerPrintouts.waiting
							)}</span
						>
						<Btn
							onclick={async () => {
								const f = await callerPrintouts.take();
								if (f) send.addFiles([f]);
							}}>{t('caller.fax.printouts_join')}</Btn
						>
					</p>
				{/if}
			</div>
			{#if pages}
				<div class="preview"><FaxPreviewPages {send} layout={wide ? 'grid' : 'strip'} /></div>
			{/if}
			<p class="drop" aria-hidden="true">{t('caller.fax.drop')}</p>
			{#if faxByMail.usable}
				<!-- Mail to fax is on: one quiet line to where its address is -->
				<a class="by-mail" href={link('/phone/settings#fax')} onclick={() => (callerFax.draft = null)}
					>{t('caller.fax.also_by_mail')}</a
				>
			{/if}
		</div>
	{/if}
	{#snippet foot()}
		<Btn variant="primary" glyph="send" disabled={!send?.ready} onclick={() => void go()}
			>{send?.pages
				? tn('caller.fax.send_pages_one', 'caller.fax.send_pages_other', send.pages)
				: t('caller.fax.send_now')}</Btn
		>
	{/snippet}
</Sheet>

<style>
	.by-mail {
		justify-self: start;
		color: var(--np-ink-2);
		font-size: var(--np-size-1);
		text-decoration: underline;
		text-underline-offset: 3px;
	}
	.by-mail:hover {
		color: var(--np-ink);
	}
	.np-fax-send {
		position: relative;
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: var(--np-space-5);
		padding-block-start: var(--np-space-2);
	}
	.np-fax-send:not(.side) .preview {
		order: -1;
		min-width: 0;
	}
	.np-fax-send.side {
		grid-template-columns: minmax(280px, 360px) minmax(0, 1fr);
		align-items: start;
	}
	.side .preview {
		max-height: min(560px, 62vh);
		overflow: auto;
		scrollbar-width: thin;
	}
	.printouts {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: var(--np-space-2);
		margin: var(--np-space-4) 0 0;
		color: var(--np-ink-2);
	}
	.drop {
		position: absolute;
		inset: 0;
		display: none;
		place-items: center;
		margin: 0;
		border: 2px dashed var(--np-ink-2);
		border-radius: var(--np-radius-m);
		background: color-mix(in srgb, var(--np-raised) 92%, transparent);
		font-weight: 600;
	}
	.np-fax-send:global(.dropping) > .drop {
		display: grid;
	}
</style>
