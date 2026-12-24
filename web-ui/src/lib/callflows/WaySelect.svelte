<!-- Where one way of a step goes on: a step that is there, a new one, or nothing yet -->
<script lang="ts">
	import type { FlowNode } from '#lib/api/callflows.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Field from '#lib/ui/Field.svelte';
	import Select from '#lib/ui/Select.svelte';
	import type { Designer } from './designer.svelte.ts';
	import { targetOf } from './model.ts';

	let { d, node, port, label }: { d: Designer; node: FlowNode; port: string; label: string } = $props();

	const NEW = '+';
	const to = $derived(targetOf(d.doc, node.id, port));
	const problem = $derived(
		d.findings.find((f) => f.code === 'port_unconnected' && f.node_id === node.id && f.params.port === port)
	);
</script>

<Field {label} error={problem && !to ? problem.message : undefined}>
	{#snippet children(f)}<Select
			{...f}
			options={[
				{ value: '', label: t('callflows.story.nothing_yet') },
				...(d.readonly ? [] : [{ value: NEW, label: t('callflows.add_step') }]),
				...d.targets
			]}
			value={d.shape.nodes.has(to) ? to : ''}
			disabled={d.readonly}
			onchange={(e) => {
				const el = e.currentTarget;
				const ways = [{ from: node.id, port }];
				if (el.value === NEW) {
					el.value = to;
					d.pick(ways, el);
				} else d.redirect(ways, el.value);
			}}
		/>{/snippet}
</Field>
