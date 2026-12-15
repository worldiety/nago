/**
 * Copyright (c) 2026 worldiety GmbH
 *
 * This file is part of the NAGO Low-Code Platform.
 * Licensed under the terms specified in the LICENSE file.
 *
 * SPDX-License-Identifier: Custom-License
 */

/**
 * The helpers decide, who handles a click on a radio button, a checkbox or a toggle: the control itself, if a state is
 * bound to it, or a clickable stack around it, if not. A control without a state only shows a value, e.g.
 * HStack(RadioButton(selected), Text("Train")).Action(select). If it kept the click, the action would never run, but
 * the browser would show the control as selected.
 *
 * The functions only use a few members of the DOM types, so that node can test them with plain objects, see
 * test/controlClick.test.ts.
 */

/** ControlLike is the part of a Radiobutton, Checkbox or Toggle, which the helpers use. */
export interface ControlLike {
	readonly inputValue?: number;
	readonly disabled?: boolean;
}

/**
 * handleControlClick sends the new value of an enabled control, which is bound to a state, and keeps the click, so that
 * a clickable stack around the control (e.g. a selectable card) does not send its action for the same click as well.
 * The server would then render twice, because the action of the stack refers to the tree before the state update and is
 * stale. This also covers the click, which the browser forwards to the input for a click on an associated label.
 * Any other click goes on to the stack.
 */
export function handleControlClick(ui: ControlLike, event: Pick<Event, 'stopPropagation'>, send: () => void): void {
	if (ui.disabled || !ui.inputValue) return;

	event.stopPropagation();
	send();
}

/**
 * keepUnboundValue prevents, that the browser toggles an input without a bound state on its own. The server would not
 * know about it, so that the input would keep showing a value, which nobody has selected.
 */
export function keepUnboundValue(ui: ControlLike, event: Pick<Event, 'preventDefault'>): void {
	if (!ui.inputValue) event.preventDefault();
}
