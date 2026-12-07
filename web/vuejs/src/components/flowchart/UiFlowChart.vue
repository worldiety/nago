<!--
 Copyright (c) 2026 worldiety GmbH

 This file is part of the NAGO Low-Code Platform.
 Licensed under the terms specified in the LICENSE file.

 SPDX-License-Identifier: Custom-License
-->

<template>
	<div ref="flowChartContainer" class="ui-flow-chart" :style="frameStyles" @keydown="onContainerKeyDown">
		<FlowChartActions
			v-if="flowReady && ui.toolbar && ui.toolbar.actions"
			:toolbar="ui.toolbar"
			:orientation="ui.orientation ?? OrientationValues.Horizontal"
			@action:auto-layout="autoLayout"
			@action:zoom-in="zoomIn"
			@action:zoom-out="zoomOut"
			@action:fit-view="fitView"
		/>
		<VueFlow
			v-model:nodes="nodes"
			v-model:edges="edges"
			class="ui-flow-chart__canvas"
			:class="{
				dark: themeManager.getActiveThemeKey() === ThemeKey.DARK,
				ungrabbable: ui.readOnly || !ui.nodesDraggable,
			}"
			:nodes-draggable="!ui.readOnly && !!ui.nodesDraggable"
			:nodes-connectable="!ui.readOnly && !!ui.nodesConnectable"
			:edges-reconnectable="!ui.readOnly && !!ui.edgesEditable"
			:elements-selectable="!!ui.elementsSelectable"
			:select-nodes-on-drag="false"
			:connection-mode="ConnectionMode.Loose"
			:aria-label-config="ariaLabelConfig"
			:pro-options="{ hideAttribution: !!ui.hideAttribution }"
			:min-zoom="ui.minZoom || 0.2"
			:max-zoom="ui.maxZoom || 2"
			:default-viewport="{ x: 0, y: 0, zoom: 1 }"
			:fit-view="nodes.length > 0"
			:fit-view-options="{ padding: fitViewPadding }"
			:prevent-scrolling="!ui.movable"
			:pan-on-drag="!!ui.movable"
			:pan-on-scroll="!!ui.movable"
			:zoom-on-double-click="!!ui.movable"
			:zoom-on-scroll="!!ui.movable"
			:zoom-on-pinch="!!ui.movable"
			@move="enforceViewportLock"
			@init="onInit"
			@nodes-change="onNodesUpdate"
			@edges-change="onEdgesUpdate"
			@connect="onNodesConnect"
			@node-click="onNodeClick"
			@node-context-menu="onNodeContextMenu"
			@edge-click="onEdgeClick"
			@edge-context-menu="onEdgeContextMenu"
			@pane-click="onPaneClick"
			@pane-context-menu.prevent="onPaneContextMenu"
		>
			<Background
				v-if="ui.background"
				:color="
					ui.background.gridColor
						? colorValue(ui.background.gridColor)
						: themeManager.getActiveThemeKey() === ThemeKey.DARK
							? '#aaa6'
							: '#aaa'
				"
				:gap="ui.background.gridGap"
				:variant="
					ui.background.gridStyle === FlowChartBackgroundGridStyleValues.FlowChartBackgroundGridStyleLines
						? 'lines'
						: 'dots'
				"
			/>
			<template #node-custom="node">
				<FlowChartCustomNode
					v-if="node.data instanceof FlowChartNode"
					:node="node.data"
					:orientation="ui.orientation"
					:custom-contents="ui.customContents"
					:zoom="currentZoom"
					:readonly="ui.readOnly"
				/>
				<FlowChartCustomMenu
					v-if="node.data instanceof FlowChartMenu"
					:content="node.data.content as Component"
					:zoom="currentZoom"
				/>
			</template>
		</VueFlow>

		<span class="aria-hidden" role="status" aria-live="polite" aria-atomic="true">
			{{ selectionAnnouncement }}
		</span>
	</div>
