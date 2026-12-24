<!--
  What a step says: one line per thing, typed as it should be heard. The
  prompts the server has recordings of are offered by their words while
  typing, as are the messages this flow records; words that match none are
  spoken by text to speech. A prompt with values in it (a number, a key)
  asks for them below. Nobody needs a prompt's key.
-->
<script lang="ts">
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import IconButton from '#lib/ui/IconButton.svelte';
	import Input from '#lib/ui/Input.svelte';
	import { ICONS } from '#lib/util/display.ts';
	import type { Option } from './designer.svelte.ts';

	interface Item {
		prompt?: string;
		vars?: Record<string, string>;
		text?: string;
		recording?: string;
	}

	interface Props {
		label: string;
		value: unknown;
		promptOptions: readonly Option[];
		/** The variables the flow keeps messages in */
		recordings: readonly string[];
		/** All variables and built-in values, offered for a prompt's values */
		values: readonly string[];
		error?: string | undefined;
		/** The values the check misses, by line: the way to them when the prompts can't be read */
		missing?: readonly { line: number; name: string }[];
		disabled?: boolean;
		onchange: (value: Item[]) => void;
	}

	let {
		label,
		value,
		promptOptions,
		recordings,
		values,
		error,
		missing = [],
		disabled = false,
		onchange
	}: Props = $props();

	const uid = $props.id();
	const items = $derived(Array.isArray(value) ? (value as Item[]) : []);
	/** An empty line waits for the first words */
	const rows = $derived(items.length ? items : [{} as Item]);
	const texts = $derived(new Map(promptOptions.map((p) => [p.value, p.label])));

	let open = $state(-1);
	let at = $state(-1);
	let typed = $state(false);

	const recorded = (name: string) => t('callflows.story.recording_in', { name });
	const shown = (it: Item) =>
		it.prompt ? (texts.get(it.prompt) ?? it.prompt) : it.recording ? recorded(it.recording) : (it.text ?? '');

	/** The groups of prompts a flow says most often come first */
	const GROUPS = ['hours', 'general', 'flow', 'ivr', 'queue', 'unavailable'];
	const rank = (h: Hit) => {
		const at = GROUPS.indexOf((h.item.prompt ?? '').split('.')[0] ?? '');
		return h.item.recording ? -1 : at < 0 ? GROUPS.length : at;
	};

	const usual = (h: Hit) => rank(h) < GROUPS.length;

	interface Hit {
		item: Item;
		label: string;
		icon: string;
	}
	const hits = $derived.by((): Hit[] => {
		if (open < 0) return [];
		const q = typed
			? shown(rows[open] ?? {})
					.trim()
					.toLocaleLowerCase()
			: '';
		const all: Hit[] = [
			...recordings.map((r) => ({ item: { recording: r }, label: recorded(r), icon: 'voicemail' })),
			...promptOptions.map((p) => ({ item: { prompt: p.value }, label: p.label, icon: 'volume_up' }))
		];
		// A person looks for the meaning, not the exact words: what shares the most words comes first
		const words = q.split(/[^\p{L}\p{N}]+/u).filter((w) => w.length > 2 || w === q);
		if (!words.length) return all.sort((x, y) => rank(x) - rank(y));
		return all
			.map((h) => ({ h, n: words.filter((w) => h.label.toLocaleLowerCase().includes(w)).length }))
			.filter((x) => x.n > 0)
			.sort((x, y) => +usual(y.h) - +usual(x.h) || y.n - x.n || rank(x.h) - rank(y.h))
			.map((x) => x.h);
	});

	const set = (i: number, item: Item) => onchange(rows.map((r, j) => (j === i ? item : r)));

	/** Typed words: the prompt that says exactly this, a prompt's key where the prompts can't be read, else spoken text */
	function type(i: number, text: string) {
		typed = true;
		at = -1;
		open = i;
		const same = promptOptions.find((p) => p.label === text);
		if (same) set(i, { prompt: same.value });
		else if (!promptOptions.length && /^[a-z_]+(\.[a-z0-9_]+)+$/.test(text)) set(i, { prompt: text });
		else set(i, { text });
	}

	function take(i: number, h: Hit | undefined) {
		if (!h) return;
		set(i, h.item);
		open = -1;
	}

	function onkeydown(e: KeyboardEvent, i: number) {
		if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
			e.preventDefault();
			if (open !== i) {
				open = i;
				typed = false;
				at = 0;
			} else if (hits.length)
				at = (at + (e.key === 'ArrowDown' ? 1 : at < 0 ? hits.length : hits.length - 1)) % hits.length;
			requestAnimationFrame(() =>
				document.getElementById(`${uid}-${i}-${at}`)?.scrollIntoView({ block: 'nearest' })
			);
		} else if (e.key === 'Enter' && open === i && at >= 0) {
			e.preventDefault();
			take(i, hits[at]);
		} else if (e.key === 'Escape' && open === i) {
			e.preventDefault();
			e.stopPropagation();
			open = -1;
		}
	}

	/** The values a prompt's words ask for */
	const asks = (it: Item, i: number): string[] => [
		...new Set([
			...[...(it.prompt ? (texts.get(it.prompt) ?? '') : '').matchAll(/\{(\w+)\}/g)].map((m) => m[1] ?? ''),
			...Object.keys(it.vars ?? {}),
			...missing.filter((m) => m.line === i).map((m) => m.name)
		])
	];

	function setVar(i: number, name: string, text: string) {
		const it = rows[i] ?? {};
		const vars = Object.fromEntries(Object.entries({ ...it.vars, [name]: text }).filter(([, v]) => v !== ''));
		const { vars: _, ...rest } = it;
		set(i, Object.keys(vars).length ? { ...rest, vars } : rest);
	}
	const icon = (it: Item) =>
		it.recording ? 'voicemail' : it.prompt || !it.text ? 'volume_up' : 'text_fields';
