// Mirrors the plugin backend's JSON (internal/engine, internal/rules,
// internal/notify) and the bits of virtdock's host API the UI uses.

export type Role = 'viewer' | 'operator' | 'admin';
export type Severity = 'warning' | 'critical';

export interface Http {
	get<T = unknown>(path: string): Promise<T>;
	post<T = unknown>(path: string, body?: unknown): Promise<T>;
	put<T = unknown>(path: string, body?: unknown): Promise<T>;
	del<T = unknown>(path: string): Promise<T>;
}

export interface Host {
	version: number;
	plugin: { id: string; name: string; version: string };
	user?: { name?: string; login?: string } | null;
	can(role: Role): boolean;
	backend: Http;
	navigate(href: string): void;
	toast(kind: 'info' | 'success' | 'error' | 'warning', message: string): void;
}

export interface Mute {
	reason: 'silenced' | 'maintenance' | 'offline';
	until?: string;
	by?: string;
	comment?: string;
}

export interface Alert {
	id: string;
	key: string;
	rule: string;
	ruleName: string;
	scope?: string;
	severity: Severity;
	node?: string;
	nodeName?: string;
	nodes?: string[];
	subject?: string;
	title: string;
	detail?: string;
	value?: number;
	event?: boolean;
	peak: Severity;
	started: string;
	fired?: string;
	resolved?: string;
	resolvedNote?: string;
	acked?: { by: string; at: string };
	muted?: Mute;
	notified?: boolean;
}

export interface Silence {
	id: string;
	node?: string;
	nodeName?: string;
	key?: string;
	title?: string;
	until: string;
	by: string;
	comment?: string;
	created: string;
}

export interface NodeInfo {
	id: string;
	name: string;
	status: string;
	exec: boolean;
	maintenance?: boolean;
	silence?: Silence;
}

export interface Overview {
	alerts: Alert[];
	silences: Silence[];
	nodes: NodeInfo[];
	channels: number;
	rules: number;
	lastEval?: string;
	interval: number;
	error?: string;
}

export interface Rule {
	id: string;
	enabled: boolean;
	warn?: number | null;
	crit?: number | null;
	severity?: Severity | '';
	for: number;
	nodes?: string[];
	ignore?: string[];
}

export interface RuleDef {
	id: string;
	name: string;
	description: string;
	category: string;
	kind: 'threshold' | 'state' | 'event';
	unit?: string;
	subject: string;
	ignoreHint?: string;
	needsExec?: boolean;
	defaults: Rule;
}

export interface RuleSet {
	defs: RuleDef[];
	rules: Rule[];
	open: Record<string, number>;
}

export interface Field {
	key: string;
	label: string;
	kind: 'text' | 'url' | 'email' | 'number' | 'password' | 'select';
	placeholder?: string;
	help?: string;
	default?: string;
	options?: string[];
	required?: boolean;
	secret?: boolean;
}

export interface ChannelType {
	id: string;
	name: string;
	description: string;
	help?: string;
	fields: Field[];
}

export interface Channel {
	id?: string;
	name: string;
	type: string;
	enabled: boolean;
	minSeverity: Severity;
	sendResolved: boolean;
	config: Record<string, string>;
	secrets?: string[];
	target?: string;
	lastSent?: string;
	lastError?: string;
	lastErrorAt?: string;
}

export interface Settings {
	baseURL: string;
	remindMinutes: number;
}

export interface ChannelSet {
	types: ChannelType[];
	channels: Channel[];
	settings: Settings;
}
