<!--
  System › Updates on the VM image (docs/vm-image.md): Debian's updates of
  the VM's own system as its root timer saw them (waiting updates, the last
  run, a waiting restart, the clock, the journal), and the update window:
  the hour it starts and whether the VM may restart in it. The root unit
  carries a change out within seconds; while one waits the part asks again
  every three seconds. Outside the VM image it shows nothing.
-->
<script lang="ts">
	import { getOS, saveOS, type OSView } from '#lib/api/system.ts';
	import { formatBytes } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import { canWrite } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Facts from '#lib/ui/Facts.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Switch from '#lib/ui/Switch.svelte';
	import Time from '#lib/ui/Time.svelte';

	let os = $state<OSView | null>(null);
	let start = $state(3);
	let restart = $state(true);
	let busy = $state(false);
	let line = $state<{ message: string; tone: 'ok' | 'error' }>({ message: '', tone: 'ok' });
	const writable = $derived(canWrite('server.config'));
	const hours = Array.from({ length: 24 }, (_, h) => ({
		value: h,
		label: `${String(h).padStart(2, '0')}:00`
	}));
	const changed = $derived(!!os && (start !== os.settings.window_start || restart !== os.settings.restart));

	function take(v: OSView) {
		os = v;
		start = v.settings.window_start;
		restart = v.settings.restart;
	}
	$effect(() => {
		getOS()
			.then(take)
			.catch(() => {});
	});
	$effect(() => {
		if (!os?.waiting) return;
		const timer = setInterval(() => {
			getOS()
				.then(take)
				.catch(() => {});
		}, 3000);
		return () => clearInterval(timer);
	});

	async function save() {
		busy = true;
		line = { message: '', tone: 'ok' };
		try {
			take(await withStepUp(() => saveOS({ window_start: start, restart })));
		} catch (err) {
			const text = failureText(err, t('system.os.save_failed'));
			if (text) line = { message: text, tone: 'error' };
		} finally {
			busy = false;
		}
	}
</script>

{#snippet since()}<Time value={os?.status?.security_since} />{/snippet}
{#snippet lastRun()}<Time value={os?.status?.last_run} />{/snippet}
{#snippet checked()}<Time value={os?.status?.at} />{/snippet}

{#if os?.available}
	<section class="section" aria-labelledby="os-title">
		<h2 id="os-title">{t('system.os.title')}</h2>
		{#if os.status}
			{@const st = os.status}
			<Facts
				label={t('system.os.title')}
				items={[
					{
						label: t('system.os.waiting'),
						value: st.updates
							? t('system.os.waiting_value', { all: st.updates, security: st.security_updates })
							: null,
						empty: t('system.none')
					},
					...(st.security_since ? [{ label: t('system.os.since'), value: since }] : []),
					{ label: t('system.os.last_run'), value: st.last_run ? lastRun : null, empty: t('system.never') },
					{
						label: t('system.os.restart'),
						value: st.restart_needed
							? t('system.os.restart_needed', { packages: st.restart_packages.join(', ') })
							: t('system.os.restart_none')
					},
					{
						label: t('system.os.clock'),
						value: st.clock_synced ? t('system.os.clock_synced') : t('system.os.clock_not_synced')
					},
					{ label: t('system.os.journal'), value: formatBytes(st.journal_bytes) },
					{ label: t('system.os.checked'), value: checked }
				]}
			/>
			{#if st.error}
				<Notice tone="warning" message={t('system.os.read_error', { error: st.error })} />
			{/if}
		{:else}
			<p class="note">{t('system.os.not_yet')}</p>
		{/if}
		{#if writable}
			<Field label={t('system.os.window')} hint={t('system.os.window_hint')} width="short">
				{#snippet children(f)}<Select {...f} options={hours} bind:value={start} />{/snippet}
			</Field>
			<Switch
				label={t('system.os.restart_switch')}
				hint={t('system.os.restart_switch_hint')}
				bind:checked={restart}
			/>
			<div class="actions">
				<Button {busy} disabled={!changed || os.waiting} onclick={() => void save()}
					>{t('system.os.save')}</Button
				>
			</div>
		{/if}
		{#if os.waiting}
			<Notice message={t('system.os.waiting_note')} />
		{/if}
		<FormStatus message={line.message} tone={line.tone} />
	</section>
{/if}

<style>
	.note {
		margin: 0;
		color: var(--text-muted);
		max-width: var(--measure);
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
		align-items: center;
	}
	.section {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
	}
</style>
