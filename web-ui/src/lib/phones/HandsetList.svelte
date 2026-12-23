<!--
  The handsets of a DECT base, one row each: handset 1 rings for the base's
  own device, every further handset for the extension it is given here.
  Pairing a handset happens on the base; a base that takes handsets in by
  their IPUI (Yealink's multi-cell managers) shows and changes it here. A base with hundreds of slots
  (Snom M700, M900) lists the handsets with an extension and the next free
  one, whose sheet takes any other free number.
-->
<script lang="ts">
	import { removeHandset, type Phone, type PhoneModel } from '#lib/api/phones.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ApiError } from '#lib/api/client.ts';
	import HandsetSheet from './HandsetSheet.svelte';

	interface Props {
		phone: Phone;
		model: PhoneModel;
		canEdit: boolean;
		onchanged: (phone: Phone) => void;
		/** The phone changed meanwhile (412): load it again */
		onstale?: () => void;
	}

	let { phone, model, canEdit, onchanged, onstale }: Props = $props();
	let editing = $state<number | null>(null);
	let busy = $state(0);

	// Up to this many slots every handset has a row
	const LIST_ALL_UP_TO = 30;
	const compact = $derived(model.dect_handsets > LIST_ALL_UP_TO);
	const taken = $derived(new Set(phone.handsets.map((h) => h.slot)));
	const nextFree = $derived.by(() => {
		for (let slot = 2; slot <= model.dect_handsets; slot++) if (!taken.has(slot)) return slot;
		return 0;
	});

	const rows = $derived.by(() => {
		const slots = compact
			? [1, ...taken, ...(nextFree ? [nextFree] : [])].sort((a, b) => a - b)
			: Array.from({ length: model.dect_handsets }, (_, i) => i + 1);
		return slots.map((slot) => {
			if (slot === 1)
				return {
					slot,
					number: phone.extension_number,
					name: phone.extension_name,
					own: true,
					set: false,
					ipui: phone.ipui ?? ''
				};
			const h = phone.handsets.find((x) => x.slot === slot);
			return {
				slot,
				number: h?.extension_number ?? '',
				name: h?.extension_name ?? '',
				own: false,
				set: !!h,
				ipui: h?.ipui ?? ''
			};
		});
	});

	async function remove(slot: number, number: string, ipui: string) {
		const { id, updated_at } = phone;
		const ok = await confirm({
			// A handset whose extension is in another department shows no
			// number (#1118)
			title: number
				? t('phones.handset_remove_title', { slot: String(slot), number })
				: t('phones.handset_free_title', { slot: String(slot) }),
			message: t(ipui ? 'phones.handset_remove_gone' : 'phones.handset_remove_message'),
			confirmLabel: t('phones.handset_remove'),
			danger: true
		});
		if (!ok) return;
		busy = slot;
		try {
			const saved = await removeHandset(id, slot, updated_at);
			toast.success(t('phones.handset_removed_done', { slot: String(slot) }));
			if (saved.resync_error) toast.info(t('phones.handset_next_fetch'));
			onchanged(saved);
		} catch (err) {
			if (err instanceof ApiError && err.code === 'changed_meanwhile') {
				// Someone else changed the base meanwhile: show what holds now (#1247)
				toast.info(t('phones.changed_meanwhile'));
				onstale?.();
				return;
			}
			toast.error(err instanceof Error && err.message ? err.message : t('phones.handset_failed'));
		} finally {
			busy = 0;
		}
	}
</script>

<section class="section handsets" aria-labelledby="phone-handsets-title">
	<h2 id="phone-handsets-title">{t('phones.handsets_title')}</h2>
	<p class="hint">{t('phones.handsets_hint')}</p>
	{#if phone.handsets_over_sets?.length}
		<p class="over-sets">
			{t('phones.handsets_over_sets', { slots: phone.handsets_over_sets.join(', ') })}
		</p>
	{/if}
	<ul class={['rows', model.handset_ipui && 'with-ipui']}>
		{#each rows as r (r.slot)}
			<li data-slot={r.slot}>
				<span class="slot" id="handset-slot-{r.slot}"
					>{t('phones.handset_line', { slot: String(r.slot) })}</span
				>
				{#if r.number}
					<span class="who">{t('phones.extension_line', { number: r.number, name: r.name })}</span>
				{:else if r.set}
					<span class="who empty">{t('phones.handset_other_department')}</span>
				{:else}
					<span class="who empty">{t('phones.handset_empty')}</span>
				{/if}
				{#if model.handset_ipui && r.ipui}<bdi class="ipui" dir="ltr">{r.ipui}</bdi>{/if}
				{#if canEdit && (!r.own || model.handset_ipui)}
					<span class="actions">
						<Button
							size="sm"
							class="handset-assign"
							aria-describedby="handset-slot-{r.slot}"
							onclick={() => (editing = r.slot)}
							>{r.number ? t('phones.handset_change') : t('phones.handset_assign')}</Button
						>
						{#if r.set}
							<Button
								size="sm"
								class="handset-remove"
								aria-describedby="handset-slot-{r.slot}"
								busy={busy === r.slot}
								onclick={() => void remove(r.slot, r.number, model.handset_ipui ? r.ipui : '')}
								>{t('phones.handset_remove')}</Button
							>
						{/if}
					</span>
				{/if}
			</li>
		{/each}
	</ul>
</section>

{#if editing !== null}
	<HandsetSheet
		{onstale}
		{phone}
		slot={editing}
		follows={model.shared_sip_settings}
		ipui={model.handset_ipui ? (rows.find((r) => r.slot === editing)?.ipui ?? '') : undefined}
		pick={compact && editing !== 1 && !taken.has(editing) ? { max: model.dect_handsets, taken } : undefined}
		onclose={() => (editing = null)}
		onsaved={onchanged}
	/>
{/if}

<style>
	.hint {
		margin: 0;
		max-width: var(--measure);
		color: var(--text-muted);
	}
	.over-sets {
		margin: 0;
		max-width: var(--measure);
		color: var(--np-amber);
		font-weight: 500;
	}
	.rows {
		margin: 0;
		padding: 0;
		list-style: none;
	}
	.rows li {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2) var(--space-4);
		padding-block: var(--space-3);
		border-block-end: 1px solid var(--border);
	}
	.slot {
		min-inline-size: 7rem;
		font-weight: 600;
	}
	.who {
		flex: 1;
		min-inline-size: 10rem;
	}
	/* The IPUIs stand under each other, whatever actions a row has */
	.with-ipui .who {
		flex: 0 1 20rem;
	}
	.ipui {
		color: var(--text-muted);
		font-family: var(--mono);
	}
	.empty {
		color: var(--text-muted);
	}
	.actions {
		display: flex;
		gap: var(--space-2);
		margin-inline-start: auto;
	}
</style>
