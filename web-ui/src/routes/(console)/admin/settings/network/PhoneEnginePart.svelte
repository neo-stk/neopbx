<!--
  The phone engine on Settings > Network and certificates (server.config):
  the server's link to Asterisk, read from GET /api/pbx/status once and
  again when the live events say the link changed (pbx.link), and every
  few seconds only while a restart runs. Three states: Asterisk is switched off on this
  server (NEOPBX_ASTERISK off), not reachable (the link is down, with
  since when and why), or connected. Then Asterisk's version, its build
  (and the expected one when it is another, Admin Home's asterisk_outdated
  links here) and uptime,
  the registered devices and calls, the configuration's revision and
  when it was applied, files changed by hand that the next apply
  overwrites, the last failed apply, and whether Asterisk needs a restart
  and why. Actions: Apply now, and Restart, once idle or
  at once (that one asks and needs the password again, decision P26).
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { getCertificates, type CertificateStatus } from '#lib/api/certificates.ts';
	import { applyPBX, getPBXStatus, type PBXStatus } from '#lib/api/pbx.ts';
	import { formatDateTime, formatDuration, formatNumber, formatWords } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import MobilePushStatus from '#lib/pbx/MobilePushStatus.svelte';
	import RestartActions from '#lib/pbx/RestartActions.svelte';
	import { driftFiles, hasDrift, linkState, linkStatus, restartOwed } from '#lib/pbx/status.ts';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import { can, canWrite } from '#lib/state/session.svelte.ts';
	import { poll } from '#lib/state/live.ts';
	import { onConsoleEvents } from '#lib/shell/live-events.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Facts, { type Fact } from '#lib/ui/Facts.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import States from '#lib/ui/States.svelte';
	import Status from '#lib/ui/Status.svelte';

	const allowed = can('server.config');
	const writable = canWrite('server.config');

	let status = $state.raw<PBXStatus | null>(null);
	let loadError = $state<string | null>(null);

	async function load() {
		try {
			status = await getPBXStatus();
			loadError = null;
		} catch (err) {
			loadError = err instanceof Error && err.message ? err.message : t('pbx.load_failed');
			throw err;
		}
	}

	$effect(() => {
		if (!allowed) return;
		untrack(() => void load().catch(() => {}));
	});

	$effect(() => {
		if (!allowed) return;
		return onConsoleEvents((event) => {
			if (event.type === 'pbx.link' || event.type === 'resync') void load().catch(() => {});
		});
	});

	/* A restart someone started: follow it until it is done */
	const restarting = $derived(!!status?.restart?.scheduled);
	$effect(() => {
		if (!allowed || (!restarting && !status?.config?.login_changes_pending)) return;
		return poll(load, { every: 3_000, immediate: false, essential: true });
	});

	/** SIP over TLS from the certificate's state, read once; without it the fact is left out */
	let tls = $state.raw<CertificateStatus['sip_tls'] | null>(null);
	$effect(() => {
		if (!allowed) return;
		getCertificates().then(
			(c) => (tls = c.sip_tls),
			() => (tls = null)
		);
	});

	let applying = $state(false);
	let applyMessage = $state('');
	let applyTone = $state<'ok' | 'error'>('ok');

	async function apply() {
		if (applying) return;
		applying = true;
		applyMessage = '';
		try {
			const res = await applyPBX();
			applyTone = 'ok';
			applyMessage =
				res.changes.length === 0
					? t('pbx.apply_nothing')
					: res.restart_needed
						? t('pbx.apply_done_restart', { count: formatNumber(res.changes.length) })
						: t('pbx.apply_done', { count: formatNumber(res.changes.length) });
		} catch (err) {
			applyTone = 'error';
			applyMessage = err instanceof Error && err.message ? err.message : t('pbx.apply_failed');
		} finally {
			applying = false;
			void load().catch(() => {});
		}
	}

	const linkNow = $derived(status ? linkState(status) : null);
	const word = $derived(status ? linkStatus(status) : null);
	const since = (iso: string | null | undefined) => (iso ? t('pbx.since', { at: formatDateTime(iso) }) : '');

	/** Text kept left to right inside a right-to-left page (first strong isolate) */
	const ltr = (text: string) => String.fromCodePoint(0x2066) + text + String.fromCodePoint(0x2069);

	/** The build Asterisk names: NeoPBX's level and recipe, or its build user */
	function buildText(b: NonNullable<PBXStatus['asterisk']>['build']): string {
		if (!b) return '';
		if (b.level > 0 && b.recipe)
			return t('pbx.build_level', { level: formatNumber(b.level), recipe: ltr(b.recipe) });
		if (b.user) return t('pbx.build_other', { user: ltr(b.user) });
		return t('pbx.build_unnamed');
	}

	const linkFacts = $derived.by((): Fact[] => {
		if (!status || linkNow === 'off') return [];
		const a = status.asterisk;
		return [
			{ label: t('pbx.fact_version'), value: a?.version, empty: t('pbx.unknown') },
			{ label: t('pbx.fact_build'), value: buildText(a?.build ?? null), empty: t('pbx.unknown') },
			...(a?.build && !a.build.expected
				? [
						{
							label: t('pbx.fact_build_expected'),
							value: t('pbx.build_expected', { level: formatNumber(a.expected_level) })
						}
					]
				: []),
			{
				label: t('pbx.fact_uptime'),
				value: a?.started_at && linkNow === 'up' ? formatDuration(a.uptime_seconds) : '',
				empty: t('pbx.unknown')
			},
			{ label: t('pbx.fact_devices'), value: formatNumber(status.registered_devices) },
			{ label: t('pbx.fact_calls'), value: formatNumber(status.active_calls) },
			{ label: t('pbx.fact_reconnects'), value: formatNumber(status.link?.reconnects ?? 0) },
			...(tls
				? [
						{
							label: t('certs.sip_tls'),
							value: tls.enabled ? `${t('common.on')} (${ltr(String(tls.port))})` : t('common.off')
						}
					]
				: [])
		];
	});
	const configFacts = $derived.by((): Fact[] => {
		const c = status?.config;
		if (!c) return [];
		return [
			{ label: t('pbx.fact_revision'), value: c.revision ?? '', empty: t('pbx.not_applied') },
			{
				label: t('pbx.fact_applied'),
				value: c.applied_at ? formatDateTime(c.applied_at) : '',
				empty: t('pbx.not_applied')
			},
			{
				label: t('pbx.fact_disk'),
				value:
					c.matches_disk === null
						? t('pbx.disk_unknown')
						: c.matches_disk
							? t('pbx.disk_matches')
							: t('pbx.disk_differs')
			},
			// A path reads left to right on a right-to-left page too
			{ label: t('pbx.fact_folder'), value: ltr(c.folder) }
		];
	});
