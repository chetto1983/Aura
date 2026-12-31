//go:build docker_integration

package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/sandbox/usersandbox"
)

// Where a page takes text, as a phone's view hears it, on the real image and through the server's
// own routes.

type pageField struct {
	X, Y, Width, Height int
	Kind                string
}

type pageFields struct {
	Focused  *pageField
	Editable []pageField
}

// fields is what the relay said last of the page's fields; ok is false when it said nothing yet or
// that the page cannot be read.
func (v *phoneView) fields() (said pageFields, ok bool) {
	for _, line := range v.said.all() {
		var msg struct {
			Type string
			pageFields
		}
		if json.Unmarshal([]byte(line), &msg) == nil && msg.Type == "fields" {
			said, ok = msg.pageFields, strings.Contains(line, "editable")
		}
	}
	return said, ok
}

func (v *phoneView) waitFields(what string, wanted func(said pageFields, ok bool) bool) pageFields {
	v.t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if said, ok := v.fields(); wanted(said, ok) {
			return said
		}
	}
	said, ok := v.fields()
	v.t.Fatalf("no word of %s within 10s, the last is %+v, %t", what, said, ok)
	return pageFields{}
}

func (v *phoneView) waitFocus(kind string) pageField {
	v.t.Helper()
	return *v.waitFields("the focus in a field of kind "+kind, func(said pageFields, _ bool) bool {
		return said.Focused != nil && said.Focused.Kind == kind
	}).Focused
}

func (v *phoneView) tap(x, y int) {
	v.t.Helper()
	v.post("input", fmt.Sprintf(`{"type":"input_touch","eventType":"touchStart","touchPoints":[{"x":%d,"y":%d,"id":0}],"took":0}`, x, y))
	v.post("input", `{"type":"input_touch","eventType":"touchEnd","touchPoints":[],"took":30}`)
}

// typeText sends text as the cockpit does (web/src/browserLive/liveInput.ts, textEvents).
func (v *phoneView) typeText(parts ...string) {
	v.t.Helper()
	for _, part := range parts {
		text, _ := json.Marshal(part)
		v.post("input", fmt.Sprintf(`{"type":"input_keyboard","eventType":"keyDown","key":%s,"text":%s}`, text, text))
		v.post("input", fmt.Sprintf(`{"type":"input_keyboard","eventType":"keyUp","key":%s}`, text))
	}
}

// goTo opens another page in the same view.
func (v *phoneView) goTo(page string) {
	v.t.Helper()
	v.run(`open "` + page + `"`)
}

const signInForm = `data:text/html,<body style='margin:0'><style>input,iframe{position:absolute;left:20px;width:300px;height:40px;margin:0;border:0;padding:0}</style>
<input id=user style='top:20px'><input id=pass type=password style='top:100px'><input type=hidden value=hidden-value>
<script>onmessage = (e) => { inside = e.data }</script>
<iframe style='top:200px;height:80px' sandbox=allow-scripts srcdoc='<body style=margin:0><input style=width:200px;height:40px><script>const say = () => parent.postMessage([innerWidth, document.querySelector(&quot;input&quot;).value].join(), &quot;*&quot;); oninput = onresize = say; say()</script>'></iframe>`

func TestBrowserFieldsOfASignInPage(t *testing.T) {
	v := openPhoneView(t, signInForm)
	v.post("view", phoneSize)
	v.becomes(pageSize, `"360,676"`)
	if _, ok := v.fields(); ok {
		t.Fatal("the page's fields were read with nobody in control")
	}
	v.post("control", `{"held":true}`)
	said := v.waitFields("the page's fields", func(_ pageFields, ok bool) bool { return ok })
	want := pageFields{Editable: []pageField{{20, 20, 300, 40, "text"}, {20, 100, 300, 40, "password"}}}
	if fmt.Sprint(said) != fmt.Sprint(want) {
		t.Fatalf("the fields are %+v, want %+v", said, want)
	}

	v.tap(100, 120)
	if focused := v.waitFocus("password"); focused != want.Editable[1] {
		t.Fatalf("the focus is on %+v, want %+v", focused, want.Editable[1])
	}
	v.typeText("S", "3", "g", "r", "è", "👍")
	// Asked for in numbers: the daemon tells the stream every command and its result.
	v.becomes("[...pass.value].map((c) => c.codePointAt()).join()", `"83,51,103,114,232,128077"`)

	v.tap(100, 220)
	if frame := v.waitFocus("frame"); frame != (pageField{20, 200, 300, 80, "frame"}) {
		t.Fatalf("the focus is on %+v, want the other site's frame", frame)
	}
	// Nobody can see into it, and it is as wide as its box, and typed in like any other.
	v.typeText("4", "2")
	v.becomes("inside", `"300,42"`)

	v.post("control", `{"held":false}`)
	time.Sleep(time.Second)
	heard := len(v.said.all())
	v.run(`eval "user.style.top = '300px'"`)
	time.Sleep(time.Second)
	for _, line := range v.said.all()[heard:] {
		if strings.Contains(line, `"fields"`) {
			t.Fatalf("the fields are still read after control was given back: %s", line)
		}
	}
	for _, line := range v.said.all() {
		for _, secret := range []string{"S3gr", "hidden-value\"", "aura-fields", "pageFields"} {
			if strings.Contains(line, secret) && !strings.Contains(line, "data:text/html") {
				t.Fatalf("%q is in the relay's output: %s", secret, line)
			}
		}
	}
}

