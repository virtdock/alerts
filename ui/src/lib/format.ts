import type { Alert, Rule, RuleDef } from './types';

export function ago(iso?: string): string {
	if (!iso) return 'never';
	const s = (Date.now() - new Date(iso).getTime()) / 1000;
	if (s < 45) return 'just now';
	if (s < 90) return 'a minute ago';
	if (s < 3600) return `${Math.round(s / 60)} min ago`;
	if (s < 86400) return `${Math.round(s / 3600)} h ago`;
	return `${Math.round(s / 86400)} d ago`;
}

/** A duration for people: "45 s", "12 min", "3 h 5 min", "2 d 4 h". */
export function dur(ms: number): string {
	const s = Math.max(0, Math.round(ms / 1000));
	if (s < 60) return `${s} s`;
	const m = Math.floor(s / 60);
	if (m < 60) return `${m} min`;
	const h = Math.floor(m / 60);
	if (h < 24) return m % 60 ? `${h} h ${m % 60} min` : `${h} h`;
	const d = Math.floor(h / 24);
	return h % 24 ? `${d} d ${h % 24} h` : `${d} d`;
}

/** How long an alert has been (or was) open. */
export function openFor(a: Alert): string {
	const end = a.resolved ? new Date(a.resolved).getTime() : Date.now();
	return dur(end - new Date(a.started).getTime());
}

export function when(iso?: string): string {
	if (!iso) return '';
	const d = new Date(iso);
	const today = new Date();
	if (d.toDateString() === today.toDateString()) {
		return d.toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' });
	}
	return d.toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' });
}

export function plural(n: number, one: string, many = one + 's'): string {
	return `${n} ${n === 1 ? one : many}`;
}

export function minutes(m: number): string {
	if (m === 0) return 'right away';
	if (m < 60) return `${m} min`;
	if (m % 60 === 0 && m < 1440) return `${m / 60} h`;
	return dur(m * 60000);
}

/** Why an alert is quiet, in words. */
export function muteText(a: Alert): string {
	const m = a.muted;
	if (!m) return '';
	if (m.reason === 'maintenance') return 'Node is being updated';
	if (m.reason === 'offline') return 'Node is unreachable';
	return `Snoozed until ${when(m.until)}${m.by ? ' by ' + m.by : ''}`;
}

/** A rule's settings in one line, e.g. "Warning at 85%, critical at 95%". */
export function ruleSummary(d: RuleDef, r: Rule, nodeName: (id: string) => string): string {
	const parts: string[] = [];
	if (d.kind === 'threshold') {
		const u = d.unit ?? '';
		if (r.warn != null && r.crit != null) parts.push(`Warning at ${r.warn}${u}, critical at ${r.crit}${u}`);
		else if (r.warn != null) parts.push(`Warning at ${r.warn}${u}`);
		else if (r.crit != null) parts.push(`Critical at ${r.crit}${u}`);
	} else {
		parts.push(r.severity === 'critical' ? 'Critical' : 'Warning');
	}
	if (d.kind !== 'event') parts.push(r.for ? `after ${minutes(r.for)}` : 'right away');
	if (r.nodes?.length) parts.push('on ' + r.nodes.map(nodeName).join(', '));
	if (r.ignore?.length) parts.push(`ignoring ${r.ignore.join(', ')}`);
	return parts.join(' · ');
}

export const silencePresets = [
	{ label: '1 hour', minutes: 60 },
	{ label: '4 hours', minutes: 240 },
	{ label: 'Until tomorrow', minutes: -1 },
	{ label: '1 day', minutes: 1440 },
	{ label: '1 week', minutes: 10080 }
];

/** Minutes until 08:00 tomorrow, for "Until tomorrow". */
export function untilTomorrow(): number {
	const t = new Date();
	t.setDate(t.getDate() + 1);
	t.setHours(8, 0, 0, 0);
	return Math.max(1, Math.round((t.getTime() - Date.now()) / 60000));
}

export const typeIcon: Record<string, string> = {
	ntfy: 'phone',
	email: 'mail',
	slack: 'chat',
	discord: 'chat',
	telegram: 'send',
	webhook: 'webhook'
};
