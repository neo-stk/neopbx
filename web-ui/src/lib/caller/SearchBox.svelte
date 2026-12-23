<!--
  The desktop's search in the top bar: a combobox that opens with a click
  or Ctrl+K (the key caps show until it has the focus) and lists people,
  numbers, recent calls and what the lookup providers know under it. Arrow keys move through the results,
  Enter calls or opens the chosen one, Escape closes the list.
-->
<script lang="ts">
	import { listPhonebook, type PhonebookEntry } from '#lib/api/phonebook.ts';
	import { formatPhone, formatTime } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { phoneText } from '#lib/i18n/phone.ts';
	import { caller } from '#lib/webcaller/caller.svelte.ts';
	import { KIND_LABEL } from '#lib/webcaller/history.ts';
	import { LookupSearch, lookupProviders } from '#lib/webcaller/lookupsearch.svelte.ts';
	import { joinParts } from '#lib/i18n/parts.ts';
	import Avatar from './Avatar.svelte';
	import Glyph from './Glyph.svelte';
	import { presenceOf } from './people.ts';
	import PresenceMark from './PresenceMark.svelte';
	import { recent } from './recent.svelte.ts';
	import { searchAll, type SearchHit } from './search.ts';

	interface Props {
		element?: HTMLInputElement | null;
		oncall: (number: string) => void;
		onrecent: (id: string) => void;
	}

	let { element = $bindable(null), oncall, onrecent }: Props = $props();

	/** The letter of the search's shortcut, Ctrl+K in every language */
	const SEARCH_KEY = 'K';

	let query = $state('');
	let open = $state(false);
	let index = $state(0);
	let entries = $state.raw<PhonebookEntry[]>([]);

	let gen = 0;
	$effect(() => {
		const q = query.trim();
		const my = ++gen;
		if (q.length < 2) {
			entries = [];
			return;
		}
		const timer = setTimeout(() => {
			listPhonebook({ search: q, limit: 6 })
				.then((p) => my === gen && (entries = p.items))
				.catch(() => undefined);
		}, 200);
		return () => clearTimeout(timer);
	});

	const found = new LookupSearch();
	$effect(() => {
		if (open) lookupProviders.load();
		found.set(open ? query : '');
		return () => found.stop();
	});

	const hits = $derived(
		open
			? searchAll(query, {
					colleagues: caller.others,
					favourites: caller.favourites,
					entries,
					contacts: found.results.flatMap((r) => r.contacts),
					rows: recent.rows((id) => caller.colleagues.find((c) => c.extension_id === id)?.number ?? '')
				})
			: []
	);
	const chosen = $derived(Math.min(index, Math.max(0, hits.length - 1)));
	const GROUP: Record<SearchHit['group'], string> = {
		numbers: 'caller.search.numbers',
		people: 'caller.search.people',
		recent: 'caller.search.recent',
		providers: 'caller.search.providers'
	};

	function act(h: SearchHit) {
		open = false;
		query = '';
		element?.blur();
		if (h.group === 'numbers') oncall(h.number);
		else if (h.group === 'people') oncall(h.number);
		else if (h.group === 'recent') onrecent(h.row.id);
		else if (h.contact.numbers[0]) oncall(h.contact.numbers[0]);
		else window.open(h.contact.open_url, '_blank', 'noopener,noreferrer');
	}

	function onkeydown(e: KeyboardEvent) {
		if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
			e.preventDefault();
			open = true;
			const n = Math.max(1, hits.length);
			index = (chosen + (e.key === 'ArrowDown' ? 1 : -1) + n) % n;
		} else if (e.key === 'Enter') {
			e.preventDefault();
			const h = hits[chosen];
			if (h) act(h);
		} else if (e.key === 'Escape') {
			e.preventDefault();
			e.stopPropagation();
			open = false;
			query = '';
			element?.blur();
		}
	}
</script>

