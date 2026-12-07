import dagre from '@dagrejs/dagre';
import { type Edge, type Node, Position, type VueFlowInstance } from '@xyflow/vue';
import { ref } from 'vue';
import { FlowChartNode, FlowChartPoint, OrientationValues } from '@/shared/proto/nprotoc_gen';

// the node data are protocol class instances, which don't satisfy Vue Flow's Record<string, unknown> constraint
export type ChartNode = Node<any>;
export type ChartEdge = Edge<any>;

/**
 * Composable to run the layout algorithm on the graph.
 * It uses the `dagre` library to calculate the layout of the nodes and edges.
 */
export function useLayout() {
	const graph = ref(new dagre.graphlib.Graph());

	const previousDirection = ref(OrientationValues.Horizontal);

	function layout(flow: VueFlowInstance<ChartNode, ChartEdge>, direction: OrientationValues): ChartNode[] {
		// we create a new graph instance, in case some nodes/edges were removed, otherwise dagre would act as if they were still there
		const dagreGraph = new dagre.graphlib.Graph();
		const nodes = flow.getNodes.value;
		const edges = flow.getEdges.value;

		graph.value = dagreGraph;

		dagreGraph.setDefaultEdgeLabel(() => ({}));

		const isHorizontal = direction === OrientationValues.Horizontal;
		dagreGraph.setGraph({ rankdir: direction === OrientationValues.Horizontal ? 'LR' : 'TB' });

		previousDirection.value = direction;

		for (const node of nodes) {
			const internalNode = flow.getInternalNode(node.id);
			if (!internalNode) continue;

			dagreGraph.setNode(node.id, {
				width: internalNode.measured.width || 150,
				height: internalNode.measured.height || 50,
			});
		}

		for (const edge of edges) {
			dagreGraph.setEdge(edge.source, edge.target);
		}

		dagre.layout(dagreGraph);

		// set nodes with updated positions
		return nodes.map((node) => {
			const nodeWithPosition = dagreGraph.node(node.id);
			if (!nodeWithPosition) return node;

			// dagre places the center of a node, vue flow its top left corner
			const position = {
				x: nodeWithPosition.x - nodeWithPosition.width / 2,
				y: nodeWithPosition.y - nodeWithPosition.height / 2,
			};

			// the data must stay a FlowChartNode: the node template renders only instances of it, a plain copy
			// made every node disappear after an auto layout
			let data = node.data;
			if (data instanceof FlowChartNode) {
				data = Object.assign(Object.create(Object.getPrototypeOf(data)), data, {
					position: new FlowChartPoint(position.x, position.y),
				});
			}

			return {
				...node,
				data,
				targetPosition: isHorizontal ? Position.Left : Position.Top,
				sourcePosition: isHorizontal ? Position.Right : Position.Bottom,
				position,
			};
		});
	}

	return { graph, layout, previousDirection };
}
