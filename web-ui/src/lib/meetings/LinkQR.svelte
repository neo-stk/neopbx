<!-- A meeting's link as a QR code, to go on with it on a phone or to show it to others in the room -->
<script lang="ts">
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import QR from '#lib/ui/QR.svelte';

	let { url, title, onclose }: { url: string; title: string; onclose: () => void } = $props();
</script>

<Dialog {title} size="small" {onclose}>
	<div class="link-qr">
		<QR text={url} label={t('meet.qr_label')} size={240} />
	</div>
	{#snippet footer()}<Button onclick={onclose}>{t('common.close')}</Button>{/snippet}
</Dialog>

<style>
	.link-qr {
		display: grid;
		justify-items: center;
	}
</style>
