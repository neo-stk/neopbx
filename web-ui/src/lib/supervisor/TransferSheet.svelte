<!--
  Slide-over drawer for blind-transferring an active call or diverting a
  waiting call on Supervisor > Live: free people first, search, or any
  typed number. A whole row sends the call. `others` are the same person's
  other calls, to connect this one with (an attended transfer). With `add`
  the chosen person joins the call instead. `listedOf` says how many people
  there are when not all of them loaded (#889).
-->
<script lang="ts">
	import type { SupervisorLivePerson } from '#lib/api/supervisor.ts';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { i18n, t } from '#lib/i18n/i18n.svelte.ts';
	import { phoneText } from '#lib/i18n/phone.ts';
	import { personPresenceKind, transferTargets } from '#lib/supervisor/live-board.ts';
	import Button from '#lib/ui/Button.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import AvatarPicture from '#lib/people/AvatarPicture.svelte';
	import { initials } from '#lib/util/display.ts';

	interface Props {
		open?: boolean;
		callerLabel: string;
		callerSub?: string;
		people: readonly SupervisorLivePerson[];
		excludeExtensionIds?: readonly string[];
		busy?: boolean;
		/** How many people there are, when the list was cut before all of them loaded */
		listedOf?: number;
		add?: boolean;
		others?: readonly { id: string; from: string; label: string }[];
		onconnect?: (id: string, label: string) => void | Promise<void>;
		onselect: (number: string, label: string) => void | Promise<void>;
		onclose: () => void;
	}

	let {
		open = true,
		callerLabel,
		callerSub = '',
		people,
		excludeExtensionIds = [],
		busy = false,
		listedOf = 0,
		add = false,
		others = [],
		onconnect,
		onselect,
		onclose
	}: Props = $props();

	let query = $state('');
	const targets = $derived(transferTargets(people, excludeExtensionIds, query));
	const trimmed = $derived(query.trim());
	const dialable = $derived(trimmed.length >= 2 && /^[+\d*#()\- ]+$/.test(trimmed));
	const exactMatch = $derived(targets.some((a) => a.number === trimmed));

	function presenceWord(person: SupervisorLivePerson): string {
		const kind = personPresenceKind(person);
		if (kind === 'available') return t('supervisor.live_agent_free');
		if (kind === 'on-call') return t('supervisor.live_agent_on_call');
		if (kind === 'away') return t('supervisor.live_agent_away');
		return t('supervisor.live_agent_offline');
	}

	function submitCustom(e: SubmitEvent) {
		e.preventDefault();
		if (!dialable || busy) return;
		void onselect(trimmed, trimmed);
	}
</script>

<Sheet
	{open}
	title={add ? t('caller.add.title') : t('supervisor.transfer_title')}
	subtitle={callerSub ? `${callerLabel}, ${callerSub}` : callerLabel}
	beforeclose={() => !busy}
	{onclose}
>
	<div class="transfer-drawer">
		<form class="transfer-search" onsubmit={submitCustom}>
			<label class="sr-only" for="transfer-search-input">{t('supervisor.transfer_search')}</label>
			<div class="transfer-input-wrap">
				<input
					id="transfer-search-input"
					type="search"
					bind:value={query}
					placeholder={t('supervisor.transfer_search')}
					autocomplete="off"
				/>
			</div>
			{#if dialable && !exactMatch}
				<Button type="submit" variant="primary" disabled={busy}>
					{t(add ? 'supervisor.add_number' : 'supervisor.transfer_send_number', {
						number: phoneText(trimmed)
					})}
				</Button>
			{/if}
		</form>
		{#if listedOf > people.length}
			<p class="transfer-cut">
				{t('supervisor.people_cut', { shown: formatNumber(people.length), total: formatNumber(listedOf) })}
				{t('supervisor.transfer_others')}
			</p>
		{/if}

		{#if others.length > 0 && !trimmed}
			<ul class="transfer-list">
				{#each others as o (o.id)}
					<li>
						<button
							type="button"
							class="transfer-row connect"
							disabled={busy}
							onclick={() => void onconnect?.(o.id, o.label)}
						>
							<Icon name="call_merge" />
							<span class="transfer-name"
								>{t('supervisor.transfer_connect', { other: o.from, name: o.label })}</span
							>
						</button>
					</li>
				{/each}
			</ul>
		{/if}

		{#if targets.length > 0}
			<!-- A whole row sends the call: a large target on a call that is up -->
			<ul class="transfer-list" aria-label={t('supervisor.transfer_people')}>
				{#each targets as a (a.extension_id)}
					{@const kind = personPresenceKind(a)}
					<li>
						<button
							type="button"
							class="transfer-row"
							disabled={busy}
							onclick={() => void onselect(a.number, a.name)}
						>
							<span class="rail-avatar" aria-hidden="true">
								{initials(a.name, i18n.lang)}<AvatarPicture number={a.number} />
								<span class={`pm pm-${kind}`}></span>
							</span>
							<span class="transfer-info">
								<span class="transfer-name">
									<span>{a.name}</span>
									<span class="transfer-ext">{a.number}</span>
								</span>
								<span class={['transfer-state', kind === 'available' && 'is-free']}>
									{presenceWord(a)}
								</span>
							</span>
							<span class="transfer-send">
								<Icon name={add ? 'add' : 'phone_forwarded'} />
								{add ? t('caller.add.add') : t('supervisor.transfer_send')}
							</span>
						</button>
					</li>
				{/each}
			</ul>
		{:else if !dialable}
			<p class="transfer-empty">{t('switchboard.none_match')}</p>
		{/if}
	</div>
</Sheet>

<style>
	.transfer-drawer {
		display: flex;
		flex-direction: column;
		gap: 16px;
	}
	.transfer-search {
		display: flex;
		flex-wrap: wrap;
		gap: 8px;
		align-items: center;
	}
	.transfer-input-wrap {
		flex: 1 1 200px;
		display: flex;
		align-items: center;
		height: var(--control-h);
		padding: 0 var(--control-pad-x-sm);
		border: var(--field-bw) solid var(--field-line);
		border-radius: var(--field-radius);
		background: var(--field-bg);
	}
	.transfer-input-wrap:focus-within {
		outline: var(--focus-ring);
		outline-offset: var(--focus-offset);
	}
	.transfer-input-wrap input {
		width: 100%;
		border: 0;
		background: none;
		color: var(--np-ink);
		font: inherit;
		outline: none;
	}
	.transfer-list {
		list-style: none;
		margin: 0;
		padding: 0;
		border-top: 1px solid var(--np-line);
	}
	.transfer-row {
		display: grid;
		grid-template-columns: 32px minmax(0, 1fr) auto;
		align-items: center;
		gap: 12px;
		width: 100%;
		min-height: 60px;
		padding: 10px 8px;
		border: 0;
		border-bottom: 1px solid var(--np-line);
		background: none;
		color: inherit;
		font: inherit;
		text-align: start;
		cursor: pointer;
	}
	.transfer-row.connect {
		grid-template-columns: 32px minmax(0, 1fr);
		justify-items: start;
	}
	.transfer-row:hover:not(:disabled) {
		background: var(--np-hover);
	}
	.transfer-row:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: -2px;
	}
	.transfer-row:disabled {
		opacity: 0.45;
		cursor: not-allowed;
	}
	.transfer-send {
		display: inline-flex;
		align-items: center;
		gap: 6px;
		font-size: 14px;
		font-weight: 500;
		color: var(--np-ink);
	}
	.transfer-cut {
		margin: 0;
		font-size: 13px;
		color: var(--np-ink-2);
	}
	.transfer-info {
		display: grid;
		gap: 2px;
		min-width: 0;
	}
	.transfer-name {
		display: flex;
		align-items: baseline;
		gap: 8px;
		font-size: 14px;
		font-weight: 500;
		color: var(--np-ink);
	}
	.transfer-ext {
		font-size: 13px;
		color: var(--np-ink-2);
		font-variant-numeric: var(--np-numbers);
	}
	.transfer-state {
		font-size: 13px;
		color: var(--np-ink-2);
	}
	.transfer-state.is-free {
		color: var(--np-lime-ink);
		font-weight: 500;
	}
	.transfer-empty {
		color: var(--np-ink-2);
		padding: 12px 0;
	}
	.rail-avatar {
		position: relative;
		display: grid;
		place-items: center;
		width: 32px;
		height: 32px;
		border-radius: 50%;
		border: 1px solid var(--np-line-strong);
		color: var(--np-ink-2);
		font-size: 11px;
		font-weight: 600;
		letter-spacing: 0.02em;
	}
	.pm {
		position: absolute;
		right: -1px;
		bottom: -1px;
		width: 10px;
		height: 10px;
		border-radius: 50%;
		border: 2px solid var(--np-bg);
	}
	.pm-available {
		background: var(--np-lime-ink);
	}
	.pm-on-call {
		background: var(--np-ink);
	}
	.pm-away {
		background: var(--np-bg);
		box-shadow: inset 0 0 0 1.6px var(--np-ink-2);
	}
	.pm-offline {
		background: var(--np-amber);
	}
</style>
