/**
 * The call flow editor's one brain: the draft with undo (FlowEditor), what
 * the server says about it, the names things go by, the shape and the
 * layout of the flow, and everything a person does to it. The map, the
 * list, the settings panel, the step picker and the try-out all work on
 * this one object, so an edit is written once and means the same
 * everywhere.
 */
import { tick } from 'svelte';
import type {
	CallFlowDetail,
	Catalogue,
	Config,
	Figures,
	Finding,
	FlowDocument,
	FlowNode,
	TraceEvent
} from '#lib/api/callflows.ts';
import type { DestinationOption } from '#lib/api/trunks.ts';
import { formatNumber, formatWords } from '#lib/i18n/format.ts';
import { t, tn } from '#lib/i18n/i18n.svelte.ts';
import { announce } from '#lib/ui/announce.svelte.ts';
import { confirm } from '#lib/ui/dialogs.svelte.ts';
import { toast } from '#lib/ui/toasts.svelte.ts';
import { stepClipboard } from './clipboard.svelte.ts';
import {
	along,
	goesOn,
	canMove,
	copySteps,
	ensureVariable,
	insertStep,
	leftOpen,
	moveStep,
	NEW_VARIABLE,
	pasteSteps,
	removeStep,
	send,
	type Fragment
} from './edits.ts';
import { FlowEditor } from './editor.svelte.ts';
import { firstOf, grouped, setOf } from './group.ts';
import { plainPort, portLabel } from './labels.ts';
import { optionalPorts, shapeOf, waysOf, type Lane, type Shape, type Way } from './lanes.ts';
import { layoutOf, STEP_H, STEP_W, type MapLayout } from './layout.ts';
import { listRows } from './list.ts';
import { addNode, componentOf, defaultsOf, updateNode } from './model.ts';
import { either, makeNames, promptText, type Prompt } from './names.ts';
import { NEEDED } from './needed.ts';
import { arrange, hangsUnder, offsetsOf, placeBy, tidy, type Offset } from './placed.ts';
import { departmentHours, withHours, type HoursChoice } from './officehours.ts';
import {
	messageVariables,
	refusal,
	restrictedIn,
	typeReason,
	withoutAttachments,
	type Restricted
} from './restricted.ts';
import { sentence } from './sentence.ts';
import { textWidth } from './text-width.ts';

export interface Option {
	value: string;
	label: string;
}

/** What waits for a place: steps for a + , or the end of a line for a step */
export type Placing =
	| { kind: 'new'; type: string }
	| { kind: 'move'; id: string }
	| { kind: 'paste'; fragment: Fragment }
	| { kind: 'link'; ways: readonly Way[] };

/** What the open view does with a step dragged in from the sidebar; the point is the pointer's */
export interface DropPlace {
	over(p: { x: number; y: number } | null): void;
	drop(p: { x: number; y: number }): void;
}

/** Where the step picker is open: the line, and what it opens beside */
export interface Picking {
	ways: readonly Way[];
	anchor: HTMLElement | null;
}

const named = (d: DestinationOption): Option => ({
	value: d.id,
	label: d.name ? `${d.name} (${d.number})` : d.number
});

export class Designer {
	readonly editor: FlowEditor;
	readonly readonly: boolean;

	flow = $state.raw<CallFlowDetail | null>(null);
	catalogue = $state.raw<Catalogue | null>(null);
	findings = $state.raw<Finding[]>([]);
	prompts = $state.raw<Prompt[]>([]);
	destinations = $state.raw<DestinationOption[]>([]);
	/** The Discord channels the flow's department may use, by id: with several companies its own; null while not known */
	usableChannels = $state.raw<ReadonlySet<string> | null>(null);
	extensions = $state.raw<Option[]>([]);
	schedules = $state.raw<(HoursChoice & { name: string })[]>([]);
	/** The real calls of the last days at each step and way */
	figures = $state.raw<Figures | null>(null);
	/** What the try-out has done so far, and the step it stands at */
	trace = $state.raw<readonly TraceEvent[]>([]);
	at = $state('');
	/** The step a search stands at */
	found = $state('');