</template>
<script lang="ts" setup>
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue';
import FlowChartCustomNode from '@/components/flowchart/FlowChartCustomNode.vue';
import { colorValue } from '@/components/shared/colors';
import { frameCSS } from '@/components/shared/frame';
import { randomStr } from '@/components/shared/util';
import { useServiceAdapter } from '@/composables/serviceAdapter';
import { nextRID } from '@/eventhandling';
import type {
	AriaLabelConfig,
	Connection,
	EdgeChangeset,
	EdgeMouseEvent,
	NodeChangeset,
	NodeMouseEvent,
	Styles,
	Viewport,
} from '@xyflow/vue';
import {
	Background,
	ConnectionMode,
	type EdgeMarkerType,
	MarkerType,
	Position,
	VueFlow,
	setupVueFlow,
} from '@xyflow/vue';
import {
	CallRequested,
	Component,
	FlowChart,
	FlowChartAutoLayout,
	FlowChartMenu,
	FlowChartNode,
	FlowChartNodes,
	NagoEvent,
	OrientationValues,
} from '@/shared/proto/nprotoc_gen';
import { FlowChartBackgroundGridStyleValues } from '@/shared/proto/nprotoc_gen';
import {
	FlowChartEdge,
	FlowChartEdgeMarkerValues,
	FlowChartEdgeStyleValues,
	FlowChartEdges,
	FlowChartModel,
	FlowChartNodeTypeValues,
	FlowChartPoint,
	UpdateStateValueRequested,
} from '@/shared/proto/nprotoc_gen';
import { ThemeKey, useThemeManager } from '@/shared/themeManager';
import '@xyflow/vue/style.css';
import FlowChartActions from '@/components/flowchart/FlowChartActions.vue';
import ConnectionHandler from '@/shared/network/connectionHandler';
import { type ChartEdge, type ChartNode, useLayout } from '@/components/flowchart/useLayout';
import FlowChartCustomMenu from '@/components/flowchart/FlowChartCustomMenu.vue';
import { useI18n } from 'vue-i18n';

const props = defineProps<{
	ui: FlowChart;
}>();

const { t } = useI18n();
const themeManager = useThemeManager();
const serviceAdapter = useServiceAdapter();
const flow = setupVueFlow<ChartNode, ChartEdge>();
let debounceTimer: number = 0;

const { layout } = useLayout();

// Vue Flow 2 reduced the default padding to 5 %, which often hits the max zoom, so the previous default is kept
const fitViewPadding = 0.1;
const flowReady = ref(false);
const flowChartContainer = ref<HTMLElement>();

const nodes = ref<ChartNode[]>([]);
const edges = ref<ChartEdge[]>([]);

let resizeObserver: ResizeObserver | undefined;
const lockedViewport = ref<Viewport>();

const currentZoom = computed<number>(() => flow.viewport.value.zoom);

const ariaLabelConfig = computed<Partial<AriaLabelConfig>>(() => ({
	'node.a11yDescription.default': t('flowChart.node.accessibilityDescription'),
	'node.a11yDescription.keyboardDisabled': t('flowChart.node.accessibilityDescription'),
	'node.a11yDescription.ariaLiveMessage': ({ direction, x, y }) =>
		t('flowChart.node.moved', { direction: t(`flowChart.direction.${direction}`), x, y }),
	'edge.a11yDescription.default': t('flowChart.edge.accessibilityDescription'),
	'handle.ariaLabel': t('flowChart.handle.accessibilityLabel'),
}));

const frameStyles = computed<string>(() => {
	const styles = frameCSS(props.ui.frame);
	styles.push('position:relative');
	styles.push('overflow:hidden');

	if (!props.ui.frame?.height && !props.ui.frame?.minHeight) {
		styles.push('min-height:16rem');
	}

	if (props.ui.background?.color) {
		styles.push(`background-color:${colorValue(props.ui.background?.color)}`);
	}

	return styles.join(';');
});

function onInit(): void {
	flowReady.value = true;
	if (!props.ui.movable) {
		lockedViewport.value = flow.getViewport();
	}
}

function enforceViewportLock(): void {
	if (props.ui.movable || !lockedViewport.value || !flowReady.value) return;

	const currentViewport = flow.getViewport();
	const viewport = lockedViewport.value;
	if (
		currentViewport.x !== viewport.x ||
		currentViewport.y !== viewport.y ||
		currentViewport.zoom !== viewport.zoom
	) {
		flow.setViewport(viewport, { duration: 0 });
	}
}

