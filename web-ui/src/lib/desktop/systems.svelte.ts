/**
 * Reactive view of the phone systems configured in the NeoPBX desktop app
 * (apps/desktop). Empty in plain browsers or with older v1 bridges that do
 * not expose getSystems / onSystemsChange.
 */

import { formatNumber } from '#lib/i18n/format.ts';
import { joinParts } from '#lib/i18n/parts.ts';
import { t } from '#lib/i18n/i18n.svelte.ts';
import { desktopBridge, type SystemsSnapshot, type SystemSummary, type TrayStatus } from './bridge.ts';

const STATUS_KEY: Record<TrayStatus, string> = {
	ready: 'desktop.tray_ready',
	connecting: 'desktop.tray_connecting',
	offline: 'desktop.tray_offline',
	in_call: 'desktop.tray_in_call',
	ringing: 'desktop.tray_ringing',
	unread: 'desktop.tray_ready'
};

class DesktopSystems {
	snapshot = $state.raw<SystemsSnapshot | null>(null);
	canSwitch = $state(false);
	canManage = $state(false);

	syncCapabilities(): void {
		const b = desktopBridge();
		this.canSwitch = typeof b?.switchSystem === 'function';
		this.canManage = typeof b?.openSystemsManager === 'function';
		if (!b) this.snapshot = null;
	}

	setSnapshot(snap: SystemsSnapshot | null): void {
		this.snapshot = snap;
	}

	clear(): void {
		this.snapshot = null;
		this.canSwitch = false;
		this.canManage = false;
	}

	get list(): SystemSummary[] {
		return this.snapshot?.systems ?? [];
	}

	get active(): SystemSummary | null {
		const snap = this.snapshot;
		if (!snap) return null;
		return snap.systems.find((s) => s.active) ?? snap.systems.find((s) => s.id === snap.activeId) ?? null;
	}

	/** True when another configured system has a ringing call, live call, or unread items. */
	get hasOtherActivity(): boolean {
		return this.list.some((s) => !s.active && (s.ringing_count > 0 || s.in_call || s.unread_count > 0));
	}

	/** Short quiet description of another system's status and activity. */
	detail(s: SystemSummary): string {
		const parts: string[] = [t(STATUS_KEY[s.status] ?? 'desktop.tray_ready')];
		if (s.unread_count > 0) {
			parts.push(t('caller.system.unread', { count: formatNumber(s.unread_count) }));
		}
		return joinParts(parts);
	}

	async switchTo(id: string): Promise<boolean> {
		const b = desktopBridge();
		if (typeof b?.switchSystem !== 'function') return false;
		try {
			return (await b.switchSystem(id)) === true;
		} catch {
			return false;
		}
	}

	manage(): void {
		const b = desktopBridge();
		if (typeof b?.openSystemsManager === 'function') b.openSystemsManager();
	}
}

export const desktopSystems = new DesktopSystems();
