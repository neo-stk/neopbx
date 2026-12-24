<!--
  "What should happen?": opens right at the + that was pressed. The common
  steps come first, then the rest by what they are for, going on at a step
  that is already in the flow, and pasting copied steps. Typing narrows the
  list; the arrows go through it and Enter takes one, while the keyboard
  stays in the search field. On a phone it covers the lower half.
-->
<script lang="ts">
	import { tick, untrack } from 'svelte';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Icon from '#lib/ui/Icon.svelte';
	import SearchField from '#lib/ui/SearchField.svelte';
	import { openPopup } from '#lib/ui/popups.svelte.ts';
	import { portal } from '#lib/ui/portal.ts';
	import type { Designer, Picking } from './designer.svelte.ts';
	import { stepIcon } from './icons.ts';
	import { ADD_KEY, STEP_GROUPS, textOf, TYPE_ABOUT_KEY } from './labels.ts';
	import { componentOf } from './model.ts';
	import { typeReason } from './restricted.ts';

	let { d, picking: given }: { d: Designer; picking: Picking } = $props();

	// The page makes a new picker for each +; what it was opened for holds until its choice is done
	const picking = untrack(() => given);

	const uid = $props.id();
	let query = $state('');
	let goOn = $state(false);
	let at = $state(0);
	let panel = $state<HTMLElement | null>(null);
	let input = $state<HTMLInputElement | null>(null);

	interface Choice {
		id: string;
		group: string;
		icon: string;
		name: string;
		note: string;
		disabled: boolean;
		take: () => void;
	}

	const words = (s: string) => s.toLocaleLowerCase();
	const matches = (...texts: string[]) => {
		const q = words(query.trim());
		return !q || texts.some((x) => words(x).includes(q));
	};

	const steps = $derived(
		d.targets
			.filter((x) => matches(x.label))
			.map((x): Choice => ({
				id: `at:${x.value}`,
				group: t('callflows.story.go_on_at'),
				icon: stepIcon(d.shape.nodes.get(x.value)?.type ?? ''),
				name: x.label,
				note: '',
				disabled: false,
				take: () => d.link(picking.ways, x.value)
			}))
	);

	const choices = $derived.by(() => {
		if (goOn) return steps;
		const out: Choice[] = [];
		for (const g of STEP_GROUPS)
			for (const type of g.types) {
				if (!componentOf(d.catalogue, type)) continue;
				const name = textOf(ADD_KEY, type);
				if (!matches(name, textOf(TYPE_ABOUT_KEY, type, ''))) continue;
				const reason = typeReason(d.restricted, type);
				out.push({
					id: type,
					group: t(g.key),
					icon: stepIcon(type),
					name,
					note: reason,
					disabled: !!reason,
					take: () => d.add(type, picking.ways)
				});
			}
		const more = t('callflows.story.group.flow');
		if (d.canPaste() && matches(t('callflows.story.paste')))
			out.push({
				id: 'paste',
				group: more,
				icon: 'content_paste',
				name: t('callflows.story.paste'),
				note: '',
				disabled: false,
				take: () => d.paste(picking.ways)
			});
		if (query.trim()) out.push(...steps);
		else if (d.targets.length)
			out.push({
				id: 'at',
				group: more,
				icon: 'arrow_forward',
				name: t('callflows.story.go_on_at'),
				note: '',
				disabled: false,
				take: () => {
					goOn = true;
					at = 0;
					input?.focus();
				}
			});
		return out;
	});
	const now = $derived(choices[Math.min(at, choices.length - 1)]);

	function close(back: boolean) {
		if (d.picking !== picking) return;
		d.picking = null;
		if (back && picking.anchor?.isConnected) picking.anchor.focus({ preventScroll: true });
	}

	function take(c: Choice | undefined) {
		if (!c || c.disabled) return;
		if (c.id !== 'at') d.picking = null;
		c.take();
	}

	function onkeydown(e: KeyboardEvent) {
		const n = choices.length;
		if (e.key === 'Escape') {
			e.preventDefault();
			e.stopPropagation();
			if (goOn) goOn = false;
			else close(true);
		} else if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
			e.preventDefault();
			at = (Math.min(at, n - 1) + (e.key === 'ArrowDown' ? 1 : n - 1)) % Math.max(1, n);
			void tick().then(() =>
				panel?.querySelector('[aria-selected="true"]')?.scrollIntoView({ block: 'nearest' })
			);
		} else if (e.key === 'Enter') {
			e.preventDefault();
			take(now);
		} else if (e.key === 'Tab') {
			e.preventDefault();
			close(true);
		}
	}

	/** Beside the + where there is room for the list */
	function place(el: HTMLElement) {
		const a = picking.anchor?.getBoundingClientRect();
		if (!a || matchMedia('(max-width: 767px)').matches) return;
		const pad = 8;
		const vw = document.documentElement.clientWidth;
		const vh = window.innerHeight;
		const w = el.offsetWidth;
		const rtl = getComputedStyle(el).direction === 'rtl';
		const right = a.right + pad + w <= vw - pad;
		const left = a.left - pad - w >= pad;
		const x = (rtl ? left || !right : !right && left) ? a.left - pad - w : a.right + pad;
		const room = Math.min(520, vh - 2 * pad);
		el.style.left = `${Math.max(pad, Math.min(x, vw - w - pad))}px`;
		el.style.top = `${Math.max(pad, Math.min(a.top - 60, vh - room - pad))}px`;
		el.style.height = `${room}px`;
	}

	$effect(() => {
		const el = panel;
		if (!el) return;
		const release = openPopup(() => close(false));
		place(el);
		input?.focus({ preventScroll: true });
		const outside = (e: PointerEvent) => {
			if (!el.contains(e.target as Node)) close(false);
		};
		const again = () => place(el);
		document.addEventListener('pointerdown', outside, true);
		window.addEventListener('resize', again);
		return () => {
			document.removeEventListener('pointerdown', outside, true);
			window.removeEventListener('resize', again);
			release();
		};
	});
