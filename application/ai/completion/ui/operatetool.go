// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package uicompletion

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/worldiety/i18n"
	"go.wdy.de/nago/application/ai/completion"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/presentation/core"
	"golang.org/x/text/language"
)

var StrOperateConfirm = i18n.MustString("nago.ai.operate.confirm", i18n.Values{
	language.English: "Operates the user interface on your behalf, e.g. clicks buttons and fills in forms. This can change real data.",
	language.German:  "Bedient die Oberfläche in deinem Namen, klickt also z. B. Schaltflächen und füllt Formulare aus. Das kann echte Daten ändern.",
}, i18n.LocalizationHint("Description of an AI tool, which asks for the approval of the user"))

// MaxOperateSteps is how many steps a single call of the [OperateTool] may contain.
const MaxOperateSteps = 10

// OperateToolOptions configures [OperateTool].
type OperateToolOptions struct {
	// Name of the tool. Defaults to operate_screen.
	Name string

	// Timeout for the frontend to answer a single step. Zero means [DefaultScreenToolTimeout].
	Timeout time.Duration

	// Confirm is the sentence, which tells the user what the tool does, if the run asks for an approval, see
	// [completion.Tool.Confirm]. Defaults to [StrOperateConfirm].
	Confirm string
}

type operateStep struct {
	Action string `json:"action" desc:"one of: click (a button, link, card, row, menu item, checkbox, tab or day of a calendar), set_text (replaces the text of a field and submits it), select (chooses an option of a combobox), press (a key), open (a page of the application), back (to the former page), reload (the current page from scratch)"`
	Ref    int    `json:"ref" optional:"true" desc:"the number of the element, e.g. 7 for [ref=7], from the latest snapshot. Required for click, set_text, select and for press with Enter"`
	Text   string `json:"text" optional:"true" desc:"set_text: the new text, empty to clear the field. select: the label of the option. press: either Enter or Escape"`
	Path   string `json:"path" optional:"true" desc:"open: the path of the page within the application as shown by Route, optionally with its parameters, e.g. customers/details?id=42"`
}

type operateToolIn struct {
	Steps []operateStep `json:"steps" desc:"the steps in their order, at most 10. The first failed step ends the list"`
}

// OperateTool returns a ready-made tool that lets the model operate the screen of wnd like a person: it clicks, fills
// fields, chooses options and opens pages. It is the counterpart of [ScreenTool], which must be wired with
// [ScreenToolOptions.Refs], because the model names the elements by the numbers of the snapshot:
//
//	Tools: append(tools,
//		uicompletion.ScreenTool(wnd, uicompletion.ScreenToolOptions{Refs: true}),
//		uicompletion.OperateTool(wnd, uicompletion.OperateToolOptions{}),
//	),
//
// It is meant for an assistant which builds user interfaces and shall try them out by itself. Nago never adds it on its
// own. Each call returns the executed steps and the new snapshot, also if a step failed. The tool follows the browser tab
// to other pages as long as the same user is signed in, see [core.Tab].
//
// Everything is real: the steps run with the permissions of the signed in user and change real data, there is no dry
// run. Thus, the tool is [completion.Tool.Mutating], and the settings of the user decide, whether each list of steps
// needs an approval. It is not marked by [completion.Tool.RequireApproval], which the application can add. If the user
// stops the run, a list of steps which is already being executed still runs to its end.
//
// An element is only operated, if it is still the same as in the snapshot and if a person could operate it as well, so
// neither if it is disabled nor if a dialog covers it. Within lists with rows of the same text, the rows or their buttons
// need an ID. The tool can neither enter passwords, choose files, drag, nor operate sliders, canvases, charts or the
// cells of a sheet.
func OperateTool(wnd core.Window, opts OperateToolOptions) completion.Tool {
	name := opts.Name
	if name == "" {
		name = "operate_screen"
	}

	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = DefaultScreenToolTimeout
	}

	confirm := opts.Confirm
	if confirm == "" && wnd != nil {
		confirm = StrOperateConfirm.Get(wnd)
	}

	desc := "Operates the application window like the user would do with mouse and keyboard, e.g. to try out and verify a " +
		"user interface, its dialogs and its forms. It is real: it uses the permissions of the user and changes real data. " +
		"Elements are named by their number like [ref=7] from the latest accessibility snapshot, inspect the screen first " +
		"if you have none. " +
		"The result contains a new snapshot, so inspect the screen again only for an image or to wait for something. " +
		"Combine steps only if you already know the refs of all of them, e.g. to fill in a form and submit it. " +
		"A step which opens a dialog, a menu or another page must be the last one, because its content has new refs. " +
		"Elements marked as [blocked] are behind an open dialog and cannot be operated, like for the user. " +
		"Not possible: passwords, choosing files, dragging, sliders, canvases, charts and the cells of a sheet. " +
		"The screen also contains the assistant chat itself; never operate that part."

	// the tab remembers the user, who is signed in now
	tab := core.NewTab(wnd)
	tool := completion.NewSubjectContentTool(name, desc, func(subject auth.Subject, in operateToolIn) ([]completion.Content, error) {
		return operateScreen(subject, tab, in.Steps, timeout)
	}).AsMutating(confirm)

	// like the [ScreenTool], it is useless without the user in front of the window
	tool.NoDelegate = true
	return tool
}

