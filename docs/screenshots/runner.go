// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package main

import (
	"context"
	"crypto/rand"
	_ "embed"
	"fmt"
	"log"
	"math"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
	"go.wdy.de/nago/application/adm"
)

//go:embed page.js
var pageJS string

// envMailService is application.EnvMailService, which is not imported to keep the runner free of the application.
const envMailService = "NAGO_MAIL_SERVICE"

type runner struct {
	root     string
	site     string
	manifest Manifest
	headful  bool
}

func (r *runner) renderExample(ctx context.Context, example string, shots []Shot) error {
	tmp, err := os.MkdirTemp("", "nago-shot-"+filepath.Base(example)+"-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	log.Printf("%s: building", example)
	bin := filepath.Join(tmp, "app")
	pkg := "./example/cmd/" + example
	if strings.Contains(example, "/") {
		pkg = "./" + example // e.g. example/gallery/basic, relative to the repository root
	}

	build := exec.CommandContext(ctx, "go", "build", "-o", bin, pkg)
	build.Dir = r.root
	if out, err := build.CombinedOutput(); err != nil {
		return fmt.Errorf("build failed: %w\n%s", err, out)
	}

	port, err := freePort()
	if err != nil {
		return err
	}

	stateDir := filepath.Join(tmp, "state")
	if err := os.MkdirAll(stateDir, 0700); err != nil {
		return err
	}

	var adminPassword string
	if slices.ContainsFunc(shots, func(s Shot) bool { return s.Admin }) {
		adminPassword = "Docs-" + rand.Text()[:12] + "-1a!"
		err := adm.Write(filepath.Join(stateDir, "adm", "once-after-cfg"), adm.EnableBootstrapAdmin{
			AliveUntil: time.Now().Add(time.Hour),
			Password:   adminPassword,
		})
		if err != nil {
			return err
		}
	}

	logFile, err := os.Create(filepath.Join(tmp, "app.log"))
	if err != nil {
		return err
	}
	defer logFile.Close()

	app := exec.CommandContext(ctx, bin)
	app.Dir = tmp
	app.Env = append(os.Environ(), fmt.Sprintf("PORT=%d", port), "STATE_DIRECTORY="+stateDir)
	// rendering must not depend on the network: by default, an example enrolls at the Nago Mail Service, see
	// application.EnvMailService, which the shots of the mail pages would then show
	if _, ok := os.LookupEnv(envMailService); !ok {
		app.Env = append(app.Env, envMailService+"=off")
	}
	app.Stdout = logFile
	app.Stderr = logFile
	if err := app.Start(); err != nil {
		return err
	}
	defer stop(app)

	base := fmt.Sprintf("http://localhost:%d", port)
	if err := waitHTTP(ctx, base, 60*time.Second); err != nil {
		return r.withLog(err, logFile)
	}

	opts := append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.Flag("headless", !r.headful),
		chromedp.Flag("hide-scrollbars", true),
		chromedp.Flag("force-color-profile", "srgb"),
		chromedp.Flag("font-render-hinting", "none"),
		chromedp.Flag("lang", "en-US"),
		chromedp.UserAgent(userAgent),
	)
	allocCtx, cancelAlloc := chromedp.NewExecAllocator(ctx, opts...)
	defer cancelAlloc()

	// all shots of an example share this tab, because the nago session belongs to it
	browserCtx, cancelBrowser := chromedp.NewContext(allocCtx)
	defer cancelBrowser()

	// the docs are english, independent of the machine. The frontend reads navigator.languages.
	err = chromedp.Run(browserCtx,
		emulation.SetUserAgentOverride(userAgent).WithAcceptLanguage("en-US"),
		emulation.SetLocaleOverride().WithLocale("en-US"),
	)
	if err != nil {
		return err
	}

	for _, shot := range shots {
		log.Printf("%s: rendering %s", example, shot.Out)
		if err := r.renderShot(browserCtx, base, withPassword(shot, adminPassword), adminPassword); err != nil {
			return r.withLog(fmt.Errorf("%s: %w", shot.Out, err), logFile)
		}
	}

	return nil
}

