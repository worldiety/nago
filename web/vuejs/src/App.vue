<!--
 Copyright (c) 2026 worldiety GmbH

 This file is part of the NAGO Low-Code Platform.
 Licensed under the terms specified in the LICENSE file.

 SPDX-License-Identifier: Custom-License
-->

<script setup lang="ts">
import { nextTick, onBeforeMount, onMounted, onUnmounted, ref, watch } from 'vue';
import SkipLink from '@/components/SkipLink.vue';
import UIClipboardModal from '@/components/UIClipboardModal.vue';
import UiPushPermissionSheet from '@/components/UiPushPermissionSheet.vue';
import GenericUi from '@/components/UiGeneric.vue';
import ConnectingChannelOverlay from '@/components/overlays/ConnectingChannelOverlay.vue';
import ConnectionLostOverlay from '@/components/overlays/ConnectionLostOverlay.vue';
import UiTransfers from '@/components/transfer/UiTransfers.vue';
import { dockActive } from '@/components/shared/dockState';
import { useServiceAdapter } from '@/composables/serviceAdapter';
import {
	applyRootViewState,
	callRequested,
	clipboardWriteText,
	getWindowInfo,
	installPushNavigationOnStart,
	lastRID,
	loadFonts,
	navigateBack,
	navigateForward,
	nextInvalidationScrollsTop,
	nextRID,
	onScopeConfigurationChanged,
	openHttpFlow,
	openHttpLink,
	rendered,
	requestRootViewAllocation,
	requestRootViewRendering,
	requestScopeConfigurationChange,
	scrollToTop,
	setTheme,
	triggerFileDownload,
	triggerFileUpload,
	windowInfoChanged,
} from '@/eventhandling';
import ConnectionHandler from '@/shared/network/connectionHandler';
import { ConnectionState } from '@/shared/network/connectionState';
import {
	CallRequested,
	ClipboardWriteTextRequested,
	Component,
	ErrorRootViewAllocationRequired,
	FileImportRequested,
	Fonts,
	FontsRequested,
	NavigationBackRequested,
	NavigationForwardToRequested,
	NavigationReloadRequested,
	NavigationReplaceRequested,
	NavigationResetRequested,
	OpenHttpFlow,
	OpenHttpLink,
	RootViewInvalidated,
	RootViewParameters,
	RootViewRenderingRequested,
	ScopeConfigurationChanged,
	ScopeDestructionRequested,
	SendMultipleRequested,
	Str,
	ThemeRequested,
} from '@/shared/proto/nprotoc_gen';
import { RenderingCatchUp } from '@/shared/renderingCatchUp';
import { useThemeManager } from '@/shared/themeManager';

enum State {
	Loading,
	ShowUI,
	Error,
}

const serviceAdapter = useServiceAdapter();
const themeManager = useThemeManager();
const state = ref(State.Loading);
const ui = ref<Component>();
const copy_component_text = ref('');

const connected = ref(true);

const catchUp = new RenderingCatchUp(lastRID, (rid) => serviceAdapter.sendEvent(new RootViewRenderingRequested(rid)));

//TODO: Torben baut zukünftig /health ein, der einen 200er und eine json-response zurückgibt, wenn der Service grundsätzlich läuft

