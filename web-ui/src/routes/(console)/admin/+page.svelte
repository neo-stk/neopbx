<!--
  Admin > Home (/admin): operational triage for a running system, or the
  4-step setup guide for a new system, backed by GET /api/console/home.

  Running system: Needs attention as plain rows (a mark, what is wrong, what
  to do, one text action leading to the page that fixes it), or one line
  when nothing does; up to four figures as links (shaped by permissions);
  Recent activity from the audit log. New system: the setup steps the
  server evaluates, with the one primary action on the next undone step.

  Loads once on entry and refreshes only on live events (never in a polling
  loop). While live updates are paused, changes wait behind NewEntries.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { ApiError } from '#lib/api/client.ts';
	import { getConsoleHome, type ConsoleHome, type HomeAttentionItem } from '#lib/api/home.ts';
	import { createSecurityAddress, deleteSecurityAddress } from '#lib/api/security.ts';
	import {
		activityLine,
		attentionCopy,
		nextSetupStepKey,
		reloadsHome,
		setupStepCopy,
		visibleFigureCount
	} from '#lib/home/home.ts';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { onConsoleEvents } from '#lib/shell/live-events.svelte.ts';
	import { setPageTitle } from '#lib/shell/page.svelte.ts';
	import { HeldPushes } from '#lib/state/held-pushes.svelte.ts';
	import { setHomeAttentionCount } from '#lib/state/home-badge.svelte.ts';
	import { markUpdated } from '#lib/state/live-updates.svelte.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import AttentionRow from '#lib/ui/AttentionRow.svelte';
	import Button from '#lib/ui/Button.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import NewEntries from '#lib/ui/NewEntries.svelte';
	import Time from '#lib/ui/Time.svelte';
	import { announce } from '#lib/ui/announce.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';

	const allowed = $derived(session.nav.some((a) => a.id === 'admin'));

	$effect(() => setPageTitle(t('server.nav.entry_home')));

	let home = $state.raw<ConsoleHome | null>(null);
	let loadError = $state<string | null>(null);
	let forbidden = $state(false);
	let generation = 0;
	let inFlight = false;
	let reloadQueued = false;
	let mounted = false;
	let activeController: AbortController | null = null;
	let pushTimer: ReturnType<typeof setTimeout> | undefined;

	async function load(force = false) {
		if (inFlight && !force) {
			reloadQueued = true;
			return;
		}
		const gen = ++generation;
		inFlight = true;
		reloadQueued = false;
		activeController?.abort();
		const controller = new AbortController();
		activeController = controller;
		const from = held.begin();
		try {
			const data = await getConsoleHome(controller.signal);
			if (gen !== generation) return;
			home = data;
			loadError = null;
			forbidden = false;
			setHomeAttentionCount(data.mode === 'running' ? data.attention.length : 0);
			markUpdated();
			held.loaded(from);
		} catch (err) {
			if (gen !== generation) return;
			if (err instanceof DOMException && err.name === 'AbortError') return;
			if (err instanceof ApiError && err.status === 403) {
				forbidden = true;
				loadError = null;
				setHomeAttentionCount(0);
				return;
			}
			const msg = err instanceof ApiError && err.status !== 500 ? err.message : t('home.load_failed');
			loadError = msg;
			announce(msg, { assertive: true });
		} finally {
			if (gen === generation) {
				inFlight = false;
				if (reloadQueued && mounted && pushTimer === undefined) {
					reloadQueued = false;
					pushTimer = setTimeout(() => {
						pushTimer = undefined;
						held.push();
					}, 500);
				}
			}
		}
	}

	const held = new HeldPushes(() => load(false));

	let unblocking = false;
	/** Lifts a block that keeps somebody out, as the address list does: its entry goes, or a feed's address is allowed */
	async function unblock(item: HomeAttentionItem) {
		if (unblocking) return;
		unblocking = true;
		const { entry, address = '' } = item.details;
		try {
			await withStepUp(() =>
				entry ? deleteSecurityAddress(entry) : createSecurityAddress({ action: 'allow', address })
			);
			toast.success(t(entry ? 'security.removed' : 'security.added'));
		} catch (err) {
			const message = failureText(err, t('security.remove_failed'));
			if (message) toast.error(message);
		} finally {
			unblocking = false;
		}
		void load(true);
	}

	$effect(() => {
		if (!allowed) return;
		mounted = true;
		untrack(() => void load(true));
		const off = onConsoleEvents((e) => {
			if (!reloadsHome(e.type)) return;
			// At most one reload per half second: a burst becomes one load,
			// and steady traffic still refreshes the page.
			if (pushTimer !== undefined) return;
			pushTimer = setTimeout(() => {
				pushTimer = undefined;
				held.push();
			}, 500);
		});
		return () => {
			mounted = false;
			reloadQueued = false;
			inFlight = false;
			off();
			clearTimeout(pushTimer);
			pushTimer = undefined;
			activeController?.abort();
		};
	});

	let pageBox = $state<HTMLElement | null>(null);

	const figureCount = $derived(home ? visibleFigureCount(home) : 0);
	const nextStep = $derived(home ? nextSetupStepKey(home.setup) : null);
	const showBroadNormal = $derived(!!home && (home.figures.lines !== null || home.figures.version !== null));