func (r *runner) renderShot(browserCtx context.Context, base string, shot Shot, password string) error {
	ctx, cancel := context.WithTimeout(browserCtx, 60*time.Second)
	defer cancel()

	scheme := "light"
	if shot.Dark != nil && *shot.Dark {
		scheme = "dark"
	}

	err := chromedp.Run(ctx,
		emulation.SetDeviceMetricsOverride(int64(shot.Width), int64(shot.Height), shot.Scale, false),
		emulation.SetEmulatedMedia().WithFeatures([]*emulation.MediaFeature{
			{Name: "prefers-color-scheme", Value: scheme},
			{Name: "prefers-reduced-motion", Value: "reduce"},
		}),
		chromedp.Navigate(base+shot.Path),
		chromedp.Evaluate(pageJS, nil),
	)
	if err != nil {
		return err
	}

	if err := settle(ctx); err != nil {
		return err
	}

	for _, step := range shot.Steps {
		if err := runStep(ctx, base, step, password); err != nil {
			return err
		}

		if err := settle(ctx); err != nil {
			return err
		}
	}

	clip, err := cropRect(ctx, shot)
	if err != nil {
		return err
	}

	format := page.CaptureScreenshotFormatPng
	if strings.EqualFold(filepath.Ext(shot.Out), ".webp") {
		format = page.CaptureScreenshotFormatWebp
	}

	var buf []byte
	err = chromedp.Run(ctx, chromedp.ActionFunc(func(ctx context.Context) error {
		cap := page.CaptureScreenshot().
			WithFormat(format).
			WithCaptureBeyondViewport(true).
			WithClip(&page.Viewport{X: clip.X, Y: clip.Y, Width: clip.W, Height: clip.H, Scale: 1})
		if format != page.CaptureScreenshotFormatPng {
			cap = cap.WithQuality(int64(shot.Quality))
		}

		var err error
		buf, err = cap.Do(ctx)
		return err
	}))
	if err != nil {
		return err
	}

	dst := filepath.Join(r.site, shot.Out)
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return err
	}

	return os.WriteFile(dst, buf, 0644)
}

type rect struct {
	X, Y, W, H float64
}

// cropRect asks page.js for the region to capture. Padding is applied here and the result is clamped
// to the document, so that a crop never shows anything outside of the page.
func cropRect(ctx context.Context, shot Shot) (rect, error) {
	var res struct {
		Rect rect    `json:"rect"`
		DocW float64 `json:"docW"`
		DocH float64 `json:"docH"`
	}

	expr := fmt.Sprintf("window.__nagoShot.crop(%q)", shot.Crop)
	if err := chromedp.Run(ctx, chromedp.Evaluate(expr, &res)); err != nil {
		return rect{}, err
	}

	if res.Rect.W <= 0 || res.Rect.H <= 0 {
		return rect{}, fmt.Errorf("crop %q matched nothing visible", shot.Crop)
	}

	r := res.Rect
	if shot.Crop != "viewport" && shot.Crop != "page" {
		p := float64(*shot.Padding)
		r = rect{X: r.X - p, Y: r.Y - p, W: r.W + 2*p, H: r.H + 2*p}
	}

	x0 := math.Max(0, math.Floor(r.X))
	y0 := math.Max(0, math.Floor(r.Y))
	x1 := math.Min(res.DocW, math.Ceil(r.X+r.W))
	y1 := math.Min(res.DocH, math.Ceil(r.Y+r.H))

	return rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}, nil
}

// withPassword replaces {{adminPassword}} in the steps of a copy of the shot.
func withPassword(shot Shot, password string) Shot {
	steps := slices.Clone(shot.Steps)
	for i, step := range steps {
		if step.Type != nil {
			t := *step.Type
			t.Text = strings.ReplaceAll(t.Text, "{{adminPassword}}", password)
			steps[i].Type = &t
		}

		steps[i].JS = strings.ReplaceAll(step.JS, "{{adminPassword}}", password)
	}

	shot.Steps = steps
	return shot
}

func runStep(ctx context.Context, base string, step Step, password string) error {
	switch {
	case step.Click != "":
		return clickAt(ctx, fmt.Sprintf("window.__nagoShot.centerOf(%q)", step.Click), step.Click)
	case step.ClickText != "":
		return clickAt(ctx, fmt.Sprintf("window.__nagoShot.centerOfText(%q)", step.ClickText), step.ClickText)
	case step.Hover != "":
		pt, err := pointOf(ctx, fmt.Sprintf("window.__nagoShot.centerOf(%q)", step.Hover), step.Hover)
		if err != nil {
			return err
		}

		return chromedp.Run(ctx, input.DispatchMouseEvent(input.MouseMoved, pt.X, pt.Y))
	case step.Type != nil:
		return chromedp.Run(ctx,
			chromedp.Click(step.Type.Selector, chromedp.ByQuery),
			chromedp.SendKeys(step.Type.Selector, step.Type.Text, chromedp.ByQuery),
		)
	case step.Wait != "":
		d, _ := time.ParseDuration(step.Wait) // validated by loadManifest
		return chromedp.Run(ctx, chromedp.Sleep(d))
	case step.JS != "":
		return chromedp.Run(ctx, chromedp.Evaluate(step.JS, nil))
	case step.Login:
		// typing before the frontend has bound the inputs loses keystrokes, so settle first and retry
		for attempt := 0; attempt < 3; attempt++ {
			ok, err := login(ctx, base, password)
			if err != nil {
				return err
			}

			if ok {
				return nil
			}
		}

		return fmt.Errorf("login as admin@localhost failed, is admin: true set?")
	case step.Goto != "":
		return chromedp.Run(ctx, chromedp.Navigate(base+step.Goto), chromedp.Evaluate(pageJS, nil))
	default:
		return fmt.Errorf("empty step")
	}
}

