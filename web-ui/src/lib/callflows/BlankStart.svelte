<!-- An empty flow: the one question it starts with, the common steps and the ready flows -->
<script lang="ts">
	import { listTemplates, type Template } from '#lib/api/callflows.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Icon from '#lib/ui/Icon.svelte';
	import type { Designer } from './designer.svelte.ts';
	import { stepIcon } from './icons.ts';
	import { ADD_KEY, STEP_GROUPS, textOf } from './labels.ts';
	import { waysOf } from './lanes.ts';
	import { componentOf } from './model.ts';
	import { TEMPLATE_KEY } from './templates.ts';

	let { d }: { d: Designer } = $props();

	const uid = $props.id();
	let templates = $state.raw<Template[]>([]);
	$effect(() => {
		const ctrl = new AbortController();
		listTemplates(ctrl.signal).then(
			(list) => (templates = list.filter((x) => TEMPLATE_KEY[x.id])),
			() => (templates = [])
		);
		return () => ctrl.abort();
	});
	const steps = $derived((STEP_GROUPS[0]?.types ?? []).filter((x) => componentOf(d.catalogue, x)));
	const ways = $derived([...d.shape.lanes.values()].flat().flatMap(waysOf));
</script>

<section class="blank" aria-labelledby={`${uid}-q`}>
	<h2 id={`${uid}-q`}>{t('callflows.blank_question')}</h2>
	<div class="cols">
		<ul>
			{#each steps as type (type)}
				<li>
					<button type="button" onclick={() => d.add(type, ways)}
						><Icon name={stepIcon(type)} />{textOf(ADD_KEY, type)}</button
					>
				</li>
			{/each}
		</ul>
		{#if templates.length}
			<div>
				<h3>{t('callflows.blank_ready')}</h3>
				<ul>
					{#each templates as x (x.id)}
						<li>
							<button
								type="button"
								title={t(TEMPLATE_KEY[x.id]?.about ?? '')}
								onclick={() => d.take(x.document)}>{t(TEMPLATE_KEY[x.id]?.title ?? '')}</button
							>
						</li>
					{/each}
				</ul>
			</div>
		{/if}
	</div>
</section>

<style>
	.blank {
		position: absolute;
		inset-block: 210px 0;
		inset-inline: 0;
		inline-size: fit-content;
		max-inline-size: 100%;
		box-sizing: border-box;
		margin-inline: auto;
		padding: 0 var(--space-4) var(--space-5);
		overflow-y: auto;
		background: var(--np-bg);
	}
	h2 {
		margin: 0 0 var(--space-4);
		font-size: var(--text-xl);
	}
	h3 {
		margin: 0 0 var(--space-1);
		padding-block: 11px;
		font-size: var(--text-base);
		color: var(--np-ink-2);
	}
	.cols {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-4) var(--space-7);
	}
	ul {
		margin: 0;
		padding: 0;
		list-style: none;
	}
	button {
		display: flex;
		align-items: center;
		gap: var(--space-3);
		min-block-size: 44px;
		padding: 0;
		border: 0;
		background: none;
		color: var(--np-blue-ink);
		font: 500 var(--text-md) / 1.3 var(--np-font-text);
		text-align: start;
		cursor: pointer;
	}
	button:hover {
		text-decoration: underline;
	}
	button :global(.material-icons) {
		color: var(--np-ink-2);
	}
</style>
