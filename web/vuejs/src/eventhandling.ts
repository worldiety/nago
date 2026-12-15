/**
 * Copyright (c) 2025 worldiety GmbH
 *
 * This file is part of the NAGO Low-Code Platform.
 * Licensed under the terms specified in the LICENSE file.
 *
 * SPDX-License-Identifier: Custom-License
 */
import { nextTick } from 'vue';
import { UploadRepository } from '@/api/upload/uploadRepository';
import { Channel } from '@/shared/network/serviceAdapter';
import {
	CallMediaDevicesEnumerate,
	CallOperate,
	CallPushState,
	CallPushSubscribe,
	CallPushUnsubscribe,
	CallRequested,
	CallRequestFocus,
	CallResolved,
	CallScreenshot,
	ClipboardWriteTextRequested,
	ColorSchemeValues,
	FileImportRequested,
	Fonts,
	GostrictCall,
	GostrictDeliver,
	GostrictListen,
	GostrictMessages,
	GostrictReceived,
	InputEvent,
	InputEventTypeValues,
	Locale,
	MediaDevice,
	MediaDeviceKindValues,
	MediaDevices,
	NavigationForwardToRequested,
	OpenHttpFlow,
	OpenHttpLink,
	RegisterInputEventListener,
	RetMediaDevicesEnumerate,
	RetError,
	RetMediaDevicesPermissionsError,
	RetPushState,
	RetPushSubscription,
	RetScreenshot,
	RetVoid,
	RID,
	RootViewAllocationRequested,
	RootViewID,
	RootViewParameters,
	RootViewRenderingRequested,
	ScopeConfigurationChanged,
	ScopeConfigurationChangeRequested,
	SendMultipleRequested,
	ThemeRequested,
	UnregisterInputEventListener,
	URI,
	WindowInfo,
	WindowInfoChanged,
	WindowSizeClass,
	WindowSizeClassValues,
} from '@/shared/proto/nprotoc_gen';
import { deliver, openChannel } from '@/components/gostrict/channels';
import { call as callProgram } from '@/components/gostrict/engine';
import { type InputSample, listenInput } from '@/shared/inputEvents';
import { capture, type CaptureOptions } from '@/shared/screenshot';
import ThemeManager, { ThemeKey } from '@/shared/themeManager';
import { confirmPushPermission } from '@/shared/pushPermissionSheet';
import { hasUserGesture, withUserGesture } from '@/shared/userGestureBridge';
import {
	type PushState,
	type PushSubscriptionData,
	installPushNavigation,
	PushTimeoutError,
	readPushState,
	subscribePush,
	unsubscribePush,
} from '@/shared/webPush';

let nextRequestTracingID: number = 1;

/**
 * nextRID increments the global request tracing number and returns it.
 * This is not functionally relevant, but it may help for debugging event order related questions.
 */
export function nextRID(): RID {
	nextRequestTracingID++;
	return nextRequestTracingID;
}

// lastRID returns that last returned request/response tracing number.
export function lastRID(): RID {
	return nextRequestTracingID;
}

let renderedRequestTracingID: RID = 0;

/**
 * renderedRID returns the highest request tracing id, which an applied root view rendering has answered. The server
 * processes the events of a scope in their order and renders right after handling an event with its id, so it has
 * processed every event up to this id. A rendering the server makes on its own carries 0 and does not count.
 */
export function renderedRID(): RID {
	return renderedRequestTracingID;
}

/**
 * rendered records the request tracing id of a root view rendering, which is about to be applied, see renderedRID.
 */
export function rendered(rid: RID | undefined): void {
	if (rid && rid > renderedRequestTracingID) {
		renderedRequestTracingID = rid;
	}
}

// the request tracing id of the last request for another page
let allocationRID: RID = 0;

// until when the popstate event of a requested history.back() is expected
let backUntil = 0;

/**
 * navigating tells, whether a page has been requested, which has not arrived yet. An agent must not look at the former
 * page meanwhile, see operate.ts.
 */
export function navigating(): boolean {
	return allocationRID > renderedRID() || performance.now() < backUntil;
}

/**
 * requestNavigatedRendering lets the backend answer the request for the page again. If only the parameters of the page
 * have changed, the backend keeps its window and renders without any request tracing id, so nothing would tell that the
 * page has arrived. The id stays the same, thus the answer to the request itself is still valid.
 */
export function requestNavigatedRendering(chan: Channel): void {
	if (allocationRID > renderedRID()) {
		chan.sendEvent(new RootViewRenderingRequested(allocationRID));
	}
}

/** navigateBack goes back within the history of the browser, which requests the former page a bit later. */
export function navigateBack(): void {
	// nothing happens at all, if there is no former page
	backUntil = performance.now() + 500;
	history.back();
}