// login signs in as the bootstrap admin and reports whether the frontend left the login page.
func login(ctx context.Context, base, password string) (bool, error) {
	err := chromedp.Run(ctx,
		chromedp.Navigate(base+"/account/login"),
		chromedp.Evaluate(pageJS, nil),
		chromedp.WaitVisible("#nago-password", chromedp.ByQuery),
	)
	if err != nil {
		return false, err
	}

	if err := settle(ctx); err != nil {
		return false, err
	}

	err = chromedp.Run(ctx,
		chromedp.SendKeys("#nago-login", "admin@localhost", chromedp.ByQuery),
		chromedp.SendKeys("#nago-password", password+"\r", chromedp.ByQuery),
	)
	if err != nil {
		return false, err
	}

	for i := 0; i < 40; i++ {
		var url string
		if err := chromedp.Run(ctx, chromedp.Sleep(250*time.Millisecond), chromedp.Location(&url)); err != nil {
			return false, err
		}

		if !strings.Contains(url, "/account/login") {
			return true, nil
		}
	}

	return false, nil
}

type point struct {
	X, Y float64
	OK   bool
}

func pointOf(ctx context.Context, expr, what string) (point, error) {
	var pt point
	if err := chromedp.Run(ctx, chromedp.Evaluate(expr, &pt)); err != nil {
		return pt, err
	}

	if !pt.OK {
		return pt, fmt.Errorf("nothing visible found for %q", what)
	}

	return pt, nil
}

// clickAt dispatches real mouse events, because the nago frontend reacts on pointer events and not only on
// synthetic click events.
func clickAt(ctx context.Context, expr, what string) error {
	pt, err := pointOf(ctx, expr, what)
	if err != nil {
		return err
	}

	return chromedp.Run(ctx, chromedp.MouseClickXY(pt.X, pt.Y))
}

// settle waits until the frontend has rendered, all fonts and images are loaded and the DOM did not change
// for a moment, so that animations and late server updates are part of the capture.
func settle(ctx context.Context) error {
	var ok bool
	if err := chromedp.Run(ctx, chromedp.Evaluate("window.__nagoShot.settle()", &ok, func(p *runtime.EvaluateParams) *runtime.EvaluateParams {
		return p.WithAwaitPromise(true)
	})); err != nil {
		return err
	}

	if !ok {
		var body string
		_ = chromedp.Run(ctx, chromedp.Evaluate("document.body.innerHTML.slice(0, 2000)", &body))
		return fmt.Errorf("page did not render any content:\n%s", body)
	}

	return nil
}

func (r *runner) withLog(err error, f *os.File) error {
	buf, _ := os.ReadFile(f.Name())
	lines := strings.Split(strings.TrimSpace(string(buf)), "\n")
	if len(lines) > 20 {
		lines = lines[len(lines)-20:]
	}

	return fmt.Errorf("%w\n--- last lines of the app log:\n%s", err, strings.Join(lines, "\n"))
}

func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()

	return l.Addr().(*net.TCPAddr).Port, nil
}

func waitHTTP(ctx context.Context, url string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if res, err := http.DefaultClient.Do(req); err == nil {
			res.Body.Close()
			if res.StatusCode == http.StatusOK {
				return nil
			}
		}

		time.Sleep(250 * time.Millisecond)
	}

	return fmt.Errorf("app did not answer on %s within %v", url, timeout)
}

func stop(cmd *exec.Cmd) {
	_ = cmd.Process.Signal(syscall.SIGTERM)
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		_ = cmd.Process.Kill()
		<-done
	}
}

// userAgent is a regular desktop Chrome, because the frontend does not boot for crawlers and the default
// headless user agent is detected as one.
const userAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36"