async function fitViewOnResize(): Promise<void> {
	if (!props.ui.readOnly || props.ui.movable || !flowReady.value) return;

	lockedViewport.value = undefined;
	await flow.fitView({ padding: fitViewPadding, duration: 0 });

	if (!props.ui.movable) {
		lockedViewport.value = flow.getViewport();
	}
}

function onUpdateNodes(updated: ChartNode[]): void {
	nodes.value = updated;
	flow.fitView({ padding: fitViewPadding });

	const newValue = new FlowChartModel(
		new FlowChartNodes(updated.map((u) => u.data as FlowChartNode)),
		props.ui.value?.edges
	);
	debouncedInputModel(newValue);
}

function setNodesAndEdges() {
	setNodes();
	setEdges();
}

function setNodes() {
	const previousNodes = new Map(nodes.value.map((node) => [node.id, node]));

	const newNodes: ChartNode[] = (props.ui.value?.nodes?.value ?? []).map((node, index) => {
		const id = node.id?.trim() || `${index}`;
		const customContent = props.ui.customContents?.value.find((cc) => cc.nodeId === node.id);
		const hasMenu = !!customContent?.menu;
		// "graphics-symbol" makes its children presentational, which would hide interactive custom content
		// from screen readers, so nodes with custom content are exposed as a group instead.
		const hasCustomContent = !!customContent?.content || hasMenu;
		const previous = previousNodes.get(id);

		return {
			id: id,
			type: 'custom',
			data: node,
			ariaLabel: getNodeAccessibilityLabel(node),
			position: {
				x: node.position?.x ?? 0,
				y: node.position?.y ?? 0,
			},
			sourcePosition: mapSourcePosition(node),
			targetPosition: mapTargetPosition(node),
			focusable: true,
			class: nodeClass(node),
			zIndex: hasMenu ? 1 : undefined,
			// nodes are immutable, so the selection and the measured size of the replaced node have to be kept
			selected: previous?.selected,
			measured: previous?.measured,
			domAttributes: {
				...withoutDescriptionIfNotSelectable(),
				'role': hasCustomContent ? 'group' : 'graphics-symbol',
				'aria-roledescription': t('flowChart.node.accessibilityRoleDescription'),
				'tabindex': 0,
			},
		};
	});

	if (props.ui.menu?.position && props.ui.menu.content) {
		newNodes.push({
			id: 'menu',
			type: 'custom',
			data: props.ui.menu,
			position: {
				x: props.ui.menu.position.x ?? 0,
				y: props.ui.menu.position.y ?? 0,
			},
			draggable: false,
			selectable: false,
			connectable: false,
			focusable: false,
			deletable: false,
			zIndex: 2,
			measured: previousNodes.get('menu')?.measured,
		});
	}

	nodes.value = withAriaSelected(newNodes);
}

function setEdges() {
	const availableNodeIds = new Set(nodes.value.map((node) => node.id));
	const previousEdges = new Map(edges.value.map((edge) => [edge.id, edge]));

	const newEdges: FlowChartEdge[] =
		props.ui.value?.edges?.value.filter((edge) => {
			const source = edge.sourceNodeId?.trim();
			const target = edge.targetNodeId?.trim();
			return source && target && availableNodeIds.has(source) && availableNodeIds.has(target);
		}) || [];

	edges.value = newEdges.map((edge) => {
		const source = edge.sourceNodeId?.trim();
		const target = edge.targetNodeId?.trim();
		const edgeColor = edge.color ? colorValue(edge.color) : undefined;

		const edgeId = edge.id?.trim() || `${source}-${target}-${randomStr(8)}`;

		return {
			id: edgeId,
			data: edge,
			selected: previousEdges.get(edgeId)?.selected,
			source: source as string,
			target: target as string,
			label: edge.label?.trim(),
			ariaLabel: getEdgeAccessibilityLabel(edge),
			animated: edge.animated ?? false,
			focusable: true,
			markerStart: mapMarker(edge.markerStart, edgeColor),
			markerEnd: mapMarker(edge.markerEnd, edgeColor),
			style: edgeStyle(edge, edgeColor),
			labelShowBg: !!edge.label,
			labelBgPadding: [6, 6],
			labelBgBorderRadius: 6,
			labelBgStyle: { fill: colorValue(edge.labelBgColor ?? props.ui.background?.color) },
			labelStyle: { fill: edge.labelTextColor ? colorValue(edge.labelTextColor) : edgeColor },
			domAttributes: {
				...withoutDescriptionIfNotSelectable(),
				'role': 'graphics-symbol',
				'aria-roledescription': t('flowChart.edge.accessibilityRoleDescription'),
				// Vue Flow sets "tabIndex" and "onKeyDown" on the edge's SVG element, which neither the browser
				// (case-sensitive SVG attributes) nor Vue (event "key-down") recognize, so we set them correctly here.
				'tabindex': 0,
				'onKeydown': (event: KeyboardEvent) => onEdgeKeyDown(event, edgeId),
				// the type omits "role", but Vue Flow applies the dom attributes after its own role
			} as ChartEdge['domAttributes'],
		};
	});
	edges.value = withAriaSelected(edges.value);
}