</script>

<div
	bind:this={panel}
	class="picker"
	role="dialog"
	aria-label={t('callflows.story.choose_title')}
	{@attach portal}
>
	<SearchField
		bind:element={input}
		label={goOn ? t('callflows.story.go_on_at') : t('callflows.story.choose_title')}
		value={query}
		role="combobox"
		aria-expanded="true"
		aria-controls={`${uid}-list`}
		aria-autocomplete="list"
		aria-activedescendant={now ? `${uid}-${now.id}` : undefined}
		oninput={(e) => {
			query = e.currentTarget.value;
			at = 0;
		}}
		{onkeydown}
	/>
	<div class="choices" id={`${uid}-list`} role="listbox" aria-label={t('callflows.story.choose_title')}>
		{#each choices as c, i (c.id)}
			{#if c.group !== choices[i - 1]?.group && (i > 0 || query.trim() || goOn)}
				<div class="group" role="presentation">{c.group}</div>
			{/if}
			<!-- The search field has the keyboard (aria-activedescendant) -->
			<!-- svelte-ignore a11y_click_events_have_key_events -->
			<div
				id={`${uid}-${c.id}`}
				class="choice"
				role="option"
				tabindex="-1"
				aria-selected={c === now}
				aria-disabled={c.disabled || undefined}
				onpointermove={() => (at = i)}
				onclick={() => take(c)}
			>
				<Icon name={c.icon} />
				<span class="name"
					>{c.name}{#if c.note}<small>{c.note}</small>{/if}</span
				>
			</div>
		{/each}
		{#if !choices.length}<p class="none">{t('callflows.story.search_none')}</p>{/if}
	</div>
</div>

<style>
	.picker {
		position: fixed;
		z-index: var(--layer-menu);
		display: flex;
		box-sizing: border-box;
		flex-direction: column;
		gap: var(--space-2);
		inline-size: 320px;
		padding: var(--space-3) 0 0;
		border: 1px solid var(--float-line);
		border-radius: var(--radius);
		background: var(--np-raised);
		color: var(--np-ink);
	}
	.picker > :global(.search-wrapper) {
		margin-inline: var(--space-3);
	}
	.choices {
		flex: 1;
		min-block-size: 0;
		padding-block-end: var(--space-2);
		overflow-y: auto;
	}
	.group {
		padding: var(--space-3) var(--space-4) var(--space-1);
		color: var(--np-ink-2);
		font-size: var(--text-sm);
	}
	.choice {
		display: flex;
		align-items: center;
		gap: var(--space-3);
		min-block-size: 38px;
		padding: 0 var(--space-4);
		cursor: pointer;
	}
	.choice[aria-selected='true'] {
		background: var(--np-hover);
	}
	.choice[aria-disabled] {
		color: var(--np-ink-2);
		cursor: not-allowed;
	}
	.choice > :global(.material-icons) {
		flex: none;
		color: var(--np-ink-2);
		font-size: 20px;
	}
	.name {
		min-inline-size: 0;
		padding-block: 6px;
		overflow-wrap: anywhere;
	}
	.name small {
		display: block;
		font-size: var(--text-sm);
	}
	.none {
		margin: var(--space-3) var(--space-4);
		color: var(--np-ink-2);
	}
	@media (max-width: 767px) {
		.picker {
			inset: auto 0 0;
			inline-size: auto;
			block-size: 70dvh;
			border-width: 1px 0 0;
		}
	}
	@media (pointer: coarse) {
		.choice {
			min-block-size: 46px;
		}
	}
	@media (forced-colors: active) {
		.choice[aria-selected='true'] {
			outline: 2px solid Highlight;
			outline-offset: -2px;
		}
	}
</style>
