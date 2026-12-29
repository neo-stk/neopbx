<!--
  The one menu, at the left: the places of this person with their counts,
  at the bottom Supervisor and Admin for whoever may open them, Settings,
  and the person with their status, whose click opens the status, the
  account, help, the pop-out phone and Sign out (the sheet "me"). Below
  1100 px it is icons with their names under them. With several phone
  systems in the desktop app the system's name stands under the logo.
-->
<script lang="ts">
	import { desktopSystems } from '#lib/desktop/systems.svelte.ts';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { joinParts } from '#lib/i18n/parts.ts';
	import { link } from '#lib/nav.ts';
	import BrandLogo from '#lib/shell/BrandLogo.svelte';
	import { session } from '#lib/state/session.svelte.ts';
	import { caller } from '#lib/webcaller/caller.svelte.ts';
	import { myForwards } from '#lib/webcaller/forwards.svelte.ts';
	import Avatar from './Avatar.svelte';
	import Glyph from './Glyph.svelte';
	import { areaLinks, arrive, leavesCall, menuPlaces, placeCount } from './menu.svelte.ts';
	import { statusMark } from './people.ts';
	import type { CallerPlace } from './places.ts';
	import PresenceMark from './PresenceMark.svelte';
	import { myStatus } from './status.svelte.ts';
	import SystemButton from './SystemButton.svelte';
	import { ui } from './ui.svelte.ts';

	let { here, narrow = false }: { here: CallerPlace; narrow?: boolean } = $props();

	const name = $derived(session.raw?.user.display_name || (session.raw?.user.username ?? ''));
	const own = $derived(caller.profile?.extension?.number ?? '');
	const status = $derived(caller.profile?.features.status ? myStatus.current : null);
	const word = $derived(status ? myStatus.word(status.status) : '');
	const systems = $derived(desktopSystems.list.length > 1 || desktopSystems.canManage);
	const away = $derived(leavesCall() ? '_blank' : undefined);
</script>

