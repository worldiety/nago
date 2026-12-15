// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package uicompletion_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"go.wdy.de/nago/application"
	"go.wdy.de/nago/application/ai/completion"
	uicompletion "go.wdy.de/nago/application/ai/completion/ui"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/nagotest"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/proto"
	"go.wdy.de/nago/presentation/ui"
)

// operateApp has a list with a button, which opens the details, where a dialog asks for a name.
type operateApp struct {
	w     *nagotest.Window
	wnd   core.Window
	tool  completion.Tool
	shot  completion.Tool
	saved []string
}

func openOperateApp(t *testing.T, opts ...nagotest.OpenOption) *operateApp {
	t.Helper()

	a := &operateApp{}
	app := nagotest.New(t, func(cfg *application.Configurator) {
		cfg.SetApplicationID("de.worldiety.operate")
		cfg.RootView("list", func(wnd core.Window) core.View {
			if a.wnd == nil {
				a.wnd = wnd
				a.tool = uicompletion.OperateTool(wnd, uicompletion.OperateToolOptions{Timeout: 10 * time.Second})
				a.shot = uicompletion.ScreenTool(wnd, uicompletion.ScreenToolOptions{Refs: true, Timeout: 10 * time.Second})
			}

			visits := core.AutoState[int](wnd)
			return ui.VStack(
				ui.Text("list"),
				ui.PrimaryButton(func() { visits.Set(visits.Get() + 1) }).Title("count"),
				ui.Text("count is "+strings.Repeat("x", visits.Get())),
				ui.PrimaryButton(func() {
					wnd.Navigation().ForwardTo("details", core.Values{"id": "42"})
				}).Title("details"),
			)
		})
		cfg.RootView("details", func(wnd core.Window) core.View {
			name := core.AutoState[string](wnd)
			return ui.VStack(
				ui.Text("details of "+wnd.Values()["id"]),
				ui.TextField("name", name.Get()).InputValue(name),
				ui.PrimaryButton(func() { a.saved = append(a.saved, name.Get()) }).Title("save").Enabled(name.Get() != ""),
			)
		})
	})

	opts = append([]nagotest.OpenOption{
		nagotest.AnswerScreenshots(func(req nagotest.ScreenshotRequest) (core.Screenshot, error) {
			if !req.Refs || !req.Snapshot {
				return core.Screenshot{}, errors.New("the snapshot must have refs")
			}

			return core.Screenshot{Snapshot: "- the snapshot"}, nil
		}),
		nagotest.AnswerOperations(func(op core.Operation) (nagotest.Matcher, error) {
			switch op.Ref {
			case 1:
				return nagotest.Text("details"), nil
			case 2:
				return nagotest.Label("name"), nil
			case 3:
				return nagotest.Text("save"), nil
			case 4:
				return nagotest.Text("count"), nil
			default:
				return nagotest.Matcher{}, errors.New("the element is gone")
			}
		}),
	}, opts...)
	a.w = app.Open(t, nil, "list", opts...)

	return a
}

// invoke calls the tool like a run, which works in the background, while the window follows its navigations.
func (a *operateApp) invoke(t *testing.T, tool completion.Tool, args string) (string, error) {
	t.Helper()

	type result struct {
		content []completion.Content
		err     error
	}

	done := make(chan result, 1)
	go func() {
		content, err := tool.InvokeContent(nil, json.RawMessage(args))
		done <- result{content, err}
	}()

	for {
		select {
		case res := <-done:
			a.w.Settle()
			if res.err != nil {
				return "", res.err
			}

			return res.content[0].(completion.Text).Text, nil
		case <-time.After(5 * time.Millisecond):
			a.w.Settle()
		}
	}
}