	picking = $state.raw<Picking | null>(null);
	placing = $state.raw<Placing | null>(null);
	/** The pointer holds what waits for a place */
	dragging = $state(false);
	/** The map or the list, whichever is open */
	dropPlace: DropPlace | null = null;
	/** The step that is being placed by hand right now, and how far from its own place */
	held = $state.raw<({ id: string } & Offset) | null>(null);
	/** What the view puts the keyboard on next: a key of the map and the list */
	focus = $state.raw<{ key: string } | null>(null);
	/** The step that stays where it is on the map while the flow changes around it */
	anchor = '';
	/** The setting the panel puts the keyboard on next; '' for the first one */
	field = $state.raw<{ name: string } | null>(null);

	constructor(readonly_: boolean) {
		this.readonly = readonly_;
		this.editor = new FlowEditor(() => this.restricted);
	}

	/** Where the person lacks the permission for some steps */
	readonly restricted = $derived.by<Restricted>(() =>
		this.readonly
			? {}
			: {
					texts: this.flow?.sms_permission_required_in,
					recordings: this.flow?.recording_permission_required_in
				}
	);
	readonly doc = $derived.by(() => this.editor.doc);
	readonly selected = $derived.by(() => this.doc.nodes.find((n) => n.id === this.editor.selected) ?? null);
	readonly shape = $derived.by(() => shapeOf(this.doc, this.catalogue));
	readonly rows = $derived.by(() => listRows(this.shape));
	/** Every step at its own place */
	readonly #own = $derived.by(() => this.#layoutOf(this.shape));
	readonly offsets = $derived.by(() => offsetsOf(this.doc));
	readonly layout = $derived.by(() => {
		const { held } = this;
		return arrange(this.#own, this.shape, held ? offsetsOf(placeBy(this.doc, held.id, held)) : this.offsets);
	});
	readonly scheduleOptions = $derived.by(() => this.schedules.map((s) => ({ value: s.id, label: s.name })));
	readonly names = $derived.by(() =>
		makeNames({
			prompts: this.prompts,
			destinations: this.destinations,
			schedules: this.scheduleOptions,
			extensions: this.extensions
		})
	);
	readonly promptOptions = $derived.by(() =>
		this.prompts.map((p) => ({ value: p.key, label: promptText(p) }))
	);
	readonly queues = $derived.by(() => this.destinations.filter((d) => d.kind === 'queue').map(named));
	/** The Discord channels a flow may connect a call to */
	readonly discordChannels = $derived.by(() => {
		// One a step has already stays shown, so it can be changed
		const set = this.doc.nodes.filter((n) => n.type === 'discord').map((n) => n.config.channel_id);
		return this.destinations
			.filter(
				(d) =>
					d.kind === 'discord_channel' &&
					(!this.usableChannels || this.usableChannels.has(d.id) || set.includes(d.id))
			)
			.map(named);
	});
	/** The other flows a sub-flow step may run */
	readonly flows = $derived.by(() =>
		this.destinations
			.filter(
				(d) =>
					d.kind === 'call_flow' && d.id !== this.flow?.id && d.department_id === this.flow?.department_id
			)
			.map(named)
	);
	/** The findings in words: steps by what they do and ways by the words on their line, never by their ids */
	readonly told = $derived.by(() =>
		this.findings.map((f) => {
			let message = f.message;
			const { nodes, port } = f.params;
			if (nodes) {
				const names = nodes.split(/,\s*/).map((id) => this.nameOf(id) || id);
				message = message.replace(nodes, () => formatWords(names));
			}
			const node = this.shape.nodes.get(f.node_id);
			if (port && node) message = message.replace(plainPort(port), () => portLabel(node, port));
			return message === f.message ? f : { ...f, message };
		})
	);
	/** The lines that lead nowhere and the problem that is: it shows at their end, not at the step */
	readonly openEnds = $derived.by(() => {
		const laneOf = (f: Finding) =>
			this.shape.lanes.get(f.node_id)?.find((l) => l.kind === 'open' && l.ports.includes(f.params.port ?? ''))
				?.key ?? '';
		return firstOf(
			this.told.filter((f) => f.code === 'port_unconnected' && laneOf(f)),
			laneOf
		);
	});
	/** The problems of each step; what is about the whole flow shows at the start */
	readonly problems = $derived.by(() =>
		grouped(
			this.told.filter((f) => f.code !== 'port_unconnected'),
			(f) => f.node_id || (this.shape.roots[0] ?? '')
		)
	);
	/** The steps and the ways the tried call has passed */
	readonly passed = $derived.by(() =>
		setOf(this.trace.filter((e) => e.event === 'entered').map((e) => e.node_id))
	);
	readonly taken = $derived.by(() =>
		setOf(this.trace.filter((e) => e.event === 'port').map((e) => `${e.node_id}:${e.port}`))
	);
	readonly #sentences = $derived.by(() => {
		const names = this.names;
		const done = new WeakMap<FlowNode, string>();
		return (n: FlowNode) => {
			let s = done.get(n);
			if (s === undefined) done.set(n, (s = sentence(n, names, t)));
			return s;
		};
	});
	/** The steps a line can go on at, by what they do */
	readonly targets = $derived.by(() =>
		this.rows.flatMap((r) =>
			r.kind === 'step' && r.node.type !== 'start'
				? [{ value: r.node.id, label: this.nameOf(r.node.id) }]
				: []
		)
	);

	/** The problems in the order of the flow; each with the end of a line it is at, '' for a step */
	readonly inOrder = $derived.by(() =>
		this.rows.flatMap((r): { finding: Finding; end: string }[] => {
			if (r.kind === 'step')
				return (this.problems.get(r.node.id) ?? []).map((finding) => ({ finding, end: '' }));
			const finding = r.kind === 'open' ? this.openEnds.get(r.lane.key) : undefined;
			return finding && r.kind === 'open' ? [{ finding, end: r.lane.key }] : [];
		})
	);

	#layoutOf(shape: Shape): MapLayout {
		return layoutOf(shape, (l) => textWidth(this.laneText(l)) + 24);
	}

	/** What a step does, in words */
	say(n: FlowNode): string {
		return this.#sentences(n);
	}

	/** A step by the name the person gave it, else by what it does */
	nameOf(id: string): string {
		const n = this.shape.nodes.get(id);
		return n ? n.label || this.say(n) : '';
	}

	/** The words on a line: when it is taken */
	laneText(lane: Lane): string {
		const n = this.shape.nodes.get(lane.from);
		return n ? either(lane.ports.map((p) => portLabel(n, p))) : '';
	}

	/** The real calls that took a line, null while the figures are off */
	laneCalls(lane: Lane): string {
		if (!this.figures || !lane.to) return '';
		return this.callsText(
			this.figures.ways.find((w) => w.from === lane.from && w.to === lane.to)?.calls ?? 0
		);
	}

	stepCalls(id: string): string {
		return this.figures ? this.callsText(this.figures.steps[id] ?? 0) : '';
	}

	callsText(n: number): string {
		return tn('callflows.story.figure_one', 'callflows.story.figure_other', n, { count: formatNumber(n) });
	}

	select(id: string | null): void {
		if (this.editor.selected === id) return;
		this.anchor = '';
		this.editor.selected = id;
		this.editor.breakMerge();
	}

	/** Takes a change back or makes it again; the keyboard stays in the flow when its step went with it */
	undo(again = false): void {
		if (again) this.editor.redo();
		else this.editor.undo();
		void tick().then(() => {
			if (document.activeElement !== document.body) return;
			const id = [this.anchor, this.shape.roots[0]].find((x) => x && this.shape.nodes.has(x));
			if (id) this.focus = { key: `step:${id}` };
		});
	}

	/** Closes the settings and puts the keyboard back on the step */
	close(): void {
		const id = this.editor.selected;
		this.select(null);
		if (id) this.focus = { key: `step:${id}` };
	}

	/** Shows a problem at the step and the setting it is about, or at the end of its line */
	show({ finding: f, end }: { finding: Finding; end: string }): void {
		if (end) {
			this.focus = { key: `end:${end}` };
			return;
		}
		const id = f.node_id || (this.shape.roots[0] ?? '');
		if (!this.shape.nodes.has(id)) return;
		this.select(id);
		this.field = { name: f.field.split('.')[0] ?? '' };
	}

	pick(ways: readonly Way[], anchor: HTMLElement | null): void {
		if (!this.readonly && ways.length) this.picking = { ways, anchor };
	}

	/** The new step's settings: the component's defaults and what the flow already knows */
	#newConfig(type: string): {
		config: Config;
		variable?: { name: string; type: 'string' | 'number' | 'boolean' };
	} {
		const comp = componentOf(this.catalogue, type);
		const config = comp ? defaultsOf(comp) : {};
		if (type === 'office_hours')
			// The department's own hours, never another's (#1014)
			config.schedule_id = departmentHours(this.schedules, this.flow?.department_id ?? '');
		if (type === 'email') {
			const [message] = this.restricted.recordings ? [] : messageVariables(this.doc);
			if (message) {
				config.recording = message;
				config.subject = t('callflows.new_mail_subject', { number: '{{caller.number}}' });
				config.body = t('callflows.new_mail_body', { number: '{{caller.number}}' });
			}
		}
		const variable = NEW_VARIABLE[type];
		if (variable) config.variable = variable.name;
		return variable ? { config, variable } : { config };
	}

	/** Takes a ready flow instead of an empty one, with the department's office hours */
	take(doc: FlowDocument): void {
		const ready = this.restricted.recordings ? withoutAttachments(doc) : doc;
		this.editor.apply(withHours(ready, departmentHours(this.schedules, this.flow?.department_id ?? '')));
	}

	/** Puts a step at a point of the map */
	#putAt(doc: FlowDocument, id: string, at: { x: number; y: number }): FlowDocument {
		const bare = placeBy(doc, id, null);
		const shape = shapeOf(bare, this.catalogue);
		const own = arrange(this.#layoutOf(shape), shape, offsetsOf(bare)).steps.find((s) => s.id === id);
		return own ? placeBy(bare, id, { x: at.x - own.x, y: at.y - own.y }) : bare;
	}

	/** Places a step so far from its own place; several in a row are one step of undo */
	placeStep(id: string, by: Offset, merge = ''): void {
		if (this.readonly || this.shape.nodes.get(id)?.type === 'start') return;
		this.anchor = hangsUnder(this.shape).get(id) ?? '';
		this.editor.apply(placeBy(this.doc, id, by), merge);
	}

	/** Puts every step back to its own place */
	tidy(): void {
		if (this.readonly) return;
		this.anchor = this.shape.roots[0] ?? '';
		this.editor.apply(tidy(this.doc));
	}

	/** Adds a step on a line and opens it; without a line it stands apart, around the point given */
	add(type: string, ways: readonly Way[], apart?: { x: number; y: number }): void {
		const comp = componentOf(this.catalogue, type);
		if (!comp || this.readonly || typeReason(this.restricted, type)) return;
		const { config, variable } = this.#newConfig(type);
		const doc = variable ? ensureVariable(this.doc, variable.name, variable.type) : this.doc;
		this.anchor = ways[0]?.from ?? this.shape.roots[0] ?? '';
		let added: { doc: FlowDocument; id: string };
		if (apart) {
			added = addNode(doc, comp, { x: 0, y: 0 });
			added.doc = this.#putAt(updateNode(added.doc, added.id, { config }), added.id, {
				x: apart.x - STEP_W / 2,
				y: apart.y - STEP_H / 2
			});
		} else added = insertStep(doc, this.catalogue, ways, comp, config);
		this.editor.apply(added.doc);
		this.editor.selected = added.id;
		const node = added.doc.nodes.find((n) => n.id === added.id);
		if (!node) return;
		announce(t('callflows.added_node', { name: this.say(node) }));
		// The first setting the step can't work without gets the keyboard
		const empty = comp.fields?.find(
			(f) =>
				NEEDED[type]?.includes(f.name) &&
				(f.required || f.kind === 'destination' || type === 'play') &&
				!filled(node.config[f.name])
		);
		if (empty && !matchMedia('(pointer: coarse)').matches) this.field = { name: empty.name };
		else this.focus = { key: `step:${added.id}` };
	}

	/** Sends a line to a step that is already in the flow */
	link(ways: readonly Way[], to: string): void {
		if (this.readonly || to === this.doc.nodes.find((n) => n.type === 'start')?.id) return;
		this.anchor = ways[0]?.from ?? '';
		const next = send(this.doc, ways, to);
		// A step that stood apart where a person put it stays there when a line reaches it
		const at =
			this.offsets.has(to) && this.shape.roots.includes(to)
				? this.layout.steps.find((s) => s.id === to)
				: undefined;
		this.editor.apply(at ? this.#putAt(next, to, at) : next);
		const w = ways[0];
		if (to) announce(t('callflows.story.went_on_at', { step: this.nameOf(to) }));
		if (w) this.focus = { key: `step:${w.from}` };
	}

	/** Where a way goes, set in the panel: the keyboard stays there */
	redirect(ways: readonly Way[], to: string): void {
		if (!this.readonly) this.editor.apply(send(this.doc, ways, to));
	}

	canPaste(frag = stepClipboard.fragment): boolean {
		return !this.readonly && !!frag && !frag.nodes.some((n) => restrictedIn(this.restricted, n));
	}

	paste(ways: readonly Way[], frag: Fragment | null = stepClipboard.fragment): void {
		if (!frag || this.readonly || !ways.length) return;
		const refused = frag.nodes.find((n) => restrictedIn(this.restricted, n));
		if (refused) {
			toast.error(refusal(this.restricted, refused));
			return;
		}
		this.anchor = ways[0]?.from ?? '';
		const res = pasteSteps(this.doc, this.catalogue, ways, frag, this.flow?.id);
		this.editor.apply(res.doc);
		announce(
			tn('callflows.story.pasted_one', 'callflows.story.pasted_other', frag.nodes.length, {
				count: formatNumber(frag.nodes.length)
			})
		);
		this.focus = { key: `step:${res.id}` };
	}

	/** The line after a step: its only way on; null when it has several or none */
	after(id: string): Way[] | null {
		const lanes = this.shape.lanes.get(id) ?? [];
		const only = lanes[0];
		const n = this.shape.nodes.get(id);
		if (lanes.length !== 1 || !only || !n) return null;
		return only.ports.some((p) => optionalPorts(n, this.catalogue).has(p)) ? null : waysOf(only);
	}

	/** Pastes after a step, or asks where when the step has no single way on */
	pasteAfter(id: string, frag: Fragment | null = stepClipboard.fragment): void {
		if (!frag || !this.canPaste(frag)) return;
		const ways = this.after(id);
		if (ways) this.paste(ways, frag);
		else this.placing = { kind: 'paste', fragment: frag };
	}

	/** The steps in a paste event's text, or the last copied ones */
	clipboard(e: ClipboardEvent): Fragment | null {
		return stepClipboard.take(e.clipboardData?.getData('text/plain'));
	}

	fragment(id: string): Fragment | null {
		return copySteps(this.doc, id, this.flow?.id);
	}

	async copy(id: string): Promise<boolean> {
		const frag = this.fragment(id);
		if (!frag) return false;
		await stepClipboard.put(frag);
		toast.success(
			tn('callflows.story.copied_one', 'callflows.story.copied_other', frag.nodes.length, {
				count: formatNumber(frag.nodes.length)
			})
		);
		return true;
	}

	duplicate(id: string): void {
		const frag = this.fragment(id);
		if (!frag || !this.canPaste(frag)) return;
		const into = (this.shape.into.get(id) ?? []).flatMap(waysOf);
		// In front of the step, which follows the copy; after steps that end the call nothing could follow
		if (goesOn(this.catalogue, frag) && into.length) this.paste(into, frag);
		else this.placing = { kind: 'paste', fragment: frag };
	}

	/** Asks before more than the step itself goes */
	async #sure(id: string, cut: boolean): Promise<boolean> {
		const open = leftOpen(this.doc, id);
		const more = along(this.doc, id).steps.size - 1;
		const lanes = setOf(open.map((w) => w.from));
		if (lanes.size <= 1 && !more) return true;
		const ways = open.map((w) => {
			const n = this.shape.nodes.get(w.from) as FlowNode;
			return `${this.nameOf(w.from)}: ${portLabel(n, w.port)}`;
		});
		const step = this.nameOf(id);
		return confirm({
			title: t(cut ? 'callflows.story.cut_title' : 'callflows.story.remove_title', { step }),
			message: [
				more && !cut
					? tn('callflows.story.remove_message_one', 'callflows.story.remove_message_other', more, {
							count: formatNumber(more)
						})
					: '',
				lanes.size > 1
					? t(cut ? 'callflows.story.cut_open_ways' : 'callflows.story.remove_open_ways', {
							ways: formatWords(ways)
						})
					: ''
			]
				.filter(Boolean)
				.join(' '),
			confirmLabel: t(cut ? 'callflows.story.cut' : 'callflows.story.remove'),
			danger: !cut
		});
	}

	async cut(id: string): Promise<void> {
		if (this.readonly || (leftOpen(this.doc, id).length > 1 && !(await this.#sure(id, true)))) return;
		if (await this.copy(id)) this.#take(id);
	}

	async remove(id: string): Promise<void> {
		const n = this.shape.nodes.get(id);
		if (!n || n.type === 'start' || this.readonly || !(await this.#sure(id, false))) return;
		const name = this.nameOf(id);
		this.#take(id);
		announce(t('callflows.deleted_node', { name }));
	}

	#take(id: string): void {
		const before = (this.shape.into.get(id) ?? [])[0]?.from;
		this.anchor = before ?? '';
		this.editor.apply(removeStep(this.doc, id));
		this.editor.selected = null;
		this.focus = { key: `step:${before ?? this.shape.roots[0] ?? ''}` };
	}

	/** What goes along with the step that is moved: worked out once, not for every + */
	readonly #lifted = $derived.by(
		() => along(this.doc, this.placing?.kind === 'move' ? this.placing.id : '').steps
	);

	/** Whether what waits for a place may go here */
	fits(ways: readonly Way[]): boolean {
		const p = this.placing;
		if (!p || p.kind === 'link') return false;
		return p.kind !== 'move' ? ways.length > 0 : canMove(this.doc, p.id, ways, this.#lifted);
	}

	/** Puts what waits for a place on a line */
	place(ways: readonly Way[]): void {
		const p = this.placing;
		if (!p || !this.fits(ways)) return;
		this.placing = null;
		if (p.kind === 'new') this.add(p.type, ways);
		else if (p.kind === 'paste') this.paste(ways, p.fragment);
		else if (p.kind === 'move') {
			this.anchor = ways[0]?.from ?? '';
			this.editor.apply(moveStep(this.doc, this.catalogue, p.id, ways));
			announce(t('callflows.moved_step', { step: this.nameOf(p.id) }));
			this.focus = { key: `step:${p.id}` };
		}
	}
}

const filled = (v: unknown): boolean =>
	Array.isArray(v) ? v.length > 0 : v !== '' && v !== null && v !== undefined;
