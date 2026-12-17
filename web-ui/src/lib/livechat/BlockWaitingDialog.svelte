<!--
  Block the visitors waiting on a full widget (#1069): how long and why, as
  the visitor sheet's block asks it. The server blocks the address of every
  chat nobody answered yet on the widget, an IPv6 address by its /64, from
  the widget's department's live chat widgets, and ends those chats.
  Browser sessions prove the password again (StepUpHost on the page).
-->
<script lang="ts">
	import { blockWaitingVisitors, type BlockedWaiting, type BusyWidget } from '#lib/api/livechat.ts';
	import { t, tn } from '#lib/i18n/i18n.svelte.ts';
	import { BLOCK_HOURS, BLOCK_HOURS_KEY } from '#lib/livechat/widgets.ts';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';

	interface Props {
		widget: BusyWidget;
		onclose: () => void;
		ondone: (result: BlockedWaiting) => void;
	}

	let { widget, onclose, ondone }: Props = $props();

	let hours = $state('24');
	let reason = $state('');
	let busy = $state(false);
	let error = $state('');

	async function submit(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		error = '';
		try {
			ondone(
				await withStepUp(() =>
					blockWaitingVisitors(widget.widget_id, { hours: Number(hours), reason: reason.trim() })
				)
			);
		} catch (err) {
			const msg = failureText(err, t('live_chat.action_failed'));
			if (msg) error = msg;
		} finally {
			busy = false;
		}
	}
</script>

<Dialog
	class="block-waiting-dialog"
	size="small"
	title={t('live_chat.block_waiting_title', { widget: widget.widget_name })}
	message={tn('live_chat.block_waiting_message_one', 'live_chat.block_waiting_message_other', widget.waiting)}
	{onclose}
>
	<form id="block-waiting-form" onsubmit={submit} novalidate>
		<Field label={t('live_chat.block_for')}>
			{#snippet children(f)}<Select
					{...f}
					class="block-hours"
					data-autofocus
					options={BLOCK_HOURS.map((h) => ({ value: String(h), label: t(BLOCK_HOURS_KEY[h]) }))}
					bind:value={hours}
				/>{/snippet}
		</Field>
		<Field
			label={t('live_chat.block_reason')}
			hint={t('live_chat.block_reason_hint')}
			error={error || undefined}
		>
			{#snippet children(f)}<Input
					{...f}
					class="block-reason"
					maxlength={200}
					bind:value={reason}
				/>{/snippet}
		</Field>
	</form>
	{#snippet footer()}
		<Button onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="danger" type="submit" form="block-waiting-form" {busy}
			>{t('live_chat.block_waiting_confirm')}</Button
		>
	{/snippet}
</Dialog>
