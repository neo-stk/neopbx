<!--
  An opened fax: who and when, where a live fax stands (with Cancel, or
  Send again after a failure), the actions, then its pages (children,
  the reader). Answer by fax opens the sender with the number; the
  rare actions (forward by mail, mark unread, delete) are in one menu.
-->
<script lang="ts">
	import type { Snippet } from 'svelte';
	import { documentURL, type Fax } from '#lib/api/fax.ts';
	import { formatPhone, formatWords } from '#lib/i18n/format.ts';
	import { joinParts } from '#lib/i18n/parts.ts';
	import { t, tn } from '#lib/i18n/i18n.svelte.ts';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import Menu from '#lib/ui/Menu.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import { session } from '#lib/state/session.svelte.ts';
	import Btn from './Btn.svelte';
	import DetailHead from './DetailHead.svelte';
	import FaxPrint from '#lib/fax/FaxPrint.svelte';
	import FaxPrinterSheet from './FaxPrinterSheet.svelte';
	import FaxState from '#lib/fax/FaxState.svelte';
	import { boxName, callerFax, nameOf } from './fax.svelte.ts';
	import { canCall } from './handover.ts';
	import { numberParty } from './party.ts';
	import Sheet from './Sheet.svelte';
	import { ui } from './ui.svelte.ts';
	import { viewport } from './viewport.svelte.ts';
	import { whenText } from './when.ts';

	interface Props {
		fax: Fax;
		/** In a column beside the list: Close instead of Back */
		side: boolean;
		children?: Snippet;
	}

	let { fax: f, side, children }: Props = $props();

	const uid = $props.id();
	let moreOpen = $state(false);
	let moreButton = $state<HTMLElement | null>(null);
	let printerOpen = $state(false);
	let printerButton = $state<HTMLElement | null>(null);
	let forwardOpen = $state(false);
	let forwardTo = $state('');
	let forwarding = $state(false);
	let forwardError = $state('');
	const domainsHint = $derived(
		callerFax.forward === 'domains' && callerFax.forwardDomains.length
			? t('caller.fax.forward_domains', { domains: formatWords(callerFax.forwardDomains) })
			: ''
	);

	const name = $derived(nameOf(f));
	const subLine = $derived.by(() => {
		const parts = [whenText(f.created_at)];
		if (f.remote_number && name !== formatPhone(f.remote_number)) parts.push(formatPhone(f.remote_number));
		if (f.pages) parts.push(tn('caller.fax.pages_one', 'caller.fax.pages_other', f.pages));
		const box = callerFax.boxes.find((b) => b.id === f.box_id);
		if (callerFax.boxes.length > 1 && box) parts.push(boxName(box));
		return joinParts(parts);
	});

	async function act(what: () => Promise<void>, done?: string) {
		try {
			await what();
			if (done) ui.say(done);
		} catch (err) {
			ui.say(ui.errorText(err));
		}
	}

	async function remove() {
		const yes = await confirm({
			title: t('caller.fax.delete_title', { name }),
			// A fax on its way stops first, as Cancel does
			message: t(callerFax.allows(f, 'cancel') ? 'caller.fax.delete_running' : 'caller.fax.delete_message'),
			confirmLabel: t('caller.fax.delete'),
			danger: true
		});
		if (yes) await act(() => callerFax.remove(f), t('caller.fax.deleted'));
	}

	async function cancel() {
		const yes = await confirm({
			title: t('caller.fax.cancel_title'),
			message: t('caller.fax.cancel_message', { name }),
			confirmLabel: t('caller.fax.stop'),
			danger: true
		});
		if (!yes) return;
		try {
			// It may have started in that moment: then it says so, and Cancel is still there
			ui.say(t((await callerFax.cancel(f)) ? 'caller.fax.cancelled' : 'caller.fax.cancel_started'));
		} catch (err) {
			ui.say(ui.errorText(err));
		}
	}

	async function forward() {
		const to = forwardTo
			.split(/[,;\s]+/)
			.map((x) => x.trim())
			.filter(Boolean);
		if (!to.length) return;
		forwarding = true;
		forwardError = '';
		try {
			await callerFax.forwardByMail(f, to);
			forwardOpen = false;
			forwardTo = '';
			ui.say(tn('caller.fax.forwarded_one', 'caller.fax.forwarded_other', to.length));
		} catch (err) {
			forwardError = ui.errorText(err);
		} finally {
			forwarding = false;
		}
	}
