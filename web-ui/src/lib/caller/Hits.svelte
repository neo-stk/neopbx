<!--
  What the field found, under it: a grid with a row for everybody, the
  person in the first cell and their Call in the second. A click on the
  row opens the person, Call calls; one of several pasted numbers goes
  into the field instead. The arrow keys come from the field,
  which keeps the focus and names the chosen cell (aria-activedescendant).
-->
<script lang="ts">
	import { formatPhone } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { joinParts } from '#lib/i18n/parts.ts';
	import type { ProviderResult } from '#lib/webcaller/lookupsearch.svelte.ts';
	import Avatar from './Avatar.svelte';
	import type { Chosen, Hit } from './find.ts';
	import Glyph from './Glyph.svelte';
	import { presenceOf } from './people.ts';
	import PresenceMark from './PresenceMark.svelte';

	interface Props {
		id: string;
		hits: readonly Hit[];
		/** The cell the arrow keys chose */
		chosen: Chosen | null;
		/** The row Enter opens while nothing is chosen */
		first: boolean;
		/** Nobody is found and no search is under way */
		nothing: boolean;
		/** What providers did not answer or were asked too often */
		results: readonly ProviderResult[];
		notices: readonly string[];
		onopen: (hit: Hit) => void;
		oncall: (hit: Hit) => void;
	}

	let { id, hits, chosen, first, nothing, results, notices, onopen, oncall }: Props = $props();

	const isChosen = (i: number, call: boolean) =>
		chosen ? chosen.index === i && chosen.call === call : first && i === 0 && !call;
</script>

<!-- The field keeps the focus: a press here must not take it -->
<div class="pop" role="presentation" onmousedown={(e) => e.preventDefault()}>
	{#if hits.length}
		<div {id} role="grid" aria-label={t('caller.search.results')}>
			{#each hits as h, i (h.key)}
				<div class={['hit', (isChosen(i, false) || isChosen(i, true)) && 'chosen']} role="row">
					<div
						id="{id}-{i}"
						class="who"
						role="gridcell"
						tabindex="-1"
						aria-selected={isChosen(i, false)}
						onclick={() => onopen(h)}
						onkeydown={() => undefined}
					>
						<Avatar name={h.name} number={h.colleague?.number} />
						<span class="copy">
							<strong>{h.name || formatPhone(h.number)}</strong>
							<span
								>{#if h.colleague}<PresenceMark
										mark={presenceOf(h.colleague).mark}
										label={joinParts([t(presenceOf(h.colleague).key), h.colleague.number])}
									/>{:else if h.pasted}{h.pasted.fax
										? t('caller.tabs.fax')
										: ''}{:else if h.contact}{joinParts([
										h.contact.provider_name,
										...(h.number ? [formatPhone(h.number)] : [])
									])}{:else if h.name && h.number}{formatPhone(h.number)}{/if}</span
							>
						</span>
					</div>
					{#if h.number}
						<div
							id="{id}-{i}-call"
							class={['call', isChosen(i, true) && 'on']}
							role="gridcell"
							tabindex="-1"
							aria-selected={isChosen(i, true)}
							aria-label={t('webcaller.favourites.call_name', { name: h.name || formatPhone(h.number) })}
							onclick={() => oncall(h)}
							onkeydown={() => undefined}
						>
							<Glyph name="call" size={20} /><span>{t('caller.dial.call')}</span>
						</div>
					{/if}
				</div>
			{/each}
		</div>
	{:else if nothing}
		<p class="quiet">{t('caller.search.nothing')}</p>
	{/if}
	{#each results.filter((r) => r.failed) as r (r.provider.id)}
		<p class="quiet">{t('webcaller.contacts.provider_failed', { provider: r.provider.name })}</p>
	{/each}
	{#each notices as notice (notice)}<p class="quiet">{notice}</p>{/each}
</div>

<style>
	.pop {
		position: absolute;
		inset-inline: -1px;
		top: calc(100% + 8px);
		z-index: var(--layer-menu, 50);
		max-height: min(70vh, 560px);
		overflow: auto;
		padding: var(--np-space-2);
		border: 1px solid var(--np-line);
		border-radius: var(--np-radius-l);
		background: var(--np-raised);
		box-shadow: var(--np-shadow);
		color: var(--np-ink);
		scrollbar-width: thin;
	}
	.hit {
		display: flex;
		align-items: center;
		gap: var(--np-space-2);
		padding-inline-end: var(--np-space-1);
		border-radius: 10px;
	}
	.hit.chosen {
		background: var(--np-hover);
	}
	.who {
		display: flex;
		flex: 1;
		align-items: center;
		gap: var(--np-space-3);
		min-width: 0;
		min-height: var(--np-row);
		padding: var(--np-space-1) var(--np-space-2);
		cursor: pointer;
	}
	.copy {
		display: grid;
		flex: 1;
		min-width: 0;
	}
	.copy strong {
		overflow: hidden;
		font-size: var(--np-size-3);
		font-weight: 500;
		line-height: var(--np-line-3);
		text-overflow: ellipsis;
		white-space: nowrap;
		text-align: var(--np-start);
		unicode-bidi: plaintext;
	}
	.copy > span {
		color: var(--np-ink-2);
		font-variant-numeric: var(--np-numbers);
	}
	.call {
		display: inline-flex;
		flex: none;
		align-items: center;
		gap: 6px;
		min-height: var(--np-touch);
		padding: 0 var(--np-space-3);
		border-radius: var(--np-radius-round);
		background: var(--np-face);
		color: var(--np-ink);
		font-weight: 600;
		cursor: pointer;
	}
	.chosen > .call {
		background: var(--np-face-hover);
	}
	.call.on {
		outline: 2px solid var(--np-focus);
		outline-offset: -2px;
	}
	.quiet {
		margin: 0;
		padding: var(--np-space-3) var(--np-space-2);
		color: var(--np-ink-2);
	}
	@media (hover: hover) {
		.hit:hover {
			background: var(--np-hover);
		}
		.call:hover {
			background: var(--np-face-hover);
		}
	}
</style>
