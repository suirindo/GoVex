package flow_test

import (
	"context"
	"fmt"
	"io"
	"testing"

	"github.com/newoxanamerym/GoVex/pkg/flow"
	"github.com/newoxanamerym/GoVex/pkg/router"
	goxrt "github.com/newoxanamerym/GoVex/pkg/runtime"
)

type testView func(io.Writer) error

func (v testView) Render(w io.Writer) error { return v(w) }

type counterActions struct{ increment func() }

func TestRouterHarnessSessionFlowAndDerivedValues(t *testing.T) {
	counter := flow.DefineWithActions("counter", 0, func(c flow.Controller[int]) counterActions {
		return counterActions{increment: func() { c.Mutate(func(n *int) { (*n)++ }) }}
	})
	double := flow.Derived(counter, func(n int) int { return 2 * n })
	tree := router.NewTree()
	if err := tree.Add("/", func(ctx *goxrt.Context, _ *router.Nav, _ router.Params) (goxrt.Component, bool) {
		// These views are siblings, using the same route's context independently.
		button := testView(func(w io.Writer) error {
			handle := counter.Use(ctx)
			ctx.RegisterHandler("increment", func(_ []any) { handle.Actions.increment() })
			_, err := fmt.Fprintf(w, "<button>%d</button>", handle.Data)
			return err
		})
		readout := testView(func(w io.Writer) error {
			_, err := fmt.Fprintf(w, "<output>%d</output>", double.Use(ctx).Data)
			return err
		})
		return testView(func(w io.Writer) error {
			if err := button.Render(w); err != nil {
				return err
			}
			return readout.Render(w)
		}), true
	}); err != nil {
		t.Fatal(err)
	}

	first, err := router.MountTestRouter(tree, "/", nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := router.MountTestRouter(tree, "/", nil)
	if err != nil {
		t.Fatal(err)
	}
	wantHTML(t, first.Harness, "<button>0</button><output>0</output>")
	wantHTML(t, second.Harness, "<button>0</button><output>0</output>")
	dispatch(t, first.Harness, "increment")
	wantHTML(t, first.Harness, "<button>1</button><output>2</output>")
	if err := second.Render(); err != nil {
		t.Fatal(err)
	}
	wantHTML(t, second.Harness, "<button>0</button><output>0</output>")
	dispatch(t, second.Harness, "increment")
	wantHTML(t, second.Harness, "<button>1</button><output>2</output>")
	dispatch(t, first.Harness, "increment")
	wantHTML(t, first.Harness, "<button>2</button><output>4</output>")
	if err := second.Render(); err != nil {
		t.Fatal(err)
	}
	wantHTML(t, second.Harness, "<button>1</button><output>2</output>")
}

func TestComponentHarnessSharedFlowAndBatch(t *testing.T) {
	shared := flow.DefineShared("shared-counter", 0)
	var firstDirty, secondDirty, firstRenders, secondRenders int
	var midBatch, afterBatch int
	mount := func(dirty, renders *int) *goxrt.Harness {
		t.Helper()
		h, err := goxrt.MountTestComponent(func(ctx *goxrt.Context) goxrt.Component {
			reqCtx, cancel := context.WithCancel(ctx.ReqCtx)
			ctx.ReqCtx = reqCtx
			t.Cleanup(cancel)
			ctx.OnDirty = func() { (*dirty)++ }
			return testView(func(w io.Writer) error {
				(*renders)++
				h := shared.Use(ctx)
				ctx.RegisterHandler("advance", func(_ []any) {
					before := *dirty
					flow.Batch(ctx, func() {
						h.Ctrl.Set(1)
						h.Ctrl.Set(2)
						midBatch = *dirty - before
					})
					afterBatch = *dirty - before
				})
				_, err := fmt.Fprintf(w, "<output>%d</output>", h.Data)
				return err
			})
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	first := mount(&firstDirty, &firstRenders)
	second := mount(&secondDirty, &secondRenders)
	wantHTML(t, first, "<output>0</output>")
	wantHTML(t, second, "<output>0</output>")

	dispatch(t, first, "advance")
	wantHTML(t, first, "<output>2</output>")
	if midBatch != 0 || afterBatch != 1 {
		t.Fatalf("dirty notifications during/after batch = %d/%d; want 0/1", midBatch, afterBatch)
	}
	// Dispatch marks its own context dirty separately after the handler.
	if firstDirty != 2 || firstRenders != 2 {
		t.Fatalf("dispatch: got %d dirty notifications and %d renders; want 2 and 2", firstDirty, firstRenders)
	}
	// A peer is notified but its harness never auto-renders. Batch only
	// coalesces notifications in the context explicitly passed to it.
	if secondDirty == 0 || secondRenders != 1 {
		t.Fatalf("peer got %d dirty notifications and %d renders; want a notification and no extra render", secondDirty, secondRenders)
	}
	wantHTML(t, second, "<output>0</output>")
	if err := second.Render(); err != nil {
		t.Fatal(err)
	}
	wantHTML(t, second, "<output>2</output>")
	if secondRenders != 2 {
		t.Fatalf("peer renders = %d; want 2", secondRenders)
	}
}

func wantHTML(t *testing.T, h *goxrt.Harness, want string) {
	t.Helper()
	if got := h.RenderedHTML(); got != want {
		t.Fatalf("HTML = %q; want %q", got, want)
	}
}

func dispatch(t *testing.T, h *goxrt.Harness, handler string) {
	t.Helper()
	if ok, err := h.Dispatch(handler); !ok || err != nil {
		t.Fatalf("dispatch %q: %v, %v", handler, ok, err)
	}
}
