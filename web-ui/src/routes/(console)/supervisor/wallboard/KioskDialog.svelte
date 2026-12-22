<!--
  A wallboard's kiosk link (queue.edit), in a sheet so the step-up dialog
  can open on top of it: a read-only address that shows this one board on
  a screen without a sign-in. Making a link needs the password again in a
  browser (step-up, StepUpHost on the page) and replaces the old link; the
  address is shown once. End link… stops it.
-->
<script lang="ts">
	import { ApiError } from '#lib/api/client.ts';
	import { createKioskLink, revokeKioskLink, type Wallboard } from '#lib/api/supervisor.ts';
	import { formatDateTime } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { kioskURL } from '#lib/supervisor/board.ts';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import ValueCopy from '#lib/ui/ValueCopy.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';

	interface Props {
		board: Wallboard;
		onclose: () => void;
		onchanged: () => void;
	}

	let { board, onclose, onchanged }: Props = $props();

	let url = $state<string | null>(null);
	let busy = $state(false);
	let status = $state<{ state: 'idle' | 'error'; message: string }>({ state: 'idle', message: '' });
	// Follows the board until a link is made or ended here
	let hasLink = $derived(board.kiosk);

	async function make() {
		busy = true;
		status = { state: 'idle', message: '' };
		try {
			const link = await withStepUp(() => createKioskLink(board.id));
			url = kioskURL(window.location.origin, link.path);
			hasLink = true;
			onchanged();
		} catch (err) {
			const message = failureText(err, t('wallboard.action_failed'));
			if (message !== null) status = { state: 'error', message };
		} finally {
			busy = false;
		}
	}

	async function end() {
		const ok = await confirm({
			title: t('wallboard.kiosk_end_title'),
			message: t('wallboard.kiosk_end_confirm', { name: board.name }),
			confirmLabel: t('wallboard.kiosk_end'),
			confirmIcon: ICONS.revoke,
			danger: true
		});
		if (!ok) return;
		try {
			await revokeKioskLink(board.id);
			url = null;
			hasLink = false;
			toast.success(t('wallboard.kiosk_ended', { name: board.name }));
			onchanged();
		} catch (err) {
			status = {
				state: 'error',
				message: err instanceof ApiError && err.status !== 500 ? err.message : t('wallboard.action_failed')
			};
		}
	}
</script>

<Sheet class="kiosk-sheet" title={t('wallboard.kiosk_title', { name: board.name })} {onclose}>
	<div class="kiosk-body">
		<p>{t('wallboard.kiosk_explain')}</p>
		{#if url}
			<p class="kiosk-once" role="status">{t('wallboard.kiosk_once')}</p>
			<div class="kiosk-url"><ValueCopy value={url} label={t('wallboard.kiosk_link')} /></div>
		{:else if hasLink}
			<p>
				{t('wallboard.kiosk_exists', {
					hint: board.kiosk_hint,
					time: formatDateTime(board.kiosk_created_at)
				})}
			</p>
		{/if}
		<FormStatus {status} />
	</div>
	{#snippet footer()}
		{#if hasLink}
			<Button
				class="sheet-footer-start act-end"
				variant="danger-quiet"
				icon={ICONS.revoke}
				onclick={() => void end()}>{t('wallboard.kiosk_end_menu')}</Button
			>
		{/if}
		<Button onclick={onclose}>{t('common.close')}</Button>
		<Button class="act-make" variant="primary" icon={ICONS.link} {busy} onclick={() => void make()}
			>{hasLink ? t('wallboard.kiosk_replace') : t('wallboard.kiosk_make')}</Button
		>
	{/snippet}
</Sheet>

<style>
	.kiosk-body {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
	}
	.kiosk-body p {
		margin: 0;
	}
	.kiosk-once {
		font-weight: 600;
	}
	.kiosk-url {
		min-width: 0;
	}
</style>