// oddPage has a field of every sort: those that take text say which keyboard they want.
const oddPage = `data:text/html,<body style='margin:0'><style>*{box-sizing:border-box;border:0;padding:0}.f{position:absolute;left:10px;width:300px;height:30px;margin:0;display:block}</style>
<input class=f style='top:0' inputmode=numeric><textarea class=f style='top:40px'></textarea><div class=f style='top:80px' contenteditable></div>
<input class=f style='top:120px' readonly><fieldset disabled><input class=f style='top:160px'></fieldset><input class=f style='top:200px' type=checkbox>
<input class=f style='top:240px;visibility:hidden'><input class=f style='top:280px;height:4px'><input class=f style='top:2000px'>
<input class=f style='top:320px'><div style='position:absolute;top:320px;left:0;width:360px;height:30px'><p style='margin:0;height:30px'>banner</p></div>
<label class=f style='top:360px;z-index:1' for=b>name</label><input id=b class=f style='top:360px' type=email>
<div id=light class=f style='top:400px'></div><x-shut id=sealed class=f style='top:440px'></x-shut>
<iframe id=mine class=f style='top:480px;border:5px solid' srcdoc='<body style=margin:0><input id=in type=tel style=display:block;box-sizing:border-box;margin:0;width:100px;height:20px>'></iframe>
<script>
light.attachShadow({mode:'open'}).innerHTML='<input type=search style=display:block;box-sizing:border-box;width:300px;height:30px;margin:0>';
sealed.attachShadow({mode:'closed'}).innerHTML='<input style=width:290px;height:20px>';
</script>`

func TestBrowserFieldsOfOddPages(t *testing.T) {
	v := openPhoneView(t, oddPage)
	v.post("view", phoneSize)
	v.becomes(pageSize, `"360,676"`)
	v.post("control", `{"held":true}`)

	said := v.waitFields("the page's fields", func(said pageFields, _ bool) bool { return len(said.Editable) > 0 })
	want := []pageField{
		{10, 0, 300, 30, "number"}, {10, 40, 300, 30, "multiline"}, {10, 80, 300, 30, "multiline"},
		{10, 360, 300, 30, "email"}, {10, 400, 300, 30, "search"}, {15, 485, 100, 20, "tel"},
	}
	if fmt.Sprint(said.Editable) != fmt.Sprint(want) {
		t.Fatalf("the fields are %+v, want %+v", said.Editable, want)
	}
	v.tap(100, 415)
	v.waitFocus("search")
	v.tap(50, 495)
	if focused := v.waitFocus("tel"); focused != want[5] {
		t.Fatalf("the focus in a frame of the page's own is on %+v, want %+v", focused, want[5])
	}
	// Nobody can see into a closed root.
	v.tap(100, 455)
	v.waitFocus("frame")

	v.run("frame '#mine'")
	v.waitFields("a page whose frame the agent is in", func(_ pageFields, ok bool) bool { return !ok })
	v.run("frame main")

	many := func(said pageFields, _ bool) bool { return len(said.Editable) == 100 }
	v.run(`eval "document.body.innerHTML = '<input style=width:8px;height:8px>'.repeat(300)"`)
	v.waitFields("a hundred fields of three hundred", many)

	v.run(`eval "Array.prototype.push = function () { this[this.length] = {x:1,y:1,width:9,height:'secret-' + this.length,kind:'secret'} }"`)
	v.waitFields("a page that gives its own text for a box", func(said pageFields, ok bool) bool { return ok && len(said.Editable) == 0 })
	v.run(`eval "Element.prototype.getBoundingClientRect = () => { throw new Error('secret') }"`)
	v.waitFields("a page that cannot be read", func(_ pageFields, ok bool) bool { return !ok })
	for _, line := range v.said.all() {
		if strings.HasPrefix(line, `{"type":"fields"`) && strings.Contains(line, "secret") {
			t.Fatalf("the page's text is among its fields: %s", line)
		}
	}
	v.goTo(signInForm)
	v.waitFields("the next page's fields", func(said pageFields, _ bool) bool { return len(said.Editable) == 2 })
}