// allocating returns the request tracing id for the request of a page.
function allocating(): RID {
	backUntil = 0;
	allocationRID = nextRID();
	return allocationRID;
}

/**
 * windowInfoChanged emits the according event into the channel. There is logic behind it to avoid
 * sending redundant or spamming changed events.
 */
export function windowInfoChanged(chan: Channel, themeManager: ThemeManager) {
	const windowInfo = getWindowInfo(themeManager);
	chan.sendEvent(new WindowInfoChanged(windowInfo, nextRID()));
}

/**
 * getWindowInfo calculates the current WindowInfo and returns it.
 */
export function getWindowInfo(themeManager: ThemeManager): WindowInfo {
	const windowInfo = new WindowInfo();
	windowInfo.density = window.devicePixelRatio;
	windowInfo.width = window.innerWidth;
	windowInfo.height = window.innerHeight;
	windowInfo.sizeClass = currentSizeClass();
	windowInfo.userAgent = navigator.userAgent;

	switch (themeManager.getActiveThemeKey()) {
		case ThemeKey.LIGHT:
			windowInfo.colorScheme = ColorSchemeValues.Light;
			break;
		case ThemeKey.DARK:
			windowInfo.colorScheme = ColorSchemeValues.Dark;
			break;
		default:
			windowInfo.colorScheme = ColorSchemeValues.System;
			break;
	}

	switch (themeManager.getSystemThemeKey()) {
		case ThemeKey.LIGHT:
			windowInfo.systemColorScheme = ColorSchemeValues.Light;
			break;
		case ThemeKey.DARK:
			windowInfo.systemColorScheme = ColorSchemeValues.Dark;
			break;
		default:
			windowInfo.systemColorScheme = ColorSchemeValues.System;
			break;
	}

	return windowInfo;
}

/**
 * requestRootViewRendering emits the according request blindly to the backend. This may either result
 * in various error variants or the actual rendering.
 * Note that, depending on the way how a scope is re-connected, there may be still a view allocated which just waits
 * to be displayed. We can never know that.
 */
export function requestRootViewRendering(chan: Channel) {
	chan.sendEvent(new RootViewRenderingRequested());
}

/**
 * requestRootViewAllocation emits the according event based on the current window location.
 * It also replaces the current history state, so that going back and forth will result in correct navigation behavior.
 * The backend will trigger a rendering by specification automatically.
 */
export function requestRootViewAllocation(chan: Channel, locale: Locale) {
	const rootViewID = requiredRootViewID();
	const rootViewParams = requiredRootViewParameter();

	history.replaceState(new NavigationForwardToRequested(rootViewID, rootViewParams), '', null);

	chan.sendEvent(new RootViewAllocationRequested(locale, rootViewID, allocating(), rootViewParams));
}

/**
 * requestConfigurationChange sends an initiative event to the backend. Usually, this should only happen
 * once after initialization. Note, that there is a special event just for [WindowInfoChanged].
 */
export function requestScopeConfigurationChange(chan: Channel, themeManager: ThemeManager) {
	const evt = new ScopeConfigurationChangeRequested();
	evt.windowInfo = getWindowInfo(themeManager);

	evt.acceptLanguage = getLocale();
	chan.sendEvent(evt);
}

/**
 * getLocale returns whatever the browser thinks, the locale/language the user wants.
 */
export function getLocale(): Locale {
	if (navigator.languages && navigator.languages.length > 0) {
		return navigator.languages[0] as Locale;
	}

	return navigator.language as Locale;
}

/**
 * onScopeConfigurationChanged is called if the backend has changed its configuration. This will at least happen
 * after the backend has processed a [ScopeConfigurationChangeRequested] event.
 */
export function onScopeConfigurationChanged(themeManager: ThemeManager, evt: ScopeConfigurationChanged) {
	if (evt.themes) {
		themeManager.setThemes(evt.themes);
		themeManager.applyActiveTheme();
	}

	if (evt.activeLocale) {
		themeManager.activeLocale = evt.activeLocale;
	}

	if (evt.appIcon) {
		updateFavicon(evt.appIcon);
	}

	if (evt.fonts) {
		loadFonts(evt.fonts);
	}

	console.log('onScopeConfigurationChanged', evt);
}

const alreadyLoadedFonts = new Map<string, boolean>();

/**
 * loadFonts inspects whatever is in the given fonts and loads only those faces, which are unknown.
 */
