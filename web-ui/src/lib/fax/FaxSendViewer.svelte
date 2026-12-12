<!--
  A page of a fax being written, large enough to read before it goes: the
  reader with the pages as the recipient gets them, the page that was
  chosen in view, arrow keys and Page Up, Page Down to move, a tap on the
  page to zoom. Back or Escape shows the sender again with nothing lost.
-->
<script lang="ts">
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Glyph from '#lib/caller/Glyph.svelte';
	import FaxReader from './FaxReader.svelte';
	import type { FaxSend } from './send.svelte.ts';

	let { send }: { send: FaxSend } = $props();

	let shown = $state(0);

	// The large pages at the width the viewer shows, at the screen's density
	$effect(() => {
		if (shown && send.viewing !== null)
			void send.loadLarge(shown * (typeof devicePixelRatio === 'number' ? devicePixelRatio : 1));
	});

	function onkeydown(e: KeyboardEvent) {
		if (e.key !== 'Escape') return;
		// Back to the sender, not out of the sheet
		e.preventDefault();
		e.stopPropagation();
		send.closePage();
	}
</script>

{#if send.preview && send.viewing !== null}
	<!-- svelte-ignore a11y_no_static_element_interactions -->
	<div class="np-fax-viewer" {onkeydown} bind:clientWidth={shown}>
		<button type="button" class="back" onclick={() => send.closePage()}
			><Glyph name="back" /><span>{t('caller.fax.back_to_sender')}</span></button
		>
		<FaxReader
			images={{ small: send.preview.images, large: send.large }}
			start={send.viewing}
			side={false}
			zoom
			autofocus
		/>
	</div>
{/if}

<style>
	.np-fax-viewer {
		display: grid;
		gap: var(--np-space-3);
		min-width: 0;
	}
	.back {
		display: inline-flex;
		align-items: center;
		justify-self: start;
		gap: var(--np-space-2);
		min-height: var(--np-touch);
		padding: 0 var(--np-space-3) 0 0;
		border: 0;
		background: none;
		color: var(--np-ink);
		font: inherit;
		font-weight: 500;
		cursor: pointer;
	}
	.back:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: 2px;
	}
</style>