// Vue Flow describes how to select elements via the "ariaLabelConfig", which is wrong if nothing is selectable.
function withoutDescriptionIfNotSelectable(): { 'aria-describedby'?: undefined } {
	return props.ui.elementsSelectable ? {} : { 'aria-describedby': undefined };
}

function getNodeAccessibilityLabel(node: FlowChartNode): string {
	const nodeLabel = node.label ?? node.id ?? '?';
	return t('flowChart.node.accessibilityLabel', { node: nodeLabel });
}

function getEdgeAccessibilityLabel(edge: FlowChartEdge): string {
	const sourceNode = nodes.value.find((n) => n.id === edge.sourceNodeId);
	const targetNode = nodes.value.find((n) => n.id === edge.targetNodeId);

	const sourceLabel = sourceNode?.data.label ?? sourceNode?.id ?? '?';
	const targetLabel = targetNode?.data.label ?? targetNode?.id ?? '?';

	const describing = t('flowChart.edge.accessibilityLabel', { source: sourceLabel, target: targetLabel });

	if (edge.label) return `${describing}: ${edge.label}`;
	return describing;
}

function mapSourcePosition(node: FlowChartNode): Position | undefined {
	if (node.type === FlowChartNodeTypeValues.FlowChartNodeTypeEnd) {
		return undefined;
	}

	return Position.Right;
}

function mapTargetPosition(node: FlowChartNode): Position | undefined {
	if (node.type === FlowChartNodeTypeValues.FlowChartNodeTypeStart) {
		return undefined;
	}

	return Position.Left;
}

function nodeClass(node: FlowChartNode): string[] {
	const classes = ['ui-flow-chart__node'];

	if (node.type === FlowChartNodeTypeValues.FlowChartNodeTypeStart) {
		classes.push('ui-flow-chart__node--start');
	}

	if (node.type === FlowChartNodeTypeValues.FlowChartNodeTypeEnd) {
		classes.push('ui-flow-chart__node--end');
	}

	return classes;
}

function edgeStyle(edge: FlowChartEdge, edgeColor?: string): Styles {
	const style: Styles = {};

	if (edgeColor) {
		style.stroke = edgeColor;
	}

	if (edge.width !== undefined) {
		style.strokeWidth = edge.width;
	}

	switch (edge.style) {
		case FlowChartEdgeStyleValues.FlowChartEdgeStyleDashed:
			style.strokeDasharray = `${(edge.width ?? 1) * 6} ${(edge.width ?? 1) * 4}`;
			break;
		case FlowChartEdgeStyleValues.FlowChartEdgeStyleDotted:
			style.strokeDasharray = `${edge.width ?? 1} ${(edge.width ?? 1) * 4}`;
			break;
	}

	return style;
}

function mapMarker(marker: number | undefined, color?: string): EdgeMarkerType | undefined {
	switch (marker) {
		case FlowChartEdgeMarkerValues.FlowChartEdgeMarkerArrow:
			return { type: MarkerType.Arrow, color };
		default:
			return undefined;
	}
}

