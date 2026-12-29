<!--
  System › Updates on the VM image (docs/vm-image.md): Debian's updates of
  the VM's own system as its root timer saw them (waiting updates, the last
  run, a waiting restart and why it waits, the clock, the journal), and the
  update window: the hour it starts, how long it lasts and whether the VM
  may restart in it once no call is up (#2184). The root unit
  carries a change out within seconds; while one waits the part asks again
  every three seconds. Outside the VM image it shows nothing.
-->
<script lang="ts">
	import { getOS, saveOS, type OSView } from '#lib/api/system.ts';
	import { formatBytes, formatDuration, formatNumber, formatWords } from '#lib/i18n/format.ts';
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
	let length = $state(3);
	let restart = $state(true);
	let busy = $state(false);
	let line = $state<{ message: string; tone: 'ok' | 'error' }>({ message: '', tone: 'ok' });
	const writable = $derived(canWrite('server.config'));
	const hours = Array.from({ length: 24 }, (_, h) => ({
		value: h,
		label: `${String(h).padStart(2, '0')}:00`
	}));
	const lengths = Array.from({ length: 8 }, (_, i) => ({
		value: i + 1,
		label: t('system.os.window_hours_value', { hours: formatNumber(i + 1) })
	}));
	const change = $derived.by(() => {
		const body: { window_start?: number; window_hours?: number; restart?: boolean } = {};
		if (!os) return body;
		if (start !== os.settings.window_start) body.window_start = start;
		if (length !== os.settings.window_hours) body.window_hours = length;
		if (restart !== os.settings.restart) body.restart = restart;
		return body;
	});
	const changed = $derived(Object.keys(change).length > 0);

	/** Fills the fields; one the person changed and did not save yet stays */
	function take(v: OSView) {
		const was = os?.settings;
		const now = v.settings;
		if (!was || start === was.window_start) start = now.window_start;
		if (!was || length === was.window_hours) length = now.window_hours;
		if (!was || restart === was.restart) restart = now.restart;
		os = v;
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
			const body = change;
			take(await withStepUp(() => saveOS(body)));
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
{#snippet restartSince()}<Time value={os?.status?.restart_since} />{/snippet}
{#snippet lastRestart()}<Time value={os?.status?.last_restart?.at} />{/snippet}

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
							? t('system.os.restart_needed', { packages: formatWords(st.restart_packages) })
							: t('system.os.restart_none')
					},
					...(st.restart_needed && st.restart_since
						? [{ label: t('system.os.restart_since'), value: restartSince }]
						: []),
					...(st.restart_needed && st.restart_hold
						? [
								{
									label: t('system.os.restart_hold'),
									value:
										st.restart_hold.reason === 'calls'
											? t('system.os.restart_held_calls', { calls: formatNumber(st.restart_hold.calls) })
											: st.restart_hold.reason === 'updates_running'
												? t('system.os.restart_held_updates')
												: st.restart_hold.reason === 'server_update'
													? t('system.os.restart_held_server_update')
													: t('system.os.restart_held_unknown')
								}
							]
						: []),
					...(st.last_restart ? [{ label: t('system.os.restart_last'), value: lastRestart }] : []),
					...(st.last_restart?.held_since
						? [
								{
									label: t('system.os.restart_last_waited'),
									value: formatDuration(
										(Date.parse(st.last_restart.at) - Date.parse(st.last_restart.held_since)) / 1000
									)
								}
							]
						: []),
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
			<Field label={t('system.os.window_hours')} hint={t('system.os.window_hours_hint')} width="short">
				{#snippet children(f)}<Select {...f} options={lengths} bind:value={length} />{/snippet}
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
