// Command uicheck drives the page of the tracker in headless Chrome, signed in
// through /dev/sign-in, at a desk width and a phone width. It opens the
// overview and a task page, and checks that the sample tasks show and that the
// page has no error in its console. Run it with `mage ui:check`, which starts
// a local server against a throwaway database.
//
// It is its own module, so the site's module does not depend on chromedp.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
)

func main() {
	base := flag.String("base", "http://localhost:8080", "the URL of the site")
	out := flag.String("out", "tmp/ui", "the directory for the screenshots")
	flag.Parse()

	if err := os.MkdirAll(*out, 0o750); err != nil {
		fmt.Println("ERROR", err)
		os.Exit(1)
	}

	failed := false

	for _, w := range []width{{"wide", 1280, 900, false}, {"narrow", 390, 844, true}} {
		if err := run(*base, *out, w); err != nil {
			fmt.Printf("FAIL %s: %v\n", w.name, err)

			failed = true
		}
	}

	if failed {
		fmt.Println("FAILED")
		os.Exit(1)
	}

	fmt.Println("ALL UI CHECKS PASS")
}

// width is one screen size.
type width struct {
	name   string
	w, h   int64
	mobile bool
}

func run(base, out string, w width) error {
	actx, cancel := chromedp.NewExecAllocator(
		context.Background(),
		chromedp.DefaultExecAllocatorOptions[:]...)
	defer cancel()

	ctx, cancel := chromedp.NewContext(actx)
	defer cancel()

	ctx, cancel = context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()

	var console []string

	chromedp.ListenTarget(ctx, func(ev any) {
		switch e := ev.(type) {
		case *runtime.EventConsoleAPICalled:
			if e.Type == "error" {
				console = append(console, fmt.Sprint(e.Args))
			}
		case *runtime.EventExceptionThrown:
			console = append(console, e.ExceptionDetails.Text)
		}
	})

	// The sign-in sets the cookies and redirects to the overview.
	var title, body, taskPath string

	err := chromedp.Run(ctx,
		emulation.SetDeviceMetricsOverride(w.w, w.h, 2, w.mobile),
		chromedp.Navigate(base+"/dev/sign-in?as=roles&next=/"),
		chromedp.WaitVisible("main"),
		chromedp.Title(&title),
		chromedp.Text("main", &body, chromedp.ByQuery),
		chromedp.AttributeValue(`main a[href^="/tasks/"]`, "href", &taskPath, nil),
	)
	if err != nil {
		return fmt.Errorf("open the overview signed in: %w", err)
	}

	if err := shot(ctx, out, w.name+"-overview.png"); err != nil {
		return err
	}

	for _, want := range []string{"Renew the passport", "Fix the sign-in page"} {
		if !strings.Contains(body, want) {
			return fmt.Errorf("the overview (%q) lacks the sample task %q", title, want)
		}
	}

	fmt.Printf("PASS %s overview shows the sample tasks\n", w.name)

	var task string

	err = chromedp.Run(ctx,
		chromedp.Navigate(base+taskPath),
		chromedp.WaitVisible("main"),
		chromedp.Text("main", &task, chromedp.ByQuery),
	)
	if err != nil {
		return fmt.Errorf("open %s: %w", taskPath, err)
	}

	if strings.TrimSpace(task) == "" {
		return fmt.Errorf("%s is empty", taskPath)
	}

	if err := shot(ctx, out, w.name+"-task.png"); err != nil {
		return err
	}

	fmt.Printf("PASS %s task page %s opens\n", w.name, taskPath)

	if len(console) > 0 {
		return fmt.Errorf("console errors: %s", strings.Join(console, "; "))
	}

	return nil
}

func shot(ctx context.Context, out, name string) error {
	var b []byte
	if err := chromedp.Run(ctx, chromedp.CaptureScreenshot(&b)); err != nil {
		return err
	}

	return os.WriteFile(filepath.Join(out, name), b, 0o600)
}