</script>

{#if !allowed || forbidden}
	<NoAccess />
{:else}
	<div class="home-page" bind:this={pageBox}>
		<h1>{t('server.nav.entry_home')}</h1>

		{#if !home}
			{#if loadError}
				<div class="home-state" role="alert">
					<h2>{t('home.error_title')}</h2>
					<p class="state-msg">{loadError}</p>
					<Button variant="primary" onclick={() => void load(true)}>{t('actions.retry')}</Button>
				</div>
			{:else}
				<div class="home-skeleton" aria-busy="true">
					<span class="sr-only">{t('home.loading')}</span>
					{#each [0, 1, 2] as i (i)}
						<div class="skel-row">
							<div class="skel-bar w-lg"></div>
							<div class="skel-bar w-xs"></div>
						</div>
					{/each}
				</div>
			{/if}
		{:else if home.mode === 'setup'}
			<NewEntries {held} focus={() => pageBox} />
			<section class="home-section" aria-labelledby="home-setup-heading">
				<div class="home-section-head">
					<h2 id="home-setup-heading">
						{t('home.setup_heading', { name: home.company || home.server_name })}
					</h2>
					<p class="home-section-meta num">
						{t('home.setup_progress', {
							done: formatNumber(home.setup.done),
							total: formatNumber(home.setup.count)
						})}
					</p>
				</div>

				<ol class="setup-steps">
					{#each home.setup.steps as step, index (step.key)}
						{@const copy = setupStepCopy(step)}
						{@const isNext = step.key === nextStep}
						<li class={['setup-step', step.done && 'is-done']}>
							{#if step.done}
								<span class="step-mark is-done">
									<span class="sr-only">{t('home.setup_done_label')}</span>
									<Icon name="check" />
								</span>
							{:else}
								<span class={['step-mark', isNext && 'is-next']} aria-hidden="true">
									{formatNumber(index + 1)}
								</span>
							{/if}
							<div class="step-copy">
								<strong>{copy.title}</strong>
								<span>{copy.description}</span>
							</div>
							<Button
								class="step-action"
								href={link(step.href)}
								variant={isNext ? 'primary' : 'secondary'}
								size={step.done ? 'sm' : 'default'}
							>
								{copy.actionLabel}
							</Button>
						</li>
					{/each}
				</ol>
			</section>
		{:else}
			<NewEntries {held} focus={() => pageBox} />
			{#if home.attention.length > 0}
				<section class="home-section" aria-labelledby="home-attention-heading">
					<h2 id="home-attention-heading">{t('home.attention_title')}</h2>
					<ul class="attention-list">
						{#each home.attention as item (`${item.kind}:${item.details?.folder ?? ''}:${item.details?.target ?? item.details?.targets ?? ''}:${item.details?.address ?? ''}`)}
							{@const copy = attentionCopy(item)}
							<li>
								<AttentionRow
									tone={item.severity === 'critical' ? 'critical' : 'warning'}
									title={copy.title}
									detail={copy.detail}
									action={copy.actionLabel}
									href={item.href && item.kind !== 'address_blocked' ? link(item.href) : undefined}
									onclick={item.kind === 'address_blocked' ? () => void unblock(item) : undefined}
								/>
							</li>
						{/each}
					</ul>
				</section>
			{:else}
				<p class="all-normal">
					<Icon name="check_circle" class="all-normal-mark" />
					{showBroadNormal ? t('home.all_normal_title') : t('home.all_normal_scoped')}
				</p>
			{/if}

			{#if figureCount > 0}
				<nav class="figures" aria-label={t('home.figures_label')}>
					{#if home.figures.people}
						<a class="figure" href={link(home.figures.people.href)}>
							<span class="figure-val num">
								{t('home.figure_ratio', {
									part: formatNumber(home.figures.people.reachable),
									total: formatNumber(home.figures.people.count)
								})}
							</span>
							<span class="figure-label">{t('home.figure_people')}</span>
						</a>
					{/if}
					{#if home.figures.lines}
						<a class="figure" href={link(home.figures.lines.href)}>
							<span class="figure-val num">
								{t('home.figure_ratio', {
									part: formatNumber(home.figures.lines.registered),
									total: formatNumber(home.figures.lines.count)
								})}
							</span>
							<span class="figure-label">{t('home.figure_lines')}</span>
						</a>
					{/if}
					{#if home.figures.live_calls}
						<a class="figure" href={link(home.figures.live_calls.href)}>
							<span class="figure-val num">
								{#if home.figures.live_calls.count > 0}<span class="live-dot" aria-hidden="true"></span>{/if}
								{formatNumber(home.figures.live_calls.count)}
							</span>
							<span class="figure-label">{t('home.figure_live_calls')}</span>
						</a>
					{/if}
					{#if home.figures.version}
						<a class="figure" href={link(home.figures.version.href)}>
							<span class="figure-val num">{home.figures.version.current}</span>
							<span class="figure-label">
								{home.figures.version.available
									? t('home.figure_update_ready', { version: home.figures.version.available })
									: t('home.figure_up_to_date')}
							</span>
						</a>
					{/if}
				</nav>
			{/if}

			{#if home.recent_activity !== null}
				<section class="home-section" aria-labelledby="home-activity-heading">
					<div class="home-section-head">
						<h2 id="home-activity-heading">{t('home.activity_title')}</h2>
						<a href={link('/admin/settings/logs')}>{t('home.activity_all_logs')}</a>
					</div>

					{#if home.recent_activity.length > 0}
						<ul class="activity-list">
							{#each home.recent_activity as entry (entry.id)}
								{@const line = activityLine(entry)}
								<li class="activity-row">
									<div class="activity-main">
										<span class="activity-title">{line.title}</span>
										{#if line.sub}
											<span class="activity-sub">{line.sub}</span>
										{/if}
									</div>
									<span class="activity-meta num"><Time value={entry.at} /></span>
								</li>
							{/each}
						</ul>
					{:else}
						<p class="activity-empty">{t('home.activity_empty')}</p>
					{/if}
				</section>
			{/if}
		{/if}
	</div>
	<StepUpHost />
{/if}

<style>
	.home-page {
		display: flex;
		flex-direction: column;
		gap: var(--space-6);
		max-width: var(--reading-w);
		min-width: 0;
	}
	.num {
		font-variant-numeric: var(--np-numbers);
	}

	.home-section {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		min-width: 0;
	}
	.home-section-head {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		justify-content: space-between;
		gap: var(--space-1) var(--space-4);
	}
	.home-section-meta {
		color: var(--text-muted);
	}

	/* Nothing needs attention: one line */
	.all-normal {
		display: flex;
		align-items: center;
		gap: var(--space-2);
		font-weight: 600;
	}
	.all-normal > :global(.all-normal-mark) {
		font-size: 20px;
		color: var(--success);
	}

	/* The figures: links in one row, a hairline above and below */
	.figures {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(140px, 1fr));
		border-block: 1px solid var(--rule);
	}
	.figure {
		display: flex;
		flex-direction: column;
		gap: 2px;
		padding: var(--space-4) var(--space-4) var(--space-4) 0;
		color: var(--text);
		text-decoration: none;
	}
	.figure-val {
		display: inline-flex;
		align-items: center;
		gap: var(--space-2);
		font-family: var(--font-display);
		font-size: var(--title-size);
		font-weight: 500;
		line-height: var(--title-line);
		letter-spacing: -0.02em;
	}
	.figure-label {
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	@media (hover: hover) {
		.figure:hover .figure-label {
			color: var(--text);
			text-decoration: underline;
		}
	}
	/* A call is on: the one lime of the page */
	.live-dot {
		width: 9px;
		height: 9px;
		border-radius: 50%;
		background: var(--np-lime-ink);
	}

	/* Recent activity */
	.activity-list {
		margin: 0;
		padding: 0;
		list-style: none;
		border-top: 1px solid var(--rule);
	}
	.activity-row {
		display: grid;
		grid-template-columns: minmax(0, 1fr) auto;
		align-items: center;
		gap: var(--space-4);
		min-height: 52px;
		padding-block: var(--space-2);
		border-bottom: 1px solid var(--rule);
	}
	.activity-main {
		display: grid;
		gap: 2px;
		min-width: 0;
	}
	.activity-title,
	.activity-sub {
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.activity-title {
		font-weight: 500;
	}
	.activity-sub,
	.activity-meta {
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.activity-meta {
		white-space: nowrap;
	}
	.activity-empty {
		color: var(--text-muted);
	}

	/* Setup guide */
	.setup-steps {
		margin: 0;
		padding: 0;
		border-top: 1px solid var(--rule);
		list-style: none;
	}
	.setup-step {
		display: grid;
		grid-template-columns: 28px minmax(0, 1fr) auto;
		align-items: start;
		gap: var(--space-2) var(--space-4);
		padding-block: var(--space-4);
		border-bottom: 1px solid var(--rule);
	}
	.step-mark {
		display: grid;
		place-items: center;
		width: 28px;
		height: 28px;
		border: 1px solid var(--border);
		border-radius: 50%;
		color: var(--text-muted);
		font-size: var(--text-sm);
		font-weight: 600;
		font-variant-numeric: var(--np-numbers);
	}
	.step-mark.is-next {
		border-color: var(--text);
		background: var(--text);
		color: var(--bg);
	}
	.step-mark.is-done {
		border-color: transparent;
		color: var(--success);
	}
	.step-mark.is-done :global(.material-icons) {
		font-size: 22px;
	}
	.step-copy {
		display: grid;
		gap: 2px;
		min-width: 0;
	}
	.step-copy strong {
		font-size: var(--text-md);
		font-weight: 500;
	}
	.step-copy span {
		color: var(--text-muted);
	}
	.setup-step.is-done .step-copy strong {
		color: var(--text-muted);
	}
	.setup-step > :global(.step-action:not(.btn-primary)) {
		margin-inline-end: calc(-1 * var(--control-pad-x));
	}

	/* Error state */
	.home-state {
		display: flex;
		flex-direction: column;
		align-items: flex-start;
		gap: var(--space-2);
	}
	.state-msg {
		margin-bottom: var(--space-2);
		color: var(--text-muted);
	}

	/* Loading */
	.skel-row {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: var(--space-4);
		min-height: 52px;
		border-bottom: 1px solid var(--rule);
	}
	.skel-bar {
		height: 12px;
		border-radius: var(--radius);
		background: var(--hover);
	}
	.skel-bar.w-xs {
		width: 64px;
	}
	.skel-bar.w-lg {
		width: 240px;
		max-width: 65%;
	}

	@media (max-width: 599px) {
		.setup-step {
			grid-template-columns: 28px minmax(0, 1fr);
		}
		.setup-step > :global(.step-action) {
			grid-column: 2;
			justify-self: start;
		}
		.setup-step > :global(.step-action:not(.btn-primary)) {
			margin-inline: calc(-1 * var(--control-pad-x));
		}
	}
</style>
