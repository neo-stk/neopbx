<!--
  An opened fax in the console: who and when, where a live fax stands
  (the shared FaxState), its one main action (Stop, Send again, or Answer
  by fax), the PDF, and the rare actions (forward by mail, mark unread, a
  new fax to the number, delete) in one menu; then its pages (children,
  the shared reader). The web caller's detail does the same in its own
  frame (lib/caller/FaxDetail.svelte); the list, the reader, the progress
  and the sender are shared (lib/fax). What is offered for a fax is what
  the store allows.
-->
<script lang="ts">
	import type { Snippet } from 'svelte';
	import { formatWords } from '#lib/i18n/format.ts';
	import { documentURL, type Fax } from '#lib/api/fax.ts';
	import FaxPrint from '#lib/fax/FaxPrint.svelte';
	import PrintElsewhere from '#lib/fax/PrintElsewhere.svelte';
	import FaxState from '#lib/fax/FaxState.svelte';
	import type { FaxStore } from '#lib/fax/store.svelte.ts';
	import { t, tn } from '#lib/i18n/i18n.svelte.ts';
	import { phoneText } from '#lib/i18n/phone.ts';
	import Button from '#lib/ui/Button.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Input from '#lib/ui/Input.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Time from '#lib/ui/Time.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';

	interface Props {
		fax: Fax;
		store: FaxStore;
		/** Beside the list on a wide screen: Close instead of Back */
		side: boolean;
		children?: Snippet;
	}

	let { fax: f, store, side, children }: Props = $props();

	const name = $derived(store.nameOf(f));
	const box = $derived(store.boxes.find((b) => b.id === f.box_id));
	const subParts = $derived.by(() => {
		const parts: string[] = [];
		if (f.remote_number && name !== phoneText(f.remote_number)) parts.push(phoneText(f.remote_number));
		if (f.pages) parts.push(tn('caller.fax.pages_one', 'caller.fax.pages_other', f.pages));
		parts.push(box ? store.boxName(box) : f.box_name);
		return parts;
	});

	let elsewhereOpen = $state(false);
	let forwardOpen = $state(false);
	let forwardTo = $state('');
	let forwarding = $state(false);
	let forwardError = $state('');

	function failed(err: unknown) {
		toast.error(err instanceof Error && err.message ? err.message : t('fax.action_failed'));
	}

	async function act(what: () => Promise<void>, done: string) {
		try {
			await what();
			toast.success(done);
		} catch (err) {
			failed(err);
		}
	}

	async function print() {
		try {
			await store.print(f);
		} catch (err) {
			failed(err);
		}
	}

	async function remove() {
		const yes = await confirm({
			title: t('caller.fax.delete_title', { name }),
			message: t('caller.fax.delete_message'),
			confirmLabel: t('caller.fax.delete'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (yes) await act(() => store.remove(f), t('caller.fax.deleted'));
	}

	async function cancel() {
		const yes = await confirm({
			title: t('caller.fax.cancel_title'),
			message: t('caller.fax.cancel_message', { name }),
			confirmLabel: t('caller.fax.stop'),
			confirmIcon: ICONS.stop,
			danger: true
		});
		if (!yes) return;
		try {
			// It may have started in that moment: then it says so, and Stop is still there
			const stopped = await store.cancel(f);
			toast.success(t(stopped ? 'caller.fax.cancelled' : 'caller.fax.cancel_started'));
		} catch (err) {
			failed(err);
		}
	}

	async function forward(e: SubmitEvent) {
		e.preventDefault();
		const to = forwardTo
			.split(/[,;\s]+/)
			.map((x) => x.trim())
			.filter(Boolean);
		if (!to.length) return;
		forwarding = true;
		forwardError = '';
		try {
			await store.forwardByMail(f, to);
			forwardOpen = false;
			forwardTo = '';
			toast.success(tn('caller.fax.forwarded_one', 'caller.fax.forwarded_other', to.length));
		} catch (err) {
			forwardError = err instanceof Error && err.message ? err.message : t('fax.action_failed');
		} finally {
			forwarding = false;
		}
	}

	const answerDraft = $derived({ number: f.remote_number, name: f.remote_name, boxId: f.box_id });
</script>

<section class={['fax-detail', side && 'side']} aria-labelledby="fax-detail-title">
	<div class="head">
		{#if !side}
			<Button class="fax-back" variant="link" icon="arrow_back" onclick={() => store.open(null)}
				>{t('caller.fax.back')}</Button
			>
		{/if}
		<h2 id="fax-detail-title">{name}</h2>
		<p class="sub">
			<Time value={f.created_at} />{#each subParts as part (part)}<span>{part}</span>{/each}
		</p>
	</div>

	<FaxState fax={f} {store} />
	<FaxPrint fax={f} />

	<div class="actions">
		{#if store.allows(f, 'cancel')}
			<Button class="fax-cancel" variant="danger-quiet" icon={ICONS.stop} onclick={() => void cancel()}
				>{t('caller.fax.stop')}</Button
			>
		{:else if store.allows(f, 'retry')}
			<Button
				class="fax-retry"
				icon={ICONS.retry}
				onclick={() => void act(() => store.retry(f), t('caller.fax.retried'))}
				>{t('caller.fax.send_again')}</Button
			>
		{:else if store.allows(f, 'answer')}
			<Button class="fax-answer" icon={ICONS.send} onclick={() => store.compose(answerDraft)}
				>{t('caller.fax.answer')}</Button
			>
		{/if}
		{#if f.has_document}
			<Button icon={ICONS.download} href={documentURL(f.id, true)}>{t('caller.fax.download_pdf')}</Button>
		{/if}
		{#if store.allows(f, 'print')}
			<Button class="fax-print" icon="print" onclick={() => void print()}
				>{t(f.print ? 'fax.print.again' : 'fax.print.action')}</Button
			>
		{:else if f.print?.elsewhere}
			<Button class="fax-print-elsewhere" icon="print" onclick={() => (elsewhereOpen = true)}
				>{t('fax.print.elsewhere')}</Button
			>
		{/if}
		<span class="apart">
			<MenuButton kebab label={t('caller.fax.more', { name })}>
				{#if store.allows(f, 'print_elsewhere') && !f.print?.elsewhere}
					<MenuItem class="act-print-elsewhere" icon="print" onselect={() => (elsewhereOpen = true)}
						>{t('fax.print.elsewhere')}</MenuItem
					>
				{/if}
				{#if store.allows(f, 'forward')}
					<MenuItem class="act-forward" icon={ICONS.send} onselect={() => (forwardOpen = true)}
						>{t('caller.fax.forward')}</MenuItem
					>
				{/if}
				{#if store.allows(f, 'unread')}
					<MenuItem
						class="act-unread"
						icon={ICONS.view}
						onselect={() => void act(() => store.unreadAgain(f), t('fax.marked_unread'))}
						>{t('caller.fax.mark_unread')}</MenuItem
					>
				{/if}
				{#if store.allows(f, 'new_to')}
					<MenuItem icon={ICONS.send} onselect={() => store.compose(answerDraft)}
						>{t('caller.fax.new_to')}</MenuItem
					>
				{/if}
				<MenuItem
					class="act-delete"
					icon={ICONS.delete}
					danger
					disabled={!store.allows(f, 'delete')}
					onselect={() => void remove()}>{t('caller.fax.delete_ask')}</MenuItem
				>
			</MenuButton>
		</span>
	</div>

	{#if children}<div class="pages">{@render children()}</div>{/if}
</section>

{#if elsewhereOpen}
	<PrintElsewhere fax={f} {store} onclose={() => (elsewhereOpen = false)} />
{/if}

{#if forwardOpen}
	<Dialog
		open
		title={t('caller.fax.forward_title')}
		class="fax-forward-dialog"
		onclose={() => (forwardOpen = false)}
		beforeclose={() => !forwarding}
	>
		<form id="fax-forward-form" onsubmit={(e) => void forward(e)} novalidate>
			<Field
				label={t('caller.fax.forward_to')}
				hint={store.forward === 'domains' && store.forwardDomains.length
					? t('caller.fax.forward_domains', { domains: formatWords(store.forwardDomains) })
					: undefined}
			>
				{#snippet children(fl)}<Input
						{...fl}
						type="email"
						multiple
						autocomplete="email"
						placeholder={t('caller.fax.forward_placeholder')}
						data-autofocus
						bind:value={forwardTo}
					/>{/snippet}
			</Field>
			<FormStatus message={forwardError} tone="error" />
		</form>
		{#snippet footer()}
			<Button onclick={() => (forwardOpen = false)}>{t('common.cancel')}</Button>
			<Button
				variant="primary"
				type="submit"
				form="fax-forward-form"
				busy={forwarding}
				disabled={!forwardTo.trim()}>{t('caller.fax.forward_send')}</Button
			>
		{/snippet}
	</Dialog>
{/if}

<style>
	.fax-detail {
		display: grid;
		gap: var(--space-4);
		align-content: start;
	}
	.head {
		display: grid;
		gap: var(--space-1);
		justify-items: start;
	}
	.head h2 {
		margin: 0;
	}
	.sub {
		display: flex;
		flex-wrap: wrap;
		gap: 0 var(--space-3);
		margin: 0;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
	}
	.apart {
		margin-inline-start: auto;
	}
</style>
