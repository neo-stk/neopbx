<!--
  The one switch that lets a number, a line or a person's numbers take faxes
  too (docs/fax.md, "Fax detection"), under a heading of its own, apart
  from the page's form and its Save, with a label that says what takes
  faxes ("This number also takes faxes" on a number). It acts at once,
  without a dialog, and says so:
  turned on, the server picks the box (`turnOn()` without a box) and the
  line under the switch names it, with Change to pick another box from
  `loadBoxes`: the box in use first, then the department and team boxes;
  the people's own boxes only through the search beside it, so a server
  with hundreds of people still offers a short list. A box chosen there
  goes to `turnOn(boxId)`. `note` is one
  more line when the line's last calls say the switch cannot work as
  meant; `covers` says which numbers it covers (a person's).

  The switch shows the saved state: it moves when the server took the
  change, and a refusal says the server's reason next to it.
-->
<script lang="ts">
	import type { DIDFax, FaxBox } from '#lib/api/fax.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import SearchField from '#lib/ui/SearchField.svelte';
	import { boxGroups } from './fax.ts';
	import Select from '#lib/ui/Select.svelte';
	import Switch from '#lib/ui/Switch.svelte';

	interface Props {
		label: string;
		/** The box it takes faxes into; null when it does not */
		value: DIDFax | null;
		/** May change it (number.edit) */
		editable: boolean;
		/** Turn it on; boxId left out lets the server pick */
		turnOn: (boxId?: string) => Promise<DIDFax>;
		turnOff: () => Promise<void>;
		/** The boxes Change offers; left out, there is no Change */
		loadBoxes?: () => Promise<FaxBox[]>;
		/** Which numbers it covers, under the switch */
		covers?: string;
		note?: string;
		class?: string;
		onchange?: (value: DIDFax | null) => void;
	}

	let {
		label,
		value = $bindable(),
		editable,
		turnOn,
		turnOff,
		loadBoxes,
		covers = '',
		note = '',
		class: cls = '',
		onchange
	}: Props = $props();

	const uid = $props.id();
	let busy = $state(false);
	let error = $state('');
	let choosing = $state(false);
	let boxes = $state.raw<FaxBox[] | null>(null);
	let select = $state<HTMLSelectElement | null>(null);
	let query = $state('');

	// Change puts the focus on the list of boxes it opened
	$effect(() => {
		if (choosing && select) select.focus();
	});

	function failed(err: unknown) {
		error = err instanceof Error && err.message ? err.message : t('fax.action_failed');
	}

	async function toggle() {
		if (busy || !editable) return;
		busy = true;
		error = '';
		try {
			if (value) {
				await turnOff();
				value = null;
				choosing = false;
			} else {
				value = await turnOn();
			}
			onchange?.(value);
		} catch (err) {
			failed(err);
		} finally {
			busy = false;
		}
	}

	async function choose() {
		error = '';
		query = '';
		choosing = true;
		if (boxes || !loadBoxes) return;
		try {
			boxes = await loadBoxes();
		} catch (err) {
			choosing = false;
			failed(err);
		}
	}

	async function pick(id: string) {
		if (!value || id === value.box_id || busy) return;
		busy = true;
		error = '';
		try {
			value = await turnOn(id);
			choosing = false;
			onchange?.(value);
		} catch (err) {
			failed(err);
		} finally {
			busy = false;
		}
	}

	/** Whether the people's own boxes are there to search */
	const hasPeople = $derived((boxes ?? []).some((b) => b.kind === 'user' && b.id !== value?.box_id));

	const options = $derived.by(() => {
		const current = value ? [{ value: value.box_id, label: value.box_name }] : [];
		const { shared, people } = boxGroups(boxes ?? [], query, value?.box_id ?? '');
		const rest = [...shared, ...(query.trim() ? people : [])]
			.filter((b) => b.id !== value?.box_id)
			.map((b) => ({ value: b.id, label: b.name }));
		return [...current, ...rest];
	});
</script>

<div class={['fax-switch', cls]}>
	<Switch
		class="fax-switch-toggle"
		{label}
		checked={!!value}
		disabled={!editable || busy}
		aria-describedby={`${uid}-into`}
		onclick={(e: MouseEvent) => {
			// The switch shows the saved state until the server took the change
			e.preventDefault();
			void toggle();
		}}
	/>
	<div class="fax-switch-lines" id={`${uid}-into`}>
		{#if covers}<p class="fax-switch-covers">{covers}</p>{/if}
		{#if value}
			<p class="fax-switch-box">
				{#if choosing && boxes}
					<label class="sr-only" for={`${uid}-box`}>{t('fax.switch_into_choose')}</label>
					<span aria-hidden="true">{t('fax.switch_into_choose')}</span>
					<Select
						id={`${uid}-box`}
						class="fax-switch-select"
						small
						{options}
						value={value.box_id}
						disabled={busy}
						bind:element={select}
						onchange={(e) => void pick(e.currentTarget.value)}
					/>
					{#if hasPeople}
						<SearchField
							class="fax-switch-find"
							small
							label={t('fax.switch_find')}
							placeholder={t('fax.switch_find_placeholder')}
							bind:value={query}
						/>
					{/if}
					<Button size="sm" variant="link" onclick={() => (choosing = false)}>{t('common.cancel')}</Button>
				{:else}
					<span class="fax-switch-into">{t('fax.switch_into', { box: value.box_name })}</span>
					{#if editable && loadBoxes}
						<Button class="fax-switch-change" size="sm" variant="link" onclick={() => void choose()}
							>{t('fax.switch_change')}</Button
						>
					{/if}
				{/if}
			</p>
		{/if}
		{#if note}<p class="fax-switch-note">{note}</p>{/if}
		{#if editable}<p class="fax-switch-at-once">{t('fax.switch_at_once')}</p>{/if}
		{#if error}<p class="fax-switch-error" role="alert">{error}</p>{/if}
	</div>
</div>

<style>
	.fax-switch {
		display: grid;
		gap: 2px;
	}
	.fax-switch-lines {
		display: grid;
		gap: 2px;
		/* Under the label, past the switch */
		padding-inline-start: calc(var(--check-size) + var(--check-gap));
	}
	.fax-switch-lines p {
		margin: 0;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.fax-switch-box {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
	}
	.fax-switch-lines .fax-switch-error {
		color: var(--danger);
	}
</style>
