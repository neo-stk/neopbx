<!--
  The server's phonebook settings (server.config): by how many digits a
  caller is matched, and the order of the lists.
-->
<script lang="ts">
	import { ApiError } from '#lib/api/client.ts';
	import {
		getPhonebookSettings,
		updatePhonebookSettings,
		type PhonebookSettings,
		type PhonebookSort
	} from '#lib/api/phonebook.ts';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import Skeleton from '#lib/ui/Skeleton.svelte';
	import States from '#lib/ui/States.svelte';
	import { createForm } from '#lib/ui/form.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';

	interface Props {
		onclose: () => void;
		onsaved: () => void;
	}
	let { onclose, onsaved }: Props = $props();

	/** What the server takes (phonebook.MinMatchDigits, MaxMatchDigits) */
	const DIGITS = [5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15];

	let loaded = $state(false);
	let failed = $state('');
	const form = createForm({
		initial: { match_digits: '0', sort: 'last_name' as PhonebookSort },
		submit: async (v) => {
			await updatePhonebookSettings({ match_digits: Number(v.match_digits), sort: v.sort });
			toast.success(t('webcaller.settings.saved'));
			onsaved();
			onclose();
		}
	});

	async function load(signal?: AbortSignal) {
		failed = '';
		try {
			const s: PhonebookSettings = await getPhonebookSettings(signal);
			form.values.match_digits = String(s.match_digits);
			form.values.sort = s.sort;
			loaded = true;
		} catch (err) {
			if (signal?.aborted) return;
			failed = err instanceof ApiError && err.message ? err.message : t('webcaller.contacts.load_failed');
		}
	}
	$effect(() => {
		const ctrl = new AbortController();
		void load(ctrl.signal);
		return () => ctrl.abort();
	});
</script>

<Sheet
	class="phonebook-settings-sheet"
	title={t('phonebook.settings')}
	status={form.status.message}
	statusTone={form.status.state === 'error' ? 'error' : 'neutral'}
	beforeclose={() => !form.busy}
	{onclose}
>
	{#if failed}
		<States kind="error" message={failed} onretry={() => void load()} />
	{:else if !loaded}
		<Skeleton lines={4} />
	{:else}
		<form id={form.id} onsubmit={form.onsubmit} novalidate>
			<Field label={t('phonebook.match')} hint={t('phonebook.match_hint')}>
				{#snippet children(f)}<Select
						{...f}
						options={[
							{ value: '0', label: t('phonebook.match_whole') },
							...DIGITS.map((n) => ({
								value: String(n),
								label: t('phonebook.match_last', { count: formatNumber(n) })
							}))
						]}
						bind:value={form.values.match_digits}
					/>{/snippet}
			</Field>
			<Field label={t('people.sort')}>
				{#snippet children(f)}<Select
						{...f}
						options={[
							{ value: 'last_name', label: t('webcaller.contacts.last_name') },
							{ value: 'first_name', label: t('webcaller.contacts.first_name') },
							{ value: 'company', label: t('webcaller.contacts.company') }
						]}
						bind:value={form.values.sort}
					/>{/snippet}
			</Field>
		</form>
	{/if}
	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" type="submit" form={form.id} busy={form.busy} disabled={!loaded}
			>{t('webcaller.contacts.save')}</Button
		>
	{/snippet}
</Sheet>
