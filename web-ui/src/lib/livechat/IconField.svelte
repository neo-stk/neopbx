<!--
  The icon of a widget's button: the speech bubble, or a picture of one's
  own. A chosen picture is kept until the sheet saves; the preview beside it
  shows it.
-->
<script lang="ts">
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Field from '#lib/ui/Field.svelte';

	interface Props {
		/** The button has a picture of its own */
		own: boolean;
		onchoose: (file: File) => void;
		onremove: () => void;
	}

	let { own, onchoose, onremove }: Props = $props();

	let input = $state<HTMLInputElement | null>(null);

	function chosen() {
		const file = input?.files?.[0];
		if (input) input.value = '';
		if (file) onchoose(file);
	}
</script>

<Field label={t('live_chat.field_icon')} hint={t('live_chat.field_icon_hint')}>
	{#snippet children(f)}
		<div class="icon-field">
			<input
				bind:this={input}
				type="file"
				class="file"
				accept="image/jpeg,image/png,image/webp,image/gif"
				tabindex="-1"
				aria-hidden="true"
				onchange={chosen}
			/>
			<Button {...f} class="w-icon" size="sm" onclick={() => input?.click()}
				>{own ? t('account.picture_change') : t('account.picture_choose')}</Button
			>
			{#if own}
				<Button class="w-icon-remove" size="sm" variant="ghost" onclick={onremove}
					>{t('account.picture_remove')}</Button
				>
			{/if}
		</div>
	{/snippet}
</Field>

<style>
	.icon-field {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2) var(--space-3);
	}
	.file {
		display: none;
	}
</style>
