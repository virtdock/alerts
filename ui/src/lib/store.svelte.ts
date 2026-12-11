import type { Alert, Host, Overview } from './types';

/**
 * Shared state for every mounted view (page, node tab, widget): one poller
 * for the open alerts.
 */
class Store {
	host: Host | null = null;
	overview = $state<Overview | null>(null);
	error = $state('');

	#users = 0;
	#timer: ReturnType<typeof setTimeout> | undefined;

	attach(host: Host): () => void {
		this.host = host;
		this.#users++;
		if (this.#users === 1) void this.refresh();
		return () => {
			this.#users--;
			if (this.#users === 0) clearTimeout(this.#timer);
		};
	}

	async refresh(): Promise<void> {
		if (!this.host) return;
		clearTimeout(this.#timer);
		try {
			this.overview = await this.host.backend.get<Overview>('/overview');
			this.error = '';
		} catch (e) {
			this.error = (e as Error).message;
		}
		if (this.#users > 0) {
			this.#timer = setTimeout(() => void this.refresh(), document.hidden ? 60000 : 10000);
		}
	}

	can(role: 'operator' | 'admin'): boolean {
		return this.host?.can(role) ?? false;
	}

	/** Runs an action, shows its error as a toast, and refreshes. */
	async act(fn: () => Promise<unknown>, ok?: string): Promise<boolean> {
		try {
			await fn();
			if (ok) this.host?.toast('success', ok);
			return true;
		} catch (e) {
			this.host?.toast('error', (e as Error).message);
			return false;
		} finally {
			void this.refresh();
		}
	}

	ack(a: Alert, on = true) {
		return this.act(() => this.host!.backend.post(`/alerts/${a.id}/${on ? 'ack' : 'unack'}`));
	}

	dismiss(a: Alert) {
		return this.act(() => this.host!.backend.post(`/alerts/${a.id}/dismiss`));
	}

	silence(req: { node?: string; alert?: string; minutes: number; comment?: string }, ok: string) {
		return this.act(() => this.host!.backend.post('/silences', req), ok);
	}

	unsilence(id: string) {
		return this.act(() => this.host!.backend.del(`/silences/${id}`), 'Alerts are on again');
	}
}

export const store = new Store();