async function applyConfiguration(): Promise<void> {
	// Former versions kept the session id in the local storage during an http flow and restored the cookie from it.
	// The session cookie is SameSite=Lax now, so this is gone. Remove a leftover, which would expose the session id
	// to scripts.
	localStorage.removeItem('http-flow-session');

	// establish connection, may be to an existing scope (hold in SPAs memory only to avoid n:1 connection
	// restoration).

	await serviceAdapter.initialize();
	addEventListeners();
	installPushNavigationOnStart(serviceAdapter);
	addConnectionListeners();

	requestScopeConfigurationChange(serviceAdapter, themeManager);
	fixHistoryInit();

	ConnectionHandler.addEventListener((evt) => {
		//console.log('app received nago event', evt);
		if (evt instanceof ScopeConfigurationChanged) {
			onScopeConfigurationChanged(themeManager, evt);
			return;
		}

		if (evt instanceof RootViewInvalidated) {
			if (evt.rID && evt.rID != 0 && evt.rID < lastRID()) {
				console.log(
					'received outdated root view rendering, discarding',
					'expected',
					lastRID(),
					'received',
					evt.rID
				);
				catchUp.discarded();
				return;
			}

			catchUp.settled();
			rendered(evt.rID);
			const focusedID = document.activeElement?.id;
			ui.value = evt.root;
			state.value = State.ShowUI;
			nextTick(() => restoreFocus(focusedID));

			// because our views are replaced dynamically, the browser don't know about page
			// changes, thus scroll to the top of a new page, only if really intended
			if (nextInvalidationScrollsTop()) {
				scrollToTop(false);
			}

			return;
		}

		if (evt instanceof ErrorRootViewAllocationRequired) {
			requestRootViewAllocation(serviceAdapter, themeManager.activeLocale);
			return;
		}

		if (evt instanceof SendMultipleRequested) {
			triggerFileDownload(evt);
			return;
		}

		if (evt instanceof FileImportRequested) {
			triggerFileUpload(evt);
			return;
		}

		if (evt instanceof NavigationForwardToRequested) {
			navigateForward(serviceAdapter, evt);
			return;
		}

		if (evt instanceof NavigationReplaceRequested) {
			navigateForward(serviceAdapter, evt, true);
			return;
		}

		if (evt instanceof OpenHttpLink) {
			openHttpLink(evt);
			return;
		}

		if (evt instanceof OpenHttpFlow) {
			openHttpFlow(evt);
			return;
		}

		if (evt instanceof FontsRequested) {
			loadFonts(evt.fonts ?? new Fonts());
			return;
		}

		if (evt instanceof ThemeRequested) {
			setTheme(serviceAdapter, themeManager, evt);
			return;
		}

		if (evt instanceof NavigationBackRequested) {
			navigateBack();
			return;
		}

		if (evt instanceof NavigationReloadRequested) {
			location.reload();
			return;
		}

		if (evt instanceof NavigationResetRequested) {
			// todo this seems not possible in the web
			navigateForward(serviceAdapter, new NavigationForwardToRequested(evt.rootView, evt.values));
			return;
		}

		if (evt instanceof ClipboardWriteTextRequested) {
			clipboardWriteText(evt).then((not_copied_text) => {
				copy_component_text.value = not_copied_text!;
			});
			return;
		}

		if (evt instanceof CallRequested) {
			callRequested(serviceAdapter, evt);
			return;
		}

		console.log('unhandled event from backend', evt);
	});

	requestRootViewRendering(serviceAdapter);
}

function fixHistoryInit() {
	// create a new component (which is likely a page but not necessarily)
	let factoryId = window.location.pathname.substring(1);
	if (factoryId.length === 0) {
		factoryId = '.'; // this is by ora definition the root page
	}
	let params = new Map<Str, Str>();
	new URLSearchParams(window.location.search).forEach((value, key) => {
		params.set(key, value);
	});
	history.replaceState(new NavigationForwardToRequested(factoryId, new RootViewParameters(params)), '', null);
}

const activeBreakpoint = ref(-1);

function addEventListeners(): void {
	addEventListener('popstate', (event) => {
		if (event.state === null) {
			return;
		}

		console.log('pop state', event);
		applyRootViewState(serviceAdapter, history.state);
	});

	// the page instance ends without the page cache, e.g. a closed tab or a navigation to another site: the backend may
	// free the scope at once instead of keeping it for a reconnect, which can never come, because a page, which comes
	// back, has a scope of its own
	window.addEventListener('pagehide', (event: PageTransitionEvent) => {
		if (event.persisted) {
			return;
		}

		serviceAdapter.sendEvent(new ScopeDestructionRequested(nextRID()));
	});

	window.addEventListener('resize', () => {
		const info = getWindowInfo(themeManager);
		if (info.sizeClass === activeBreakpoint.value) {
			// avoid spamming the backend with messages from fluid window resizing
			return;
		}

		activeBreakpoint.value = info.sizeClass!;
		windowInfoChanged(serviceAdapter, themeManager);
	});
}

function onConnectionChange(connectionState: ConnectionState): void {
	connected.value = connectionState.connected;
	console.log('connection changed', connected.value);
	// nothing can be requested without a connection, and a new one requests a rendering anyway
	catchUp.settled();
	if (connected.value) {
		console.log('websocket connected, poke server');
		// always send the window info changed, otherwise if the server lost its state, the rendering
		// has the wrong dimensions and breakspoints apply wrong
		windowInfoChanged(serviceAdapter, themeManager);
		serviceAdapter.sendEvent(new RootViewRenderingRequested(nextRID()));
	}
}

