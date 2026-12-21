<!--
 Copyright (c) 2025 worldiety GmbH

 This file is part of the NAGO Low-Code Platform.
 Licensed under the terms specified in the LICENSE file.

 SPDX-License-Identifier: Custom-License
-->

<script lang="ts" setup>
import { computed } from 'vue';
import { frameCSS } from '@/components/shared/frame';
import { useServiceAdapter } from '@/composables/serviceAdapter';
import { nextRID } from '@/eventhandling';
import { FunctionCallRequested, Video } from '@/shared/proto/nprotoc_gen';

const props = defineProps<{
	ui: Video;
}>();

const serviceAdapter = useServiceAdapter();

// A source, which the browser cannot load or does not know, fires its own error event, which does not bubble. The video
// itself fires one, if it cannot be decoded while it plays.
function onLoadError() {
	if (props.ui.onLoadError) {
		serviceAdapter.sendEvent(new FunctionCallRequested(props.ui.onLoadError, nextRID()));
	}
}

const styles = computed<string>(() => {
	let styles = frameCSS(props.ui.frame);

	return styles.join(';');
});
</script>

<template>
	<video
		:controls="ui.controls || undefined"
		:autoplay="ui.autoplay || undefined"
		:loop="ui.loop || undefined"
		:poster="ui.poster || undefined"
		:muted="ui.muted || undefined"
		:playsinline="ui.playsInline || undefined"
		:style="styles"
		@error="onLoadError"
	>
		<source :src="ui.src" @error="onLoadError" />
	</video>
</template>