export function loadFonts(fonts: Fonts) {
	if (fonts.defaultFontFace) {
		document.documentElement.style.setProperty('font-family', `'${fonts.defaultFontFace}', sans-serif`);
	}

	if (!fonts.faces) {
		return;
	}

	fonts.faces.value.forEach((faceDef) => {
		if (alreadyLoadedFonts.has(faceDef.source!)) {
			return;
		}

		const fontFace = new FontFace(faceDef.family!, `url(${faceDef.source!})`, {
			weight: faceDef.weight ? faceDef.weight : '400',
			style: faceDef.style ? faceDef.style : 'normal',
		});

		fontFace
			.load()
			.then(() => {
				document.fonts.add(fontFace);
				console.log(`extra font ${JSON.stringify(faceDef)} loaded`);
			})
			.catch((err) => {
				const debug = JSON.stringify(faceDef);
				console.log(`failed to load font ${debug}:`, err);
			});

		alreadyLoadedFonts.set(faceDef.source!, true);
	});
}

/**
 * currentSizeClass determines (in a partially hardcoded way) which tailwind break point matches the Nago size class.
 * This is error-prone, because we cannot read out the tailwind config here (as far as I know), so if the tailwind
 * break points change, this must be updated by hand to be consistent.
 */
function currentSizeClass(): WindowSizeClass {
	const breakpoints = {
		'sm': 640,
		'md': 768,
		'lg': 1024,
		'xl': 1280,
		'2xl': 1536,
	};

	let wsc: WindowSizeClass;
	const width = window.innerWidth;

	if (width >= breakpoints['2xl']) wsc = WindowSizeClassValues.SizeClass2XL;
	else if (width >= breakpoints.xl) wsc = WindowSizeClassValues.SizeClassXL;
	else if (width >= breakpoints.lg) wsc = WindowSizeClassValues.SizeClassLarge;
	else if (width >= breakpoints.md) wsc = WindowSizeClassValues.SizeClassMedium;
	else wsc = WindowSizeClassValues.SizeClassSmall;

	return wsc;
}

/**
 * updateFavicon installs the given uri (if not empty) into the document, replacing any other favicon.
 */
function updateFavicon(uri?: URI) {
	if (!uri) {
		return;
	}

	let link = document.querySelector("link[rel~='icon']") as HTMLLinkElement;
	if (!link) {
		link = document.createElement('link');
		link.rel = 'icon';
		document.head.appendChild(link);
	}

	link.href = uri;
}

/**
 * requiredRootViewID returns the current root view based on the current window location path.
 * If pathname is empty, the Nago defined index identifier "." is returned.
 */
function requiredRootViewID(): RootViewID {
	let factoryId = window.location.pathname.substring(1);
	if (factoryId.length === 0) {
		factoryId = '.'; // this is by ora definition the root page
	}

	return factoryId;
}

/**
 * requiredRootViewParameter return the current expected root view parameters based on the current window location
 * query parameters. This is how Nago root view parameters are defined to work in the web. These params must
 * be stateless and safe for bookmarking and must not expose secrets. But that is the responsibility of the backend.
 */
function requiredRootViewParameter(): RootViewParameters {
	const params = new RootViewParameters();
	new URLSearchParams(window.location.search).forEach((value, key) => {
		params.value.set(key, value);
	});

	return params;
}

/**
 * triggerFileDownload applies some hacks to simulate a user-requested file download by inserting fake
 * nodes and clicking on them. After some tries, this seems to be the most stable behavior across all browsers.
 *
 * A page in a frame, which another site embeds, has its session in a partitioned cookie. Chrome sends the request
 * of a link with the download attribute without that cookie, thus nago does not find the download. The navigation
 * of a hidden frame carries it, and the attachment of the answer becomes the download. An answer without
 * attachment, like "not found", loads into the hidden frame, which then goes away.
 * @param evt
 */
export function triggerFileDownload(evt: SendMultipleRequested): void {
	if (!evt.resources) {
		return;
	}

	const res = evt.resources.value[0];
	if (window.self !== window.top) {
		const frame = document.createElement('iframe');
		frame.style.display = 'none';
		frame.onload = () => frame.remove();
		frame.src = res.uRI!;
		document.body.appendChild(frame);
		return;
	}

	const a = document.createElement('a');
	a.href = res.uRI!;
	a.download = res.name!;
	document.body.appendChild(a);
	a.click();
	document.body.removeChild(a);
}

/**
 * triggerFileUpload applies some hack to simulate a user-requested file upload by inserting fake
 * nodes and showing the native browser file picker.
 * @param uploadRepository
 * @param evt
 */