function addConnectionListeners(): void {
	ConnectionHandler.addConnectionChangeListener(onConnectionChange);
}

onBeforeMount(applyConfiguration);

onMounted(() => {
	window
		.matchMedia('(prefers-color-scheme: dark)')
		.addEventListener('change', () => themeManager.systemThemeChanged(serviceAdapter));
});

onUnmounted(() => {
	catchUp.settled();
	serviceAdapter.teardown();
	// TODO we have seen weired side effects, which cannot normally occur. Perhaps we have multiple instances of the same App or still registered listeners?
	ConnectionHandler.reset();
});

//modal dialog support
const anyModalVisible = ref<boolean>(false);
const windowScrollY = ref<number>(0);

// we just watch for changes
// TODO dont know the render timing and states
watch(
	() => ui.value,
	(newValue) => {
		if (newValue) {
			if (!anyModalVisible.value) {
				windowScrollY.value = window.scrollY * -1;
				anyModalVisible.value = true;
			}
		} else {
			anyModalVisible.value = false;
			nextTick(() => {
				window.scrollTo(0, windowScrollY.value * -1);
			});
		}
	}
);

// restoreFocus moves the focus back to the element with the given id, if a rendering has replaced the
// previously focused element, e.g. because its position within the tree has changed.
function restoreFocus(id: string | undefined) {
	if (!id || document.activeElement?.id === id) {
		return;
	}

	const elem = document.getElementById(id);
	if (!elem || (elem as HTMLButtonElement).disabled) {
		return;
	}

	elem.focus({ preventScroll: true });
}
</script>

<template>
	<SkipLink />
	<ConnectionLostOverlay v-if="!connected" />
	<ConnectingChannelOverlay v-if="state === State.Loading" />

	<!-- with a dock (see dock.ts), the containers and the content keep its width free at the right edge -->
	<div
		id="ora-overlay"
		class="modal-container fixed inset-0 pointer-events-none"
		:class="{ 'modal-container-docked': dockActive }"
		style="--modal-z-index: 35"
	></div>

	<div
		id="ora-modals"
		class="modal-container fixed inset-0 pointer-events-none"
		:class="{ 'modal-container-docked': dockActive }"
		style="--modal-z-index: 40"
	></div>

	<div
		id="ora-notifications"
		class="modal-container fixed inset-0 pointer-events-none"
		:class="{ 'modal-container-docked': dockActive }"
		style="--modal-z-index: 45"
	></div>

	<!-- the docks: above dialogs and overlays, below notifications, which keep its width free -->
	<div
		id="ora-dock"
		class="modal-container fixed top-0 right-0 bottom-0 flex flex-row pointer-events-none"
		style="--modal-z-index: 42"
	></div>

	<!-- the uploads: above dialogs, because they do not belong to what is rendered -->
	<div
		class="modal-container fixed inset-0 pointer-events-none"
		:class="{ 'modal-container-docked': dockActive }"
		style="--modal-z-index: 44"
	>
		<UiTransfers />
	</div>

	<div class="bg-M1 content-container min-h-screen" :class="{ 'content-container-docked': dockActive }">
		<!--  <div>Dynamic page information: {{ page }}</div> -->
		<div v-if="state === State.Loading">Warte auf Websocket-Verbindung...</div>
		<div v-else-if="state === State.Error">Failed to fetch UI definition.</div>
		<generic-ui v-else-if="state === State.ShowUI && ui" :ui="ui" />
		<div v-else>Empty UI</div>

		<UIClipboardModal v-model="copy_component_text" />
		<UiPushPermissionSheet />
	</div>
</template>

<style scoped>
@reference '@/assets/css/tailwind.css';
.modal-container {
	z-index: var(--modal-z-index);
}

.content-container.content-container-freezed {
	@apply fixed left-0 right-0;
	top: var(--content-top-offset);
}

/* the container is the containing block of its fixed children, thus they keep the width of the docks free */
.modal-container.modal-container-docked {
	right: var(--ora-dock-width);
	contain: layout;
}

.content-container.content-container-docked {
	margin-right: var(--ora-dock-width);
}

.content-container.content-container-freezed.content-container-docked {
	margin-right: 0;
	right: var(--ora-dock-width);
}
</style>