// stuckPage asks the person something when it is tapped, and is stuck until it is answered.
const stuckPage = `data:text/html,<body style='margin:0;height:4000px'><input id=q style='position:fixed;top:0;left:0;width:300px;height:40px'><button style='position:fixed;top:100px;left:0;width:300px;height:40px' onclick='window.answer=confirm(1)'>ask</button>`

// While the page is stuck behind a dialog of its own the readings wait, and nothing else does: the
// view hears of the dialog's end, types on, and closes at once.
func TestBrowserFieldsWaitBehindADialog(t *testing.T) {
	v := openPhoneView(t, stuckPage)
	v.post("view", phoneSize)
	v.becomes(pageSize, `"360,676"`)
	v.post("control", `{"held":true}`)
	v.waitFields("the page's field", func(said pageFields, _ bool) bool { return len(said.Editable) == 1 })
	v.tap(100, 120)
	time.Sleep(2 * time.Second)
	v.tap(100, 20)
	v.run("dialog accept")
	v.becomes("window.answer", "true")
	v.tap(100, 20)
	v.waitFocus("text")
	v.typeText("s", "ì")
	v.becomes("[...q.value].map((c) => c.codePointAt()).join()", `"115,236"`)

	v.tap(100, 120)
	time.Sleep(time.Second)
	start := time.Now()
	v.leave()
	if took := time.Since(start); took > 3*time.Second {
		t.Fatalf("the view of a stuck page took %s to close", took)
	}
	v.run("dialog accept")
}

// A reading is a command, and a command keeps the browser alive and can cost it its tab. After one
// that found the page stuck there is no other until the person or the page moves, and none for a
// phone that nobody has touched for ten minutes.
func TestBrowserFieldsAreLeftAlone(t *testing.T) {
	ctx, router, h := liveBox(t)
	script, err := os.ReadFile("testdata/browser_relay_rest.mjs")
	if err != nil {
		t.Fatal(err)
	}
	res, err := router.Exec(ctx, h, usersandbox.ExecRequest{Command: "agent-browser --session rest open 'data:text/html,<input>' >&2 && echo " +
		base64.StdEncoding.EncodeToString(script) + " | base64 -d > /tmp/rest.mjs && node /tmp/rest.mjs rest"})
	if err != nil || res.ExitCode != 0 {
		t.Fatalf("err=%v code=%d out=%s err=%s", err, res.ExitCode, res.Stdout, res.Stderr)
	}
	var seen struct {
		Held, Stalled, StalledThenKey, StalledThenPage, Forgotten, ForgottenThenPage, ForgottenThenKey int
		Retaken, Tabs, TabsTold, TabsTwice                                                             int
	}
	if err := json.Unmarshal(res.Stdout, &seen); err != nil {
		t.Fatalf("%v: %s", err, res.Stdout)
	}
	if seen.Held == 0 || seen.StalledThenKey == 0 || seen.StalledThenPage == 0 || seen.ForgottenThenKey == 0 {
		t.Errorf("the readings did not begin again: %+v", seen)
	}
	if seen.Stalled != 0 || seen.Forgotten != 0 || seen.ForgottenThenPage != 0 {
		t.Errorf("the page was read when it was to be left alone: %+v", seen)
	}
	if seen.Retaken != 1 {
		t.Errorf("a page taken again while it was stuck had %d readings behind it, want one", seen.Retaken)
	}
	if seen.Tabs == 0 || seen.TabsTwice != 0 || seen.TabsTold <= seen.Tabs {
		t.Errorf("the tabs were told again unchanged, or never: %+v", seen)
	}
}