export async function triggerFileUpload(uploadRepository: UploadRepository, evt: FileImportRequested): Promise<void> {
	const input = document.createElement('input');
	input.className = 'hidden';
	input.type = 'file';
	input.id = evt.iD!;
	input.multiple = evt.multiple!;
	input.onchange = async (event) => {
		document.body.removeChild(input);

		const item = event.target as HTMLInputElement;
		if (!item.files) {
			return;
		}
		for (let i = 0; i < item.files.length; i++) {
			// design decision: disallow parallel uploads which complicates backend onCompletionHandler design for developers.
			// Without serializing, the naive backend implementation will receive file handlers concurrently and in "no-time"
			// but block a "decade" which results in a lot of (at least) logical data races caused by appending to
			// slices.
			await uploadRepository.fetchUpload(
				item.files[i],
				evt.iD!,
				0,
				evt.scopeID!,
				(uploadId: string, progress: number, total: number) => {
					console.log('upload progress', uploadId, 'progress', progress, 'total', total);
				},
				(uploadId) => {
					console.debug('upload finished', uploadId);
				},
				(uploadId) => {
					console.debug('upload aborted', uploadId);
				},
				(uploadId) => {
					console.log('upload failed', uploadId);
				}
			);
		}
	};
	input.oncancel = () => document.body.removeChild(input);
	if (evt.allowedMimeTypes?.value) {
		input.accept = evt.allowedMimeTypes.value.join(',');
	}
	document.body.appendChild(input);
	input.showPicker();
	//	input.click() // this does not work properly on safari
}

/**
 * navigateForward issues a RootViewAllocationRequested to the backend and updates the browser history stack.
 * @param chan
 * @param evt
 * @param replace
 */
export function navigateForward(chan: Channel, evt: NavigationForwardToRequested, replace = false): void {
	const query = new URLSearchParams();
	let anchorValue = ``;
	evt.values?.value.forEach((value, key) => {
		if (key === `#`) {
			anchorValue = value;
			return;
		}

		query.append(key, value);
	});

	let url = `/${evt.rootView!}`;
	const queryString = query.toString();
	if (queryString !== ``) {
		url += '?' + queryString;
	}

	if (anchorValue !== ``) {
		url += '#' + anchorValue;
	}

	if (evt.target === '_blank') {
		// special case without manipulating our history, instead open in new tab
		withUserGesture(() => window.open(url, '_blank'));
		return;
	}

	// otherwise handle locally
	chan.sendEvent(new RootViewAllocationRequested(getLocale(), evt.rootView, allocating(), evt.values));
	if (lastScrolledRootView !== evt.rootView) {
		lastScrolledRootView = evt.rootView;
		nextInvalidationScrollsTopFlag = true;
	}

	if (replace) {
		history.replaceState(evt, '', url);
	} else {
		history.pushState(evt, '', url);
	}
}

/**
 * routeLinkClick turns a click on a same-origin anchor into a local root view navigation instead of a full page
 * reload, which would also tear down the websocket. Everything the browser must handle itself is left alone:
 * modified or non-primary clicks (new tab or window), downloads, foreign targets and origins, http endpoints of the
 * backend and pure anchor jumps within the current page. Use a target like _top to opt out explicitly.
 * @param chan
 * @param event the click event, whose currentTarget must be the anchor element
 */
export function routeLinkClick(chan: Channel, event: MouseEvent): void {
	routeAnchorClick(chan, event, event.currentTarget as HTMLAnchorElement);
}

/**
 * routeAnchorClick is {@link routeLinkClick} for the given anchor, e.g. one within rich text, which receives the
 * clicks of all its links.
 * @param chan
 * @param event the click event
 * @param a the clicked anchor element
 */
export function routeAnchorClick(chan: Channel, event: MouseEvent, a: HTMLAnchorElement): void {
	if (!isPlainClick(event)) {
		return;
	}

	if (a.hasAttribute('download') || (a.target !== '' && a.target !== '_self')) {
		return;
	}

	const url = new URL(a.href);
	if (url.origin !== window.location.origin || isHttpEndpoint(url.pathname)) {
		return;
	}

	if (url.hash !== '' && url.pathname === window.location.pathname && url.search === window.location.search) {
		return;
	}

	event.preventDefault();

	const values = new RootViewParameters();
	url.searchParams.forEach((value, key) => {
		values.value.set(key, value);
	});

	if (url.hash !== '') {
		values.value.set('#', url.hash.substring(1));
	}

	let rootViewID = url.pathname.substring(1);
	if (rootViewID.length === 0) {
		rootViewID = '.'; // this is by ora definition the root page
	}

	navigateForward(chan, new NavigationForwardToRequested(rootViewID, values));
}

/**
 * isPlainClick tells if the event is an unhandled click of the primary button without modifiers, which the browser
 * would follow in the current tab.
 */
export function isPlainClick(event: MouseEvent): boolean {
	return (
		!event.defaultPrevented &&
		event.button === 0 &&
		!event.metaKey &&
		!event.ctrlKey &&
		!event.shiftKey &&
		!event.altKey
	);
}

/**
 * isHttpEndpoint tells if the path belongs to a plain http handler of the backend instead of a root view.
 * By convention, custom handlers are registered below /api/, see also the dev server proxy in vite.config.ts.
 */
