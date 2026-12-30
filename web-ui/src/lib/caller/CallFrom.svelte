<!--
  Call from and Number shown on the dial pad (#402): which device of the
  person places the call and which number an outside call shows. Each
  select is there only when there is a choice; the last choice stays for
  the next call (lib/webcaller/callfrom.ts). When the outbound rule of the
  number to call sets what is shown, that number stands there instead of
  the select, because a choice would change nothing.
-->
<script lang="ts">
	import { formatPhone } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { getShownCallerID } from '#lib/api/owndevices.ts';
	import { caller } from '#lib/webcaller/caller.svelte.ts';
	import { offersChoice, otherDevices } from '#lib/webcaller/callfrom.ts';
	import Glyph from './Glyph.svelte';

	/** The number Call would dial; '' with none */
	let { to = '' }: { to?: string } = $props();

	/** The number the rule sets for a call to `to`; '' when the choice decides */
	let byRule = $state('');
	$effect(() => {
		const number = to.trim();
		byRule = '';
		// An emergency number is asked of nobody: it shows what its rules say
		if (number.length < 3 || caller.phone?.phone.emergencyNumberOf(number)) return;
		const ctrl = new AbortController();
		const timer = setTimeout(() => {
			getShownCallerID(number, '', ctrl.signal).then(
				(s) => (byRule = s.set_by_rule ? s.number : ''),
				() => undefined
			);
		}, 250);
		return () => {
			clearTimeout(timer);
			ctrl.abort();
		};
	});

	const devices = $derived(otherDevices(caller.myDevices, caller.deviceId));
	const numbers = $derived(caller.callerIds?.items ?? []);
	const choice = $derived(caller.choice);
	const usual = $derived(caller.callerIds?.default ?? '');
	/** The numbers by the line they belong to, in the server's order */
	const lines = $derived.by(() => {
		const out: { line: string; numbers: string[] }[] = [];
		for (const n of numbers) {
			const l = out.find((x) => x.line === n.line);
			if (l) l.numbers.push(n.number);
			else out.push({ line: n.line, numbers: [n.number] });
		}
		return out;
	});
</script>

{#if byRule || offersChoice(caller.myDevices, caller.deviceId, caller.callerIds)}
	<div class="np-call-from">
		{#if devices.length > 0}
			<span class="select" title={t('caller.dial.call_from')}>
				<Glyph name="move" size={18} />
				<select
					aria-label={t('caller.dial.call_from')}
					value={choice.device}
					onchange={(e) => caller.choose({ device: (e.currentTarget as HTMLSelectElement).value })}
				>
					<option value="">{t('own_devices.this_device')}</option>
					{#each devices as d (d.id)}<option value={d.id}>{d.name}</option>{/each}
				</select>
				<Glyph name="down" size={16} />
			</span>
		{/if}
		{#if byRule}
			<span class="set" role="status"
				><Glyph name="outgoing" size={18} />{t('caller.call.shown', { number: formatPhone(byRule) })}</span
			>
		{:else if numbers.length > 1}
			<span class="select" title={t('caller.dial.show_number')}>
				<Glyph name="outgoing" size={18} />
				<select
					aria-label={t('caller.dial.show_number')}
					value={choice.number || usual}
					onchange={(e) => {
						const n = (e.currentTarget as HTMLSelectElement).value;
						caller.choose({ number: n === usual ? '' : n });
					}}
				>
					{#each lines as l (l.line)}
						{#if l.line}
							<optgroup label={l.line}>
								{#each l.numbers as n (n)}<option value={n}>{formatPhone(n)}</option>{/each}
							</optgroup>
						{:else}
							{#each l.numbers as n (n)}<option value={n}>{formatPhone(n)}</option>{/each}
						{/if}
					{/each}
				</select>
				<Glyph name="down" size={16} />
			</span>
		{/if}
	</div>
{/if}

<style>
	.np-call-from {
		display: flex;
		flex: none;
		flex-wrap: wrap;
		align-items: center;
		justify-content: center;
		gap: 0 var(--np-space-3);
		min-width: 0;
		min-height: var(--np-touch);
	}
	/* Each keeps its width; the second goes under the first when both don't fit */
	.select {
		position: relative;
		display: inline-flex;
		flex: none;
		align-items: center;
		max-width: 100%;
		color: var(--np-ink-2);
	}
	/* The rule's number: text, nothing to pick */
	.set {
		display: inline-flex;
		align-items: center;
		gap: 6px;
		min-height: var(--np-touch);
		padding: 0 6px;
		color: var(--np-ink-2);
		font-variant-numeric: var(--np-numbers);
	}
	.select > :global(.np-glyph:first-child) {
		position: absolute;
		inset-inline-start: 6px;
		pointer-events: none;
	}
	.select > :global(.np-glyph:last-child) {
		position: absolute;
		inset-inline-end: 4px;
		pointer-events: none;
	}
	select {
		min-width: 0;
		max-width: 100%;
		min-height: var(--np-touch);
		padding: 0 24px 0 30px;
		overflow: hidden;
		border: 0;
		border-radius: var(--np-radius-m);
		background: none;
		color: var(--np-ink);
		font: inherit;
		font-weight: 500;
		font-variant-numeric: var(--np-numbers);
		text-overflow: ellipsis;
		white-space: nowrap;
		cursor: pointer;
		appearance: none;
		/* As wide as the chosen one, where the browser can */
		field-sizing: content;
	}
	:global([dir='rtl']) select {
		padding: 0 30px 0 24px;
	}
	select:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: 1px;
	}
	@media (hover: hover) {
		select:hover {
			background: var(--np-hover);
		}
	}
	:global(:root[data-caller-layout='operator'] .np-top:not(.phone)) .select,
	:global(:root[data-caller-layout='operator'] .np-top:not(.phone)) .set,
	:global(:root[data-caller-layout='operator'] .np-top:not(.phone)) select {
		color: var(--theme-topbar-text, var(--np-ink));
	}
	:global(:root[data-caller-layout='operator'] .np-top:not(.phone)) select option {
		background: var(--np-raised);
		color: var(--np-ink);
	}
	:global(:root[data-caller-layout='operator'] .np-top:not(.phone)) select:focus-visible {
		outline-color: var(--theme-topbar-text, var(--np-ink));
	}
	@media (hover: hover) {
		:global(:root[data-caller-layout='operator'] .np-top:not(.phone)) select:hover {
			background: var(--search-bg, var(--np-hover));
			color: var(--search-ink, var(--np-ink));
		}
	}
</style>