func operateScreen(subject auth.Subject, tab *core.Tab, steps []operateStep, timeout time.Duration) ([]completion.Content, error) {
	if len(steps) == 0 {
		return nil, errors.New("there are no steps")
	}

	if len(steps) > MaxOperateSteps {
		return nil, fmt.Errorf("there are %d steps, but at most %d are allowed", len(steps), MaxOperateSteps)
	}

	// a list with a mistake must not be executed partially
	execs := make([]func(ctx context.Context) error, len(steps))
	for i, step := range steps {
		exec, err := step.parse(tab)
		if err != nil {
			return nil, fmt.Errorf("nothing has been executed, step %d is invalid: %w", i+1, err)
		}

		execs[i] = exec
	}

	ctx := context.Background()
	if subject != nil {
		ctx = subject.Context()
	}

	var sb strings.Builder
	var failed error
	done := 0
	for i, step := range steps {
		if failed != nil {
			fmt.Fprintf(&sb, "%d. %s: not executed\n", i+1, step)
			continue
		}

		if failed = withTimeout(ctx, timeout, execs[i]); failed != nil {
			fmt.Fprintf(&sb, "%d. %s: failed: %s\n", i+1, step, operateErrorText(failed))
			continue
		}

		done++
		fmt.Fprintf(&sb, "%d. %s: ok\n", i+1, step)
	}

	var shot core.TabScreenshot
	err := withTimeout(ctx, timeout, func(ctx context.Context) (err error) {
		shot, err = tab.Screenshot(ctx, core.ScreenshotOptions{Snapshot: true, Refs: true})
		return err
	})

	if err != nil {
		if done == 0 {
			return nil, fmt.Errorf("cannot operate the screen: %w", failed)
		}

		// the model must know, what it has changed
		fmt.Fprintf(&sb, "\nThe screen cannot be inspected: %s\n", operateErrorText(err))
		return []completion.Content{completion.Text{Text: sb.String()}}, nil
	}

	sb.WriteString("\n")
	sb.WriteString(describeScreen(shot.Path, "", shot.Screenshot))

	return []completion.Content{completion.Text{Text: sb.String()}}, nil
}

func withTimeout(ctx context.Context, timeout time.Duration, fn func(ctx context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	return fn(ctx)
}

// operateErrorText returns the reason for the model.
func operateErrorText(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "the browser did not answer in time, so it is unknown whether this has been executed"
	}

	// the reason of the frontend without its technical code
	if e, ok := errors.AsType[core.AsyncError](err); ok {
		return e.Message
	}

	return err.Error()
}

func (s operateStep) String() string {
	switch {
	case s.Path != "":
		return s.Action + " " + s.Path
	case s.Ref != 0:
		return fmt.Sprintf("%s [ref=%d]", s.Action, s.Ref)
	default:
		return strings.TrimSpace(s.Action + " " + s.Text)
	}
}

// parse checks the step and returns the function which executes it.
func (s operateStep) parse(tab *core.Tab) (func(ctx context.Context) error, error) {
	op := core.Operation{Ref: s.Ref, Text: s.Text}
	switch s.Action {
	case "click":
		op.Action = core.OperateClick
	case "set_text":
		op.Action = core.OperateSetText
	case "select":
		op.Action = core.OperateSelect
	case "press":
		op.Action = core.OperatePress
		if s.Text != "Enter" && s.Text != "Escape" {
			return nil, fmt.Errorf("the text of press must be Enter or Escape, but it is %q", s.Text)
		}
	case "open":
		path, values, err := parsePage(s.Path)
		if err != nil {
			return nil, err
		}

		return func(ctx context.Context) error { return tab.Open(ctx, path, values) }, nil
	case "back":
		return tab.Back, nil
	case "reload":
		return tab.Reload, nil
	default:
		return nil, fmt.Errorf("unknown action %q", s.Action)
	}

	// only the escape key belongs to the whole screen
	escape := op.Action == core.OperatePress && s.Text == "Escape"
	if s.Ref < 0 || (s.Ref == 0 && !escape) {
		return nil, fmt.Errorf("%s needs the ref of an element", s.Action)
	}

	return func(ctx context.Context) error { return tab.Operate(ctx, op) }, nil
}

// parsePage returns the page of the application for something like customers/details?id=42.
func parsePage(s string) (core.NavigationPath, core.Values, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil, errors.New("open needs the path of a page")
	}

	u, err := url.Parse(s)
	if err != nil {
		return "", nil, fmt.Errorf("invalid path: %w", err)
	}

	if u.IsAbs() || u.Host != "" {
		return "", nil, fmt.Errorf("only pages of this application can be opened, but not %q", s)
	}

	if u.Fragment != "" {
		return "", nil, fmt.Errorf("the path must not contain an anchor: %q", s)
	}

	path := strings.Trim(u.Path, "/")
	if path == "" {
		path = "." // the index page
	}

	values := core.Values{}
	for key, vals := range u.Query() {
		values[key] = vals[0]
	}

	return core.NavigationPath(path), values, nil
}