export function isHttpEndpoint(path: string): boolean {
	return (
		path.startsWith('/api/') ||
		path.startsWith('/modern/') ||
		path.startsWith('/legacy/') ||
		path === '/wire' ||
		path === '/sitemap.xml' ||
		path.startsWith('/favicon.')
	);
}

// nextInvalidationScrollsTop is set by navigation events and tells if a redraw must trigger a scroll to top,
// e.g. because it is really a new page.
let nextInvalidationScrollsTopFlag: boolean;
let lastScrolledRootView: RootViewID | undefined;

export function nextInvalidationScrollsTop(): boolean {
	const tmp = nextInvalidationScrollsTopFlag;
	nextInvalidationScrollsTopFlag = false;
	console.log('reset next scroll flag');
	return tmp;
}

// scrollToTop issues a scrolling to the top of the window. Note that posting may cause a flickering.
export function scrollToTop(post: boolean) {
	let hashTag = window.location.hash;
	if (hashTag && hashTag !== '') {
		setTimeout(() => {
			hashTag = hashTag.substring(1);
			console.log('hashTag scroll', hashTag, 'post', post);
			const element = document.getElementById(hashTag);
			if (element) {
				const elementPosition = element.getBoundingClientRect().top + window.scrollY;
				const offsetPosition = elementPosition - 96; // TODO this break with REM scaling
				//element.scrollIntoView({behavior: "instant"}); // wrong offset due to fixed header
				window.scrollTo({
					top: offsetPosition,
					behavior: 'instant',
				});
			} else {
				console.log('hash scroll element not found', hashTag);
			}
		});

		return;
	}
	console.log('scroll to top');
	if (post) {
		setTimeout(() => window.scrollTo(0, 0), 0);
	} else {
		window.scrollTo(0, 0);
	}
}

/**
 * applyRootViewState applies a new root view based on the given state.
 * @param chan
 * @param state
 */
export function applyRootViewState(chan: Channel, state: any) {
	const evt = state as NavigationForwardToRequested;
	const req = new RootViewAllocationRequested();
	// important: evt/history.state may be in broken state, due to the way how javascript deserializes the state
	// it is NOT of NavigationForwardToRequested anymore
	console.log('applyRootViewState from history', state);
	if (evt.rootView) {
		req.factory = evt.rootView;
	}

	if (req.factory === '') {
		req.factory = '.';
	}

	if (evt.values && evt.values.value) {
		req.values = new RootViewParameters(evt.values.value);
	}

	req.locale = getLocale();
	req.rID = allocating();

	lastScrolledRootView = evt.rootView;
	nextInvalidationScrollsTopFlag = true;

	chan.sendEvent(req);
}

/**
 * openHttpLink trivially calls the browsers window open function.
 * @param evt
 */
export function openHttpLink(evt: OpenHttpLink) {
	withUserGesture(() => window.open(evt.url, evt.target));
}

/**
 * openHttpFlow replaces the current location. The session cookie is SameSite=Lax, so it is sent on the redirect
 * back and the session needs no restoration.
 * @param evt
 */
export function openHttpFlow(evt: OpenHttpFlow) {
	window.location.href = evt.url!;
}

/**
 * setTheme updates the theme from the event and triggers the theme manager.
 * @param chan
 * @param themeManager
 * @param evt
 */
export function setTheme(chan: Channel, themeManager: ThemeManager, evt: ThemeRequested): void {
	switch (evt.theme) {
		case 'light':
			themeManager.applyLightmodeTheme();
			break;
		case 'dark':
			themeManager.applyDarkmodeTheme();
			break;
		case 'system':
			themeManager.applySystemTheme();
			break;
		default:
			console.log('unknown theme', evt.theme);
	}

	windowInfoChanged(chan, themeManager);
}

export function clipboardWriteText(evt: ClipboardWriteTextRequested): Promise<string> {
	return new Promise((resolve) => {
		withUserGesture(() => {
			resolve(
				navigator.clipboard
					.writeText(evt.text!)
					.then(() => {
						console.log('text written to clipboard');
						return '';
					})
					.catch((reason) => {
						console.log('failed to copy text into clipboard', reason);
						if (reason.toString().lastIndexOf('NotAllowed') >= 0) {
							return evt.text!;
						}
						return '';
					})
			);
		});
	});
}