function onNodesUpdate(changes: NodeChangeset<ChartNode>) {
	const valueCopy = workingModel();

	for (const change of changes) {
		if (!valueCopy.nodes) continue;

		switch (change.type) {
			case 'position': {
				const position = change.position;
				if (!position) continue;
				valueCopy.nodes.value.forEach((node, index) => {
					if (!valueCopy.nodes) return;
					if (node.id === change.id) {
						valueCopy.nodes.value[index].position = new FlowChartPoint(position.x, position.y);
						debouncedInputModel(valueCopy);
					}
				});
				break;
			}
			case 'remove':
				valueCopy.nodes.value = valueCopy.nodes?.value.filter((node) => node.id !== change.id);
				syncRemoval(valueCopy);
				restoreFocusAfterRemoval();
				break;
		}
	}
}

function onEdgesUpdate(changes: EdgeChangeset<ChartEdge>) {
	const valueCopy = workingModel();

	for (const change of changes) {
		if (!valueCopy.edges) continue;

		switch (change.type) {
			case 'remove':
				valueCopy.edges.value = valueCopy.edges?.value.filter((edge) => edge.id !== change.id);
				syncRemoval(valueCopy);
				restoreFocusAfterRemoval();
				break;
		}
	}
}

let pendingModel: FlowChartModel | undefined;
let removalSyncScheduled = false;

// Changes that have not been sent yet are the base for further changes, so that e.g. the removal of a node and of its
// connected edges, which Vue Flow emits separately, don't overwrite each other.
function workingModel(): FlowChartModel {
	const base = pendingModel ?? props.ui.value;
	return new FlowChartModel(
		base?.nodes && new FlowChartNodes([...base.nodes.value]),
		base?.edges && new FlowChartEdges([...base.edges.value])
	);
}

// The removal is sent immediately and before the selection change. Otherwise, the backend would re-render the old model
// in response to the selection change, so removed elements would briefly reappear until the debounced model is sent.
function syncRemoval(value: FlowChartModel): void {
	pendingModel = value;
	if (removalSyncScheduled) return;

	removalSyncScheduled = true;
	queueMicrotask(() => {
		removalSyncScheduled = false;
		flushInputModel();
		// the selection is read once Vue Flow has applied the removal
		nextTick(onSelectionChange);
	});
}

let focusRestorePending = false;

// Vue Flow blurs a node after deselecting it via Escape, which leaves keyboard and screen reader users without
// focus, so they could not reselect the node with Enter. The focus is moved back to the node after that blur.
function onContainerKeyDown(event: KeyboardEvent): void {
	if (event.key !== 'Escape') return;

	const target = event.target;
	if (!(target instanceof HTMLElement) || !target.classList.contains('vue-flow__node')) return;

	window.setTimeout(() => {
		if (target.isConnected && document.activeElement !== target) target.focus();
	});
}

// Vue Flow emits remove changes before the DOM is updated, so the focused element and its neighbors in tab order
// are captured here. Once removed, the focus moves to the closest preceding element that still exists, or the
// closest following one if there is no preceding element.
function restoreFocusAfterRemoval(): void {
	if (focusRestorePending || !flowChartContainer.value) return;

	const active = document.activeElement;
	const focusables = Array.from(
		flowChartContainer.value.querySelectorAll<HTMLElement | SVGElement>(
			'.vue-flow__node[tabindex], .vue-flow__edge[tabindex]'
		)
	);
	const index = focusables.findIndex((el) => el === active);
	if (index < 0) return;

	const candidates = [...focusables.slice(0, index).reverse(), ...focusables.slice(index + 1)];
	focusRestorePending = true;

	window.setTimeout(() => {
		focusRestorePending = false;
		if (active?.isConnected) return;
		candidates.find((el) => el.isConnected)?.focus();
	});
}

function selectedIds(): { selectedNodes: string[]; selectedEdges: string[] } {
	return {
		selectedNodes: flow.getSelectedNodes.value.map((n) => n.id),
		selectedEdges: flow.getSelectedEdges.value.map((e) => e.id),
	};
}

function onSelectionChange(): void {
	inputAction(selectedIds());
}

function onNodesConnect(connection: Connection) {
	const valueCopy = workingModel();
	const newFlowChartEdge = new FlowChartEdge(
		`edge-${connection.source}-${connection.target}-${randomStr(8)}`,
		connection.source,
		connection.target
	);
	if (!valueCopy.edges) valueCopy.edges = new FlowChartEdges();
	valueCopy.edges.value.push(newFlowChartEdge);
	debouncedInputModel(valueCopy);
}

