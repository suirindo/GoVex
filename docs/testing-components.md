# Testing GoVex components

Use the runtime harness to check a compiled component without starting a server
or browser. Each mount creates a fresh context, so state and mocks are per test.

### A form with a stubbed browser response

Create `core/App.gox` in a scratch GoVex project:

```go
mod app
@style(
    .greeting { color: green; }
)
export component App() {
    state name = "initial"
    state greeting = "Waiting"
    submit := func() {
        greeting = @js[string](window.prompt("Confirm name", $name))
    }
    return (
        <form onSubmit={submit}>
            <input bind={name} />
            <button type="submit">Greet</button>
            <p class="greeting">{greeting}</p>
        </form>
    )
}
```

Compile it using a `govex` binary that includes the harness:

```sh
govex build . -o dist/greeting
```

For this walkthrough put the following test in `.gox/gen/app/app_harness_test.go`.
The generated directory is disposable. In a project's repeatable test command,
keep the test source outside `.gox` and copy it into the generated package after building.

```go
package app

import (
    "regexp"
    "strings"
    "testing"

    goxrt "github.com/newoxanamerym/GoVex/pkg/runtime"
)

type promptStub struct {
    calls int
    vars map[string]any
}

func (*promptStub) ExecJS(string, map[string]any) {}
func (s *promptStub) EvalJS(_ string, vars map[string]any) (any, error) {
    s.calls++
    s.vars = vars
    return "Hello Ada", nil
}

func TestGreeting(t *testing.T) {
    stub := &promptStub{}
    h, err := goxrt.MountTestComponent(func(ctx *goxrt.Context) goxrt.Component {
        return NewApp(ctx)
    }, stub)
    if err != nil { t.Fatal(err) }
    if !strings.Contains(h.RenderedHTML(), "Waiting") || !strings.Contains(h.CollectedCSS(), ".greeting") {
        t.Fatalf("missing initial content or component styles: %s / %s", h.RenderedHTML(), h.CollectedCSS())
    }
    match := regexp.MustCompile("data-gox-on-submit=\"([^\"]+)\"").FindStringSubmatch(h.RenderedHTML())
    if len(match) != 2 || !h.SetBind("name", "Ada") {
        t.Fatalf("missing submit ID or binding: %s", h.RenderedHTML())
    }
    ok, err := h.Dispatch(match[1])
    if !ok || err != nil || !strings.Contains(h.RenderedHTML(), "Hello Ada") ||
        stub.calls != 1 || stub.vars["name"] != "Ada" {
        t.Fatalf("dispatch %v/%v, HTML %s, bridge %+v", ok, err, h.RenderedHTML(), stub)
    }
}
```

```sh
cd .gox
go test ./gen/app
```

`SetBind` updates an input without rendering, like the browser's bind flush
before an event. `Dispatch` uses the current handler ID from `data-gox-on-*`
and renders again after it runs. Call `Render` explicitly if you only changed
a bound value. Treat render errors as test failures before dispatching again.
`CollectedCSS` includes the component's styles and the current render's dynamic
rules, not app-level static styles.

The bridge stub returns a value to Go; it does not execute JavaScript. Use a
browser test for DOM updates, focus, WebSocket transport, or actual JS behavior.

## Testing routes

`router.MountTestRouter` mounts a route tree the same way. It keeps one root
component across navigations, so layouts stay mounted and keep their state, as
they do in a live session.

```go
h, err := router.MountTestRouter(tree, "/admin", nil)
if err != nil { t.Fatal(err) }
if h.Path() != "/login" { // a guard redirected the request
    t.Fatalf("path = %q", h.Path())
}

h.Context().ReqCtx = context.WithValue(context.Background(), authKey{}, true)
if err := h.Navigate("/admin"); err != nil { t.Fatal(err) }
if h.Status() != 200 || h.Title() != "Admin" {
    t.Fatalf("status %d, title %q", h.Status(), h.Title())
}
```

`Navigate` and `Replace` change the location and render. `Path` reports the
location after guards and redirects ran, `Status` is 404 when no route matched,
and `Title` is the title set during the last render. The embedded component
harness still provides `RenderedHTML`, `CollectedCSS`, `SetBind` and
`Dispatch`, and a handler that calls `nav.Go` or `nav.Replace` renders the new
route when it is dispatched.

## Testing Flow state across mounts

Use the same Flow definition for sibling views and mount the same route tree
twice with `router.MountTestRouter`. Each router gets a fresh Context. Dispatch
an action on the first mount, assert the first mount's HTML includes the updated
state and derived value, then call `Render` on the second mount and assert it
still shows the initial value. Re-rendering the second mount is important:
otherwise its unchanged snapshot could hide an accidental state leak.

For state deliberately shared across sessions, mount two components with
`runtime.MountTestComponent` and have both call `Use` on the same
`flow.DefineShared` value. To observe updates without a browser:

1. Set a separate `ctx.OnDirty` counter in each mount and render both once so
   they subscribe to the flow.
2. In the first component's handler, put two updates inside
   `flow.Batch(ctx, func() { ... })`. Dispatch the handler and assert there was
   zero notifications during the batch and one when it returns, measured
   **inside** the handler. Dispatch adds its own dirty notification after the
   handler. The harness renders once after a successful Dispatch.
3. Assert the peer was notified, then call `peer.Render()` and verify both
   rendered values. The peer harness does not re-render automatically, and
   batching one context does not batch notifications in other contexts.

See [Flow state](flow-state.md) for `DefineWithActions`, `DefineShared`,
`Derived`, and `Batch`, and
[`pkg/flow/harness_integration_test.go`](../pkg/flow/harness_integration_test.go)
for the runnable examples.
