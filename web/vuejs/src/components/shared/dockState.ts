/**
 * Copyright (c) 2026 worldiety GmbH
 *
 * This file is part of the NAGO Low-Code Platform.
 * Licensed under the terms specified in the LICENSE file.
 *
 * SPDX-License-Identifier: Custom-License
 */
import { ref } from 'vue';
import { DockRegistry } from '@/components/shared/dock';

/** dockActive is true, while at least one dock (ModalTypeDock) is mounted, see dock.ts. */
export const dockActive = ref(false);

/** docks tracks the mounted docks and sets their width as CSS variable on the document element. */
export const docks = new DockRegistry(document.documentElement.style, (active) => {
	dockActive.value = active;
});