function onNodeClick(e: NodeMouseEvent<ChartNode>, rightClick?: boolean) {
	const event = e.event as PointerEvent;
	const node = e.node;

	const viewPos = {
		x: event.clientX,
		y: event.clientY,
	};
	const panePos = getPanePosFromClientPos(viewPos);

	inputAction({
		node: node.data,
		paneX: panePos.x,
		paneY: panePos.y,
		viewX: viewPos.x,
		viewY: viewPos.y,
		...selectedIds(),
		rightClick: rightClick,
	});
}

function onNodeContextMenu(e: NodeMouseEvent<ChartNode>) {
	e.event.preventDefault();
	onNodeClick(e, true);
}

function onEdgeClick(e: EdgeMouseEvent<ChartEdge>, rightClick?: boolean) {
	const event = e.event as PointerEvent;
	const edge = e.edge;

	const viewPos = {
		x: event.clientX,
		y: event.clientY,
	};
	const panePos = getPanePosFromClientPos(viewPos);

	inputAction({
		edge: edge.data,
		paneX: panePos.x,
		paneY: panePos.y,
		viewX: viewPos.x,
		viewY: viewPos.y,
		...selectedIds(),
		rightClick: rightClick,
	});
}

function onEdgeKeyDown(event: KeyboardEvent, edgeId: string) {
	if (!['Enter', ' ', 'Escape'].includes(event.key)) return;

	const edge = flow.getEdge(edgeId);
	if (!edge) return;

	event.preventDefault();

	const selectable = edge.selectable ?? !!props.ui.elementsSelectable;

	if (event.key === 'Escape') {
		if (!selectable) return;
		flow.removeSelectedEdges([edge]);
		onSelectionChange();
		return;
	}

	if (selectable) {
		flow.addSelectedEdges([edge]);
	}

	const bounds = (event.currentTarget as Element).getBoundingClientRect();
	const viewPos = {
		x: bounds.left + bounds.width / 2,
		y: bounds.top + bounds.height / 2,
	};
	const panePos = getPanePosFromClientPos(viewPos);

	inputAction({
		edge: edge.data,
		paneX: panePos.x,
		paneY: panePos.y,
		viewX: viewPos.x,
		viewY: viewPos.y,
		...selectedIds(),
	});
}

function onEdgeContextMenu(e: EdgeMouseEvent<ChartEdge>) {
	e.event.preventDefault();
	onEdgeClick(e, true);
}

function onPaneClick(e: MouseEvent, rightClick?: boolean) {
	nextTick(() => {
		const viewPos = {
			x: e.clientX,
			y: e.clientY,
		};
		const panePos = getPanePosFromClientPos(viewPos);

		inputAction({
			paneX: panePos.x,
			paneY: panePos.y,
			viewX: viewPos.x,
			viewY: viewPos.y,
			...selectedIds(),
			rightClick: rightClick,
		});
	});
}

function onPaneContextMenu(e: MouseEvent) {
	onPaneClick(e, true);
}

function getPanePosFromClientPos(clientPos: { x: number; y: number }): { x: number; y: number } {
	if (!flowReady.value) return { x: 0, y: 0 };

	return flow.screenToFlowPosition(clientPos);
}

function inputAction(action: object) {
	serviceAdapter.sendEvent(new UpdateStateValueRequested(props.ui.actionValue, 0, nextRID(), JSON.stringify(action)));
}

function debouncedInputModel(value: FlowChartModel) {
	const debounceTime = 100; // ms

	pendingModel = value;
	clearTimeout(debounceTimer);
	debounceTimer = window.setTimeout(flushInputModel, debounceTime);
}

function flushInputModel(): void {
	clearTimeout(debounceTimer);
	const value = pendingModel;
	pendingModel = undefined;
	if (!value || JSON.stringify(value) == JSON.stringify(props.ui)) return;

	serviceAdapter.sendEvent(
		new UpdateStateValueRequested(
			props.ui.inputValue,
			0,
			nextRID(),
			JSON.stringify({ nodes: value.nodes?.value, edges: value.edges?.value })
		)
	);
}

function autoLayout() {
	if (!flowReady.value) return;
	const nodes = layout(flow, props.ui.orientation ?? OrientationValues.Horizontal);
	onUpdateNodes(nodes);
}