<div class={['np-menu', narrow && 'narrow']}>
	<a class="logo" href={link('/phone')} aria-label={narrow ? 'NeoPBX' : undefined} onclick={arrive}
		><BrandLogo name="NeoPBX" mark={narrow} /></a
	>
	{#if systems}<div class="system"><SystemButton {narrow} /></div>{/if}
	<nav aria-label={t('caller.sections')}>
		{#each menuPlaces() as p (p.id)}
			{@const n = placeCount(p.id, here)}
			<a class="entry" href={link(p.href)} aria-current={here === p.id ? 'page' : undefined} onclick={arrive}>
				<Glyph name={p.glyph} />
				<span class="word">{t(p.key)}</span>
				{#if n.count}<b aria-hidden="true">{formatNumber(n.count)}</b><span class="sr-only"
						>{` ${formatNumber(n.count)} ${t(n.key)}`}</span
					>{/if}
			</a>
		{/each}
		<span class="space"></span>
		{#each areaLinks() as a (a.area.id)}
			<a class="entry" href={link(a.area.href)} target={away} rel={away && 'noopener'}>
				<Glyph name={a.glyph} /><span class="word">{a.area.text}</span>
			</a>
		{/each}
		<a
			class="entry"
			href={link('/phone/settings')}
			aria-current={here === 'settings' ? 'page' : undefined}
			onclick={arrive}
		>
			<Glyph name="settings" /><span class="word">{t('caller.settings.title')}</span>
		</a>
	</nav>
	<button
		type="button"
		class="me"
		aria-haspopup="dialog"
		aria-label={narrow ? joinParts([name, ...(word ? [word] : [])]) : undefined}
		onclick={(e) => ui.openSheet('me', e.currentTarget)}
	>
		<span class="face"
			><Avatar {name} number={own} />{#if narrow && status}<span class="corner"
					><PresenceMark mark={statusMark(status.status)} /></span
				>{/if}</span
		>
		{#if !narrow}
			<span class="copy">
				<strong>{name}</strong>
				{#if status}<span class="status"
						><PresenceMark
							mark={statusMark(status.status)}
							label={word}
						/>{#if myForwards.active.length}<Glyph name="transfer" size={16} />{/if}</span
					>{/if}
			</span>
		{/if}
	</button>
</div>

<style>
	.np-menu {
		display: flex;
		flex-direction: column;
		width: 216px;
		min-height: 0;
		padding: 18px var(--np-space-3) var(--np-space-3);
		overflow-y: auto;
		border-inline-end: 1px solid var(--np-line);
		scrollbar-width: none;
	}
	.logo {
		display: block;
		flex: none;
		width: 118px;
		margin: 2px 10px 22px;
	}
	.system {
		margin: -14px 0 var(--np-space-3);
	}
	nav {
		display: flex;
		flex: 1;
		flex-direction: column;
	}
	.space {
		flex: 1;
		min-height: var(--np-space-5);
	}
	.entry {
		position: relative;
		display: flex;
		flex: none;
		align-items: center;
		gap: 14px;
		min-height: 46px;
		padding: 0 var(--np-space-3);
		border-radius: 10px;
		color: var(--np-ink-2);
		font-size: 15px;
		font-weight: 500;
		text-decoration: none;
	}
	.entry[aria-current='page'] {
		background: var(--np-hover);
		color: var(--np-ink);
	}
	.word {
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	b {
		margin-inline-start: auto;
		color: var(--np-ink);
		font-weight: 600;
		font-variant-numeric: var(--np-numbers);
	}
	.me {
		display: flex;
		flex: none;
		align-items: center;
		gap: var(--np-space-3);
		min-height: 56px;
		margin-top: var(--np-space-1);
		padding: 0 var(--np-space-3);
		border: 0;
		border-radius: 10px;
		background: none;
		color: var(--np-ink);
		font: inherit;
		text-align: start;
		cursor: pointer;
	}
	.face {
		position: relative;
		flex: none;
	}
	.copy {
		display: grid;
		min-width: 0;
		line-height: 18px;
	}
	.copy strong {
		overflow: hidden;
		font-size: 15px;
		font-weight: 500;
		text-overflow: ellipsis;
		white-space: nowrap;
		text-align: var(--np-start);
		unicode-bidi: plaintext;
	}
	.status {
		display: flex;
		align-items: center;
		gap: 6px;
		color: var(--np-ink-2);
	}
	.entry:focus-visible,
	.me:focus-visible,
	.logo:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: -2px;
	}
	/* Icons with their names under them */
	.narrow {
		width: 84px;
		padding: 14px 6px var(--np-space-2);
	}
	.narrow .logo {
		width: auto;
		margin: 2px auto 14px;
	}
	.narrow .system {
		margin: -8px 0 var(--np-space-2);
	}
	.narrow .entry {
		flex-direction: column;
		justify-content: center;
		gap: 2px;
		min-height: 58px;
		padding: var(--np-space-1) 2px;
		font-size: var(--np-size-1);
		line-height: var(--np-line-1);
	}
	.narrow .word {
		max-width: 100%;
	}
	.narrow b {
		position: absolute;
		inset-block-start: 4px;
		inset-inline-start: calc(50% + 11px);
		min-width: 16px;
		margin: 0;
		padding: 0 4px;
		border-radius: var(--np-radius-round);
		background: var(--np-ink);
		color: var(--np-inverse);
		font-size: 11px;
		line-height: 16px;
		text-align: center;
	}
	.narrow .me {
		justify-content: center;
		padding: 0;
	}
	.corner {
		position: absolute;
		inset-block-end: -2px;
		inset-inline-end: -2px;
		display: grid;
		place-items: center;
		width: 16px;
		height: 16px;
		border-radius: 50%;
		background: var(--np-bg);
	}
	.corner > :global(.np-presence) {
		gap: 0;
	}
	@media (max-height: 640px) {
		.entry,
		.me {
			min-height: var(--np-touch);
		}
		.narrow .entry {
			min-height: 50px;
		}
		.logo {
			margin-bottom: var(--np-space-3);
		}
	}
	@media (hover: hover) {
		.entry:hover,
		.me:hover {
			background: var(--np-hover);
			color: var(--np-ink);
		}
	}
</style>
