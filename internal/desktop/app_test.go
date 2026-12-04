package desktop

import (
	"bufio"
	"fmt"
	"net"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

func TestSPAFallback(t *testing.T) {
	dist := fstest.MapFS{
		"index.html":     &fstest.MapFile{Data: []byte("index")},
		"assets/main.js": &fstest.MapFile{Data: []byte("script")},
	}
	for _, tc := range []struct {
		name, method, target, wantPath string
		rewritten                      bool
	}{
		{"root", "GET", "/", "/", false},
		{"asset", "GET", "/assets/main.js", "/assets/main.js", false},
		{"directory", "GET", "/assets", "/assets", false},
		{"deep link", "GET", "/canvas/nested?repo=one", "/", true},
		{"missing asset", "GET", "/assets/missing.js", "/", true},
		{"wails endpoint", "GET", "/wails/runtime", "/wails/runtime", false},
		{"post", "POST", "/canvas", "/canvas", false},
		{"head", "HEAD", "/canvas", "/canvas", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.target, nil)
			got := spaFallback(req, dist)
			if got.URL.Path != tc.wantPath || (got != req) != tc.rewritten {
				t.Fatalf("path = %q, rewritten = %v; want %q, %v", got.URL.Path, got != req, tc.wantPath, tc.rewritten)
			}
			if got.URL.RawQuery != req.URL.RawQuery || req.URL.Path != httptest.NewRequest(tc.method, tc.target, nil).URL.Path {
				t.Fatal("fallback changed the query or original request")
			}
			if got.Method != tc.method || got.Header == nil || got.Context() != req.Context() {
				t.Fatal("fallback did not preserve request properties")
			}
		})
	}
}

func TestLaunchArgsPreserveUnicodePaths(t *testing.T) {
	path := "/tmp/Loom Repo — 東京"
	got, handoff := ParseLaunchArgs([]string{"loom", "--open-repo", path, "--handoff-addr=127.0.0.1:32100", "--handoff-token", "test-token"})
	if got != path || handoff.Address != "127.0.0.1:32100" || handoff.Token != "test-token" {
		t.Fatalf("parseLaunchArgs() = %q, %#v", got, handoff)
	}
	window := newWindowOptions(path)
	if window.URL != "/?openRepo=%2Ftmp%2FLoom+Repo+%E2%80%94+%E6%9D%B1%E4%BA%AC" {
		t.Fatalf("repo URL = %q", window.URL)
	}
}

func TestConcurrentHandoffsCreateOneWindowPerRepository(t *testing.T) {
	const requests = 24
	var created, focused atomic.Int32
	host := &desktopHost{
		pending:         make(map[string]pendingWindow),
		pendingHandoffs: make(map[string][]*Handoff),
		newWindow: func(string) pendingWindow {
			created.Add(1)
			return &testPendingWindow{focused: &focused}
		},
	}
	repoPath := t.TempDir() + "/Repo with spaces — 東京"
	var wg sync.WaitGroup
	for i := 0; i < requests; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			host.openRepoWindow(repoPath, nil)
		}()
	}
	wg.Wait()
	if got := created.Load(); got != 1 {
		t.Fatalf("created windows = %d, want one", got)
	}
	if got := focused.Load(); got != requests-1 {
		t.Fatalf("focused pending window %d times, want %d", got, requests-1)
	}
}

func TestHandoffAcknowledgesSuccessAndFailure(t *testing.T) {
	for _, status := range []string{"opened", "failed"} {
		t.Run(status, func(t *testing.T) {
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			token := "random-test-token"
			result := make(chan string, 1)
			go func() {
				conn, err := listener.Accept()
				if err != nil {
					result <- "accept error: " + err.Error()
					return
				}
				defer conn.Close()
				_ = conn.SetDeadline(time.Now().Add(time.Second))
				reader := bufio.NewReader(conn)
				gotToken, _ := reader.ReadString('\n')
				gotStatus, _ := reader.ReadString('\n')
				result <- gotToken + gotStatus
			}()
			(&Handoff{Address: listener.Addr().String(), Token: token}).Acknowledge(status)
			if got, want := <-result, fmt.Sprintf("%s\n%s\n", token, status); got != want {
				t.Fatalf("acknowledgment = %q, want %q", got, want)
			}
		})
	}
}

type testPendingWindow struct{ focused *atomic.Int32 }

func (w *testPendingWindow) Focus() { w.focused.Add(1) }

func (*testPendingWindow) OnWindowEvent(events.WindowEventType, func(*application.WindowEvent)) func() {
	return func() {}
}