export async function callRequested(chan: Channel, evt: CallRequested) {
	if (evt.call instanceof CallMediaDevicesEnumerate) {
		await callMediaDevicesEnumerate(chan, evt, evt.call);
		return;
	}

	if (evt.call instanceof CallRequestFocus) {
		await callRequestFocus(chan, evt, evt.call);
		return;
	}

	if (evt.call instanceof RegisterInputEventListener) {
		await registerInputEvents(chan, evt, evt.call);
		return;
	}

	if (evt.call instanceof UnregisterInputEventListener) {
		await unregisterInputEvents(chan, evt, evt.call);
		return;
	}

	if (evt.call instanceof CallScreenshot) {
		await callScreenshot(chan, evt, evt.call);
		return;
	}

	if (evt.call instanceof CallOperate) {
		await callOperate(chan, evt, evt.call);
		return;
	}

	if (evt.call instanceof CallPushState) {
		await callPushState(chan, evt);
		return;
	}

	if (evt.call instanceof CallPushSubscribe) {
		await callPushSubscribe(chan, evt, evt.call);
		return;
	}

	if (evt.call instanceof CallPushUnsubscribe) {
		await callPushUnsubscribe(chan, evt);
		return;
	}

	if (evt.call instanceof GostrictListen) {
		const callPtr = evt.callPtr!;
		openChannel(evt.call.id ?? '', (msgs) => {
			chan.sendEvent(new CallResolved(callPtr, new GostrictReceived(new GostrictMessages(msgs)), nextRID()));
		});
		return;
	}

	if (evt.call instanceof GostrictCall) {
		const callPtr = evt.callPtr!;
		callProgram(evt.call).then((ret) => chan.sendEvent(new CallResolved(callPtr, ret, nextRID())));
		return;
	}

	if (evt.call instanceof GostrictDeliver) {
		deliver(evt.call.id ?? '', evt.call.messages?.value ?? []);
		return;
	}
}

async function callScreenshot(chan: Channel, evt: CallRequested, args: CallScreenshot) {
	try {
		const opts: CaptureOptions = {
			selector: args.selector,
			image: args.image ?? false,
			snapshot: args.snapshot ?? false,
			maxEdge: args.maxEdge,
		};
		const res = args.refs
			? await (await import('@/shared/operate')).captureWithRefs(chan, opts)
			: await capture(opts);
		chan.sendEvent(
			new CallResolved(
				evt.callPtr,
				new RetScreenshot(res.pngBase64, res.width, res.height, res.snapshot, true),
				lastRID()
			)
		);
	} catch (e: any) {
		console.warn('screenshot failed', e);
		chan.sendEvent(new CallResolved(evt.callPtr, new RetError(String(e?.message ?? e), 500), lastRID()));
	}
}

/**
 * callOperate operates an element on behalf of an agent. Its code is only loaded, if an application uses such an agent.
 *
 * The answer carries the id of the last event, e.g. of the click, so that the backend can tell whether it has discarded
 * that click. Besides, a new id would discard the rendering, which the click causes, see App.vue.
 */
async function callOperate(chan: Channel, evt: CallRequested, args: CallOperate) {
	try {
		const { operate } = await import('@/shared/operate');
		await operate(chan, args);
		chan.sendEvent(new CallResolved(evt.callPtr, new RetVoid(), lastRID()));
	} catch (e: any) {
		chan.sendEvent(new CallResolved(evt.callPtr, new RetError(String(e?.message ?? e), 500), lastRID()));
	}
}

function retPushState(state: PushState): RetPushState {
	return new RetPushState(
		true,
		state.supported,
		state.permission,
		state.endpoint,
		state.standalone,
		state.requiresInstall
	);
}

function retPushSubscription(sub: PushSubscriptionData): RetPushSubscription {
	return new RetPushSubscription(sub.endpoint, sub.p256dh, sub.auth, sub.origin, sub.userAgent);
}

async function callPushState(chan: Channel, evt: CallRequested) {
	const state = await readPushState();
	chan.sendEvent(new CallResolved(evt.callPtr, retPushState(state), nextRID()));
}

/**
 * callPushSubscribe is the only place, where the frontend asks for the permission for notifications and registers
 * the service worker. The backend sends the call only as the reaction to an action of the user, which the
 * application offers for that purpose.
 */
async function callPushSubscribe(chan: Channel, evt: CallRequested, args: CallPushSubscribe) {
	const result = await subscribePush(args.applicationServerKey ?? '', args.serviceWorker ?? '', {
		hasGesture: hasUserGesture,
		withGesture: withUserGesture,
		confirm: confirmPushPermission,
	});

	if ('subscription' in result) {
		installPushNavigation((url) => navigateToURL(chan, url), true);
		chan.sendEvent(new CallResolved(evt.callPtr, retPushSubscription(result.subscription), nextRID()));
		return;
	}

	if ('state' in result) {
		chan.sendEvent(new CallResolved(evt.callPtr, retPushState(result.state), nextRID()));
		return;
	}

	// 504 tells the backend, that the push service of the browser has not answered in time
	console.warn('push subscription failed', result.error);
	chan.sendEvent(new CallResolved(evt.callPtr, new RetError(result.error, result.timeout ? 504 : 500), nextRID()));
}

