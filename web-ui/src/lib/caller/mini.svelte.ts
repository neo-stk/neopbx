/**
 * The mini window's state: which kind this page can open (mini.ts), whether
 * it is open, and opening it with the live call drawn in (MiniHost). It
 * closes itself when the last call is over.
 */

import { mount, unmount } from 'svelte';
import { desktopBridge } from '#lib/desktop/bridge.ts';
import MiniHost from './MiniHost.svelte';
import { DIALER_HEIGHT, MINI_HEIGHT, miniKind, openMini, type MiniKind } from './mini.ts';

class Mini {
	kind = $state<MiniKind>(null);
	open = $state(false);
	/** Opened as the pop-out phone (#402): a dial pad while no call is up, and it stays open */
	dialer = $state(false);
	private close: (() => void) | null = null;

	/** Learns which mini window the page can open; the layout calls it once */
	detect(): void {
		const fine = typeof matchMedia === 'function' && matchMedia('(pointer: fine)').matches;
		this.kind = miniKind(globalThis, desktopBridge() !== null, fine);
	}

	/** Opens the mini window with the call, or as the pop-out phone with `dialer` */
	async show(opts: { dialer?: boolean } = {}): Promise<void> {
		if (this.open || !this.kind) return;
		this.dialer = opts.dialer === true;
		try {
			this.close = await openMini(
				this.kind,
				(target, win) => {
					const app = mount(MiniHost, { target, props: { win } });
					return () => void unmount(app);
				},
				() => {
					this.open = false;
					this.close = null;
					this.dialer = false;
				},
				this.dialer ? DIALER_HEIGHT : MINI_HEIGHT
			);
			this.open = this.close !== null;
		} catch {
			// The browser refused (no user gesture, a policy): the call screen stays as it is
			this.open = false;
		}
	}

	hide(): void {
		this.close?.();
		this.close = null;
		this.open = false;
		this.dialer = false;
	}
}

export const mini = new Mini();
