<!--
  Block a visitor's address for this widget's department: how long, and why.
  The block applies only to this department's live chat widgets (chat and
  browser calls); the console, SIP and other departments' widgets are
  untouched. Browser sessions prove the password again (StepUpHost).
-->
<script lang="ts">
	import { blockVisitor, type Visitor } from '#lib/api/livechat.ts';
	import { formatDateTime } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { BLOCK_HOURS, BLOCK_HOURS_KEY } from '#lib/livechat/widgets.ts';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';

	interface Props {
		visitor: Visitor;
		onclose: () => void;
		ondone: (until: string, address?: string) => void;
	}

	let { visitor, onclose, ondone }: Props = $props();

	let hours = $state('24');
	let reason = $state('');
	let busy = $state(false);
	let error = $state('');

	async function submit(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		error = '';
		try {
			const b = await withStepUp(() =>
				blockVisitor(visitor.id, { hours: Number(hours), reason: reason.trim() })
			);
			ondone(b.expires_at ? formatDateTime(b.expires_at) : '', b.address);
		} catch (err) {
			const msg = failureText(err, t('live_chat.action_failed'));
			if (msg) error = msg;
		} finally {
			busy = false;
		}
	}
</script>

<Dialog
	class="block-dialog"
	size="small"
	title={t('live_chat.block_title', { address: visitor.address })}
	message={t('live_chat.block_message')}
	{onclose}
>
	<form id="block-form" onsubmit={submit} novalidate>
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
		<Button variant="danger" type="submit" form="block-form" {busy}>{t('live_chat.block_confirm')}</Button>
	{/snippet}
</Dialog>