func TestOperateTool_ClicksThroughPages(t *testing.T) {
	a := openOperateApp(t)

	// the click opens another page, and its answer still arrives
	txt, err := a.invoke(t, a.tool, `{"steps":[{"action":"click","ref":4},{"action":"click","ref":1}]}`)
	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{"1. click [ref=4]: ok\n", "2. click [ref=1]: ok\n", "Route: details\n", "- the snapshot"} {
		if !strings.Contains(txt, want) {
			t.Fatalf("missing %q in:\n%s", want, txt)
		}
	}

	a.w.Find(nagotest.Text("details of 42")).Visible()

	// both tools belong to the window of the former page
	txt, err = a.invoke(t, a.tool, `{"steps":[{"action":"set_text","ref":2,"text":"Ada"},{"action":"click","ref":3}]}`)
	if err != nil {
		t.Fatal(err)
	}

	if len(a.saved) != 1 || a.saved[0] != "Ada" {
		t.Fatalf("expected to save the name, but got %v\n%s", a.saved, txt)
	}

	txt, err = a.invoke(t, a.shot, `{}`)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(txt, "Route: details\n") {
		t.Fatalf("inspect_screen must follow the tab:\n%s", txt)
	}
}

func TestOperateTool_StopsAtTheFirstError(t *testing.T) {
	a := openOperateApp(t)

	txt, err := a.invoke(t, a.tool, `{"steps":[{"action":"click","ref":4},{"action":"click","ref":9},{"action":"click","ref":4}]}`)
	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{"1. click [ref=4]: ok\n", "2. click [ref=9]: failed: the element is gone\n", "3. click [ref=4]: not executed\n", "- the snapshot"} {
		if !strings.Contains(txt, want) {
			t.Fatalf("missing %q in:\n%s", want, txt)
		}
	}

	a.w.Find(nagotest.Text("count is x")).Visible()
}

func TestOperateTool_Navigates(t *testing.T) {
	a := openOperateApp(t)

	txt, err := a.invoke(t, a.tool, `{"steps":[{"action":"open","path":"/details?id=7"}]}`)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(txt, "Route: details\n") {
		t.Fatalf("unexpected text:\n%s", txt)
	}

	a.w.Find(nagotest.Text("details of 7")).Visible()

	// the same page with other parameters keeps its window
	if _, err := a.invoke(t, a.tool, `{"steps":[{"action":"open","path":"details?id=8"},{"action":"set_text","ref":2,"text":"Ada"}]}`); err != nil {
		t.Fatal(err)
	}

	a.w.Find(nagotest.Text("details of 8")).Visible()

	// a reload loses the states, but not the parameters
	if txt, err = a.invoke(t, a.tool, `{"steps":[{"action":"reload"}]}`); err != nil || !strings.Contains(txt, "1. reload: ok") {
		t.Fatalf("%v: %s", err, txt)
	}

	a.w.Find(nagotest.Text("details of 8")).Visible()
	if field := a.w.Find(nagotest.Label("name")).Node().Component.(*proto.TextField); field.Value != "" {
		t.Fatalf("the field still contains %q", field.Value)
	}

	// back to where the tool started, but no further
	txt, err = a.invoke(t, a.tool, `{"steps":[{"action":"back"},{"action":"back"},{"action":"back"}]}`)
	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{"1. back: ok\n", "2. back: ok\n", "3. back: failed: there is no former page\n", "Route: list\n"} {
		if !strings.Contains(txt, want) {
			t.Fatalf("missing %q in:\n%s", want, txt)
		}
	}

	txt, err = a.invoke(t, a.tool, `{"steps":[{"action":"open","path":"nowhere"}]}`)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(txt, "failed: there is no such page: nowhere") {
		t.Fatalf("unexpected text:\n%s", txt)
	}
}

