package api

import (
	"bufio"
	"encoding/json"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/api/v1/problems"
	"github.com/cgund98/minke/backend/api/v1/sessions"
	"github.com/cgund98/minke/backend/api/v1/terminals"
)

// tab shows a terminal of s1, as a window does.
type tab struct {
	t      *testing.T
	server *server
	path   string
	terminals.OpenedTerminal
	stream *bufio.Reader
	seen   string
}

func startTerminalServer(t *testing.T) (s *server, folder string) {
	t.Helper()
	// A person's own shell would read their own files.
	s = startServerIn(t, t.TempDir(), "SHELL=/bin/sh", "PS1=$ ")
	folder = s.addSession(t, newRepository(t))
	s.openWindow(t).untilCondition("ready")
	return s, folder
}

func (s *server) control(t *testing.T, command string) {
	t.Helper()
	res := s.do(t, http.MethodPost, session+"/sandbox/"+command, nil, nil)
	require.Equal(t, http.StatusOK, res.status, string(res.body))
}

func (s *server) openTab(t *testing.T, id string) *tab {
	t.Helper()
	return s.openTabAt(t, session+"/terminals/"+id)
}

func (s *server) openTabAt(t *testing.T, path string) *tab {
	t.Helper()
	p := &tab{t: t, server: s, path: path}
	p.OpenedTerminal = decode[terminals.OpenedTerminal](t, s.do(t, http.MethodPut, p.path, terminals.TerminalSize{Columns: 101, Rows: 31}, nil), http.StatusOK)
	p.connect()
	return p
}

func (p *tab) connect() {
	p.t.Helper()
	p.seen = ""
	p.stream = p.server.openStream(p.t, p.path+"/stream?shellId="+p.ShellID)
}

func (p *tab) send(action string, body any) {
	p.t.Helper()
	res := p.server.do(p.t, http.MethodPost, p.path+"/"+action, body, nil)
	require.Equal(p.t, http.StatusNoContent, res.status, string(res.body))
}

func (p *tab) types(text string) {
	p.t.Helper()
	p.send("input", terminals.ShellInput{ShellID: p.ShellID, Data: []byte(text)})
}

// reads waits until the output matches, and returns the first group.
func (p *tab) reads(pattern string) string {
	p.t.Helper()
	expression := regexp.MustCompile(pattern)
	for {
		if found := expression.FindStringSubmatchIndex(p.seen); found != nil {
			group := p.seen[found[2]:found[3]]
			p.seen = p.seen[found[1]:]
			return group
		}
		event := readEvent(p.t, p.stream)
		require.NotEqual(p.t, "ended", event["event"], "%s: %q", event["data"], p.seen)
		if event["event"] == "output" {
			var output terminals.TerminalOutput
			require.NoError(p.t, json.Unmarshal([]byte(event["data"]), &output))
			p.seen += string(output.Data)
		}
	}
}

func (p *tab) ends() terminals.TerminalEnded {
	p.t.Helper()
	for {
		if event := readEvent(p.t, p.stream); event["event"] == "ended" {
			var ended terminals.TerminalEnded
			require.NoError(p.t, json.Unmarshal([]byte(event["data"]), &ended))
			return ended
		}
	}
}

func TestTerminals(t *testing.T) {
	t.Parallel()
	s, folder := startTerminalServer(t)
	size := terminals.TerminalSize{Columns: 80, Rows: 24}
	requireProblem(t, s.do(t, http.MethodPut, session+"/terminals/a", size, nil), http.StatusConflict, problems.TypeSandboxNotRunning)
	requireProblem(t, s.do(t, http.MethodPut, "/api/v1/sessions/none/terminals/a", size, nil), http.StatusNotFound, problems.TypeSessionNotFound)
	s.control(t, "start")

	web, api := s.openTab(t, "web"), s.openTab(t, "api")
	assert.Equal(t, []int{1, 2}, []int{web.Number, api.Number})
	assert.Equal(t, []sessions.SessionTerminal{{ID: "web", Number: 1}, {ID: "api", Number: 2}}, s.list(t)[0].Terminals)
	web.types("stty size\r")
	web.reads(`(31 101)`)
	web.send("size", terminals.ShellSize{ShellID: web.ShellID, TerminalSize: size})
	web.types("stty size; secret=hunter$((40+2))\r")
	web.reads(`(24 80)`)
	web.types("mkdir web; cd web; echo =$secret=\r")
	web.reads(`=(hunter42)=`)

	// Another window, or this one after a reload.
	web.connect()
	web.reads(`(31 101)`)
	web.reads(`=(hunter42)=`)

	s.control(t, "restart")
	assert.Equal(t, "sandbox_stopped", web.ends().Reason)
	assert.Equal(t, "sandbox_stopped", api.ends().Reason)
	requireProblem(t, s.do(t, http.MethodPost, web.path+"/input", terminals.ShellInput{ShellID: web.ShellID, Data: []byte("x")}, nil), http.StatusNotFound, problems.TypeShellNotFound)
	resolved, err := filepath.EvalSymlinks(folder)
	require.NoError(t, err)
	// Minke looks for the folder a second after Enter, and nothing tells that it has.
	require.Eventually(t, func() bool {
		s.control(t, "restart")
		again := s.openTab(t, "web")
		again.types("echo =$(pwd -P)=\r")
		if again.reads(`=(/.*)=`) == filepath.Join(resolved, "web") {
			return true
		}
		again.types("cd " + filepath.Join(resolved, "web") + "\r")
		return false
	}, 30*time.Second, 2*time.Second)
	api = s.openTab(t, "api")
	api.types("echo =$(pwd -P)=\r")
	assert.Equal(t, resolved, api.reads(`=(/.*)=`), "each has a folder of its own")
	for _, tab := range []*tab{s.openTab(t, "web"), api} {
		tab.types("exit 3\r")
		assert.Equal(t, terminals.TerminalEnded{Reason: "exited", ExitCode: new(3)}, tab.ends())
	}

	res := s.do(t, http.MethodDelete, web.path, nil, nil)
	require.Equal(t, http.StatusNoContent, res.status, string(res.body))
	assert.Equal(t, []sessions.SessionTerminal{{ID: "api", Number: 2}}, s.list(t)[0].Terminals)
	web.connect()
	assert.Equal(t, "gone", web.ends().Reason)
	assert.Equal(t, 1, strings.Count(s.log(t), "/input"), "only the one that failed")
	assert.NotContains(t, s.log(t), "hunter")
}

func TestStopsWithOpenTerminals(t *testing.T) {
	t.Parallel()
	s, _ := startTerminalServer(t)
	s.control(t, "start")
	busy, idle := s.openTab(t, "busy"), s.openTab(t, "idle")
	busy.types("yes\r") // Nobody draws it.
	busy.reads(`(y\r\ny)`)
	idle.reads(`(\$)`)
	s.send(t, `{"event":"shutdown"}`)
	s.waitForCleanExit(t)
}

// What a person feels while typing: a key goes out in a request, and comes back in the
// stream.
func TestTypingComesBackQuickly(t *testing.T) {
	t.Parallel()
	s, _ := startTerminalServer(t)
	s.control(t, "start")
	p := s.openTab(t, "a")
	p.types("cat\r")
	p.reads(`(cat\r\n)`)
	var delays []time.Duration
	for range 100 {
		begin := time.Now()
		p.types("x")
		p.reads(`(x)`)
		delays = append(delays, time.Since(begin))
	}
	slices.Sort(delays)
	t.Logf("a key comes back after %s, and the slowest of 20 after %s", delays[50], delays[95])
	assert.Less(t, delays[50], 100*time.Millisecond)
}