async function callPushUnsubscribe(chan: Channel, evt: CallRequested) {
	try {
		const removed = await unsubscribePush();
		const ret = removed ? retPushSubscription(removed) : new RetVoid();
		chan.sendEvent(new CallResolved(evt.callPtr, ret, nextRID()));
	} catch (e: any) {
		console.warn('push unsubscription failed', e);
		chan.sendEvent(
			new CallResolved(
				evt.callPtr,
				new RetError(String(e?.message ?? e), e instanceof PushTimeoutError ? 504 : 500),
				nextRID()
			)
		);
	}
}

/**
 * navigateToURL navigates within the application to a path with query and fragment, e.g. after a click on a push
 * notification.
 */
export function navigateToURL(chan: Channel, url: string): void {
	const u = new URL(url, location.origin);
	const params = new RootViewParameters();
	u.searchParams.forEach((value, key) => {
		params.value.set(key, value);
	});

	if (u.hash.length > 1) {
		params.value.set('#', u.hash.substring(1));
	}

	const rootView = u.pathname.substring(1) || '.';
	navigateForward(chan, new NavigationForwardToRequested(rootView, params));
}

/**
 * installPushNavigationOnStart lets a click on a push notification navigate this window. It does nothing, unless a
 * service worker of the push module controls the page.
 */
export function installPushNavigationOnStart(chan: Channel): void {
	installPushNavigation((url) => navigateToURL(chan, url));
}

const registeredInputListeners = new Map<number, () => void>();

function waitForElement(id: string, timeoutMs = 3000): Promise<Element | null> {
	const existing = document.getElementById(id);
	if (existing) return Promise.resolve(existing);

	return new Promise((resolve) => {
		const observer = new MutationObserver(() => {
			const elem = document.getElementById(id);
			if (elem) {
				observer.disconnect();
				clearTimeout(timer);
				resolve(elem);
			}
		});

		const timer = window.setTimeout(() => {
			observer.disconnect();
			console.warn('waitForElement: timeout waiting for', id);
			resolve(null);
		}, timeoutMs);

		observer.observe(document.body, { childList: true, subtree: true });
	});
}

async function registerInputEvents(chan: Channel, evt: CallRequested, args: RegisterInputEventListener) {
	if (!args.id || args.handle === undefined) return;

	// Build the set of requested input event types. If no types are requested,
	// we do not register anything to optimize event handling performance and
	// avoid unnecessary DOM event registrations and round-trips.
	const requested = new Set<InputEventTypeValues>();
	if (args.types && args.types.value) {
		for (const t of args.types.value) {
			requested.add(t);
		}
	}
	if (requested.size === 0) {
		console.log('registerInputEvents: no event types requested, skipping registration', args.id);
		return;
	}

	const elem = await waitForElement(args.id);
	if (!elem) {
		console.log('registerInputEvents: element not found', args.id);
		return;
	}

	const callPtr = evt.callPtr!;
	const handle = args.handle;

	// Per-listener deduplication state for move events. The browser delivers sub-pixel
	// coordinates which leads to a flood of redundant events. We round to integer pixels
	// per move event type and only forward when the rounded position actually changes.
	// Each registered listener (handle) keeps its own state, so concurrently registered
	// listeners do not interfere with each other.
	const lastMovePoints = new Map<InputEventTypeValues, { x: number; y: number }>();

	// Throttle state per move event type. Even after pixel-rounding, fast browsers/hardware
	// can still produce more events than the backend reasonably needs. We rate-limit move
	// events to at most one per SEND_INTERVAL milliseconds. We deliberately use a cheap
	// leading-edge throttle (no setTimeout, no trailing flush), because move events arrive
	// in huge bursts and any per-event scheduling cost would dominate.
	const SEND_INTERVAL = 16; // milliseconds (~60 Hz)
	const lastSentAt = new Map<InputEventTypeValues, number>();

	const send = (s: InputSample) => {
		chan.sendEvent(
			new CallResolved(
				callPtr,
				new InputEvent(
					handle,
					s.type,
					s.x,
					s.y,
					s.code,
					s.pointerId,
					s.buttons,
					s.pressure,
					s.shift,
					s.ctrl,
					s.alt,
					s.meta,
					s.deltaX,
					s.deltaY,
					s.deltaZ,
					s.key,
					s.repeat
				),
				nextRID()
			)
		);
	};

	// sendMove rounds the given coordinates to integer pixels, deduplicates per type and
	// applies a cheap leading-edge throttle of SEND_INTERVAL ms per type, so that fast
	// input devices cannot flood the channel.
	const sendMove = (s: InputSample) => {
		const rx = Math.round(s.x);
		const ry = Math.round(s.y);

		// dedup: skip if the rounded pixel position did not change
		const last = lastMovePoints.get(s.type);
		if (last && last.x === rx && last.y === ry) {
			return;
		}

		// leading-edge throttle: only forward at most once per SEND_INTERVAL
		const now = performance.now();
		const lastTs = lastSentAt.get(s.type) ?? 0;
		if (now - lastTs < SEND_INTERVAL) {
			return;
		}
		lastSentAt.set(s.type, now);

		lastMovePoints.set(s.type, { x: rx, y: ry });
		s.x = rx;
		s.y = ry;
		send(s);
	};

	const dispose = listenInput(elem, requested, (s) => {
		if (
			s.type === InputEventTypeValues.InputEventPointerMove ||
			s.type === InputEventTypeValues.InputEventMouseMove
		) {
			sendMove(s);
			return;
		}
		send(s);
	});

	registeredInputListeners.set(handle, dispose);
}

