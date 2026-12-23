<!--
  Ask a provider about a number, or an e-mail address when its mapping
  looks those up (POST /api/lookup/providers/{id}/test): the
  contact it found with its computers, or why it found none, and every
  request it took with status and time. Works on a provider that is off.
-->
<script lang="ts">
	import { ApiError } from '#lib/api/client.ts';
	import { testLookupProvider, type LookupProvider, type LookupTest } from '#lib/api/lookup.ts';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { failureKey } from '#lib/lookup/providers.ts';
	import ContactPanel from '#lib/webcaller/ContactPanel.svelte';
	import Button from '#lib/ui/Button.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Input from '#lib/ui/Input.svelte';
	import ListRow from '#lib/ui/ListRow.svelte';
	import RowList from '#lib/ui/RowList.svelte';
	import { ICONS } from '#lib/util/display.ts';

	let { provider, onclose }: { provider: LookupProvider; onclose: () => void } = $props();

	const byEmail = $derived(!!provider.mapping.lookup_email);

	let number = $state('');
	let busy = $state(false);
	let result = $state.raw<LookupTest | null>(null);
	let error = $state('');

	async function run(e: SubmitEvent) {
		e.preventDefault();
		if (!number.trim()) {
			error = t('lookup.test_number_required');
			return;
		}
		busy = true;
		error = '';
		try {
			const who = number.trim();
			result = await testLookupProvider(
				provider.id,
				byEmail && who.includes('@') ? { email: who } : { number: who }
			);
		} catch (err) {
			result = null;
			error = err instanceof ApiError && err.message ? err.message : t('lookup.action_failed');
		} finally {
			busy = false;
		}
	}

	function failureText(code: string, status: number): string {
		return t(failureKey(code), { status: formatNumber(status) });
	}

	const summary = $derived.by(() => {
		if (!result) return null;
		if (result.found)
			return { tone: 'ok' as const, text: t('lookup.test_found', { ms: formatNumber(result.duration_ms) }) };
		if (result.error) {
			const last = result.requests.at(-1);
			return { tone: 'error' as const, text: failureText(result.error, last?.status ?? 0) };
		}
		return {
			tone: 'neutral' as const,
			text: t('lookup.test_not_found', { number: result.email || result.number })
		};
	});
</script>

<Dialog title={t('lookup.test_title', { name: provider.name })} {onclose}>
	<form id="lookup-test" onsubmit={run} novalidate>
		<Field
			label={byEmail ? t('lookup.test_who') : t('lookup.test_number')}
			hint={t('lookup.test_number_hint')}
			error={error || undefined}
		>
			{#snippet children(f)}<Input
					{...f}
					data-autofocus
					type={byEmail ? 'text' : 'tel'}
					inputmode={byEmail ? 'text' : 'tel'}
					bind:value={number}
				/>{/snippet}
		</Field>
	</form>
	{#if summary}
		<div class="result" aria-live="polite">
			<FormStatus message={summary.text} tone={summary.tone} />
			{#if result?.contact}
				<h3>{result.contact.name || result.contact.company}</h3>
				<ContactPanel contact={result.contact} />
			{/if}
			{#if result?.requests.length}
				<h3>{t('lookup.test_requests')}</h3>
				<RowList label={t('lookup.test_requests')}>
					{#each result.requests as r, i (i)}
						<ListRow
							title={`${r.method} ${r.url}`}
							sub={r.error
								? failureText(r.error, r.status)
								: t('lookup.test_request_status', {
										status: formatNumber(r.status),
										ms: formatNumber(r.duration_ms)
									})}
						/>
					{/each}
				</RowList>
			{/if}
		</div>
	{/if}
	{#snippet footer()}
		<Button onclick={onclose}>{t('common.close')}</Button>
		<Button variant="primary" icon={ICONS.send} type="submit" form="lookup-test" {busy}
			>{t('lookup.test_run')}</Button
		>
	{/snippet}
</Dialog>

<style>
	.result {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
		margin-top: var(--space-3);
	}
	h3 {
		font-size: var(--text-md);
	}
	.result :global(.row-title) {
		overflow-wrap: anywhere;
	}
</style>