</script>

<section class={['np-fax-detail', side && 'side']} aria-label={name}>
	<DetailHead
		title={name}
		back={t('caller.fax.back')}
		{side}
		onclose={() => callerFax.open(null)}
		onwho={f.remote_number ? () => ui.open(numberParty(f.remote_number, name)) : undefined}
	>
		{#snippet sub()}{subLine}{/snippet}
	</DetailHead>

	<FaxState fax={f} store={callerFax} />
	<FaxPrint fax={f} />

	<div class="actions">
		{#if callerFax.allows(f, 'cancel')}
			<Btn glyph="close" onclick={() => void cancel()}>{t('caller.fax.cancel')}</Btn>
		{:else if callerFax.allows(f, 'retry')}
			<Btn
				variant="primary"
				glyph="redial"
				onclick={() => void act(() => callerFax.retry(f), t('caller.fax.retried'))}
				>{t('caller.fax.send_again')}</Btn
			>
		{:else if callerFax.allows(f, 'answer')}
			<Btn
				glyph="fax"
				onclick={() => callerFax.compose({ number: f.remote_number, name: f.remote_name, boxId: f.box_id })}
				>{t('caller.fax.answer')}</Btn
			>
		{/if}
		{#if f.remote_number}
			<Btn glyph="call" disabled={!canCall()} onclick={() => void ui.dial(f.remote_number)}
				>{t('caller.fax.call')}</Btn
			>
		{/if}
		{#if f.has_document && viewport.layout !== 'phone'}
			<Btn glyph="download" href={documentURL(f.id, true)}>{t('caller.fax.download')}</Btn>
		{/if}
		{#if callerFax.allows(f, 'print')}
			<Btn glyph="print" onclick={() => void act(() => callerFax.print(f))}
				>{t(f.print ? 'fax.print.again' : 'fax.print.action')}</Btn
			>
		{:else if f.print?.elsewhere}
			<Btn glyph="print" haspopup bind:element={printerButton} onclick={() => (printerOpen = true)}
				>{t('fax.print.elsewhere')}</Btn
			>
		{/if}
		<span class="apart">
			<Btn
				variant="text"
				glyph="more"
				label={t('caller.fax.more', { name })}
				haspopup
				bind:element={moreButton}
				onclick={() => (moreOpen = !moreOpen)}
			>
				{#if viewport.layout === 'wide'}{t('caller.fax.more_short')}{/if}
			</Btn>
		</span>
		<Menu
			bind:open={moreOpen}
			anchor={moreButton}
			align="end"
			id={`${uid}-more`}
			label={t('caller.fax.more', { name })}
			onclose={(ret) => {
				if (ret) moreButton?.focus();
			}}
		>
			{#if f.has_document && viewport.layout === 'phone'}
				<MenuItem href={documentURL(f.id, true)} download={`fax-${f.id}.pdf`}
					>{t('caller.fax.download_pdf')}</MenuItem
				>
			{/if}
			{#if callerFax.allows(f, 'print_elsewhere') && !f.print?.elsewhere}
				<MenuItem haspopup="dialog" onselect={() => (printerOpen = true)}>{t('fax.print.elsewhere')}</MenuItem
				>
			{/if}
			<!-- Signed in as someone else the box's allowed says no forward; the item stays and its sheet says why -->
			{#if callerFax.allows(f, 'forward') || (session.impersonation && f.has_document && callerFax.forward !== 'off')}
				<MenuItem haspopup="dialog" onselect={() => (forwardOpen = true)}>{t('caller.fax.forward')}</MenuItem>
			{/if}
			{#if callerFax.allows(f, 'unread')}
				<MenuItem onselect={() => void act(() => callerFax.unreadAgain(f))}
					>{t('caller.fax.mark_unread')}</MenuItem
				>
			{/if}
			{#if callerFax.allows(f, 'new_to')}
				<MenuItem
					onselect={() =>
						callerFax.compose({ number: f.remote_number, name: f.remote_name, boxId: f.box_id })}
					>{t('caller.fax.new_to')}</MenuItem
				>
			{/if}
			<!-- Offered only where it can be done: a fax coming in finishes first -->
			{#if callerFax.allows(f, 'delete')}
				<MenuItem danger onselect={() => void remove()}>{t('caller.fax.delete_ask')}</MenuItem>
			{/if}
		</Menu>
	</div>

	{#if children}<div class="pages">{@render children()}</div>{/if}
</section>

{#if printerOpen}
	<FaxPrinterSheet fax={f} anchor={printerButton ?? moreButton} onclose={() => (printerOpen = false)} />
{/if}

<Sheet
	open={forwardOpen}
	title={t('caller.fax.forward_title')}
	kind="fax-forward"
	mode={viewport.sheetMode}
	anchor={moreButton}
	onclose={() => (forwardOpen = false)}
>
	{#if session.impersonation}
		<!-- Signed in as someone else, the server refuses forwarding: the sheet says why -->
		<p class="hint">{t('api_errors.not_while_impersonating')}</p>
	{:else}<form
			id={`${uid}-forward`}
			class="forward"
			onsubmit={(e) => {
				e.preventDefault();
				void forward();
			}}
		>
			<label for={`${uid}-to`}>{t('caller.fax.forward_to')}</label>
			<input
				id={`${uid}-to`}
				type="text"
				inputmode="email"
				autocomplete="email"
				placeholder={t('caller.fax.forward_placeholder')}
				aria-describedby={domainsHint ? `${uid}-domains` : undefined}
				bind:value={forwardTo}
			/>
			{#if domainsHint}<p class="hint" id={`${uid}-domains`}>{domainsHint}</p>{/if}
			{#if forwardError}<p class="error" role="alert">{forwardError}</p>{/if}
		</form>{/if}
	{#snippet foot()}
		{#if !session.impersonation}<Btn
				variant="primary"
				type="submit"
				form={`${uid}-forward`}
				disabled={forwarding || !forwardTo.trim()}
				wide>{t('caller.fax.forward_send')}</Btn
			>{/if}
	{/snippet}
</Sheet>

<style>
	.np-fax-detail {
		display: grid;
		align-content: start;
		gap: var(--np-space-4);
		max-width: 1000px;
		padding: 34px 44px var(--np-space-6);
	}
	@media (max-width: 1099px) {
		.np-fax-detail {
			padding: var(--np-space-3) var(--np-space-5) var(--np-space-5);
		}
	}
	.np-fax-detail > :global(.bar) {
		margin-bottom: calc(var(--np-space-4) * -1);
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--np-space-1);
		margin-inline-start: calc(var(--np-space-4) * -1);
	}
	/* A filled first button (Send again) keeps to the column: only text buttons reach into it */
	.actions:has(> :global(.np-btn.primary:first-child)) {
		margin-inline-start: 0;
	}
	.apart {
		margin-inline-start: auto;
	}
	.pages {
		display: grid;
		gap: var(--np-space-4);
	}
	.forward {
		display: grid;
		gap: var(--np-space-2);
	}
	.forward label {
		font-weight: 500;
	}
	.forward input {
		min-height: var(--np-touch);
		padding: 0 var(--np-space-3);
		border: 1px solid var(--np-line-strong);
		border-radius: var(--np-radius-s);
		background: var(--np-bg);
		color: var(--np-ink);
		font: inherit;
	}
	.forward input:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: 1px;
	}
	.error {
		margin: 0;
		color: var(--np-red);
	}
	.hint {
		margin: 0;
		color: var(--np-ink-2);
	}
</style>
