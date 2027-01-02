package app

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// picServer is the chat's computer, a Windows one: it answers each path with
// the next of its statuses (the last one from then on), and with a picture
// for 200.
type picServer struct {
	mu    sync.Mutex
	plan  map[string][]int
	asked []string
	// folders is closed once the server answers where a chat's folder is.
	folders chan struct{}
}

func (s *picServer) count(path string) (n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.asked {
		if p == path {
			n++
		}
	}
	return n
}

func (s *picServer) set(path string, statuses ...int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.plan[path] = statuses
}

func newPicServer(t *testing.T, plan map[string][]int) (*picServer, *api.Client) {
	t.Helper()
	var pic bytes.Buffer
	if err := png.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 120, 80))); err != nil {
		t.Fatal(err)
	}
	s := &picServer{plan: plan, folders: make(chan struct{})}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if id, ok := strings.CutPrefix(r.URL.Path, "/api/workspaces/"); ok {
			<-s.folders
			_, _ = w.Write([]byte(`{"id":"` + id + `","name":"x","path":"D:/` + id + `"}`))
			return
		}
		path := r.URL.Query().Get("path")
		s.mu.Lock()
		s.asked = append(s.asked, path)
		status := http.StatusNotFound
		if left := s.plan[path]; len(left) > 0 {
			status = left[0]
			if len(left) > 1 {
				s.plan[path] = left[1:]
			}
		}
		s.mu.Unlock()
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"error":"no"}`))
			return
		}
		_, _ = w.Write(pic.Bytes())
	}))
	t.Cleanup(srv.Close)
	c := api.NewClient(srv.URL)
	c.Remote = true
	was := msgPicWaits
	msgPicWaits = []time.Duration{time.Millisecond, time.Millisecond}
	t.Cleanup(func() { msgPicWaits = was })
	return s, c
}

// The line between the two computers drops for a moment: the picture is
// asked for again. One that isn't there is asked for once.
func TestMsgFetchImageAgain(t *testing.T) {
	const path = "C:/example/preview.png"
	for name, tc := range map[string]struct {
		plan  []int
		ok    bool
		asked int
	}{
		"back at once":   {[]int{502, 200}, true, 2},
		"back a bit on":  {[]int{503, 503, 200}, true, 3},
		"stays away":     {[]int{502}, false, 3},
		"no such file":   {[]int{404}, false, 1},
		"not a picture?": {[]int{400}, false, 1},
	} {
		s, c := newPicServer(t, map[string][]int{path: tc.plan})
		_, err := msgFetchImageAgain(context.Background(), c, path, "")
		if (err == nil) != tc.ok || s.count(path) != tc.asked {
			t.Errorf("%s: err %v, asked %d times, want ok %v after %d", name, err, s.count(path), tc.ok, tc.asked)
		}
	}
	// Nobody listening is the line's fault too.
	c := api.NewClient("http://127.0.0.1:1")
	c.Remote = true
	if _, err := msgFetchImage(context.Background(), c, path, ""); !msgPicLineFault(err) {
		t.Errorf("no connection is not taken for a fault of the line: %v", err)
	}
}

// A Markdown address writes a space as %20; the file has the space. One
// whose name really holds a percent sign is still itself.
func TestMsgFetchImagePercent(t *testing.T) {
	s, c := newPicServer(t, map[string][]int{
		"C:/Users/Li Lei/a b.png": {200},
		"C:/out/50%25.png":        {200},
	})
	for _, u := range []string{"C:/Users/Li%20Lei/a%20b.png", "C:/out/50%25.png", "file:///C:/Users/Li%20Lei/a%20b.png"} {
		if _, err := msgFetchImage(context.Background(), c, u, ""); err != nil {
			t.Errorf("%s: %v (asked for %q)", u, err, s.asked)
		}
	}
	if n := s.count("C:/out/50%.png"); n != 0 {
		t.Error("a name with a percent sign was read as another file")
	}
}

// What is left where a picture failed says which one, not where the other
// computer keeps it, and Retry or a new connection brings it.
func TestMsgPicFailedRow(t *testing.T) {
	const path = "C:/Users/someone/work/preview.png"
	s, c := newPicServer(t, map[string][]int{path: {502}})
	a := New()
	a.client = c
	pal := theme.For(true)
	tt := ui.NewTester(func(cc *ui.Context) {
		ui.Column(cc).Padding(20).Children(func() { a.w5MdImage(cc, pal, nil, path, 300) })
	}, 600, 400)
	posted := make(chan func(), 32)
	a.post = func(fn func()) { posted <- fn }
	until := func(what string, ok func() bool) {
		t.Helper()
		for i := 0; i < 400; i++ {
			for len(posted) > 0 {
				(<-posted)()
			}
			tt.Frame()
			if ok() {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("%s: %q", what, tt.Texts())
	}
	failed := func() bool { return tt.HasText("Failed to load: preview.png") }
	until("no row for the failed picture", failed)
	if strings.Contains(strings.Join(tt.Texts(), "\n"), "someone") {
		t.Errorf("the other computer's path is on the screen: %q", tt.Texts())
	}
	s.set(path, 200)
	before := s.count(path)
	tt.Frame()
	if s.count(path) != before || !failed() {
		t.Error("a failed picture was asked for by drawing it")
	}
	tt.Click("Retry")
	until("Retry did not bring the picture", func() bool { _, ok := tt.Find("Image"); return ok && !failed() })

	s.set(path, 502)
	delete(a.msgState().media.pics, path)
	until("no row the second time", failed)
	s.set(path, 200)
	a.msgPicsReconnected()
	until("a new connection did not bring the picture", func() bool { _, ok := tt.Find("Image"); return ok && !failed() })
}

// A path relative to the chat's folder waits for the folder instead of
// flashing an error, and two projects' ./chart.png are two pictures.
func TestMsgPicRelative(t *testing.T) {
	s, c := newPicServer(t, map[string][]int{"D:/one/chart.png": {200}})
	a := New()
	a.client = c
	one, two := "one", "two"
	a.threads = []api.Thread{{ID: "t1", WorkspaceID: &one}, {ID: "t2", WorkspaceID: &two}, {ID: "t3"}}
	a.current = "t1"
	pal := theme.For(true)
	tt := ui.NewTester(func(cc *ui.Context) {
		ui.Column(cc).Padding(20).Children(func() { a.w5MdImage(cc, pal, nil, "./chart.png", 300) })
	}, 600, 400)
	posted := make(chan func(), 32)
	a.post = func(fn func()) { posted <- fn }
	failed := func() bool { return tt.HasText("Failed to load: chart.png") }
	shown := func() bool { _, ok := tt.Find("Image"); return ok }
	until := func(what string, ok func() bool) {
		t.Helper()
		for i := 0; i < 400; i++ {
			for len(posted) > 0 {
				(<-posted)()
			}
			tt.Frame()
			if ok() {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("%s: %q", what, tt.Texts())
	}
	for range 5 {
		tt.Frame()
		if _, ok := tt.Find("Loading image..."); !ok || failed() {
			t.Fatalf("the folder is not known yet, and the picture does not wait: %q", tt.Texts())
		}
	}
	close(s.folders)
	until("the picture did not come with its folder", shown)

	a.current = "t2" // its folder has no such file
	until("another project's chart.png stands in", func() bool { return failed() && !shown() })
	if s.count("D:/two/chart.png") != 1 {
		t.Errorf("asked for %q", s.asked)
	}
	a.current = "t3" // in no folder: nothing to ask again
	until("no row in a chat without a folder", failed)
	if tt.HasText("Retry") {
		t.Error("Retry for a path that leads nowhere")
	}
	a.current = "t1"
	until("the first picture is gone", shown)
}