const viewportAnimation = { duration: 200 };

function zoomIn() {
	flow.zoomIn(viewportAnimation);
}

function zoomOut() {
	flow.zoomOut(viewportAnimation);
}

function fitView() {
	flow.fitView({ ...viewportAnimation, padding: fitViewPadding });
}

function onNagoEvent(invoke: NagoEvent): void {
	if (!(invoke instanceof CallRequested)) return;

	if (invoke.call instanceof FlowChartAutoLayout) autoLayout();
}

function init() {
	setNodesAndEdges();
	ConnectionHandler.addEventListener(onNagoEvent);
}

// Vue Flow only reflects the selection state as a CSS class, so it is mirrored to "aria-selected" for screen readers.
// Elements are immutable, so changed elements are replaced by copies.
function withAriaSelected<T extends ChartNode | ChartEdge>(elements: T[]): T[] {
	let changed = false;
	const result = elements.map((element) => {
		if (!element.domAttributes) return element;
		const selectable = element.selectable ?? !!props.ui.elementsSelectable;
		const ariaSelected = selectable ? !!element.selected : undefined;
		if (element.domAttributes['aria-selected'] === ariaSelected) return element;

		changed = true;
		return { ...element, domAttributes: { ...element.domAttributes, 'aria-selected': ariaSelected } };
	});
	return changed ? result : elements;
}

watch(nodes, (current) => {
	const updated = withAriaSelected(current);
	if (updated !== current) nodes.value = updated;
});

watch(edges, (current) => {
	const updated = withAriaSelected(current);
	if (updated !== current) edges.value = updated;
});

interface SelectedElement {
	kind: 'node' | 'edge';
	id: string;
	label: string;
}

const selectionAnnouncement = ref('');
let previousSelection = new Map<string, SelectedElement>();

function currentSelection(): Map<string, SelectedElement> {
	const selection = new Map<string, SelectedElement>();

	flow.getSelectedNodes.value.forEach((n) =>
		selection.set(`node:${n.id}`, { kind: 'node', id: n.id, label: n.ariaLabel ?? n.id })
	);
	flow.getSelectedEdges.value.forEach((e) =>
		selection.set(`edge:${e.id}`, { kind: 'edge', id: e.id, label: e.ariaLabel ?? e.id })
	);
	return selection;
}

// Screen readers don't announce "aria-selected" changes on graphics roles, so changes are announced via a live region.
function announceSelectionChange(): void {
	const selection = currentSelection();
	const messages: string[] = [];

	selection.forEach((element, key) => {
		if (!previousSelection.has(key)) messages.push(t('flowChart.selection.selected', { element: element.label }));
	});
	previousSelection.forEach((element, key) => {
		if (selection.has(key)) return;
		// removed elements are not announced as deselected
		const stillExists = element.kind === 'node' ? flow.getNode(element.id) : flow.getEdge(element.id);
		if (stillExists) messages.push(t('flowChart.selection.deselected', { element: element.label }));
	});

	previousSelection = selection;
	if (messages.length === 0) return;

	// resetting first ensures that an identical message is announced again
	selectionAnnouncement.value = '';
	nextTick(() => {
		selectionAnnouncement.value = messages.join(', ');
	});
}

watch(() => [...currentSelection().keys()].sort().join('|'), announceSelectionChange);

watch(() => props.ui.value, setNodesAndEdges, { deep: true });
watch(
	() => props.ui.movable,
	(movable) => {
		if (movable) {
			lockedViewport.value = undefined;
		} else if (flowReady.value) {
			lockedViewport.value = flow.getViewport();
		}
	},
	{ immediate: true }
);

onMounted(() => {
	if (!flowChartContainer.value) return;

	resizeObserver = new ResizeObserver(fitViewOnResize);
	resizeObserver.observe(flowChartContainer.value);
});

onUnmounted(() => {
	resizeObserver?.disconnect();
	ConnectionHandler.removeEventListener(onNagoEvent);
});

init();
</script>
<style scoped>
@reference '@/assets/css/tailwind.css';
.ui-flow-chart__canvas {
	@apply min-h-[inherit];
}

.ui-flow-chart {
	.aria-hidden {
		@apply absolute size-px opacity-0 pointer-events-none;
	}
}
</style>