</script>

{#if allowed}
	<section class="settings-part phone-system-page" id="phone-engine" aria-labelledby="phone-engine-title">
		<div class="page-head">
			<h3 class="part-title" id="phone-engine-title">{t('settings.phone_engine')}</h3>
			{#if writable && linkNow !== 'off' && status}
				<div class="page-actions">
					<Button icon="sync" busy={applying} onclick={() => void apply()}>{t('pbx.apply')}</Button>
				</div>
			{/if}
			<FormStatus message={applyMessage} tone={applyTone} />
		</div>

		{#if !status}
			{#if loadError}
				<States kind="error" message={loadError} onretry={() => void load().catch(() => {})} />
			{:else}
				<States kind="loading" message={t('pbx.loading')} />
			{/if}
		{:else}
			{#if loadError}
				<Notice tone="warning" message={t('pbx.stale', { error: loadError })} />
			{/if}
			<section class="section" aria-labelledby="link-title">
				<h4 id="link-title">{t('pbx.link_title')}</h4>
				<p class="state-line">
					{#if word}<Status tone={word.tone} label={t(word.key)} />{/if}
					{#if linkNow !== 'off'}<span class="muted">{since(status.link?.since)}</span>{/if}
				</p>
				{#if linkNow === 'off'}
					<p class="section-note">{t('pbx.off_text')}</p>
				{:else}
					{#if linkNow === 'down'}
						<Notice tone="danger" title={t('pbx.down_title')}>
							<p class="notice-text">{t('pbx.down_text')}</p>
							{#if status.link?.error}<p class="notice-text mono">{status.link.error}</p>{/if}
						</Notice>
					{/if}
					<Facts items={linkFacts} label={t('pbx.link_title')} />
				{/if}
			</section>

			{#if linkNow !== 'off'}
				{#if status.restart?.needed || status.restart?.scheduled}
					<section class="section" aria-labelledby="restart-title">
						<h4 id="restart-title">{t('pbx.restart_title')}</h4>
						{#if status.restart.scheduled}
							<p class="section-note">
								{status.restart.scheduled === 'now'
									? t('pbx.restart_running_now')
									: t('pbx.restart_running_idle')}
							</p>
						{/if}
						{#if restartOwed(status)}
							<p class="section-note">{t('pbx.restart_why')}</p>
							<ul class="files">
								{#each status.restart.files as file (file)}<li class="mono">{file}</li>{/each}
							</ul>
							{#if writable}<RestartActions onrestarted={() => void load().catch(() => {})} />{/if}
						{/if}
					</section>
				{/if}

				<section class="section" aria-labelledby="config-title">
					<h4 id="config-title">{t('pbx.config_title')}</h4>
					<Facts items={configFacts} label={t('pbx.config_title')} />
					{#if status.config?.login_changes_pending}
						<Notice tone="warning" message={t('api_errors.pbx_login_pending')} />
					{/if}
					{#if status.config?.nat_media_warning}
						<Notice tone="warning" message={status.config.nat_media_warning} />
					{/if}
					{#if status.config?.last_error}
						{@const e = status.config.last_error}
						<Notice tone="danger" title={t('pbx.last_error_title')}>
							<p class="notice-text">{e.message}</p>
							{#if e.detail}<p class="notice-text mono">{e.detail}</p>{/if}
							{#if e.at}<p class="notice-text">{formatDateTime(e.at)}</p>{/if}
						</Notice>
					{/if}
					{#if hasDrift(status)}
						<h5>{t('pbx.drift_title')}</h5>
						<p class="section-note">{t('pbx.drift_text')}</p>
						<ul class="files">
							{#each driftFiles(status, (f) => t('pbx.drift_missing', { file: f })) as file (file)}<li
									class="mono"
								>
									{file}
								</li>{/each}
						</ul>
					{/if}
					{#if (status.config?.reload_pending.length ?? 0) > 0}
						<p class="section-note">
							{t('pbx.reload_pending', { modules: formatWords(status.config?.reload_pending ?? []) })}
						</p>
					{/if}
					<p class="section-note">
						<a href={link('/admin/settings/network')}>{t('pbx.network_link')}</a>
					</p>
				</section>
			{/if}
		{/if}
		<MobilePushStatus />
	</section>
	<StepUpHost />
{/if}

<style>
	.phone-system-page h4 {
		margin: 0 0 var(--space-3);
		font-size: var(--text-md);
	}
	.phone-system-page h5 {
		margin: var(--space-4) 0 var(--space-2);
		font-size: var(--text-base);
	}
	.state-line {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-3);
		margin: 0 0 var(--space-3);
	}
	.muted {
		color: var(--text-muted);
	}
	.notice-text {
		margin: 0 0 var(--space-1);
	}
	.mono {
		font-family: var(--mono);
		overflow-wrap: anywhere;
	}
	.files {
		margin: 0 0 var(--space-3);
		padding-inline-start: var(--space-5);
	}
	.section-note {
		margin: 0 0 var(--space-3);
		color: var(--text-muted);
	}
</style>