func TestOperateTool_RefusesInvalidStepsAtAll(t *testing.T) {
	a := openOperateApp(t)

	for name, args := range map[string]string{
		"none":     `{"steps":[]}`,
		"too many": `{"steps":[` + strings.TrimSuffix(strings.Repeat(`{"action":"click","ref":4},`, uicompletion.MaxOperateSteps+1), ",") + `]}`,
		"unknown":  `{"steps":[{"action":"click","ref":4},{"action":"drag","ref":4}]}`,
		"no ref":   `{"steps":[{"action":"click","ref":4},{"action":"click"}]}`,
		"no enter": `{"steps":[{"action":"click","ref":4},{"action":"press","text":"Enter"}]}`,
		"key":      `{"steps":[{"action":"click","ref":4},{"action":"press","ref":4,"text":"F5"}]}`,
		"website":  `{"steps":[{"action":"click","ref":4},{"action":"open","path":"https://example.com/details"}]}`,
		"host":     `{"steps":[{"action":"click","ref":4},{"action":"open","path":"//example.com/details"}]}`,
		"script":   `{"steps":[{"action":"click","ref":4},{"action":"open","path":"javascript:alert(1)"}]}`,
		"no path":  `{"steps":[{"action":"click","ref":4},{"action":"open"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			if txt, err := a.invoke(t, a.tool, args); err == nil {
				t.Fatalf("expected an error, but got:\n%s", txt)
			}
		})
	}

	// not even the valid first step
	a.w.Find(nagotest.Text("count is ")).Visible()
}

func TestOperateTool_TellsWhatIsUnknown(t *testing.T) {
	a := openOperateApp(t, nagotest.AnswerOperations(func(op core.Operation) (nagotest.Matcher, error) {
		return nagotest.Matcher{}, nagotest.ErrOperationUnanswered
	}))

	tool := uicompletion.OperateTool(a.wnd, uicompletion.OperateToolOptions{Timeout: 50 * time.Millisecond})
	txt, err := a.invoke(t, tool, `{"steps":[{"action":"click","ref":1},{"action":"click","ref":1}]}`)
	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{"1. click [ref=1]: failed: ", "it is unknown whether", "2. click [ref=1]: not executed\n", "- the snapshot"} {
		if !strings.Contains(txt, want) {
			t.Fatalf("missing %q in:\n%s", want, txt)
		}
	}
}

func TestOperateTool_KeepsTheReportWithoutSnapshot(t *testing.T) {
	a := openOperateApp(t, nagotest.AnswerScreenshots(nagotest.FailingScreenshot("out of memory")))

	txt, err := a.invoke(t, a.tool, `{"steps":[{"action":"click","ref":4}]}`)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(txt, "1. click [ref=4]: ok\n") || !strings.Contains(txt, "cannot be inspected: out of memory") {
		t.Fatalf("unexpected text:\n%s", txt)
	}
}

func TestOperateTool_NeedsAWindow(t *testing.T) {
	tool := uicompletion.OperateTool(nil, uicompletion.OperateToolOptions{})
	if _, err := tool.InvokeContent(nil, json.RawMessage(`{"steps":[{"action":"click","ref":1}]}`)); !errors.Is(err, core.ErrTabUnavailable) {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestOperateTool_RefusesAnotherUser(t *testing.T) {
	a := openOperateApp(t)

	a.wnd.Post(func() { a.wnd.UpdateSubject(otherSubject{Subject: a.wnd.Subject()}) })
	a.w.Settle()

	if _, err := a.invoke(t, a.tool, `{"steps":[{"action":"click","ref":4}]}`); !errors.Is(err, core.ErrTabSubjectChanged) {
		t.Fatalf("unexpected error: %v", err)
	}

	if _, err := a.invoke(t, a.shot, `{}`); !errors.Is(err, core.ErrTabSubjectChanged) {
		t.Fatalf("unexpected error: %v", err)
	}

	a.w.Find(nagotest.Text("count is ")).Visible()
}

type otherSubject struct {
	auth.Subject
}

func (otherSubject) ID() user.ID { return "someone-else" }

func TestOperateTool_FollowsTheSettingsOfTheUser(t *testing.T) {
	tool := uicompletion.OperateTool(nil, uicompletion.OperateToolOptions{Confirm: "klickt"})
	if tool.Def.Name != "operate_screen" || !tool.Mutating || tool.RequiresApproval || !tool.NoDelegate || tool.Confirm != "klickt" {
		t.Fatalf("unexpected tool %+v", tool)
	}
}