<div class="np-search" class:open>
	<Glyph name="search" size={20} />
	<input
		bind:this={element}
		bind:value={query}
		type="text"
		role="combobox"
		aria-autocomplete="list"
		aria-expanded={open}
		aria-controls="np-search-list"
		aria-activedescendant={open && hits.length ? `np-search-${chosen}` : undefined}
		aria-keyshortcuts="Control+K"
		aria-label={t('caller.search.label')}
		placeholder={t('caller.search.label')}
		autocomplete="off"
		spellcheck="false"
		onfocus={() => (open = true)}
		onblur={() => setTimeout(() => (open = false), 150)}
		oninput={() => {
			open = true;
			index = 0;
		}}
		{onkeydown}
	/>
	<span class="keys" aria-hidden="true"
		>{#each [t('caller.key.ctrl'), SEARCH_KEY] as k (k)}<kbd>{k}</kbd>{/each}</span
	>
	{#if open}
		<div class="pop" id="np-search-list" role="listbox" aria-label={t('caller.search.results')}>
			{#each hits as h, i (h.key)}
				{#if i === 0 || hits[i - 1]?.group !== h.group}<p class="group" role="presentation">
						{t(GROUP[h.group])}
					</p>{/if}
				<div
					id="np-search-{i}"
					class="hit"
					role="option"
					tabindex="-1"
					aria-selected={i === chosen}
					onmousedown={(e) => e.preventDefault()}
					onclick={() => act(h)}
					onkeydown={() => undefined}
				>
					<span class="icon">
						{#if h.group === 'numbers'}<Glyph name="call" />
						{:else if h.group === 'people'}<Avatar name={h.name} number={h.colleague?.number} size="s" />
						{:else if h.group === 'providers'}<Avatar name={h.contact.name || h.contact.company} size="s" />
						{:else}<Glyph name={h.row.kind} />{/if}
					</span>
					<span class="copy">
						{#if h.group === 'numbers'}
							<strong>{t('caller.search.call_number', { number: phoneText(h.number) })}</strong>
						{:else if h.group === 'people'}
							<strong>{h.name}</strong>
							<span
								>{#if h.colleague}<PresenceMark
										mark={presenceOf(h.colleague).mark}
										label={t(presenceOf(h.colleague).key)}
									/>{:else}{formatPhone(h.number)}{/if}</span
							>
						{:else if h.group === 'providers'}
							<strong>{h.contact.name || h.contact.company}</strong>
							<span
								>{joinParts([
									h.contact.provider_name,
									...(h.contact.numbers[0] ? [formatPhone(h.contact.numbers[0])] : [])
								])}</span
							>
						{:else}
							<strong>{h.row.name || formatPhone(h.row.number)}</strong>
							<span>{t(KIND_LABEL[h.row.kind].key)}, {formatTime(h.row.at)}</span>
						{/if}
					</span>
					<span class="end"
						>{#if i === chosen}{h.group === 'recent' || (h.group === 'providers' && !h.contact.numbers.length)
								? t('caller.search.open')
								: t('caller.dial.call')}<kbd>{t('caller.key.enter')}</kbd>{/if}</span
					>
				</div>
			{:else}
				{#if !found.busy && !found.notices.length}<p class="quiet">{t('caller.search.nothing')}</p>{/if}
			{/each}
			{#each found.results.filter((r) => r.failed) as r (r.provider.id)}
				<p class="quiet">{t('webcaller.contacts.provider_failed', { provider: r.provider.name })}</p>
			{/each}
			{#each found.notices as notice (notice)}<p class="quiet">{notice}</p>{/each}
		</div>
	{/if}
</div>

<style>
	.np-search {
		position: relative;
		display: flex;
		align-items: center;
		gap: var(--np-space-2);
		width: min(360px, 32vw);
		height: 40px;
		margin-inline-start: var(--np-space-6);
		padding: 0 var(--np-space-2) 0 var(--np-space-3);
		border: 1px solid var(--np-line-strong);
		border-radius: var(--np-radius-m);
		color: var(--np-ink-2);
	}
	.np-search:focus-within {
		outline: 2px solid var(--np-focus);
		outline-offset: 1px;
	}
	input {
		flex: 1;
		min-width: 0;
		border: 0;
		background: none;
		color: var(--np-ink);
		font: inherit;
		outline: none;
	}
	input::placeholder {
		color: var(--np-ink-2);
		opacity: 1;
	}
	.keys {
		display: flex;
		gap: var(--np-space-1);
	}
	.np-search:focus-within .keys {
		display: none;
	}
	kbd {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		min-width: 20px;
		height: 20px;
		padding: 0 5px;
		border: 1px solid var(--np-line-strong);
		border-bottom-width: 2px;
		border-radius: 5px;
		background: var(--np-bg);
		color: var(--np-ink-2);
		font: 500 var(--np-size-1) / 1 var(--np-font-text);
	}
	.pop {
		position: absolute;
		inset-inline-start: -1px;
		top: calc(100% + 8px);
		z-index: var(--layer-menu, 50);
		width: 360px;
		max-height: 70vh;
		overflow: auto;
		padding: var(--np-space-2);
		border: 1px solid var(--np-line);
		border-radius: var(--np-radius-l);
		background: var(--np-raised);
		box-shadow: var(--np-shadow);
		color: var(--np-ink);
	}
	.group {
		margin: 0;
		padding: var(--np-space-2) var(--np-space-2) var(--np-space-1);
		color: var(--np-ink-2);
		font-size: var(--np-size-1);
		font-weight: 500;
		line-height: var(--np-line-1);
	}
	.hit {
		display: flex;
		align-items: center;
		gap: var(--np-space-3);
		min-height: 48px;
		padding: var(--np-space-1) var(--np-space-2);
		border-radius: var(--np-radius-m);
		cursor: pointer;
	}
	.hit[aria-selected='true'] {
		background: var(--np-fill);
	}
	.icon {
		display: grid;
		flex: none;
		place-items: center;
		width: 32px;
		color: var(--np-ink-2);
	}
	.copy {
		display: grid;
		flex: 1;
		min-width: 0;
	}
	.copy strong {
		overflow: hidden;
		font-weight: 500;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.copy > span {
		color: var(--np-ink-2);
	}
	.end {
		display: inline-flex;
		align-items: center;
		gap: var(--np-space-2);
		color: var(--np-ink-2);
		font-size: var(--np-size-1);
	}
	.quiet {
		margin: 0;
		padding: var(--np-space-4) var(--np-space-2);
		color: var(--np-ink-2);
	}
	@media (hover: hover) {
		.hit:hover {
			background: var(--np-hover);
		}
	}
</style>