</script>

<fieldset>
	<legend>{label}</legend>
	{#each rows as it, i (i)}
		<div class="line">
			<Icon name={icon(it)} />
			<div class="box">
				<Input
					role="combobox"
					aria-label={t('callflows.say_line', { n: String(i + 1) })}
					aria-expanded={open === i && hits.length > 0}
					aria-controls={`${uid}-${i}-list`}
					aria-autocomplete="list"
					aria-activedescendant={open === i && at >= 0 ? `${uid}-${i}-${at}` : undefined}
					autocomplete="off"
					placeholder={t('callflows.say_placeholder')}
					title={shown(it)}
					value={shown(it)}
					invalid={!!error}
					describedby={error ? `${uid}-error` : undefined}
					{disabled}
					oninput={(e) => type(i, e.currentTarget.value)}
					onclick={() => {
						if (open === i) return;
						open = i;
						typed = false;
						at = -1;
					}}
					onfocus={() => {
						if (shown(it)) return;
						open = i;
						typed = false;
						at = -1;
					}}
					onblur={() => (open = -1)}
					onkeydown={(e) => onkeydown(e, i)}
				/>
				{#if open === i && hits.length}
					<div class="hits" id={`${uid}-${i}-list`} role="listbox" aria-label={label}>
						{#each hits as h, n (h.item.prompt ?? `rec:${h.item.recording}`)}
							<!-- The field has the keyboard (aria-activedescendant) -->
							<!-- svelte-ignore a11y_click_events_have_key_events -->
							<div
								id={`${uid}-${i}-${n}`}
								class="hit"
								role="option"
								tabindex="-1"
								aria-selected={n === at}
								onpointerdown={(e) => e.preventDefault()}
								onclick={() => take(i, h)}
							>
								<Icon name={h.icon} />{h.label}
							</div>
						{/each}
					</div>
				{/if}
			</div>
			{#if !disabled && (rows.length > 1 || items.length)}
				<IconButton
					icon={ICONS.delete}
					label={t('callflows.remove_row', { what: label, n: String(i + 1) })}
					onclick={() => onchange(items.filter((_, j) => j !== i))}
				/>
			{/if}
		</div>
		{#each asks(it, i) as name (name)}
			<label class="value">
				<span>{name}</span>
				<Input
					list={`${uid}-values`}
					value={it.vars?.[name] ?? ''}
					{disabled}
					oninput={(e) => setVar(i, name, e.currentTarget.value)}
				/>
			</label>
		{/each}
	{/each}
	<datalist id={`${uid}-values`}
		>{#each values as x (x)}<option value={x}></option>{/each}</datalist
	>
	{#if error}<p class="error" id={`${uid}-error`}>{error}</p>{/if}
	{#if !disabled && items.length && shown(items[items.length - 1] ?? {})}
		<Button size="sm" flush icon={ICONS.add} onclick={() => onchange([...items, { text: '' }])}
			>{t('callflows.add_item')}</Button
		>
	{/if}
</fieldset>

<style>
	fieldset {
		min-inline-size: 0;
		margin: 0;
		padding: 0;
		border: 0;
	}
	legend {
		margin-block-end: var(--space-2);
		padding: 0;
		font-weight: var(--strong);
	}
	.line {
		display: flex;
		align-items: center;
		gap: var(--space-2);
		margin-block-end: var(--space-2);
	}
	.line > :global(.material-icons),
	.hit :global(.material-icons) {
		flex: none;
		color: var(--np-ink-2);
		font-size: 20px;
	}
	.box {
		position: relative;
		flex: 1;
		min-inline-size: 0;
	}
	.hits {
		position: absolute;
		z-index: 5;
		inset-block-start: calc(100% + 2px);
		inset-inline: 0;
		max-block-size: 18rem;
		overflow-y: auto;
		border: 1px solid var(--float-line);
		border-radius: var(--radius);
		background: var(--np-raised);
	}
	.hit {
		display: flex;
		align-items: center;
		gap: var(--space-2);
		min-block-size: 38px;
		padding: 6px var(--space-3);
		cursor: pointer;
	}
	.hit:is(:hover, [aria-selected='true']) {
		background: var(--np-hover);
	}
	.value {
		display: grid;
		grid-template-columns: 6rem 1fr;
		align-items: center;
		gap: var(--space-2);
		margin-block-end: var(--space-2);
		margin-inline-start: 28px;
	}
	.error {
		margin: 0 0 var(--space-2);
		color: var(--danger);
		font-size: var(--text-sm);
	}
</style>
