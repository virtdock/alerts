// The plugin's UI module. virtdock imports it and calls mount() for each
// place the plugin shows up: the page, the node tab and the dashboard widget
// declared in plugin.json.
import { mount, unmount } from 'svelte';
import NodeTab from './NodeTab.svelte';
import Page from './Page.svelte';
import Widget from './Widget.svelte';
import { store } from './lib/store.svelte';
import type { Host } from './lib/types';

interface Ctx {
	kind: 'page' | 'nodeTab' | 'widget';
	id: string;
	props: { node?: { id: string } };
	host: Host;
}

const PAGE = '/plugins/alerts';

export default {
	mount(target: HTMLElement, ctx: Ctx) {
		const detach = store.attach(ctx.host);
		let app: Record<string, unknown>;
		if (ctx.kind === 'nodeTab') {
			const props = $state({ nodeId: ctx.props.node?.id ?? '', page: PAGE });
			app = mount(NodeTab, { target, props });
			return {
				update(p: Ctx['props']) {
					props.nodeId = p.node?.id ?? '';
				},
				destroy() {
					void unmount(app);
					detach();
				}
			};
		}
		if (ctx.kind === 'widget') {
			app = mount(Widget, { target, props: { page: PAGE } });
		} else {
			const tab = new URLSearchParams(location.search).get('tab') ?? 'open';
			app = mount(Page, { target, props: { tab } });
		}
		return {
			destroy() {
				void unmount(app);
				detach();
			}
		};
	}
};
