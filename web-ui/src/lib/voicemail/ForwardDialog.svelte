<script lang="ts">
	import {
		forwardMessage,
		listForwardTargets,
		type ForwardTarget,
		type Message,
		type MyBox
	} from '#lib/api/voicemail.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Select from '#lib/ui/Select.svelte';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { boxLabel } from './voicemail.ts';

	interface Props {
		message: Message;
		box: MyBox;
		onclose: () => void;
		onforwarded: () => void;
	}

	let { message, box, onclose, onforwarded }: Props = $props();

	let targets = $state.raw<ForwardTarget[]>([]);
	let target = $state('');
	let busy = $state(false);
	let error = $state('');

	$effect(() => {
		const controller = new AbortController();
		targets = [];
		target = '';
		error = '';
		listForwardTargets(box.id, controller.signal)
			.then((items) => {
				if (!controller.signal.aborted) targets = items;
			})
			.catch((err) => {
				if (controller.signal.aborted) return;
				error = err instanceof Error && err.message ? err.message : t('voicemail.list_failed');
			});
		return () => controller.abort();
	});

	const options = $derived.by(() => {
		const out: { value: string; label: string }[] = [{ value: '', label: t('voicemail.forward_pick') }];
		for (const item of targets) {
			const label = boxLabel(item);
			if (item.id !== box.id && label) out.push({ value: item.id, label });
		}
		return out;
	});

	async function send(e: SubmitEvent) {
		e.preventDefault();
		if (!target) {
			error = t('voicemail.forward_pick');
			return;
		}
		busy = true;
		error = '';
		try {
			await forwardMessage(message.id, target);
			toast.success(
				t('voicemail.forwarded_done', { box: options.find((o) => o.value === target)?.label ?? '' })
			);
			onforwarded();
			onclose();
		} catch (err) {
			error = err instanceof Error && err.message ? err.message : t('voicemail.action_failed');
		} finally {
			busy = false;
		}
	}
</script>

<Dialog title={t('voicemail.forward_title')} {onclose}>
	<form id="forward-form" onsubmit={send} novalidate>
		<Field label={t('voicemail.forward_to')} hint={t('voicemail.forward_hint')}>
			{#snippet children(f)}<Select {...f} class="forward-target" {options} bind:value={target} />{/snippet}
		</Field>
		<FormStatus tone={error ? 'error' : 'neutral'} message={error} />
	</form>
	{#snippet footer()}
		<Button onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" type="submit" form="forward-form" {busy}>{t('voicemail.forward')}</Button>
	{/snippet}
</Dialog>