async function unregisterInputEvents(chan: Channel, evt: CallRequested, args: UnregisterInputEventListener) {
	if (args.handle === undefined) return;

	const dispose = registeredInputListeners.get(args.handle);
	if (!dispose) return;

	dispose();
	registeredInputListeners.delete(args.handle);
}

async function callRequestFocus(chan: Channel, evt: CallRequested, args: CallRequestFocus) {
	if (!args.iD) {
		return;
	}

	// The element may be part of the rendering, which arrived just before, e.g. the close button of an overlay, which
	// has just been opened. Vue writes a rendering into the DOM with the next tick, but a component, which is loaded
	// lazily the first time, follows some frames later.
	await nextTick();
	const elem = await waitForElement(args.iD, focusWaitMillis);
	if (elem instanceof HTMLElement) {
		elem.focus();
	}
}

/** focusWaitMillis is how long a focus request waits at most for its element. */
const focusWaitMillis = 1000;

async function callMediaDevicesEnumerate(chan: Channel, evt: CallRequested, args: CallMediaDevicesEnumerate) {
	const withAudio = args.withAudio ?? false;
	const withVideo = args.withVideo ?? false;
	let stream: MediaStream;
	try {
		stream = await navigator.mediaDevices.getUserMedia({
			audio: withAudio,
			video: withVideo,
		});
		console.log('media device get user media success', 'video', withVideo, 'audio', withAudio);
	} catch (e: any) {
		console.warn("Couldn't get requested permissions", e);
		chan.sendEvent(new CallResolved(evt.callPtr, new RetMediaDevicesPermissionsError(e.toString(), 403)));
		return;
	}

	// The stream only asks for the permission, so stop it as soon as the devices are known: a camera, which stays open,
	// keeps most phones from starting another camera, e.g. the back camera of a QR code reader after the front camera
	// of this stream. Stop it only after the enumeration, because Firefox reveals the labels only while a capture runs.
	let devices: MediaDeviceInfo[];
	try {
		devices = await navigator.mediaDevices.enumerateDevices();
	} finally {
		stream.getTracks().forEach((track) => track.stop());
	}
	const tmp: MediaDevice[] = devices
		.map(mapMediaDeviceInfoToMediaDevice)
		.filter((d): d is MediaDevice => filterByMediaKind(d, withVideo, withAudio));

	console.log('got media devices enumeration', tmp);

	chan.sendEvent(new CallResolved(evt.callPtr, new RetMediaDevicesEnumerate(new MediaDevices(tmp)), nextRID()));
}

function filterByMediaKind(device: MediaDevice | undefined, withVideo: boolean, withAudio: boolean): boolean {
	if (!device) return false;

	switch (device.kind) {
		case MediaDeviceKindValues.AudioInput:
		case MediaDeviceKindValues.AudioOutput:
			return withAudio;
		case MediaDeviceKindValues.VideoInput:
			return withVideo;
		default:
			return false;
	}
}

function mapMediaDeviceInfoToMediaDevice(d: MediaDeviceInfo): MediaDevice | undefined {
	if (!d.deviceId || d.deviceId.length === 0) {
		// do not map unidentified devices
		return undefined;
	}

	return new MediaDevice(d.deviceId, d.groupId, d.label, getMediaDeviceKindFromMediaDeviceInfo(d));
}

function getMediaDeviceKindFromMediaDeviceInfo(device: MediaDeviceInfo): MediaDeviceKindValues {
	switch (device.kind) {
		case 'audioinput':
			return MediaDeviceKindValues.AudioInput;
		case 'audiooutput':
			return MediaDeviceKindValues.AudioOutput;
		case 'videoinput':
			return MediaDeviceKindValues.VideoInput;
	}
}
