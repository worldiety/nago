<!--
 Copyright (c) 2026 worldiety GmbH

 This file is part of the NAGO Low-Code Platform.
 Licensed under the terms specified in the LICENSE file.

 SPDX-License-Identifier: Custom-License
-->

<script lang="ts" setup>
import { computed, onBeforeUnmount, onMounted, useTemplateRef } from 'vue';
import UploadIcon from '@/assets/svg/upload.svg';
import UiGeneric from '@/components/UiGeneric.vue';
import { frameCSS } from '@/components/shared/frame';
import type { FileDropArea } from '@/shared/proto/nprotoc_gen';
import type { FileDropTarget } from '@/shared/transfer/fileDrop';
import { fileDropTarget, registerFileDropTarget } from '@/shared/transfer/fileDrop';

const props = defineProps<{
	ui: FileDropArea;
}>();

const root = useTemplateRef<HTMLElement>('root');

const styles = computed<string>(() => frameCSS(props.ui.frame).join(';'));

// always the target of the latest rendering
const area: FileDropTarget = {
	get target() {
		const { id, scopeID, revision, directories, maxBytes, allowedMimeTypes } = props.ui;
		// without a scope, the area is disabled
		if (!id || !scopeID) return undefined;

		return {
			scope: scopeID,
			receiver: id,
			revision: revision ?? 0,
			directories: !!directories,
			maxBytes: maxBytes ?? 0,
			accept: allowedMimeTypes?.value ?? [],
		};
	},
	get multiple() {
		return !!props.ui.multiple;
	},
};

const over = computed(() => fileDropTarget.value === area);

let unregister = () => {};
onMounted(() => (unregister = registerFileDropTarget(root.value!, area)));
onBeforeUnmount(() => unregister());
</script>

<template>
	<!-- file drop area -->
	<div
		:id="ui.id"
		ref="root"
		class="relative grid grid-cols-[minmax(0,1fr)] grid-rows-[minmax(0,1fr)]"
		:style="styles"
	>
		<ui-generic v-if="ui.content" :ui="ui.content" />
		<div
			v-if="over"
			class="absolute inset-0 z-10 flex items-center justify-center p-4 pointer-events-none rounded-xl border-2 border-dashed border-I0"
			data-file-drop-overlay
		>
			<div class="absolute inset-0 rounded-xl bg-M1 opacity-80"></div>
			<div class="relative flex items-center gap-3 rounded-lg bg-M1 px-4 py-2 text-center font-medium">
				<upload-icon class="h-6 shrink-0" aria-hidden="true" />
				<span>{{ ui.label || $t(ui.directories ? 'transfer.dropFolders' : 'transfer.drop') }}</span>
			</div>
		</div>
	</div>
</template>
