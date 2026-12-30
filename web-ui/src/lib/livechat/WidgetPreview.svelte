<!--
  The widget as visitors see it, beside the fields of its look: drawn by
  the script websites load, open with a sample chat, and drawn again with
  every change (lib/livechat/preview.ts). Its button closes and opens it,
  which shows the animation.
-->
<script lang="ts">
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { draw, loadScript, loadTexts, type Sample } from './preview.ts';

	let { sample }: { sample: Sample } = $props();

	let stage = $state<HTMLElement | null>(null);
	let failed = $state(false);
	const wanted = $derived(JSON.stringify(sample));

	$effect(() => {
		const into = stage;
		const s = JSON.parse(wanted) as Sample;
		if (!into) return;
		let stale = false;
		Promise.all([loadScript(), loadTexts(s.language)]).then(
			([lib, own]) => {
				if (stale) return;
				failed = false;
				draw(lib, own, into, s);
			},
			() => {
				if (!stale) failed = true;
			}
		);
		return () => {
			stale = true;
		};
	});
</script>

<div class="preview" role="group" aria-label={t('live_chat.preview')}>
	{#if failed}<p class="failed" role="status">{t('live_chat.preview_failed')}</p>{/if}
	<!-- Escape closes the chat in the preview, not the sheet around it -->
	<!-- svelte-ignore a11y_no_static_element_interactions -->
	<div
		class="stage"
		hidden={failed}
		bind:this={stage}
		onkeydown={(e) => {
			if (e.key === 'Escape') e.stopPropagation();
		}}
	></div>
</div>

<style>
	.preview {
		position: relative;
		width: 300px;
		height: 498px;
		overflow: hidden;
		background: var(--bg-subtle);
	}
	/* The transform makes the stage what the widget's fixed place refers to; at three quarters the whole chat fits */
	.stage {
		width: 400px;
		height: 664px;
		transform: scale(0.75);
		transform-origin: 0 0;
	}
	.stage[hidden] {
		display: none;
	}
	.failed {
		margin: 0;
		padding: var(--space-3);
		color: var(--text-muted);
	}
</style>
