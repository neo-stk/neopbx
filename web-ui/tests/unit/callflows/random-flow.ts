/** Made-up flows with a seed, so a failure names a flow that can be made again */
import type { Edge, FlowDocument, FlowNode } from '../../../src/lib/api/callflows.ts';

function random(seed: number): () => number {
	let s = seed >>> 0;
	return () => {
		s = (s * 1664525 + 1013904223) >>> 0;
		return s / 2 ** 32;
	};
}

const SHAPES: { type: string; config: FlowNode['config']; ports: string[] }[] = [
	{ type: 'play', config: { prompts: [] }, ports: ['next'] },
	{ type: 'play', config: { prompts: [] }, ports: ['next'] },
	{
		type: 'menu',
		config: { prompts: [], options: ['1', '2', '3'] },
		ports: ['1', '2', '3', 'timeout', 'invalid']
	},
	{
		type: 'condition',
		config: {
			branches: [
				{ id: 'a', label: '', when: 'true' },
				{ id: 'b', label: '', when: 'true' }
			]
		},
		ports: ['a', 'b', 'else']
	},
	{ type: 'office_hours', config: { schedule_id: '1' }, ports: ['open', 'closed', 'break', 'holiday'] },
	{ type: 'email', config: {}, ports: ['sent', 'failed'] },
	{ type: 'transfer', config: { target: 'number' }, ports: ['after_call'] },
	{ type: 'disconnect', config: { prompts: [] }, ports: [] }
];

export function randomFlow(seed: number, count = 0): FlowDocument {
	const next = random(seed);
	const total = count || 2 + Math.floor(next() * 14);
	const nodes: FlowNode[] = [{ id: 'start', type: 'start', label: '', x: 0, y: 0, config: {} }];
	const edges: Edge[] = [];
	const ports: { from: string; port: string }[] = [{ from: 'start', port: 'next' }];
	const pick = <T>(list: T[]): T => list[Math.floor(next() * list.length)]!;
	for (let i = 1; i < total; i++) {
		const shape = pick(ports.length < 3 ? SHAPES.slice(0, 6) : SHAPES);
		const id = `n${i}`;
		nodes.push({ id, type: shape.type, label: '', x: 7 * i, y: 3 * i, config: shape.config });
		// Most steps hang on an open way, some on none
		if (next() < 0.93 && ports.length) {
			const way = ports.splice(Math.floor(next() * ports.length), 1)[0]!;
			edges.push({ ...way, to: id });
		}
		for (const port of shape.ports) ports.push({ from: id, port });
	}
	// Then ways that meet and ways back, to any step but the start
	for (const way of ports)
		if (next() < 0.55 && total > 1) edges.push({ ...way, to: pick(nodes.slice(1)).id });
	return {
		format: 'neopbx.call_flow',
		version: 1,
		time_zone: '',
		language: '',
		variables: [],
		nodes,
		edges,
		limits: { max_steps: 0, max_seconds: 0, max_requests: 0, max_mails: 0, max_calls: 0 },
		fallback: null
	};
}
