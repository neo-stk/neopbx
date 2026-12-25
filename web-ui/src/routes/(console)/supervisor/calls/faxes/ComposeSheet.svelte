<!--
  Sending a fax from the console: the shared sender (lib/fax: the fields,
  the pages as the recipient gets them, files dropped anywhere on it) in
  the console's sheet. It opens when the store has a draft (compose) and
  sends from the boxes the server lets one send from (sendable=true), so
  a colleague's own box is never offered (decision P107). With mail to
  fax on, it also shows the address the person writes to instead
  (GET /api/fax/mail-to-fax/me), with Make a new address.
-->
<script lang="ts">
	import { getMyFaxMail, renewMyFaxMailSecret, type FaxMailMe } from '#lib/api/fax.ts';
	import ValueCopy from '#lib/ui/ValueCopy.svelte';
	import { dropFiles } from '#lib/fax/drop.ts';
	import FaxPreviewPages from '#lib/fax/FaxPreviewPages.svelte';
	import FaxSenderForm from '#lib/fax/FaxSenderForm.svelte';
	import { FaxSend } from '#lib/fax/send.svelte.ts';
	import type { FaxStore } from '#lib/fax/store.svelte.ts';
	import { t, tn } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';

	let { store }: { store: FaxStore } = $props();

	const send = $derived(store.draft ? new FaxSend(store.draft, store) : null);
	let sending = $state(false);

	$effect(() => {
		const s = send;
		return () => s?.stop();
	});

	// The box it goes out from: the one it was opened with when one may send from it, else the first
	$effect(() => {
		const list = store.sendable;
		if (!send || !list.length || list.some((b) => b.id === send.boxId)) return;
		send.boxId = store.defaultBox(list)?.id ?? '';
		send.schedule(0);
	});

	// Mail to fax: the person's address, when they may send by mail
	let byMail = $state.raw<FaxMailMe | null>(null);
	let renewing = $state(false);
	$effect(() => {
		if (!send) return;
		getMyFaxMail()
			.then((m) => (byMail = m.enabled && m.can_send && m.personal_address ? m : null))
			.catch(() => (byMail = null));
	});

	async function renewAddress() {
		if (renewing) return;
		renewing = true;
		try {
			byMail = await renewMyFaxMailSecret();
			toast.success(t('fax.mail_renewed'));
		} catch {
			toast.error(t('fax.action_failed'));
		} finally {
			renewing = false;
		}
	}

	async function go() {
		if (!send || sending) return;
		const pages = send.pages;
		sending = true;
		try {
			if (await send.send()) {
				store.draft = null;
				toast.success(tn('caller.fax.queued_one', 'caller.fax.queued_other', pages));
			}
		} finally {
			sending = false;
		}
	}
</script>

{#if send}
	<Sheet
		class="fax-compose-sheet"
		title={t('caller.fax.new')}
		wide
		beforeclose={() => !sending}
		onclose={() => (store.draft = null)}
	>
		<div class="compose np-shared" use:dropFiles={send}>
			<div class="fields"><FaxSenderForm {send} autofocus /></div>
			<div class="preview"><FaxPreviewPages {send} layout="grid" /></div>
		</div>
		{#if byMail}
			<section class="by-mail" aria-labelledby="fax-by-mail-title">
				<h3 id="fax-by-mail-title">{t('fax.mail_title')}</h3>
				<p class="note">
					{t(byMail.number_in === 'subject' ? 'fax.mail_hint_subject' : 'fax.mail_hint_address', {
						box: byMail.box_name
					})}
				</p>
				<ValueCopy label={t('fax.mail_address')} value={byMail.personal_address} />
				<div>
					<Button class="fax-mail-renew" busy={renewing} onclick={() => void renewAddress()}
						>{t('fax.mail_renew')}</Button
					>
				</div>
			</section>
		{/if}
		{#snippet footer()}
			<Button class="sheet-footer-start" onclick={() => (store.draft = null)}>{t('common.cancel')}</Button>
			<Button
				variant="primary"
				icon={ICONS.send}
				busy={sending}
				disabled={!send.ready}
				onclick={() => void go()}
				>{send.pages
					? tn('caller.fax.send_pages_one', 'caller.fax.send_pages_other', send.pages)
					: t('caller.fax.send_now')}</Button
			>
		{/snippet}
	</Sheet>
{/if}

<style>
	.compose {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: var(--space-5);
	}
	@media (min-width: 900px) {
		.compose {
			grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
			align-items: start;
		}
	}
	.preview {
		min-width: 0;
	}
	.by-mail {
		display: grid;
		gap: var(--space-2);
		margin-top: var(--space-6);
	}
	.by-mail h3 {
		margin: 0;
	}
	.note {
		margin: 0;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
</style>
